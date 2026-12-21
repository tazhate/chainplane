/*
Copyright (c) 2026 tazhate <hate@tazhate.ru>
SPDX-License-Identifier: Apache-2.0

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
package snapshot

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
)

func envMap(c corev1.Container) map[string]corev1.EnvVar {
	m := map[string]corev1.EnvVar{}
	for _, e := range c.Env {
		m[e.Name] = e
	}
	return m
}

func TestBuildUpstreamContainerGCS(t *testing.T) {
	src := Source{GCSBucket: "bucket", GCSObject: "slug/latest.tar", StripComponents: 1, TargetDir: "/data/reth"}

	t.Setenv("SNAPSHOT_GCS_BILLING_PROJECT", "my-project")
	t.Setenv("SNAPSHOT_GCS_CREDENTIALS_SECRET", "gcs-key")
	env := envMap(BuildUpstreamContainer(src))
	for name, want := range map[string]string{
		"GCS_BUCKET": "bucket", "GCS_OBJECT": "slug/latest.tar", "GCS_BILLING_PROJECT": "my-project",
		"STRIP_COMPONENTS": "1", "TARGET_DIR": "/data/reth",
	} {
		if got := env[name].Value; got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	creds := env["GCS_CREDENTIALS_JSON"]
	if creds.Value != "" || creds.ValueFrom == nil || creds.ValueFrom.SecretKeyRef == nil {
		t.Fatalf("credentials must come from a Secret, got %+v", creds)
	}
	if ref := creds.ValueFrom.SecretKeyRef; ref.Name != "gcs-key" || ref.Key != GCSCredentialsKey {
		t.Errorf("SecretKeyRef = %s/%s", ref.Name, ref.Key)
	}

	t.Setenv("SNAPSHOT_GCS_CREDENTIALS_SECRET", "")
	if _, ok := envMap(BuildUpstreamContainer(src))["GCS_CREDENTIALS_JSON"]; ok {
		t.Error("GCS_CREDENTIALS_JSON set without a configured Secret")
	}
}

func TestBuildUpstreamContainerPublic(t *testing.T) {
	t.Setenv("SNAPSHOT_GCS_BILLING_PROJECT", "my-project")
	for _, src := range []Source{{ManifestURL: "https://x/latest.json"}, {URL: "https://x/a.tar"}} {
		env := envMap(BuildUpstreamContainer(src))
		if _, ok := env["GCS_BILLING_PROJECT"]; ok {
			t.Errorf("%+v: billing project leaked into a public download", src)
		}
	}
}

// restorePython returns an interpreter able to run the restore script.
func restorePython(t *testing.T) string {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found")
	}
	probe := "import requests, tarfile; tarfile.data_filter"
	if err := exec.CommandContext(t.Context(), python, "-c", probe).Run(); err != nil {
		t.Skip("python3 lacks requests or tarfile.data_filter")
	}
	return python
}

type entry struct{ name, body string }

func makeTar(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: 0o600, Size: int64(len(e.body)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// runRestore runs the script. The chown to the pod fsGroup needs root, so it
// is stubbed out.
func runRestore(t *testing.T, target string, env ...string) (string, error) {
	t.Helper()
	script := "import os, tarfile\nos.chown = lambda *a, **k: None\n" +
		"tarfile.TarFile.chown = lambda *a, **k: None\n" + upstreamRestorePy
	cmd := exec.CommandContext(t.Context(), restorePython(t), "-c", script)
	cmd.Env = append(os.Environ(), append(env, "TARGET_DIR="+target)...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestUpstreamRestoreResumes(t *testing.T) {
	big := make([]byte, 6<<20)
	src := rand.NewChaCha8([32]byte{1})
	_, _ = src.Read(big)
	archive := makeTar(t,
		entry{"mnt/proofs/skip", "x"}, entry{"mnt/db/mdbx.dat", string(big)}, entry{"mnt/static_files/a", "sf"})

	var gets, ranged atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/version", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprintln(w, "2026") })
	mux.HandleFunc("/2026.tar.sha256", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, "%s  2026.tar\n", sum(archive))
	})
	mux.HandleFunc("/2026.tar", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			ranged.Add(1)
		}
		if gets.Add(1) == 1 {
			// Promise the whole body, send a third of it, drop the connection.
			w.Header().Set("Content-Length", fmt.Sprint(len(archive)))
			_, _ = w.Write(archive[:len(archive)/3])
			panic(http.ErrAbortHandler)
		}
		http.ServeContent(w, r, "2026.tar", time.Time{}, bytes.NewReader(archive))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	target := filepath.Join(t.TempDir(), "reth")
	env := []string{
		"SNAPSHOT_URL=" + srv.URL + "/{version}.tar", "VERSION_URL=" + srv.URL + "/version",
		"SHA256_SUFFIX=.sha256", "STRIP_COMPONENTS=1", "EXCLUDE=proofs",
	}
	out, err := runRestore(t, target, env...)
	if err != nil {
		t.Fatalf("restore: %v\n%s", err, out)
	}
	if ranged.Load() == 0 {
		t.Error("no Range request after the dropped connection")
	}
	got, err := os.ReadFile(filepath.Join(target, "db", "mdbx.dat"))
	if err != nil || !bytes.Equal(got, big) {
		t.Errorf("db/mdbx.dat differs (err=%v)", err)
	}
	if _, err := os.Stat(filepath.Join(target, "static_files", "a")); err != nil {
		t.Error(err)
	}
	for _, gone := range []string{filepath.Join(target, "proofs"), target + ".restoring"} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("%s exists", gone)
		}
	}

	before := gets.Load()
	if out, err := runRestore(t, target, env...); err != nil {
		t.Fatalf("second run: %v\n%s", err, out)
	}
	if gets.Load() != before {
		t.Error("a restored datadir was downloaded again")
	}
}

func TestUpstreamRestoreRejects(t *testing.T) {
	good := makeTar(t, entry{"db/mdbx.dat", "data"})
	tests := []struct {
		name    string
		archive []byte
		digest  string
		want    string
	}{
		{"checksum mismatch", good, strings.Repeat("0", 64), "SHA-256 mismatch"},
		{"no db", makeTar(t, entry{"other/file", "x"}), "", "has no db"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/latest.json" {
					_, _ = fmt.Fprintf(w, `{"url":"http://%s/a.tar","sha256":%q}`, r.Host, tt.digest)
					return
				}
				http.ServeContent(w, r, "a.tar", time.Time{}, bytes.NewReader(tt.archive))
			}))
			defer srv.Close()
			target := filepath.Join(t.TempDir(), "reth")
			out, err := runRestore(t, target, "MANIFEST_URL="+srv.URL+"/latest.json")
			if err == nil || !strings.Contains(out, tt.want) {
				t.Fatalf("err=%v, output %q, want %q", err, out, tt.want)
			}
			if _, err := os.Stat(filepath.Join(target, "db")); !os.IsNotExist(err) {
				t.Error("rejected snapshot was moved into place")
			}
		})
	}
}

func TestUpstreamRestoreNeedsBillingProject(t *testing.T) {
	out, err := runRestore(t, filepath.Join(t.TempDir(), "reth"),
		"GCS_BUCKET=b", "GCS_OBJECT=o", "GCS_BILLING_PROJECT=")
	if err == nil || !strings.Contains(out, "snapshot.gcs.billingProject") {
		t.Fatalf("err=%v, output %q", err, out)
	}
}
