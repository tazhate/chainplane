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
	// bttcPeers and deliveryPeers are the sentries from bttcprotocol/launch.
	bttcPeers = "enode://8ef920be1d44ad7c41a517a6420e43511f2e30d1c35a4bb05954c9f413b1712dae6e9e05f56595966470506891ff05d203e233c2e8f6df8c72621537a3d783e9@54.157.35.210:30303," +
		"enode://f3a2534ac30db7387f84c1262bce9a0737c46a8b5627f8193d412a4bde415c191191bbf984f51e04e5d974e62b70fab148f38522c5e2917ca1f1860361f14cc9@107.20.250.182:30303," +
		"enode://268cc5c4062b4c30f7ae972322ec119465655d9b3f7220df4614f2890b5cef6ac350d65890f8ecebfe6c5ce0af635f7ae420db84de7677c54b35ed1ce6bb4fbd@54.219.27.155:30303," +
		"enode://a9aa7a7ec5b34485c73436d311d86c55f900db4008058231a2fd2fb8ee7ad1b68d7d5a64acbf1f62b8d5f25388b492d16befb686d6146b374a85a6ea7d5a95c9@54.241.235.101:30303"
	deliveryPeers = "161c2cbe07fccc8c8a3b10ccdea608569a202c06@54.157.35.210:26656," +
		"f3f21c82c04003e3c6ee14eb4d11d5dd0b1f201e@107.20.250.182:26656," +
		"ed080edbac1a1a285d265e3e87269aea9f6693b7@54.219.27.155:26656," +
		"3114d9ebc7254a27de7092b071bd698d250748aa@54.241.235.101:26656"
)

// bittorrentAdapter runs BTTC: the bor fork bttc plus the heimdall fork
// deliveryd as a sidecar, both from our own image (see images/bittorrent).
// Both sync from genesis unless the volume holds the snapshots published at
// snapshots.bt.io, unpacked into /data/bttc/bttc/chaindata and
// /data/delivery/data.
type bittorrentAdapter struct {
	protocolAdapter
}

func init() {
	Register(chainsv1alpha2.ChainBitTorrent, &bittorrentAdapter{
		protocolAdapter: protocolAdapter{livenessPort: 8545},
	})
}

func (a *bittorrentAdapter) DefaultImage(client string) string {
	return DefaultImageFor(chainsv1alpha2.ChainBitTorrent, client)
}

func (a *bittorrentAdapter) ConfigTemplate(_ chainsv1alpha2.ChainInstanceSpec) (string, string, error) {
	return "", "", nil
}

func (a *bittorrentAdapter) HealthCheck(ctx context.Context, rpcURL string) (SyncStatus, error) {
	return evmHealthCheck(ctx, rpcURL)
}

func (a *bittorrentAdapter) ContainerPorts(_ chainsv1alpha2.ChainInstanceSpec) []corev1.ContainerPort {
	return append(evmPorts(30303), corev1.ContainerPort{Name: "metrics", ContainerPort: 6060, Protocol: corev1.ProtocolTCP})
}

func (a *bittorrentAdapter) ContainerArgs(spec chainsv1alpha2.ChainInstanceSpec) []string {
	args := []string{
		"--datadir", "/data/bttc", "--bttc-mainnet", "--syncmode", "full",
		"--bor.heimdall", "http://127.0.0.1:1317", "--bootnodes", bttcPeers,
		"--http", "--http.addr", "0.0.0.0", "--http.port", "8545",
		"--http.api", "eth,net,web3,txpool,bor", "--http.vhosts", "*", "--http.corsdomain", "*",
		"--ws", "--ws.addr", "0.0.0.0", "--ws.port", "8546", "--ws.api", "eth,net,web3,txpool,bor", "--ws.origins", "*",
		"--metrics", "--metrics.addr", "0.0.0.0", "--metrics.port", "6060",
	}
	if spec.NodeType == chainsv1alpha2.NodeTypeArchive {
		args = append(args, "--gcmode", "archive")
	}
	return args
}

// Sidecars adds deliveryd, which bttc asks for validator sets (spans). A
// full node does not run the bridge, so no Ethereum, BSC or Tron RPC is needed.
func (a *bittorrentAdapter) Sidecars(spec chainsv1alpha2.ChainInstanceSpec) []corev1.Container {
	return []corev1.Container{{
		Name:  "delivery",
		Image: imageFromSpec(a, spec),
		Command: []string{"sh", "-c", `set -e
H=/data/delivery
if [ ! -f $H/config/genesis.json ]; then
  deliveryd init --chain-id delivery-199 --chain mainnet --home $H
fi
exec deliveryd start --chain mainnet --home $H "$@"`, "--"},
		Args: []string{
			"--rest-server", "--laddr", "tcp://127.0.0.1:1317", "--rpc.laddr", "tcp://127.0.0.1:26657",
			"--p2p.persistent_peers", deliveryPeers,
		},
		Ports:        []corev1.ContainerPort{{Name: "delivery-p2p", ContainerPort: 26656, Protocol: corev1.ProtocolTCP}},
		VolumeMounts: []corev1.VolumeMount{{Name: "data", MountPath: "/data"}},
	}}
}

func (a *bittorrentAdapter) DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		CPURequest:    resource.MustParse("4"),
		MemoryRequest: resource.MustParse("16Gi"),
		Storage:       resource.MustParse("2Ti"),
	}
}
