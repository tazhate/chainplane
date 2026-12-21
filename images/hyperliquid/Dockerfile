# hl-visor for mainnet, after github.com/hyperliquid-dex/node. The visor
# downloads hl-node at run time and checks its signature with the key
# imported here. Upstream serves only the current visor, so a new release
# breaks the checksum: check the new binary, then bump VERSION and SHA256.
FROM ubuntu:24.04@sha256:541f4bc68ba6724c7bbf055e3f8e9fd1be134f690a5521a22e7904249ed82f09
ARG SHA256=89338207c793d80ac2fba75bb0d36c659e2cabc87a94e61a57ba532b8d212e31
ARG KEY_SHA256=586b5d1104da3b16df92f3901afa567231f813ae74f0660425c8dc07fb1a9872
ADD --checksum=sha256:${SHA256} --chmod=0755 https://binaries.hyperliquid.xyz/Mainnet/hl-visor /usr/local/bin/hl-visor
ADD --chmod=0644 https://binaries.hyperliquid.xyz/Mainnet/hl-visor.asc /tmp/hl-visor.asc
ADD --checksum=sha256:${KEY_SHA256} --chmod=0644 https://raw.githubusercontent.com/hyperliquid-dex/node/main/pub_key.asc /usr/local/share/hyperliquid-pub_key.asc
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl gnupg \
    && rm -rf /var/lib/apt/lists/* \
    && export GNUPGHOME=/tmp/gnupg && mkdir -m 0700 /tmp/gnupg \
    && gpg --import /usr/local/share/hyperliquid-pub_key.asc \
    && gpg --verify /tmp/hl-visor.asc /usr/local/bin/hl-visor \
    && gpgconf --kill all && rm -rf /tmp/gnupg /tmp/hl-visor.asc && hl-visor --version
ENTRYPOINT ["hl-visor"]
