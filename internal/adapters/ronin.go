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
	"k8s.io/apimachinery/pkg/api/resource"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
)

// roninAdapter runs Ronin, an OP Stack L2 operated by Conduit since the
// migration at block 55,577,490 (2026-05-12), with EigenDA for data
// availability. The genesis file has no pre-migration state, so the node
// starts from Conduit's snapshot, which needs snapshot.gcs in the Helm values.
//
// Pre-migration calls need an old node: pass --rollup.historicalrpc=<url> and
// --rollup.historicalrpc.block=55577500 in spec.extraArgs.
type roninAdapter struct {
	opStackNode
}

func init() {
	node := newConduitNode(chainsv1alpha2.ChainRonin, "ronin-mainnet-bfz9fadqzl",
		"50af95bcb2e8d87104970286b58b0ba54a3587437feffb04c91f74f397226ccc", "ronin-rollup.json",
		"16Uiu2HAm2gMgeDKDvWsGTm5CYmqDNNTp468jHAVhkWZEM3RW6DWM",
		"f22930a55010edf6a5a006f5e212b3a837d805ee0dff9a3b81bcda433fc80edd"+
			"7c4f8a16caee210750bb394ef992d6e0a6d79188a3ca757d911e591ea9fe6985")
	node.altDA = eigenDAProxy(
		"--apis.enabled=op-generic",
		"--storage.backends-to-enable=V2", "--storage.dispersal-backend=V2",
		"--eigenda.v2.network=mainnet",
		"--eigenda.v2.eth-rpc=$(L1_RPC_URL)",
		"--eigenda.v2.disperser-rpc=disperser.eigenda.xyz:443",
		"--eigenda.v2.cert-verifier-router-or-immutable-verifier-addr=0x1be7258230250Bc6a4548F8D59d576a87D216C12",
	)
	node.extraPolicies = map[string]ChainVersionPolicy{eigenDAProxyClient: {
		Registry: "ghcr.io", Repository: "layr-labs/eigenda-proxy", TagPattern: `^\d+\.\d+\.\d+$`,
	}}
	Register(chainsv1alpha2.ChainRonin, &roninAdapter{opStackNode: node})
}

func (a *roninAdapter) DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		CPURequest:    resource.MustParse("4"),
		MemoryRequest: resource.MustParse("16Gi"),
		Storage:       resource.MustParse("1Ti"),
	}
}
