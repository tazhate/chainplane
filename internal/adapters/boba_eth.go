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

// bobaEthAdapter runs Boba on Ethereum after boba-community in
// bobanetwork/boba. The configs built into op-reth and op-node miss Boba's
// Isthmus and Jovian times and its bedrock block, so both clients use the
// files Boba maintains. The chain was migrated from a legacy node and its
// genesis has no accounts: a new node starts from the published snapshot.
type bobaEthAdapter struct {
	opStackNode
}

func init() {
	node := opStackNode{
		opRethProtocolAdapter: newOpRethProtocolAdapter(
			chainsv1alpha2.ChainBobaEth, "", "", "https://mainnet.boba.network"),
		genesisFile: "boba-eth-genesis.json",
		rollupFile:  "boba-eth-rollup.json",
		elArgs: []string{
			"--rollup.historicalrpc", "https://mainnet.boba.network",
			"--bootnodes", "enode://ea3452bc663cde356b8b4a6e8c4a4953d4fd10fb8589d5e2955569853121700e" +
				"8f3c157634253b1238496e923108206fddff2dc55f7ba280a49ddf7e782a09d4@3.214.7.247:0?discport=30301," +
				"enode://5f34742bd61a953fde88dfae2d6e0ddded36babe72211019c5988410e1041870" +
				"bc6542045fa397a280e101ca26b4721e1738a8f9618dedcb45f027b0c066f806@100.50.243.238:0?discport=30301",
		},
		nodeArgs: []string{
			"--p2p.bootnodes", "enode://ef3def930e1c9be05b2c2b6c0de35555e1bc283feb6edf1f0f4d7385f82a011a" +
				"e88c14c4691555d6f5f3887c3e8e69d2aee4ccc39b96dc045c9e25181eaad0ec@100.58.145.205:0?discport=30301," +
				"enode://cae574d3aada643b6dea04d3f3fa737f42c38631ffee609b63aada6558c19fdf" +
				"30bfcba86c877678dbc70828bdff281bd8cc5109a69134d630782fb8d93aded1@3.217.241.101:0?discport=30301",
		},
		source: &snapshot.Source{
			ManifestURL: "https://snapshots.boba.network/boba-mainnet/latest.json",
			Exclude:     []string{"proofsdb"}, TargetDir: opRethDataDir,
		},
	}
	node.elPolicy = node.opRethProtocolAdapter.VersionPolicy()
	Register(chainsv1alpha2.ChainBobaEth, &bobaEthAdapter{opStackNode: node})
}

func (a *bobaEthAdapter) DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		CPURequest:    resource.MustParse("4"),
		MemoryRequest: resource.MustParse("16Gi"),
		Storage:       resource.MustParse("300Gi"),
	}
}
