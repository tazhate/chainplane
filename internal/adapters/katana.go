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
	"github.com/tazhate/chainplane/internal/snapshot"
)

// katanaAdapter runs Katana, an OP Stack L2 operated by Conduit. Its batches
// live in L1 blobs, which expire, so a new node starts from the public archive
// snapshot of about 220 GB. Nearly half of that is the proofs-history
// database, which the node does not use.
type katanaAdapter struct {
	opStackNode
}

func init() {
	node := newConduitNode(chainsv1alpha2.ChainKatana, "katana",
		"e5427356e6f151d3cef53e0ab8293cb235d47ba9ed03c4551113226ed690dc67", "katana-rollup.json",
		"16Uiu2HAmHH6mUXKW7erYvbUvjPMN5HfH8nktTfZBnUr8bk6aH75V",
		"eac04d7f6744ba60b816b290ced16ffd43a258ff9b4cd633dd577242e9ab886b"+
			"f97f2b707a1a587b8de15e9970ae72567bb9f8973517494b01b7e03a9675df09")
	node.sequencerURL = "https://rpc.katana.network"
	node.genesisURL = "https://raw.githubusercontent.com/katana-network/network-configs/" +
		"da662dd3bc3e53535e8e2dcbaadd97441e89ce3d/mainnet/op-reth/genesis.json"
	node.source = &snapshot.Source{
		URL:             "https://snapshots.katana-assets.network/katana/latest.tar",
		StripComponents: 1, Exclude: []string{"proofs-history"}, TargetDir: opRethDataDir,
	}
	Register(chainsv1alpha2.ChainKatana, &katanaAdapter{opStackNode: node})
}

func (a *katanaAdapter) DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		CPURequest:    resource.MustParse("4"),
		MemoryRequest: resource.MustParse("16Gi"),
		Storage:       resource.MustParse("500Gi"),
	}
}
