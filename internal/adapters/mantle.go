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

const mantleSnapshots = "https://s3.ap-southeast-1.amazonaws.com/snapshot.mantle.xyz"

// mantleAdapter runs Mantle on mantle-op-reth after
// docker-compose-mainnet-reth.yml in mantlenetworkio/networks. The client has
// no genesis sync path: a new node starts from the weekly public snapshot
// (about 55 GB compressed). That snapshot begins at block 87,370,342; older
// blocks are not served.
type mantleAdapter struct {
	opStackNode
}

func init() {
	node := opStackNode{
		opRethProtocolAdapter: newOpRethProtocolAdapter(
			chainsv1alpha2.ChainMantle, "mantle-mainnet", "", "https://rpc.mantle.xyz"),
		rollupFile: "mantle-rollup.json",
		elArgs: []string{
			"--disable-discovery", "--txpool.nolocals",
			"--min-suggested-priority-fee", "100000",
			"--engine.persistence-threshold", "0", "--engine.memory-block-buffer-target", "0",
		},
		nodeArgs: []string{
			"--verifier.l1-confs", "3",
			"--p2p.sync.req-resp",
			"--p2p.static", "/dns4/peer0.mantle.xyz/tcp/9003/p2p/16Uiu2HAmKVKzUAns2gLhZAz1PYcbnhY3WpxNxUZYeTN1x29tNBAW," +
				"/dns4/peer1.mantle.xyz/tcp/9003/p2p/16Uiu2HAm1AiZtVp8f5C8LvpSTAXC6GtwqAVKnB3VLawWYSEBmcFN," +
				"/dns4/peer2.mantle.xyz/tcp/9003/p2p/16Uiu2HAm2UHVKiPXpovs8VbbUQVPr7feBAqBJdFsH1z5XDiLEvHT",
		},
		source: &snapshot.Source{
			URL:          mantleSnapshots + "/{version}-mainnet-reth.tar.zst",
			VersionURL:   mantleSnapshots + "/current-reth.info",
			SHA256Suffix: ".sha256sum",
			TargetDir:    opRethDataDir,
		},
		elPolicy: ChainVersionPolicy{
			Registry: "docker.io", Repository: "mantlenetworkio/mantle-op-reth",
			TagPattern: `^mantle-v\d+\.\d+\.\d+$`, TagPrefix: "mantle-",
		},
		nodePolicy: ChainVersionPolicy{
			Registry: "docker.io", Repository: "mantlenetworkio/mantle-op-node", TagPattern: `^v\d+\.\d+\.\d+$`,
		},
	}
	Register(chainsv1alpha2.ChainMantle, &mantleAdapter{opStackNode: node})
}

func (a *mantleAdapter) DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		CPURequest:    resource.MustParse("4"),
		MemoryRequest: resource.MustParse("16Gi"),
		Storage:       resource.MustParse("500Gi"),
	}
}
