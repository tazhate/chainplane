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
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
)

// celoAdapter runs Celo, an OP Stack L2 with its own op-reth and op-node
// builds and EigenDA for data availability, after
// celo-org/celo-l2-node-docker-compose. celo-reth downloads the published
// snapshot itself (snapshots.celo.org) in an init container.
//
// Calls that need state from before the L2 migration go to an archive Celo L1
// node: pass --rollup.historicalrpc=<url> in spec.extraArgs.
type celoAdapter struct {
	opStackNode
}

func init() {
	node := opStackNode{
		opRethProtocolAdapter: newOpRethProtocolAdapter(
			chainsv1alpha2.ChainCelo, "celo", "celo-mainnet", "https://cel2-sequencer.celo.org"),
		prune: true,
		elArgs: []string{
			"--storage.v2=true", "--txpool.nolocals", "--rpc.txfeecap", "0",
			"--bootnodes", strings.Join(celoELNodes, ","),
			"--trusted-peers", strings.Join(celoELNodes, ","),
		},
		nodeArgs: []string{
			"--verifier.l1-confs", "4",
			"--altda.da-service", "--altda.verify-on-read=false",
			"--p2p.bootnodes", strings.Join(celoCLBootnodes, ","),
		},
		altDA: eigenDAProxy(
			"--apis.enabled=op-generic,op-keccak,standard",
			"--storage.backends-to-enable=V1,V2",
			"--eigenda.disperser-rpc=disperser.eigenda.xyz:443",
			"--eigenda.eth-rpc=$(L1_RPC_URL)",
			"--eigenda.svc-manager-addr=0x870679e138bcdf293b7ff14dd44b70fc97e12fc0",
			"--eigenda.max-blob-length=16MiB",
			"--eigenda.v2.eth-rpc=$(L1_RPC_URL)",
			"--eigenda.v2.network=mainnet",
			"--eigenda.v2.max-blob-length=16MiB",
			"--eigenda.v2.cert-verifier-router-or-immutable-verifier-addr=0x2ea418AE1852bfC79e18B37E55F278F9c598AA08",
			"--s3.credential-type=public", "--s3.bucket=eigenda-proxy-cache-mainnet",
			"--s3.path=blobs/", "--s3.endpoint=storage.googleapis.com",
			"--storage.fallback-targets=s3",
		),
		elPolicy: ChainVersionPolicy{
			Registry: "us-west1-docker.pkg.dev", Repository: "devopsre/celo-blockchain-public/op-reth",
			TagPattern: `^celo-v\d+\.\d+\.\d+$`, TagPrefix: "celo-",
		},
		nodePolicy: ChainVersionPolicy{
			Registry: "us-west1-docker.pkg.dev", Repository: "devopsre/celo-blockchain-public/op-node",
			TagPattern: `^celo-v\d+\.\d+\.\d+$`, TagPrefix: "celo-",
		},
	}
	Register(chainsv1alpha2.ChainCelo, &celoAdapter{opStackNode: node})
}

func (a *celoAdapter) DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		CPURequest:    resource.MustParse("4"),
		MemoryRequest: resource.MustParse("16Gi"),
		Storage:       resource.MustParse("1Ti"),
	}
}

// InitContainers restores the published snapshot with celo-reth's own
// downloader. The preset matches the node type, as pruning a datadir the
// other way round is not possible.
func (a *celoAdapter) InitContainers(spec chainsv1alpha2.ChainInstanceSpec) []corev1.Container {
	if spec.Snapshot != nil && spec.Snapshot.Disabled {
		return nil
	}
	preset := "--full"
	if spec.NodeType == chainsv1alpha2.NodeTypeArchive {
		preset = "--archive"
	}
	// db appears before a download is complete, so markers next to the datadir
	// tell an interrupted download, which celo-reth resumes, from a datadir
	// that needs none.
	script := `set -eu
done=/data/.celo-snapshot
if [ -f "$done" ]; then exit 0; fi
if [ -d ` + opRethDataDir + `/db ] && [ ! -f "$done.started" ]; then exit 0; fi
touch "$done.started"
celo-reth download --datadir=` + opRethDataDir + ` --chain=celo ` + preset + `
touch "$done"
`
	return []corev1.Container{{
		Name:         "celo-snapshot",
		Image:        a.mainImage(spec),
		Command:      []string{"sh", "-c", script},
		VolumeMounts: []corev1.VolumeMount{{Name: "data", MountPath: "/data"}},
	}}
}

// celoELNodes are the cLabs nodes op-reth uses as bootnodes and trusted peers.
var celoELNodes = []string{
	"enode://28f4fcb7f38c1b012087f7aef25dcb0a1257ccf1cdc4caa88584dc25416129069b514908c8cead5d0105cb0041dd65cd4ee185ae0d379a586fb07b1447e9de38@34.169.212.31:30303",
	"enode://d8bd74ff69922c3c2871ddbe24021c582e80707140f63818ad2ae0663bf9f9fdca23fc3179036e1219d5ff8182ab634d06d79cee346cd5a3ace3f366d6b2292f@34.82.139.199:30303",
	"enode://a9077c3e030206954c5c7f22cc16a32cb5013112aa8985e3575fadda7884a508384e1e63c077b7d9fcb4a15c716465d8585567f047c564ada2e823145591e444@34.82.84.247:30303",
	"enode://029b007a7a56acbaa8ea50ec62cda279484bf3843fae1646f690566f784aca50e7d732a9a0530f0541e5ed82ba9bf2a4e21b9021559c5b8b527b91c9c7a38579@34.168.45.168:30303",
	"enode://ab999db751265c714b171344de1972ed74348162de465a0444f56e50b8cfd048725b213ba1fe48c15e3dfb0638e685ea9a21b8447a54eb2962c6768f43018e5c@34.79.3.199:30303",
	"enode://9d86d92fb38a429330546fe1aefce264e1f55c5d40249b63153e7df744005fa3c1e2da295e307041fd30ab1c618715f362c932c28715bc20bed7ae4fc76dea81@34.77.144.164:30303",
	"enode://c82c31f21dd5bbb8dc35686ff67a4353382b4017c9ec7660a383ccb5b8e3b04c6d7aefe71203e550382f6f892795728570f8190afd885efcb7b78fa398608699@34.76.202.74:30303",
	"enode://4151336075dd08eb6c75bfd63855e8a4bd6fd0f91ae4a81b14930f2671e16aee55495c139380c16e1094a49691875e69e40a3a5e2b4960c7859e7eb5745f9387@35.205.149.224:30303",
}

