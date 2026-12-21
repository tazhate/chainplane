<p align="center">
  <img src="assets/logo.png" alt="ChainPlane" width="600"/>
</p>

# ChainPlane

A Kubernetes operator for deploying and managing blockchain full nodes.
Supports **102 chains** with built-in health monitoring, snapshot bootstrapping, and automatic recovery.

[![License: Apache 2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](https://www.apache.org/licenses/LICENSE-2.0)
[![Go](https://img.shields.io/badge/Go-1.23+-00ADD8.svg)](https://golang.org/)
[![Kubernetes](https://img.shields.io/badge/Kubernetes-1.25+-326CE5.svg)](https://kubernetes.io/)
[![Release](https://img.shields.io/github/v/release/tazhate/chainplane)](https://github.com/tazhate/chainplane/releases)

> **⚠ Alpha software.** The CRD API is `v1alpha2` — breaking changes may occur in minor releases until promoted to `v1beta1`. Not recommended for production without thorough testing in your environment. Bug reports and feedback are very welcome.

## Overview

`chainplane` manages the full lifecycle of blockchain nodes on Kubernetes.
Define a `ChainInstance` custom resource and the operator handles everything:
StatefulSet creation, persistent storage, configuration, health monitoring, and automatic recovery.

```yaml
apiVersion: chains.chainplane.io/v1alpha2
kind: ChainInstance
metadata:
  name: bitcoin-mainnet
  namespace: blockchain-nodes
spec:
  chain: bitcoin
  network: mainnet
  nodeGroup: heavy
  storage:
    size: 600Gi
    storageClass: fast-nvme
  resources:
    requests:
      cpu: "2"
      memory: 8Gi
```

## Key Features

- **102 supported chains** — Bitcoin family, Ethereum (4 clients), all major EVM L2s (OP Stack, ZK Stack, Arbitrum Orbit/Nitro), Cosmos SDK ecosystem, Solana, TON, TRON, NEAR, XRP, Stellar, Cardano, Polkadot, Sui, Aptos, and more
- **Chain-specific health checks** — per-chain RPC polling with sync progress, ETA calculation, and peer count tracking
- **Auto-recovery** — nodes stuck in Degraded phase restart automatically after a configurable timeout (default 15 min)
- **Snapshot bootstrap** — MinIO-based snapshot restore to skip days of initial sync
- **Multi-client Ethereum** — Nethermind, Geth, Reth, and Erigon selectable via a single CRD field
- **Adapter pattern** — each chain is a self-contained Go file providing image, config template, health check, CLI flags, env vars, and probes
- **DefaultResources() on all 102 adapters** — recommended CPU/memory/storage derived from official chain documentation; the validating webhook uses these to warn when resources are below recommended minimums
- **VersionPolicy() on 96/102 adapters** — drives `ChainVersionCatalog` auto-tracking by declaring the registry, repository, and tag pattern for each chain image
- **Multi-registry support** — docker.io, ghcr.io, Google Artifact Registry (`us-docker.pkg.dev`), and Amazon ECR Public (`public.ecr.aws`) via a unified OCI v2 client
- **Webhook validation** — admission webhook enforces minimum storage/memory requirements and immutable chain/network fields
- **Sidecars** — attach consensus-layer clients (e.g. Lighthouse for Ethereum) or any helper process

## Quick Start

### Prerequisites

- Go 1.23+
- kubectl 1.25+
- Access to a Kubernetes cluster

### Install via Helm (OCI)

```sh
helm install chainplane oci://ghcr.io/tazhate/charts/chainplane \
  --version 0.2.3 \
  --namespace chainplane-system \
  --create-namespace
```

Or from a specific tag:

```sh
helm install chainplane oci://ghcr.io/tazhate/charts/chainplane \
  --version 0.2.3 \
  --namespace chainplane-system \
  --create-namespace \
  --set image.tag=v0.2.3
```

### Install from source

```sh
git clone https://github.com/tazhate/chainplane.git
cd chainplane
make install
make deploy IMG=ghcr.io/tazhate/chainplane:latest
```

### Create Your First Node

```yaml
apiVersion: chains.chainplane.io/v1alpha2
kind: ChainInstance
metadata:
  name: bitcoin-mainnet
  namespace: blockchain-nodes
spec:
  chain: bitcoin
  network: mainnet
  nodeType: rpc
  nodeGroup: heavy
  storage:
    size: 600Gi
    storageClass: fast-nvme
  resources:
    requests:
      cpu: "2"
      memory: 8Gi
    limits:
      cpu: "4"
      memory: 16Gi
  rpc:
    enabled: true
    port: 8332
```

```sh
kubectl apply -f bitcoin-node.yaml
kubectl get chaininstances -w
```

```
NAME              CHAIN     NETWORK   TYPE   PHASE     HEIGHT    PEERS   SYNC     ETA
bitcoin-mainnet   bitcoin   mainnet   rpc    Syncing   830241    12      73.2%    14h22m
```

Sample manifests for all 102 chains are in [`config/samples/`](config/samples/).

## Architecture

```
ChainInstance CR
       │
       ▼
  Reconciler (30 s loop)
       │
       ├─── Adapter Registry
       │         Each chain adapter provides:
       │         ├── DefaultImage()       container image per client
       │         ├── ConfigTemplate()     renders config file into ConfigMap
       │         ├── HealthCheck()        calls chain RPC → SyncStatus
       │         ├── ContainerArgs()      CLI flags (optional)
       │         ├── ContainerCommand()   entrypoint override (optional)
       │         ├── ContainerEnv()       env vars (optional)
       │         ├── LivenessProbe()      k8s liveness probe
       │         └── StartupProbe()       for slow-starting chains (optional)
       │
       ├─── Managed Resources
       │         ├── StatefulSet          node pod(s)
       │         ├── PVC                  chain data (persistent)
       │         ├── ConfigMap            rendered chain config file
       │         └── Services             RPC + P2P (ClusterIP or NodePort)
       │
       ├─── Health Trigger System
       │         ├── sync_lag             block lag behind chain tip
       │         ├── error_rate           RPC error ratio over time window
       │         ├── latency              p99 RPC response time
       │         ├── crash_loop           container restart count
       │         └── disk_usage           PVC utilization percentage
       │
       └─── Snapshot Init Container      MinIO download + extract before node start
```

Node lifecycle: `Pending` → `Syncing` → `Healthy` → `Degraded` → (auto-restart)

## Supported Chains

Chains marked "none, set `spec.image`" have no usable public container image upstream, or moved to a node stack the adapter does not model yet. The webhook rejects them without `spec.image`. If the webhook is disabled, the controller marks them `Failed` with a `Degraded` condition, reason `ImageRequired`.

Images under `ghcr.io/tazhate/chainplane/` are built in this repository because upstream ships only binaries or source. They are `linux/amd64` only; see [images/](images/README.md).

### Bitcoin family (UTXO)

| Chain | Image | RPC Port | Storage |
|-------|-------|----------|---------|
| `bitcoin` | `lncm/bitcoind:v28.0` | 8332 | 600+ GiB |
| `litecoin` | `uphold/litecoin-core:0.21` | 9332 | 150+ GiB |
| `dash` | `dashpay/dashd:24.0.7` | 9998 | 50+ GiB |
| `dogecoin` | `fiftysix/dogecoin-core:1.14.9` | 22555 | 100+ GiB |
| `rootstock` | `rsksmart/rskj:ARROWHEAD-6.5.1` | 4444 | 100+ GiB |
| `ethereum-classic` | `etclabscore/core-geth:v1.12.23` | 8545 | 100+ GiB |

### Ethereum

| Chain | Default Client | Image | RPC Port |
|-------|---------------|-------|----------|
| `ethereum` | nethermind | `nethermind/nethermind:2.3.0` | 8545 |
| `ethereum-archive` | nethermind | `nethermind/nethermind:2.3.0` | 8545 |
| `ethereum-beacon` | lighthouse | `sigp/lighthouse:v8.3.3` | 5052 |

Ethereum supports multiple clients via `spec.client`, nethermind by default:

| Chain | Client | Image |
|-------|--------|-------|
| `ethereum` | nethermind | `nethermind/nethermind:2.3.0` |
| `ethereum` | geth | `ethereum/client-go:v1.17.11` |
| `ethereum` | reth | `ghcr.io/paradigmxyz/reth:v2.12.1` |
| `ethereum` | erigon | `erigontech/erigon:v3.8.3` |

### EVM — OP Stack L2

Chains from the superchain registry run `op-reth` as the node container with `op-node`
(`us-docker.pkg.dev/oplabs-tools-artifacts/images/op-node:v1.19.8`) as a sidecar. op-reth
keeps its data in `/data/reth` and writes the engine API secret there; op-node reads it,
drives op-reth over `127.0.0.1:8551` and syncs it from L2 peers (`--syncmode execution-layer`).
op-node needs an L1 execution and beacon endpoint: `L1_RPC_URL` (default `http://ethereum:8545`)
and `L1_BEACON_URL` (default `http://ethereum-beacon:5052`) in `spec.extraEnv`, plain or from a
Secret; other `OP_NODE_*` entries there are passed to op-node as well. Base runs
`base-reth-node` with `base-consensus` from one `ghcr.io/base/node` image the same way, with
`BASE_NODE_*` passthrough.

OP Mainnet requires `spec.snapshot`: op-reth cannot sync it from genesis and exits on an empty
datadir with "launched without importing the pre-Bedrock state". The restored archive (default
bucket `snapshots-optimism`) has to contain the op-reth datadir as `reth/`. blast and opbnb run
their own geth forks with `--config /config/config.toml`.

boba-eth, celo, doma, hemi, katana, mantle, ronin and zircuit bring their own client builds or
rollup configs, and all but hemi start from a snapshot the chain's operator publishes: a new node
downloads it in an init container, no MinIO needed. ronin, zircuit and doma are hosted by Conduit,
whose snapshots sit in a requester-pays Google Cloud bucket. You pay for that egress, so the pod
stops with an error until you set `snapshot.gcs.billingProject` (see
[Snapshot Bootstrap](#snapshot-bootstrap)). doma keeps its data on Celestia: without
`CELESTIA_RPC` and `CELESTIA_NAMESPACE` in `spec.extraEnv` its safe and finalized heads do not
advance. hemi first downloads the whole Bitcoin chain and opens its RPC port after that.

| Chain | Image | RPC Port |
|-------|-------|----------|
| `optimism` | `us-docker.pkg.dev/oplabs-tools-artifacts/images/op-reth:v2.12.0` + datadir from `spec.snapshot` (see above) | 8545 |
| `base` | `ghcr.io/base/node:v1.7.0` | 8545 |
| `arbitrum` | `offchainlabs/nitro-node:v3.13.0-b72783f` | 8547 |
| `blast` | `blastio/blast-geth:mainnet-v1.8.0` | 8545 |
| `mode` | `us-docker.pkg.dev/oplabs-tools-artifacts/images/op-reth:v2.12.0` | 8545 |
| `zora` | `us-docker.pkg.dev/oplabs-tools-artifacts/images/op-reth:v2.12.0` | 8545 |
| `taiko` | `us-docker.pkg.dev/evmchain/images/taiko-geth:v2.9.0` | 8545 |
| `worldchain` | `us-docker.pkg.dev/oplabs-tools-artifacts/images/op-reth:v2.12.0` | 8545 |
| `unichain` | `us-docker.pkg.dev/oplabs-tools-artifacts/images/op-reth:v2.12.0` | 8545 |
| `soneium` | `us-docker.pkg.dev/oplabs-tools-artifacts/images/op-reth:v2.12.0` | 8545 |
| `swell` | none, network shut down | 8545 |
| `superseed` | `us-docker.pkg.dev/oplabs-tools-artifacts/images/op-reth:v2.5.0`, frozen, network shut down | 8545 |
| `ink` | `us-docker.pkg.dev/oplabs-tools-artifacts/images/op-reth:v2.12.0` | 8545 |
| `bob` | `us-docker.pkg.dev/oplabs-tools-artifacts/images/op-reth:v2.12.0` | 8545 |
| `boba-eth` | `us-docker.pkg.dev/oplabs-tools-artifacts/images/op-reth:v2.12.0` | 8545 |
| `kroma` | none, network shut down 2025-06-30 | 8545 |
| `lisk` | `us-docker.pkg.dev/oplabs-tools-artifacts/images/op-reth:v2.5.0`, frozen, network shut down | 8545 |
| `fraxtal` | `us-docker.pkg.dev/oplabs-tools-artifacts/images/op-reth:v2.12.0` | 8545 |
| `celo` | `us-west1-docker.pkg.dev/devopsre/celo-blockchain-public/op-reth:celo-v1.0.11` | 8545 |
| `manta-pacific` | none, set `spec.image` ([#42](https://github.com/tazhate/chainplane/issues/42)) | 8545 |
| `morph` | `ghcr.io/morph-l2/node:0.6.6` | 8545 |
| `metis` | `metisdao/l2geth:v0.3.13` | 8545 |
| `opbnb` | `ghcr.io/bnb-chain/op-geth:v0.5.11` | 8545 |
| `hemi` | `ghcr.io/hemilabs/op-geth:539f4e3` | 8545 |
| `plume` | `offchainlabs/nitro-node:v3.13.0-b72783f` | 8547 |
| `everclear` | `offchainlabs/nitro-node:v3.13.0-b72783f` | 8547 |
| `playnance` | `offchainlabs/nitro-node:v3.13.0-b72783f` | 8547 |
| `gravity-alpha` | `offchainlabs/nitro-node:v3.13.0-b72783f` | 8547 |
| `doma` | `ghcr.io/conduitxyz/conduit-op-reth:v2.6.0`, needs `snapshot.gcs` (see above) | 8545 |
| `katana` | `ghcr.io/conduitxyz/conduit-op-reth:v2.6.0` | 8545 |
| `goat` | `ghcr.io/goatnetwork/goat-geth:v0.4.2` | 8545 |
| `zircuit` | `ghcr.io/conduitxyz/conduit-op-reth:v2.6.0`, needs `snapshot.gcs` (see above) | 8545 |

### EVM — ZK Stack L2

ZK Stack external nodes are configured via `EN_*` environment variables (no config file needed).
The node keeps its state in Postgres, so each pod also runs `postgres:16` as a native sidecar
(an init container with `restartPolicy: Always`). The database lives in the `postgres` subPath of
the node PVC and listens on `127.0.0.1` only, with trust auth: nothing outside the pod can reach it.

Every ZK Stack node also needs an Ethereum L1 RPC. `EN_ETH_CLIENT_URL` defaults to
`http://ethereum:8545`; point it at your L1 node via `spec.extraEnv`. RPC nodes restore state from
the chain's public snapshot bucket where one exists; `nodeType: archive` syncs from genesis.
The JSON-RPC port stays closed until the restore finishes, which takes hours on zkSync Era, so
probes use the healthcheck port 3081.

| Chain | Image | RPC Port |
|-------|-------|----------|
| `zksync` | `matterlabs/external-node:v34.4.0` | 3060 |
| `lens` | `matterlabs/external-node:v34.4.0` | 3060 |
| `abstract` | `matterlabs/external-node:v34.4.0` | 3060 |
| `zero-network` | none, network shut down 2026-08-12 | 3060 |
| `cronos-zkevm` | `ghcr.io/cronos-labs/external-node:v31.3.0` | 3060 |

### EVM — Other L2 / Sidechain

| Chain | Image | RPC Port |
|-------|-------|----------|
| `polygon` | `ghcr.io/0xpolygon/bor:v2.13.1` | 8545 |
| `polygon-zkevm` | `ghcr.io/0xpolygon/cdk-erigon:v2.64.2` | 8545 |
| `gnosis` | `nethermind/nethermind:2.3.0` | 8545 |
| `gnosis-beacon` | `sigp/lighthouse:v8.3.3` | 5052 |
| `mantle` | `mantlenetworkio/mantle-op-reth:mantle-v1.6.3` | 8545 |
| `linea` | `ethereum/client-go:v1.17.11` with a Maru consensus sidecar | 8545 |
| `scroll` | `scrolltech/l2geth:scroll-v5.10.12` | 8545 |
| `cronos` | `ghcr.io/tazhate/chainplane/cronos:v1.8.2` | 8545 |
| `ronin` | `ghcr.io/conduitxyz/conduit-op-reth:v2.6.0`, needs `snapshot.gcs` (see [Snapshot Bootstrap](#snapshot-bootstrap)) | 8545 |
| `fuse` | `fusenet/node:nethermind-v1.36.2` | 8545 |
| `core` | `ghcr.io/coredao-org/core-chain:1.0.27` | 8545 |
| `wemix` | `ghcr.io/tazhate/chainplane/wemix:v0.11.0` | 8588 |
| `immutable-zkevm` | `ghcr.io/immutable/immutable-geth/immutable-geth:v1.0.0-beta.17` | 8545 |
| `aurora` | none, set `spec.image` ([#31](https://github.com/tazhate/chainplane/issues/31)) | 8545 |
| `telos` | none, set `spec.image` ([#32](https://github.com/tazhate/chainplane/issues/32)) | 8545 |
| `thundercore` | `thundercore/thunder:r4.3.8` | 8545 |
| `klaytn` (Kaia) | `kaiachain/kaia:v2.2.2` | 8551 |
| `viction` | `buildonviction/node:v2.6.2` | 8545 |
| `haqq` | `alhaqq/haqq:v1.9.5` | 8545 |
| `hashkey` | `us-docker.pkg.dev/oplabs-tools-artifacts/images/op-reth:v2.12.0` | 8545 |
| `shibarium` | none, set `spec.image` ([#32](https://github.com/tazhate/chainplane/issues/32)) | 8545 |
| `bittorrent` | `ghcr.io/tazhate/chainplane/bittorrent:v1.1.0` | 8545 |
| `sonic` | `ghcr.io/tazhate/chainplane/sonic:v2.2.8` | 18545 |
| `moonbeam` | `moonbeamfoundation/moonbeam:v0.52.3` | 9933 |
| `moonriver` | `moonbeamfoundation/moonbeam:v0.52.3` | 9933 |
| `berachain` | `ghcr.io/berachain/beacon-kit:v1.5.2` | 26657 |
| `hyperliquid` | `ghcr.io/tazhate/chainplane/hyperliquid:20260909` | 3001 |
| `monad` | none, set `spec.image` ([#32](https://github.com/tazhate/chainplane/issues/32)) | 8545 |
| `megaeth` | none, set `spec.image` ([#32](https://github.com/tazhate/chainplane/issues/32)) | 8545 |
| `plasma` | `ghcr.io/plasmalaboratories/plasma-consensus-public:0.15.0` | 8545 |
| `moca` | `ghcr.io/mocachain/mocad:v2.0.0` | 8545 |

### Cosmos SDK

All Cosmos chains use `--home /data` for snapshot compatibility.

| Chain | Image | RPC Port |
|-------|-------|----------|
| `cosmos` | `ghcr.io/cosmos/gaia:v29.2.1` | 26657 |
| `osmosis` | `osmolabs/osmosis:32.0.4` | 26657 |
| `sei` | `ghcr.io/sei-protocol/sei:v6.8.0` | 26657 |
| `axelar` | `axelarnet/axelar-core:v1.6.3` | 26657 |
| `kava` | `kava/kava:v0.28.2-goleveldb` | 26657 |
| `evmos` | none, chain halted 2026-05-18 (proposal #331) | 26657 |
| `dymension` | `ghcr.io/dymensionxyz/dymension:4.0.4` | 26657 |
| `mezo` | `mezo/mezod:v13.0.4` | 26657 |
| `moca` | `ghcr.io/mocachain/mocad:v2.0.0` | 26657 |
| `harmony` | `harmonyone/harmony:v2026.1.3` | 9500 |

### Other chains

| Chain | Image | RPC Port | Notes |
|-------|-------|----------|-------|
| `solana` | `anzaxyz/agave:v3.1.14` | 8899 | |
| `bsc` | `ghcr.io/bnb-chain/bsc:1.8.3` | 8545 | |
| `avalanche` | `avaplatform/avalanchego:v1.15.4` | 9650 | |
| `ton` | `ghcr.io/ton-blockchain/ton:v2026.12-amd64` | 30003 | custom UDP ADNL NodePort |
| `tron` | `tronprotocol/java-tron:GreatVoyage-v4.8.3` | 8090 | JDK 11 recommended |
| `near` | `nearprotocol/nearcore:2.15.3` | 3030 | state sync via GCS |
| `xrp` | `xrpllabsofficial/xrpld:3.3.0` | 5005 | |
| `stellar` | `stellar/stellar-core:30.0.0-3642.0e49751aa.noble` | 11626 | |
| `cardano` | `ghcr.io/intersectmbo/cardano-node:11.3.0` | 12798 | |
| `sui` | `mysten/sui-node:mainnet-v1.86.1` | 9000 | |
| `aptos` | `aptoslabs/validator:aptos-node-v1.48.7-hotfix` | 8080 | |
| `polkadot` | `parity/polkadot:v1.27.0` | 9944 | |
| `kusama` | `parity/polkadot:v1.27.0` | 9944 | |
| `starknet` | `nethermindeth/juno:v0.17.1` | 6060 | uses Juno client |
| `filecoin` | `filecoin/lotus:v1.39.2` | 1234 | |
| `fantom` | none, Opera shut down 2026-06-30 | 18545 | |

## CRD Reference

### Spec

| Field | Type | Description | Default |
|-------|------|-------------|---------|
| `chain` | string | Chain identifier (see supported chains) | **required** |
| `network` | string | `mainnet`, `testnet`, or `devnet` | `mainnet` |
| `nodeType` | string | `rpc`, `archive`, `validator`, `light` | `rpc` |
| `client` | string | Client override (e.g. `geth`, `reth`, `erigon`) | adapter default |
| `image` | ImageSpec | Override container image | adapter default |
| `resources` | ResourceRequirements | CPU/memory requests and limits | none |
| `storage.size` | Quantity | PVC size (e.g. `600Gi`, `2Ti`) | **required** |
| `storage.storageClass` | string | Kubernetes StorageClass name | cluster default |
| `nodeGroup` | string | Hardware tier: `light`, `medium`, `heavy`, `archive`, `storage` | `medium` |
| `replicas` | int32 | Pod count (set `0` to pause) | `1` |
| `rpc.enabled` | bool | Expose RPC endpoint | `true` |
| `rpc.port` | int32 | HTTP RPC port | `8545` |
| `rpc.wsPort` | int32 | WebSocket RPC port | none |
| `extraArgs` | []string | Additional CLI arguments appended after adapter args | none |
| `extraEnv` | []EnvVar | Additional environment variables | none |
| `health.blockLagThreshold` | int64 | Max block lag before Degraded | chain default |
| `health.degradedTimeoutMinutes` | int32 | Minutes in Degraded before auto-restart (`0` disables) | `15` |
| `snapshot.disabled` | bool | Skip snapshot, sync from genesis | `false` |
| `snapshot.type` | string | `full` or `lite` (pruned snapshot) | `full` |
| `snapshot.bucket` | string | Override MinIO bucket name | `snapshots-{chain}` |
| `sidecars` | []Container | Additional containers (e.g. consensus client) | none |
| `extraVolumes` | []Volume | Additional pod volumes | none |
| `extraVolumeMounts` | []VolumeMount | Additional volume mounts for main container | none |

### Status

| Field | Description |
|-------|-------------|
| `phase` | `Pending` / `Syncing` / `Healthy` / `Degraded` / `Failed` |
| `blockHeight` | Latest confirmed block / slot / ledger number |
| `syncProgress` | Human-readable percentage, e.g. `98.5%` |
| `syncETA` | Estimated time to full sync, e.g. `2h15m` |
| `peersCount` | Connected peer count |
| `conditions` | Standard k8s conditions (`Ready`, `Syncing`, `Degraded`) |

## Health Monitoring

The controller polls each node every **30 seconds** using chain-specific RPC calls.

### Phase transitions

```
Pending ──► Syncing ──► Healthy
               ▲             │
               │             ▼
               └──────── Degraded ──► (auto-restart after degradedTimeoutMinutes)
```

### Health triggers

Five independent triggers evaluate node health:

| Trigger | What it checks | Default threshold |
|---------|---------------|-------------------|
| `sync_lag` | Block lag behind chain tip | ETH: 30, BTC: 2, TRON: 200, SOL: 150 slots |
| `error_rate` | RPC error ratio | > 5% over 5 min |
| `latency` | p99 RPC response time | ETH: 2.0s, SOL: 0.5s |
| `crash_loop` | Container restart count | 3 restarts in 10 min |
| `disk_usage` | PVC utilization | > 90% |

### Stall detection

Block height changes are tracked via pod annotations. Chain-specific logic marks nodes as
`StallExempt` when a frozen height is expected (e.g. Ethereum pipeline stages, Stellar bucket
apply, TON state download, TRON LiteFullNode cache build) to prevent false restarts.

## Snapshot Bootstrap

The operator supports MinIO-based snapshot bootstrapping to skip initial sync.

**Setup:**

1. Set `MINIO_ENDPOINT` env var on the operator deployment (e.g. `http://minio:9000`)
2. Upload snapshots to MinIO buckets named `snapshots-{chain}` (e.g. `snapshots-bitcoin`)
3. On first start, an init container downloads and extracts the snapshot before the node starts

```yaml
spec:
  snapshot:
    type: lite    # full (default) or lite (pruned, e.g. TRON: ~60 GiB vs ~2.9 TiB)
```

Disable to sync from genesis:

```yaml
spec:
  snapshot:
    disabled: true
```

### Snapshots published by the chain

These chains take the operator's own snapshot by default. `spec.snapshot.bucket` or `key` switches
to your copy in MinIO, `disabled: true` skips the restore.

| Chain | Source | Size, Dec 2026 |
|-------|--------|----------------|
| Mantle | weekly reth snapshot on S3, starts at block 87,370,342 | 55 GB compressed |
| Boba | snapshots.boba.network | 41 GB compressed |
| Katana | snapshots.katana-assets.network | 223 GB |
| Celo | `celo-reth download`, `--archive` for `nodeType: archive` | |
| Ronin, Zircuit, Doma | Conduit, requester-pays GCS bucket | |

For the Conduit chains create a service account with `roles/serviceusage.serviceUsageConsumer` on
your Google Cloud project, put its key in a Secret next to the ChainInstance and name both in the
Helm values:

```bash
kubectl create secret generic gcs-snapshots --from-file=credentials.json=key.json
helm upgrade chainplane charts/chainplane --reuse-values \
  --set snapshot.gcs.billingProject=my-project \
  --set snapshot.gcs.credentialsSecret=gcs-snapshots
```

## Ethereum Multi-Client Support

```yaml
spec:
  chain: ethereum
  client: reth    # nethermind (default) | geth | reth | erigon
```

The adapter automatically selects the correct image, config format (TOML/JSON), and CLI flags for each client.

## Attaching a Consensus Layer

```yaml
spec:
  chain: ethereum
  client: reth
  sidecars:
    - name: lighthouse
      image: sigp/lighthouse:v8.0.0
      args:
        - lighthouse
        - bn
        - --network=mainnet
        - --execution-endpoint=http://localhost:8551
        - --jwt-secrets=/jwt/jwt.hex
        - --checkpoint-sync-url=https://mainnet.checkpoint.sigp.io
```

A standalone `ethereum-beacon` or `gnosis-beacon` ChainInstance runs `lighthouse bn` in its own pod. The EL Engine API comes from `EXECUTION_ENDPOINT` (default `http://ethereum:8551`, `http://gnosis:8551` for Gnosis), the JWT secret from `EXECUTION_JWT` (default `/data/jwt.hex`, generated on first start) and the checkpoint server from `CHECKPOINT_SYNC_URL`. Override them in `spec.extraEnv`; mount the EL's secret through `spec.extraVolumes` and point `EXECUTION_JWT` at it.

## Development

```sh
make build          # Build manager binary
make test           # Unit tests with coverage
make test-e2e       # E2E tests (requires Kind cluster)
make lint           # golangci-lint
make manifests      # Regenerate CRDs and RBAC
make docker-build   # Build Docker image
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for how to add support for a new chain adapter.

### Documentation

| Doc | Description |
|-----|-------------|
| [docs/getting-started.md](docs/getting-started.md) | Installation and first steps |
| [docs/architecture.md](docs/architecture.md) | Component overview and reconciliation flow |
| [docs/configuration.md](docs/configuration.md) | CRD spec fields (full configuration reference) |
| [docs/adapters.md](docs/adapters.md) | All supported chains — images, ports, health checks |
| [docs/adding-new-chain.md](docs/adding-new-chain.md) | Adapter development guide |
| [docs/registry-support.md](docs/registry-support.md) | Supported image registries (docker.io, ghcr.io, GAR, ECR Public) |
| [docs/fleet-dashboard.md](docs/fleet-dashboard.md) | Web UI for fleet-wide node status |
| [docs/release-process.md](docs/release-process.md) | Release workflow (for maintainers) |
| [docs/smoke-testing.md](docs/smoke-testing.md) | Local image smoke tests with `cmd/chainsmoke` |
| [docs/health-monitoring.md](docs/health-monitoring.md) | Health trigger system deep-dive |
| [docs/chain-verification.md](docs/chain-verification.md) | Adapter verification report |

## License

Licensed under the [Apache License, Version 2.0](LICENSE). See [NOTICE](NOTICE) for attribution requirements.

```
Copyright (c) 2026 tazhate <hate@tazhate.ru>
SPDX-License-Identifier: Apache-2.0
```
