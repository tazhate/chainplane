# cronosd from the upstream release tarball.
FROM ubuntu:24.04@sha256:541f4bc68ba6724c7bbf055e3f8e9fd1be134f690a5521a22e7904249ed82f09
ARG VERSION=1.8.2
ARG SHA256=4c238288f063449dc15b4de24869c97b96e3510bf0279ca476966958188ee7ec
ADD --checksum=sha256:${SHA256} https://github.com/crypto-org-chain/cronos/releases/download/v${VERSION}/cronos_${VERSION}_Linux_x86_64.tar.gz /tmp/cronos.tar.gz
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir /tmp/x && tar -xzf /tmp/cronos.tar.gz -C /tmp/x \
    && install -m 0755 "$(find /tmp/x -type f -name cronosd)" /usr/local/bin/cronosd \
    && rm -rf /tmp/x /tmp/cronos.tar.gz && cronosd version --home /tmp/h && rm -rf /tmp/h
ENTRYPOINT ["cronosd"]
