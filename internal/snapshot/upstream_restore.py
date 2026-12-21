"""Restore a chain operator's published snapshot into TARGET_DIR.

Streams the archive, so the volume never holds it next to the extracted
data. A dropped connection resumes with a Range request. Data is extracted
into a staging directory and moved into place only after the whole archive
was read (and its SHA-256 matched, when the publisher provides one), so an
interrupted restore never looks like a finished one.
"""

import hashlib
import io
import json
import os
import shutil
import sys
import tarfile
import time
from pathlib import Path
from urllib.parse import quote

import requests

CHUNK = 1 << 20
MAX_RETRIES = 20  # consecutive failures without progress
TIMEOUT = (30, 120)
GID = 1000  # the pod fsGroup


def log(msg: str) -> None:
    print(msg, flush=True)


def fail(msg: str) -> None:
    sys.exit(f"ERROR: {msg}")


class ResumingReader(io.RawIOBase):
    """Readable stream over an HTTP object that survives dropped connections."""

    def __init__(self, session: requests.Session, url: str, params: dict[str, str]) -> None:
        self.session, self.url, self.params = session, url, params
        self.sha256 = hashlib.sha256()
        self.pos = 0
        self.size: int | None = None
        self.etag: str | None = None
        self.resp: requests.Response | None = None
        self._open()

    def _open(self) -> None:
        headers = {"Accept-Encoding": "identity"}
        if self.pos:
            headers["Range"] = f"bytes={self.pos}-"
            if self.etag:
                headers["If-Match"] = self.etag
        resp = self.session.get(
            self.url, params=self.params, headers=headers, stream=True, timeout=TIMEOUT
        )
        if 400 <= resp.status_code < 500 and resp.status_code not in (408, 429):
            fail(f"GET {self.url}: HTTP {resp.status_code}: {resp.text[:500]}")
        resp.raise_for_status()
        if self.pos and resp.status_code != 206:
            fail("the server ignored the Range request, cannot resume")
        if not self.pos:
            self.size = int(resp.headers["Content-Length"])
            etag = resp.headers.get("ETag", "")
            # If-Match needs a strong validator.
            self.etag = etag if etag and not etag.startswith("W/") else None
            log(f"size: {self.size >> 20} MiB")
        self.resp = resp

    def readable(self) -> bool:
        return True

    def readinto(self, buf) -> int:
        if self.pos == self.size:
            return 0
        for attempt in range(MAX_RETRIES):
            try:
                if self.resp is None:
                    self._open()
                data = self.resp.raw.read(min(len(buf), CHUNK))
                if not data:
                    raise ConnectionError("connection closed early")
                break
            except (requests.RequestException, OSError, ConnectionError) as exc:
                self._drop(exc, attempt)
            except Exception as exc:  # urllib3 raises its own hierarchy
                if not type(exc).__module__.startswith("urllib3"):
                    raise
                self._drop(exc, attempt)
        else:
            fail(f"giving up at {self.pos >> 20} MiB after {MAX_RETRIES} attempts")
        buf[: len(data)] = data
        self.sha256.update(data)
        before = self.pos
        self.pos += len(data)
        if before >> 30 != self.pos >> 30:
            log(f"downloaded {self.pos >> 30} of {self.size >> 30} GiB")
        return len(data)

    def _drop(self, exc: Exception, attempt: int) -> None:
        log(f"download interrupted at {self.pos >> 20} MiB ({exc}), resuming")
        if self.resp is not None:
            self.resp.close()
        self.resp = None
        time.sleep(min(2**attempt, 60))


def gcs_source(bucket: str, name: str) -> tuple[requests.Session, str, dict[str, str]]:
    project = os.environ.get("GCS_BILLING_PROJECT", "")
    if not project:
        fail(
            f"gs://{bucket}/{name} is a requester-pays snapshot: set "
            "snapshot.gcs.billingProject in the chainplane Helm values. To start "
            "without it (for example on a datadir you restored yourself), set "
            "spec.snapshot.disabled: true"
        )
    import google.auth
    from google.auth.transport.requests import AuthorizedSession
    from google.oauth2 import service_account

    scopes = ["https://www.googleapis.com/auth/devstorage.read_only"]
    if key := os.environ.get("GCS_CREDENTIALS_JSON"):
        creds = service_account.Credentials.from_service_account_info(
            json.loads(key), scopes=scopes
        )
    else:
        creds, _ = google.auth.default(scopes=scopes)
    url = f"https://storage.googleapis.com/storage/v1/b/{bucket}/o/{quote(name, safe='')}"
    return AuthorizedSession(creds), url, {"alt": "media", "userProject": project}


