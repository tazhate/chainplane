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
package adapters

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
)

const (
	// auroraRefinerImage follows a NEAR node and turns its blocks into Aurora
	// blocks. The tag is <refiner version>-<nearcore version>.
	auroraRefinerImage = "ghcr.io/aurora-is-near/borealis-engine-lib:0.32.2-2.15.3"
	// auroraNearcoreImage only writes the NEAR config and genesis. Its version
	// must match the nearcore version in auroraRefinerImage.
	auroraNearcoreImage = "nearprotocol/nearcore:2.15.3"
	auroraRcloneImage   = "rclone/rclone:1.71.0"
)

// auroraAdapter runs the Aurora Standalone RPC stack of
// github.com/aurora-is-near/standalone-rpc in one pod. The main container is
// the relayer, which serves the RPC. The refiner sidecar embeds a full NEAR
// node and feeds the relayer through files and a unix socket.
//
// The stack cannot sync from genesis, so init containers download the three
// snapshots Aurora publishes. They keep one directory each on the volume:
// relayer, engine (refiner) and near/data (NEAR node).
type auroraAdapter struct {
	protocolAdapter
}

func init() {
	Register(chainsv1alpha2.ChainAurora, &auroraAdapter{
		protocolAdapter: protocolAdapter{livenessPort: 8545},
	})
}

func (a *auroraAdapter) DefaultImage(client string) string {
	return DefaultImageFor(chainsv1alpha2.ChainAurora, client)
}

func (a *auroraAdapter) ConfigTemplate(_ chainsv1alpha2.ChainInstanceSpec) (string, string, error) {
	return "relayer.yaml", auroraConfig, nil
}

func (a *auroraAdapter) HealthCheck(ctx context.Context, rpcURL string) (SyncStatus, error) {
	return evmHealthCheck(ctx, rpcURL)
}

func (a *auroraAdapter) ContainerPorts(_ chainsv1alpha2.ChainInstanceSpec) []corev1.ContainerPort {
	return []corev1.ContainerPort{
		{Name: "rpc", ContainerPort: 8545, Protocol: corev1.ProtocolTCP},
		{Name: "ws", ContainerPort: 8546, Protocol: corev1.ProtocolTCP},
	}
}

// ContainerCommand generates the NEAR key the relayer signs with and puts its
// account into the config. The account is implicit: it can send transactions
// only after somebody funds it on NEAR.
func (a *auroraAdapter) ContainerCommand(_ chainsv1alpha2.ChainInstanceSpec) []string {
	return []string{"sh", "-c", `set -e
mkdir -p /data/config /data/relayer /data/refiner /data/sockets
key=/data/config/relayer.json
if [ ! -s $key ]; then
  /app/app generate-key --output=$key >/dev/null
fi
account=$(sed -n 's/.*"account_id": *"\([^"]*\)".*/\1/p' $key)
sed "s/%%SIGNER%%/$account/" /config/relayer.yaml > /data/config/relayer.yaml
printf 'filter:\n  IP:\n    policy: "deny"\n    list: []\n  EOA:\n  CA:\n' > /data/config/filter.yaml
echo "relayer signer account: $account"
exec /app/app "$@"`, "--"}
}

func (a *auroraAdapter) ContainerArgs(_ chainsv1alpha2.ChainInstanceSpec) []string {
	return []string{"start", "-c", "/data/config/relayer.yaml"}
}

// InitContainers writes the configs and downloads the snapshots.
func (a *auroraAdapter) InitContainers(_ chainsv1alpha2.ChainInstanceSpec) []corev1.Container {
	data := []corev1.VolumeMount{{Name: "data", MountPath: "/data"}}
	return []corev1.Container{
		{
			Name:  "near-init",
			Image: auroraNearcoreImage,
			Command: []string{"sh", "-c", `set -e
if [ -f /data/near/.initialized ]; then exit 0; fi
mkdir -p /data/near
rm -f /data/near/*.json
neard --home /data/near init --chain-id mainnet --download-genesis --download-config rpc
touch /data/near/.initialized`},
			VolumeMounts: data,
		},
		{
			Name:         "aurora-config",
			Image:        auroraRefinerImage,
			Command:      []string{"bash", "-c", auroraConfigScript},
			VolumeMounts: data,
		},
		{
			Name:         "aurora-snapshots",
			Image:        auroraRcloneImage,
			Command:      []string{"sh", "-c", auroraSnapshotScript},
			VolumeMounts: data,
		},
	}
}

// auroraConfigScript refreshes the NEAR boot nodes on every start: the config
// NEAR publishes has none. Without an answer the previous ones stay.
const auroraConfigScript = `set -euo pipefail
cd /data/near
nodes=$(curl -fsS --retry 10 --retry-all-errors -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","method":"network_info","params":[],"id":"1"}' https://rpc.mainnet.near.org |
  jq -r '.result as $r | [$r.active_peers[]
    | select(.id as $id | any($r.known_producers[]; .peer_id == $id))
    | "\(.id)@\(.addr)"] | join(",")') || nodes=
nodes=${nodes:-$(jq -r '.network.boot_nodes' config.json)}
if [ -z "$nodes" ]; then echo "no NEAR boot nodes" >&2; exit 1; fi
jq --arg nodes "$nodes" '.network.boot_nodes = $nodes | .telemetry.endpoints = [] | .gc_num_epochs_to_keep = 5' \
  config.json > config.json.tmp
mv config.json.tmp config.json
mkdir -p /data/config
cat > /data/config/refiner.json <<'EOF'
{
  "refiner": {
    "chain_id": 1313161554,
    "engine_path": "/data/engine",
    "tx_tracker_path": "/data/engine/tx_tracker",
    "engine_account_id": "aurora"
  },
  "input_mode": {"Nearcore": {"path": "/data/near"}},
  "output_storage": {"path": "/data/refiner", "batch_size": 10000},
  "socket_server": {"path": "/data/sockets/refiner.sock"}
}
EOF
`