// celoCLBootnodes are op-node's discovery bootnodes.
var celoCLBootnodes = []string{
	"enr:-J64QGMqTcL1GaNMzvKVFzLmLVGHKIkQviQ9ffZMwtWjM7zKSd0rW3P01lHoYuQ58eZjgU7uIjyGRxyEF7c12K2ZUW-GAaF8vsHrgmlkgnY0gmlwhCKph0CHb3BzdGFja4TsyQIAiXNlY3AyNTZrMaEC-6iUiX5FF8MxJ1ehpbQwqZ76gU-2h-JXlR1p_7m_Yp2DdGNwgiQGg3VkcIIkBg",
	"enr:-J64QGxFGMs4vi0ZIq6IAsc3dT-4V3zU7Crnt_e4fAJ-iwfubkShST6ELRVL2zniEqC0HK9RStMn9HcwWhPgQ20vDLGGAaGGmoIEgmlkgnY0gmlwhCKpySSHb3BzdGFja4TsyQIAiXNlY3AyNTZrMaEC4NPi_WB0sUd7FeSqDuPeMRzWv2vu5MDkGr-UhKkMciqDdGNwgiQGg3VkcIIkBg",
	"enr:-J64QIyU1XSXSQ0KVWabea71nRgXPJTweAwpPEo-y1awXTupeeWFfhznRhBTfuUSgoPXK6Ia3Kx_3vYh6FrkK7r0EqWGAaGGmrOYgmlkgnY0gmlwhCJTfzOHb3BzdGFja4TsyQIAiXNlY3AyNTZrMaEDv92lyaIp-hIO8iPtXAMhS7bTZ2aWp8DJ5QH-j5cfE26DdGNwgiQGg3VkcIIkBg",
	"enr:-J64QCISdTfP7sBvVNR-kclheCDssxYnwP_Qivd2kQwe6wm3Zl5fAVjE75GTXRuxXm3kHDNGvpr9qiJ8gV7vF2vBuEeGAaGF7txSgmlkgnY0gmlwhCPjrx6Hb3BzdGFja4TsyQIAiXNlY3AyNTZrMaECJN7G2gZNvPHMFyw4eWyj_XXDS0YWdMOZn5o0n7WaLd6DdGNwgiQGg3VkcIIkBg",
	"enr:-J64QNN86ZsKCUXJDsbZbpjexmK8R9XpSc3hgYV9Hhyzcx3ZMdpkKjk6LR3-pzsPlJPzLN21wZSHOvxWMDKVh1HsPLKGAaGDDXgHgmlkgnY0gmlwhCJTtG-Hb3BzdGFja4TsyQIAiXNlY3AyNTZrMaECKPT8t_OMGwEgh_eu8l3LChJXzPHNxMqohYTcJUFhKQaDdGNwgiQGg3VkcIIkBg",
	"enr:-J64QKrz0B7OLlt5PwCFzyBFZ58lk-VL7YdIJ9yF1gOx6ioeF1kV01BlhcqgwLEUdIuZ04EOpW9BopiVTvAkpFp2XIeGAaF6Q6exgmlkgnY0gmlwhCJMJgaHb3BzdGFja4TsyQIAiXNlY3AyNTZrMaECq5mdt1EmXHFLFxNE3hly7XQ0gWLeRloERPVuULjP0EiDdGNwgiQGg3VkcIIkBg",
	"enr:-J64QCdPbDB8P7fwai534OC6oN66YGxpGBlqk9ifJfMw164cY6oG0IWU8b6Ufx_VfbJ6NL-W35FZ9l75HCHFHLw4uDWGAaF6Q_KdgmlkgnY0gmlwhCO7ajaHb3BzdGFja4TsyQIAiXNlY3AyNTZrMaEDnYbZL7OKQpMwVG_hrvziZOH1XF1AJJtjFT5990QAX6ODdGNwgiQGg3VkcIIkBg",
	"enr:-J64QEcRVjGv-ZwF8tjQXx7Tjdfq4eHNScaVtA6ItLGmbaHyK3qXpZkCzpa_MCpillr16aKLPsaxsbUFxsSIx76xqPuGAaF6RD02gmlkgnY0gmlwhCJMELeHb3BzdGFja4TsyQIAiXNlY3AyNTZrMaEDyCwx8h3Vu7jcNWhv9npDUzgrQBfJ7HZgo4PMtbjjsEyDdGNwgiQGg3VkcIIkBg",
	"enr:-J64QFOu7j_LWFH0a-wbKYQKhoLAu9A_tL05mGa9ZpcqhuaZXX3Zt4UZg3WeoggGJwpW6Twf9sHEyd7gRIKlLKyyWX6GAaGL68KXgmlkgnY0gmlwhCImtd-Hb3BzdGFja4TsyQIAiXNlY3AyNTZrMaEDQVEzYHXdCOtsdb_WOFXopL1v0Pka5KgbFJMPJnHhau6DdGNwgiQGg3VkcIIkBg",
}
