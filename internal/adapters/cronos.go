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

// cronosAdapter runs Cronos, a Cosmos SDK chain with an EVM JSON-RPC, on our
// own image: see images/cronos.
type cronosAdapter struct {
	protocolAdapter
}

func init() {
	Register(chainsv1alpha2.ChainCronos, &cronosAdapter{
		protocolAdapter: protocolAdapter{livenessPort: 26657},
	})
}

func (a *cronosAdapter) DefaultImage(client string) string {
	return DefaultImageFor(chainsv1alpha2.ChainCronos, client)
}

func (a *cronosAdapter) HealthCheck(ctx context.Context, rpcURL string) (SyncStatus, error) {
	return evmHealthCheck(ctx, rpcURL)
}

func (a *cronosAdapter) ConfigTemplate(_ chainsv1alpha2.ChainInstanceSpec) (string, string, error) {
	return "app.toml", cronosConfig, nil
}

// cronosNode bootstraps cronosmainnet_25-1 through state sync.
var cronosNode = cosmosNode{
	Binary:        "cronosd",
	ChainID:       "cronosmainnet_25-1",
	GenesisURL:    "https://raw.githubusercontent.com/crypto-org-chain/cronos-mainnet/749e98ad50d31f5f58adc6c70c6ad9215aae9452/cronosmainnet_25-1/genesis.json",
	GenesisSHA256: "58f17545056267f57a2d95f4c9c00ac1d689a580e220c5d4de96570fbbc832e1",
	Seeds: "0d5cf1394a1cfde28dc8f023567222abc0f47534@cronos-seed-0.crypto.org:26656," +
		"3032073adc06d710dd512240281637c1bd0c8a7b@cronos-seed-1.crypto.org:26656," +
		"04f43116b4c6c70054d9c2b7485383df5b1ed1da@cronos-seed-2.crypto.org:26656," +
		"abedfe94dd5731e9750e045ca8d8e40aa6d3c60b@seed.cronos.jerrychong.com:26656," +
		"ade4d8bc8cbe014af6ebdf3cb7b1e9ad36f412c0@seeds.polkachu.com:23656," +
		"8542cd7e6bf9d260fef543bc49e59be5a3fa9074@seed.publicnode.com:26656",
	// Peers that served recent snapshots in December 2026. Most peers found
	// through the seeds offer none.
	PersistentPeers: "fb0f58cb0387fc4411a349a140cee69c427cd180@103.106.59.8:26658," +
		"d22ddf32b3ab8937079f1f76f14122a4c9b0fd7b@64.31.29.134:26659," +
		"55bd7778a2fcd68c62a7f1267b1c4596d1176a93@65.109.120.204:26656," +
		"4ad105f3678b4f636ae9a564712cae2dff0bb797@208.115.226.102:26658," +
		"1951e620148cde4352211d4df22c04cdae78b1ca@134.65.193.34:26656," +
		"7c570f4aabd2e7607c8528a605954f49eaac0df2@13.141.25.164:26656," +
		"3efa8367116c104dcf6508ea08720d9353420cf8@176.9.146.238:65013," +
		"21fb565fda2d70c27a8f95461797801dc6e40020@13.141.25.145:26656",
	StateSyncRPC: []string{"https://cronos-rpc.publicnode.com:443", "https://rpc.cronos.org:443"},
	// Peers take a snapshot every 50000 blocks (about 7 hours).
	TrustDepth: 110000,
}

// ContainerCommand initializes /data on first start; see cosmosNode.Command.
func (a *cronosAdapter) ContainerCommand(_ chainsv1alpha2.ChainInstanceSpec) []string {
	return cronosNode.Command()
}

// ContainerArgs are `cronosd start` flags.
func (a *cronosAdapter) ContainerArgs(_ chainsv1alpha2.ChainInstanceSpec) []string {
	return []string{"--rpc.laddr", "tcp://0.0.0.0:26657"}
}

func (a *cronosAdapter) ContainerPorts(_ chainsv1alpha2.ChainInstanceSpec) []corev1.ContainerPort {
	return append(evmPorts(26656),
		corev1.ContainerPort{Name: "tm-rpc", ContainerPort: 26657, Protocol: corev1.ProtocolTCP},
		corev1.ContainerPort{Name: "metrics", ContainerPort: 26660, Protocol: corev1.ProtocolTCP})
}

func (a *cronosAdapter) DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		CPURequest:    resource.MustParse("4"),
		MemoryRequest: resource.MustParse("16Gi"),
		Storage:       resource.MustParse("1Ti"),
	}
}

// cronosConfig holds app.toml overrides, merged into the generated file.
const cronosConfig = `# Cronos mainnet RPC node, app.toml overrides
minimum-gas-prices = "375000000000basecro"

[json-rpc]
address = "0.0.0.0:8545"
ws-address = "0.0.0.0:8546"
api = "eth,net,web3,txpool"
enable = true
`