// auroraSnapshotScript downloads the snapshots file by file. The resolved URL
// is kept, so that a restarted download resumes the same snapshot. NEAR comes
// last: its node has the most blocks to catch up on. Data without a .url file
// was not downloaded here and is left alone.
const auroraSnapshotScript = `set -eu
fetch() {
  dir=$2
  if [ -f "$dir/.complete" ]; then return 0; fi
  if [ ! -s "$dir/.url" ]; then
    if [ -d "$dir" ] && [ -n "$(ls "$dir")" ]; then
      echo "$1: $dir already has data, no snapshot needed"
      return 0
    fi
    mkdir -p "$dir"
    wget -qO "$dir/.url.tmp" "https://snapshots.aurora.dev/latest/mainnet/$1/full/uncompressed"
    mv "$dir/.url.tmp" "$dir/.url"
  fi
  url=$(cat "$dir/.url")
  echo "$1: downloading $url"
  if ! err=$(wget -qO /tmp/index "$url/index" 2>&1); then
    echo "$1: $err" >&2
    case "$err" in
    *" 404 "* | *" 403 "*)
      echo "$1: snapshot is gone, the next try takes the latest one" >&2
      rm -rf "$dir"
      ;;
    esac
    exit 1
  fi
  rclone copy --transfers 32 --checkers 32 --multi-thread-streams 1 --no-traverse \
    --retries 20 --retries-sleep 5s --stats 60s --stats-one-line --stats-log-level NOTICE \
    --files-from /tmp/index --http-url "$url/data" :http: "$dir"
  touch "$dir/.complete"
}
fetch relayer /data/relayer
fetch refiner /data/engine
fetch nearcore /data/near/data
`

// Sidecars runs the refiner. It continues from the last block it wrote, or on
// the first start from the last block in the relayer snapshot.
func (a *auroraAdapter) Sidecars(_ chainsv1alpha2.ChainInstanceSpec) []corev1.Container {
	return []corev1.Container{{
		Name:  "refiner",
		Image: auroraRefinerImage,
		Command: []string{"bash", "-c", `set -euo pipefail
last=/data/refiner/.REFINER_LAST_BLOCK
if [ -s $last ]; then
  height=$(tr -dc 0-9 < $last)
else
  while :; do
    hex=$(curl -fsS -H 'Content-Type: application/json' \
      -d '{"jsonrpc":"2.0","method":"eth_blockNumber","params":[],"id":1}' http://127.0.0.1:8545 |
      jq -r '.result // empty' || true)
    if [[ $hex == 0x* ]] && height=$((hex)) && [ $height -gt 0 ]; then break; fi
    echo "waiting for the relayer block height"
    sleep 5
  done
fi
mkdir -p /data/sockets
rm -f /data/sockets/refiner.sock
echo "starting refiner from block $height"
exec aurora-refiner -c /data/config/refiner.json run --height $height`},
		Ports: []corev1.ContainerPort{
			{Name: "near-p2p", ContainerPort: 24567, Protocol: corev1.ProtocolTCP},
		},
		VolumeMounts: []corev1.VolumeMount{{Name: "data", MountPath: "/data"}},
	}}
}

func (a *auroraAdapter) DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		CPURequest:    resource.MustParse("8"),
		MemoryRequest: resource.MustParse("32Gi"),
		Storage:       resource.MustParse("2Ti"),
	}
}

// auroraConfig is contrib/config/relayer/mainnet.yaml of standalone-rpc with
// paths and addresses of a single pod. %%SIGNER%% is filled in at start.
const auroraConfig = `# Aurora relayer, mainnet
logger:
  level: info
  logToConsole: true
  logToFile: false
db:
  badger:
    core:
      gcIntervalSeconds: 10
      scanRangeThreshold: 2000
      maxScanIterators: 10000
      filterTtlMinutes: 15
      options:
        Dir: /data/relayer
        ValueDir: /data/relayer
        InMemory: false
        DetectConflicts: false
endpoint:
  chainId: 1313161554
  filterFilePath: /data/config/filter.yaml
  engine:
    nearNetworkID: mainnet
    nearArchivalNodeURL: https://archival-rpc.mainnet.near.org
    nearNodeURL: http://127.0.0.1:3030
    signer: %%SIGNER%%
    signerKey: /data/config/relayer.json
    asyncSendRawTxs: false
    minGasPrice: 0
    minGasLimit: 21000
    gasForNearTxsCall: 300000000000000
    depositForNearTxsCall: 0
    retryWaitTimeMsForNearTxsCall: 3000
    retryNumberForNearTxsCall: 3
  eth:
    protocolVersion: 0x41
    hashrate: 0
    gasEstimate: 0x6691b7
    gasPrice: 0x0
  standaloneproxy:
    address: "/data/sockets/refiner.sock"
rpcNode:
  httpHost: 0.0.0.0
  httpPort: 8545
  httpCors:
    - "*"
  httpCompress: true
  httpTimeout: 300
  httpPathPrefix: "*"
  wsHost: 0.0.0.0
  wsPort: 8546
  wsHandshakeTimeout: 10
  wsPathPrefix: "*"
  maxBatchRequests: 1000
indexer:
  sourceFolder: /data/refiner/
  subFolderBatchSize: 10000 # same as batch_size of the refiner
  keepFiles: true
  genesisBlock: 37157758
  fromBlock: 37157758
  toBlock: 0
  retryCountOnFailure: 10
  waitForBlockMs: 500
`
