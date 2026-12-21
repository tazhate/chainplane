# Node images

Dockerfiles for chains whose upstream ships binaries or source but no usable container image.

| Directory | Contents | Source |
|---|---|---|
| `bittorrent` | `bttc`, `deliveryd` | built from pinned commits of `bttcprotocol/bttc` and `bttcprotocol/delivery` |
| `cronos` | `cronosd` | release tarball |
| `hyperliquid` | `hl-visor` | `binaries.hyperliquid.xyz`, signature checked at build time |
| `sonic` | `sonicd`, `sonictool` | release binaries |
| `wemix` | `gwemix` (RocksDB) | release tarball |

Base images are pinned by digest and downloads by sha256. All images are `linux/amd64`.

## Build and publish

The tag comes from the adapter default in `internal/adapters/versions_gen.go`.

```bash
make node-image CHAIN=sonic          # build
make node-image CHAIN=sonic PUSH=1   # build and push, needs docker login ghcr.io
```

A package pushed to ghcr.io for the first time is private. Make it public in the package settings, or clusters cannot pull it.

To bump a version, change the `ARG` values in the Dockerfile and the tag in `versions_gen.go`, then run the node for a minute:

```bash
go run ./cmd/chainsmoke -level 1 -chains '^sonic$'
```

## Limits

- `cronos` state syncs from a short list of peers that serve recent snapshots. If they go away, set others with `spec.extraArgs: ["--p2p.persistent_peers", "..."]`.
- `sonic`: the first start downloads a genesis file (about 7 GB, or 190 GB for `nodeType: archive`) and imports it before the node runs.
- `wemix` and `bittorrent` sync from genesis. BTTC publishes snapshots at `snapshots.bt.io`.
- `hyperliquid`: peers prefer nodes that are reachable on public ports 4001 and 4002. Upstream serves only the current `hl-visor`, so an old Dockerfile stops building after a release.
- `shibarium` has no image here. None of the published bootnodes and Heimdall seeds accepted a connection in December 2026, so a node could not be checked.
