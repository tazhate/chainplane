# BTTC's bttc (bor fork) and deliveryd (heimdall fork), built from pinned
# commits: upstream publishes neither binaries nor images.
FROM golang:1.23-bookworm@sha256:167053a2bb901972bf2c1611f8f52c44d5fe7e762e5cab213708d82c421614db AS build
ARG BTTC_VERSION=v1.1.0
ARG BTTC_COMMIT=d7cf007ce7983cffbf1f4a1ff55637b4860ae630
ARG DELIVERY_VERSION=v1.1.1
ARG DELIVERY_COMMIT=ac44eaf2fdda31db180f59f56c041c6f351c1ffb
ADD https://github.com/bttcprotocol/bttc.git#${BTTC_COMMIT} /src/bttc
ADD https://github.com/bttcprotocol/delivery.git#${DELIVERY_COMMIT} /src/delivery
# The memsize dependency links against runtime internals, which Go 1.23+
# allows only with -checklinkname=0.
RUN cd /src/bttc && go build -trimpath -ldflags "-s -w -checklinkname=0 -X main.gitCommit=${BTTC_COMMIT}" -o /out/bttc ./cmd/geth
RUN cd /src/delivery && go build -trimpath -ldflags "-s -w -checklinkname=0 \
      -X github.com/cosmos/cosmos-sdk/version.Version=${DELIVERY_VERSION} \
      -X github.com/cosmos/cosmos-sdk/version.Commit=${DELIVERY_COMMIT}" -o /out/ ./cmd/deliveryd

FROM ubuntu:24.04@sha256:541f4bc68ba6724c7bbf055e3f8e9fd1be134f690a5521a22e7904249ed82f09
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/ /usr/local/bin/
RUN bttc version && deliveryd version
ENTRYPOINT ["bttc"]
