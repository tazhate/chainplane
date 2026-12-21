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
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
)

// hyperliquidMaxLag is how far the L1 clock may trail before the node counts
// as syncing. Blocks come several times per second.
const hyperliquidMaxLag = time.Minute

// hyperliquidAdapter runs a non-validating mainnet node on our own image: see
// images/hyperliquid. hl-visor downloads hl-node, checks its signature and
// keeps it up to date. The EVM RPC is at :3001/evm, the info API at
// :3001/info.
//
// Peers put nodes last whose ports 4001 and 4002 are not reachable from
// outside, and such a node can wait very long for its first state.
type hyperliquidAdapter struct {
	protocolAdapter
}

func init() {
	Register(chainsv1alpha2.ChainHyperliquid, &hyperliquidAdapter{
		protocolAdapter: protocolAdapter{livenessPort: 3001},
	})
}

func (a *hyperliquidAdapter) DefaultImage(client string) string {
	return DefaultImageFor(chainsv1alpha2.ChainHyperliquid, client)
}

func (a *hyperliquidAdapter) ConfigTemplate(_ chainsv1alpha2.ChainInstanceSpec) (string, string, error) {
	return "", "", nil
}

// HealthCheck reads the L1 time of the latest applied block.
func (a *hyperliquidAdapter) HealthCheck(ctx context.Context, rpcURL string) (SyncStatus, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rpcURL+"/info",
		bytes.NewReader([]byte(`{"type":"exchangeStatus"}`)))
	if err != nil {
		return SyncStatus{}, fmt.Errorf("hyperliquid health request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := rpcClient.Do(req)
	if err != nil {
		return SyncStatus{}, fmt.Errorf("hyperliquid health: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return SyncStatus{}, fmt.Errorf("hyperliquid /info returned HTTP %d", resp.StatusCode)
	}
	var status struct {
		Time int64 `json:"time"` // Unix milliseconds
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&status); err != nil {
		return SyncStatus{}, fmt.Errorf("hyperliquid exchangeStatus: %w", err)
	}
	if status.Time == 0 || time.Since(time.UnixMilli(status.Time)) > hyperliquidMaxLag {
		return SyncStatus{IsSyncing: true, StallExempt: true}, nil
	}
	return SyncStatus{Progress: 100}, nil
}

func (a *hyperliquidAdapter) ContainerPorts(_ chainsv1alpha2.ChainInstanceSpec) []corev1.ContainerPort {
	return []corev1.ContainerPort{
		{Name: "rpc", ContainerPort: 3001, Protocol: corev1.ProtocolTCP},
		{Name: "gossip-1", ContainerPort: 4001, Protocol: corev1.ProtocolTCP},
		{Name: "gossip-2", ContainerPort: 4002, Protocol: corev1.ProtocolTCP},
	}
}

func (a *hyperliquidAdapter) ContainerEnv(_ chainsv1alpha2.ChainInstanceSpec) []corev1.EnvVar {
	return []corev1.EnvVar{{Name: "HOME", Value: "/data"}}
}

// ContainerCommand prepares the visor's home on the volume. hl-visor looks
// for visor.json next to itself and puts hl-node there. On mainnet hl-node
// refuses to start without a list of root peers, which the public API serves.
func (a *hyperliquidAdapter) ContainerCommand(_ chainsv1alpha2.ChainInstanceSpec) []string {
	return []string{"sh", "-c", `set -e
mkdir -p /data/bin
cp /usr/local/bin/hl-visor /data/bin/hl-visor
echo '{"chain": "Mainnet"}' > /data/bin/visor.json
gpg --batch --import /usr/local/share/hyperliquid-pub_key.asc
peers=$(curl -fsS --retry 10 --retry-all-errors -H 'Content-Type: application/json' \
  -d '{"type":"gossipRootIps"}' https://api.hyperliquid.xyz/info |
  grep -oE '[0-9]+([.][0-9]+){3}' | sed 's/.*/{"Ip": "&"}/' | paste -sd,)
if [ -n "$peers" ]; then
  echo "{\"root_node_ips\": [$peers], \"try_new_peers\": true, \"chain\": \"Mainnet\", \"reserved_peer_ips\": []}" \
    > /data/override_gossip_config.json
fi
cd /data
exec /data/bin/hl-visor "$@"`, "--"}
}

func (a *hyperliquidAdapter) ContainerArgs(_ chainsv1alpha2.ChainInstanceSpec) []string {
	return []string{
		"run-non-validator", "--serve-eth-rpc", "--serve-info", "--replica-cmds-style", "recent-actions",
	}
}

// Sidecars adds a pruner: the node writes about 100 GB of data files per day
// and never deletes them. It is a container of its own because hl-visor
// panics when another process in its PID namespace matches its command line.
func (a *hyperliquidAdapter) Sidecars(spec chainsv1alpha2.ChainInstanceSpec) []corev1.Container {
	return []corev1.Container{{
		Name:  "pruner",
		Image: imageFromSpec(a, spec),
		Command: []string{"sh", "-c", `while :; do
  if [ -d /data/hl/data ]; then
    find /data/hl/data -type f -mmin +2880 ! -path '*/visor_child_stderr/*' -delete
  fi
  sleep 3600
done`},
		VolumeMounts: []corev1.VolumeMount{{Name: "data", MountPath: "/data"}},
	}}
}

// StartupProbe allows an hour for the first state download.
func (a *hyperliquidAdapter) StartupProbe(_ chainsv1alpha2.ChainInstanceSpec) *corev1.Probe {
	return tcpProbe(3001, 30, 30, 10, 120)
}

func (a *hyperliquidAdapter) DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		CPURequest:    resource.MustParse("16"),
		MemoryRequest: resource.MustParse("64Gi"),
		Storage:       resource.MustParse("1Ti"),
	}
}
