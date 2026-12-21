# gwemix (RocksDB build) from the upstream release tarball. Mainnet genesis
# and bootnodes are built into the binary.
FROM ubuntu:22.04@sha256:f8094bc50f643efc04935a4bc01e4050c7e117cfaefc6653c8215aa876f7762f
ARG VERSION=0.11.0
ARG BUILD=stable-9969591a
ARG SHA256=455519a9b0ca870ee8d3aa47490b453d46a0ac85632818e5315c5fca9e38d830
ADD --checksum=sha256:${SHA256} https://github.com/wemixarchive/go-wemix/releases/download/w${VERSION}/gwemix-v${VERSION}-${BUILD}-linux-amd64-ubuntu22.04-rocksdb.tar.gz /tmp/gwemix.tar.gz
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates libjemalloc2 libsnappy1v5 \
    && rm -rf /var/lib/apt/lists/* \
    && tar -xzf /tmp/gwemix.tar.gz -C /usr/local bin/gwemix && rm /tmp/gwemix.tar.gz \
    && gwemix version
ENTRYPOINT ["gwemix"]