def get(url: str) -> requests.Response:
    resp = requests.get(url, timeout=TIMEOUT)
    resp.raise_for_status()
    return resp


def resolve() -> tuple[requests.Session, str, dict[str, str], str]:
    """Return session, url, query parameters and expected SHA-256 ("" if none)."""
    if bucket := os.environ.get("GCS_BUCKET"):
        return *gcs_source(bucket, os.environ["GCS_OBJECT"]), ""
    if manifest := os.environ.get("MANIFEST_URL"):
        doc = get(manifest).json()
        return requests.Session(), doc["url"], {}, doc["sha256"]
    url = os.environ["SNAPSHOT_URL"]
    digest = ""
    if version_url := os.environ.get("VERSION_URL"):
        url = url.replace("{version}", get(version_url).text.strip())
    if os.environ.get("SHA256_SUFFIX"):
        digest = get(url + os.environ["SHA256_SUFFIX"]).text.split()[0]
    return requests.Session(), url, {}, digest


def member_filter(strip: int, exclude: set[str]):
    """Strip leading path components, drop excluded top-level entries and make
    everything writable for the pod fsGroup."""

    def apply(member: tarfile.TarInfo, dest: str) -> tarfile.TarInfo | None:
        parts = [p for p in member.name.split("/") if p not in ("", ".")][strip:]
        if not parts or parts[0] in exclude:
            return None
        member = member.replace(name="/".join(parts), deep=False)
        member = tarfile.data_filter(member, dest)
        mode = 0o2775 if member.isdir() else 0o664
        return member.replace(mode=mode, uid=0, gid=GID, uname="", gname="", deep=False)

    return apply


def extract(reader: ResumingReader, name: str, staging: Path) -> None:
    buffered = io.BufferedReader(reader, buffer_size=4 * CHUNK)
    stream = buffered
    if name.endswith(".zst"):
        import zstandard

        stream = zstandard.ZstdDecompressor(max_window_size=1 << 31).stream_reader(
            buffered, read_across_frames=True
        )
    strip = int(os.environ.get("STRIP_COMPONENTS", "0"))
    exclude = set(filter(None, os.environ.get("EXCLUDE", "").split(",")))
    with tarfile.open(fileobj=stream, mode="r|", bufsize=CHUNK, copybufsize=CHUNK) as tar:
        tar.extractall(staging, filter=member_filter(strip, exclude))
    while buffered.read(CHUNK):  # trailing padding still counts for the digest
        pass


def main() -> None:
    target = Path(os.environ["TARGET_DIR"])
    required = os.environ.get("REQUIRED_ENTRY", "db")
    if (target / required).exists():
        log(f"{target / required} exists, nothing to restore")
        return
    staging = target.with_name(target.name + ".restoring")
    if staging.exists():
        log(f"removing {staging}, left by an interrupted restore")
        shutil.rmtree(staging)
    staging.mkdir(parents=True)

    session, url, params, digest = resolve()
    log(f"restoring {url} into {target}")
    reader = ResumingReader(session, url, params)
    extract(reader, url.split("?")[0], staging)
    if digest and reader.sha256.hexdigest() != digest:
        fail(f"SHA-256 mismatch: got {reader.sha256.hexdigest()}, want {digest}")
    if not (staging / required).exists():
        fail(f"the archive has no {required} at its top level")

    target.mkdir(parents=True, exist_ok=True)
    # The required entry marks a finished restore, so it moves last.
    for entry in sorted(staging.iterdir(), key=lambda p: p.name == required):
        dest = target / entry.name
        if dest.is_dir():
            shutil.rmtree(dest)
        entry.rename(dest)
    staging.rmdir()
    os.chown(target, -1, GID)
    target.chmod(0o2775)
    log("snapshot restore complete")


if __name__ == "__main__":
    main()
