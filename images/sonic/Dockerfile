# sonicd and sonictool from the upstream release. curl fetches the genesis.
FROM ubuntu:24.04@sha256:541f4bc68ba6724c7bbf055e3f8e9fd1be134f690a5521a22e7904249ed82f09
ARG VERSION=2.2.8
ARG SONICD_SHA256=2ce2ecc7d5103b41f46928aafa61fbe497578d652f190184a94f3ed54a441316
ARG SONICTOOL_SHA256=1c63ee33b56f7d534b6476b47e505bdbcf03ae3d0c702cacf53b715cf13d9851
ADD --checksum=sha256:${SONICD_SHA256} --chmod=0755 https://github.com/0xsoniclabs/sonic/releases/download/v${VERSION}/sonicd /usr/local/bin/sonicd
ADD --checksum=sha256:${SONICTOOL_SHA256} --chmod=0755 https://github.com/0xsoniclabs/sonic/releases/download/v${VERSION}/sonictool /usr/local/bin/sonictool
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl \
    && rm -rf /var/lib/apt/lists/* && sonicd version
ENTRYPOINT ["sonicd"]
