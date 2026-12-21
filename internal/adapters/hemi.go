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
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
)

const (
	hemiDataDir     = "/data/geth"
	hemiJWTPath     = opStackConfigDir + "/jwt.hex"
	hemiMetricsPort = 5555

	// hemiGenesisURL is pinned to a commit of hemilabs/hemi-node.
	hemiGenesisURL = "https://raw.githubusercontent.com/hemilabs/hemi-node/" +
		"e15e5122b6ad499bf9fe7e7846f86b95d7578744/mainnet/genesis.json"
	hemiGenesisSHA256 = "d9b39d87a903d72b370202f094a3e6588574e32dc0105a14f4b31bea49197b01"

	// hemiHVMGenesisHeader is the Bitcoin header at height 883092, where
	// Hemi's embedded Bitcoin view starts.
	hemiHVMGenesisHeader = "0000003efaaa2ba65de684c512bb67ef115298d1d16bcb49b16c02000000000000000000ed31a567" +
		"88c4488afc4ee69e0791ad6aeeb9ea05f069e0fdde6159068765ad3f4128a96726770217e7f41c86"
)

// hemiAdapter runs Hemi on its own op-geth and op-node builds, after the
// hemi-min profile of hemilabs/hemi-node. op-geth embeds a Bitcoin full node
// (TBC), which downloads the Bitcoin chain over P2P into /data/tbc, so plan
// for 2 TB. L2 state comes over snap sync.
//
// Images are published under commit tags only: there is no version to track,
// and the pins in versions_gen.go are bumped by hand.
type hemiAdapter struct {
	protocolAdapter
}

func init() {
	Register(chainsv1alpha2.ChainHemi, &hemiAdapter{
		// op-geth opens its RPC ports only once TBC is synced, which takes
		// a day or more on a new volume. The TBC metrics port is up at once.
		protocolAdapter: protocolAdapter{livenessPort: hemiMetricsPort},
	})
}

func (a *hemiAdapter) DefaultImage(string) string {
	return DefaultImageFor(chainsv1alpha2.ChainHemi, "")
}

func (a *hemiAdapter) ConfigTemplate(_ chainsv1alpha2.ChainInstanceSpec) (string, string, error) {
	return "", "", nil
}

// HealthCheck asks the L2 RPC. While that is still closed it reports the
// Bitcoin sync from the TBC metrics, so that the controller does not take a
// node on its first sync for a broken one and restart it.
func (a *hemiAdapter) HealthCheck(ctx context.Context, rpcURL string) (SyncStatus, error) {
	status, err := evmHealthCheck(ctx, rpcURL)
	if err == nil {
		return status, nil
	}
	u, parseErr := url.Parse(rpcURL)
	if parseErr != nil {
		return SyncStatus{}, err
	}
	u.Host = net.JoinHostPort(u.Hostname(), strconv.Itoa(hemiMetricsPort))
	u.Path = "/metrics"
	if tbc, ok := hemiTBCStatus(ctx, u.String()); ok {
		return tbc, nil
	}
	return SyncStatus{}, err
}

// hemiTBCStatus reads the Bitcoin sync state. It returns false when TBC does
// not answer or is done: a closed L2 RPC is a real failure then.
func hemiTBCStatus(ctx context.Context, metricsURL string) (SyncStatus, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, metricsURL, nil)
	if err != nil {
		return SyncStatus{}, false
	}
	resp, err := rpcClient.Do(req)
	if err != nil {
		return SyncStatus{}, false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return SyncStatus{}, false
	}
	values := map[string]float64{}
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, maxResponseBytes))
	for scanner.Scan() {
		name, _, _ := strings.Cut(scanner.Text(), " ")
		name, _, _ = strings.Cut(name, "{")
		if v, ok := parsePromMetric(scanner.Text()); ok {
			values[name] = v
		}
	}
	if values["tbc_running"] != 1 || values["tbc_synced"] == 1 {
		return SyncStatus{}, false
	}
	// CurrentBlock stays 0: it counts L2 blocks.
	status := SyncStatus{IsSyncing: true, StallExempt: true, Peers: int32(values["tbc_peers_connected"])}
	if tip := values["tbc_block_height"]; tip > 0 {
		status.Progress = min(100, 100*values["tbc_utxo_sync_height"]/tip)
	}
	return status, true
}

func (a *hemiAdapter) ContainerPorts(_ chainsv1alpha2.ChainInstanceSpec) []corev1.ContainerPort {
	return append(evmPorts(opRethP2PPort), corev1.ContainerPort{
		Name: "metrics", ContainerPort: hemiMetricsPort, Protocol: corev1.ProtocolTCP,
	})
}

func (a *hemiAdapter) InitContainers(_ chainsv1alpha2.ChainInstanceSpec) []corev1.Container {
	return opStackConfigContainers(hemiGenesisURL, hemiGenesisSHA256, "", "hemi-rollup.json")
}

// ContainerCommand initializes the datadir on first start.
func (a *hemiAdapter) ContainerCommand(_ chainsv1alpha2.ChainInstanceSpec) []string {
	return []string{"sh", "-c", `set -e
if [ ! -d ` + hemiDataDir + `/geth/chaindata ]; then
  geth init --state.scheme hash --datadir ` + hemiDataDir + ` ` + opStackGenesisPath + `
fi
exec geth "$@"`, "--"}
}

func (a *hemiAdapter) ContainerArgs(spec chainsv1alpha2.ChainInstanceSpec) []string {
	args := []string{
		"--datadir=" + hemiDataDir,
		"--networkid=43111",
		"--syncmode=snap", "--gcmode=archive", "--state.scheme=hash",
		"--http", "--http.addr=0.0.0.0", "--http.port=" + strconv.Itoa(opRethHTTPPort),
		"--http.api=web3,eth,txpool,net", "--http.vhosts=*", "--http.corsdomain=*",
		"--ws", "--ws.addr=0.0.0.0", "--ws.port=" + strconv.Itoa(opRethWSPort),
		"--ws.api=eth,txpool,net", "--ws.origins=*",
		"--authrpc.addr=127.0.0.1", "--authrpc.port=" + strconv.Itoa(opRethAuthPort),
		"--authrpc.jwtsecret=" + hemiJWTPath,
		"--port=" + strconv.Itoa(opRethP2PPort), "--maxpeers=100",
		"--rollup.disabletxpoolgossip=false",
		"--override.ecotone=1725868497", "--override.canyon=1725868497", "--override.hvm0=1739286001",
		"--override.isthmus=1751554801", "--override.holocene=1751554801",
		"--override.granite=1751554801", "--override.fjord=1751554801",
		"--tbc.network=mainnet", "--tbc.leveldbhome=/data/tbc/data",
		"--tbc.prometheusaddress=0.0.0.0:" + strconv.Itoa(hemiMetricsPort),
		"--hvm.headerdatadir=/data/tbc/headers",
		"--hvm.genesisheight=883092", "--hvm.genesisheader=" + hemiHVMGenesisHeader,
		"--bootnodes=" + strings.Join(hemiBootnodes, ","),
	}
	return args
}

// Sidecars adds Hemi's op-node. BTC finality data for its RPC comes from a
// bssd service, which the node does not need to sync: set OP_NODE_BSS_WS in
// spec.extraEnv to use one. It gives up after ten failed dials, so it starts
// only when op-geth has opened the engine API.
func (a *hemiAdapter) Sidecars(spec chainsv1alpha2.ChainInstanceSpec) []corev1.Container {
	return []corev1.Container{{
		Name:  opNodeClient,
		Image: DefaultImageFor(chainsv1alpha2.ChainHemi, opNodeClient),
		Command: []string{"sh", "-c", "mkdir -p " + opNodeDataDir + ` && until nc -z 127.0.0.1 ` +
			strconv.Itoa(opRethAuthPort) + `; do sleep 10; done; exec op-node "$@"`, "--"},
		Args: []string{
			"--rollup.config=" + opStackRollupPath,
			"--l1.rpckind=any",
			"--l2=ws://127.0.0.1:" + strconv.Itoa(opRethAuthPort),
			"--l2.jwt-secret=" + hemiJWTPath,
			"--syncmode=execution-layer",
			"--override.ecotone=1725868497", "--override.canyon=1725868497", "--override.delta=1725868497",
			"--override.pectrablobschedule=1751554801", "--override.isthmus=1751554801",
			"--override.holocene=1751554801", "--override.granite=1751554801", "--override.fjord=1751554801",
			"--rpc.addr=0.0.0.0", "--rpc.port=" + strconv.Itoa(opNodeRPCPort),
			"--metrics.enabled", "--metrics.addr=0.0.0.0", "--metrics.port=" + strconv.Itoa(opNodeMetricsPort),
			"--p2p.listen.tcp=" + strconv.Itoa(opNodeP2PPort), "--p2p.listen.udp=" + strconv.Itoa(opNodeP2PPort),
			"--p2p.priv.path=" + opNodeDataDir + "/p2p_priv.txt",
			"--p2p.peerstore.path=" + opNodeDataDir + "/peerstore",
			"--p2p.discovery.path=" + opNodeDataDir + "/discovery",
			"--p2p.ban.peers=false",
			"--p2p.bootnodes=" + strings.Join(hemiCLBootnodes, ","),
			"--p2p.static=" + strings.Join(hemiCLStaticPeers, ","),
		},
		Env: l1Env(spec.ExtraEnv, "OP_NODE_L1_ETH_RPC", "OP_NODE_L1_BEACON", "OP_NODE_"),
		Ports: []corev1.ContainerPort{
			{Name: "opnode-rpc", ContainerPort: opNodeRPCPort, Protocol: corev1.ProtocolTCP},
			{Name: "opnode-p2p-tcp", ContainerPort: opNodeP2PPort, Protocol: corev1.ProtocolTCP},
			{Name: "opnode-p2p-udp", ContainerPort: opNodeP2PPort, Protocol: corev1.ProtocolUDP},
			{Name: "opnode-metrics", ContainerPort: opNodeMetricsPort, Protocol: corev1.ProtocolTCP},
		},
		VolumeMounts: []corev1.VolumeMount{{Name: "data", MountPath: "/data"}},
	}}
}

func (a *hemiAdapter) DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		CPURequest:    resource.MustParse("4"),
		MemoryRequest: resource.MustParse("12Gi"),
		Storage:       resource.MustParse("2Ti"),
	}
}

var hemiBootnodes = []string{
	"enode://e7970a29d89f8b158371a8d4aca909ee8c1c759e711547b797a6a6f01513c1e7c85121dd2600397ca20cebf3cea21025001be7c0f577b496caf32ea0433a1cfd@34.90.21.246:30303",
	"enode://70877d3aa6c4ccc09d960c269846215d5dcc8bf47013ac532c1ccc3d9cfe61434c96b9d6cad88a96c3f91187fb00214d903a6be6d8e93140ac4a3c099684ce34@34.13.162.152:30303",
	"enode://27f75e68a8c14cae2f4e12f060477c150767e98149e16a448baddc25d800c008edf8b1fefd13b206c27e5473ac9234ba1958a8267fe5272e9de3819ac080bf22@34.13.171.139:30303",
	"enode://588ffb65f841aede8d8f69a3175f9cfed1b79d20d40a7feb8a70e574b5610fb4049bf02f3170f1ae25bff806b2c823653b28af711e1962ea3f45d99d58608191@34.91.216.121:30303",
	"enode://ba86a76186268948bc34b7fa1c2f08c24ed60cda61346cf1a1cca278b0ef1de49e567039952e06e4887a0252974401a6d6729bfc12945c6d8c65eacbf3b11ca7@34.141.148.19:30303",
}

var hemiCLBootnodes = []string{
	"enr:-J64QACnJ0giPmPXowNCHP-FDleMMbDqYg5nuLABYfJeYbP9OA6_fZtvCsTbAwvlPD8_C6ZSXEk1-XPabDBwD8UTyNCGAZMxdy4tgmlkgnY0gmlwhCINopiHb3BzdGFja4Tn0AIAiXNlY3AyNTZrMaED22EOmUryrNnFOwq6Ve1Hpw5CMFz_TnhIkVS4Sq8JhkmDdGNwgiMrg3VkcIKjLg",
	"enr:-J64QA20VNMfLMtbSuHYmQH2I-xaqT4-9g7lqO-VHr0fFvtSB7QybJ_7W5fuEjLAa6kh82fGLjRUdZE0hW0pfVBcxP6GAZMxdwfngmlkgnY0gmlwhCJaFfaHb3BzdGFja4Tn0AIAiXNlY3AyNTZrMaEDjt3C-gv87B5rWa5M52WUFGy16mjQvFsC7OgPkqu-rn-DdGNwgiMrg3VkcIKRXQ",
	"enr:-J64QLQyh3lXjQLzfCbfNw0DUb4A0OEcTLmVGexMbK-2jjCtHOIlRnDqLuedQ0orNHt7zmsILELYi4ozg-0bQzc34F-GAZMxdxNogmlkgnY0gmlwhCINq4uHb3BzdGFja4Tn0AIAiXNlY3AyNTZrMaED1NV9w0EmnMXBNRnDWj6kdqzE6_4HigHopeu3ewQTwouDdGNwgiMrg3VkcIK1Iw",
	"enr:-J64QNPfOEViWkN7U_ul5Zhw_mc5_Hta92eUufrgu6oTqSMzRsqCje-P0vPrOQ9XjVIk4VP7mmFVP6qoTrtkIwvwUV2GAZMxdv4zgmlkgnY0gmlwhCJb2HmHb3BzdGFja4Tn0AIAiXNlY3AyNTZrMaEDYAidV8rzABKrKAL9jwP1aoi3wj-GtuML4FKtUDOgzCGDdGNwgiMrg3VkcILijg",
	"enr:-J64QFalFr9Y4r9v8Svh7XFwerJeLTRnfTixfCy_NZw3OTMVZL_dSAvcZ6JIeK0JAZf6-PU3YknV9m9Jd5V5WlnqHKWGAZMxdxT4gmlkgnY0gmlwhCKNlBOHb3BzdGFja4Tn0AIAiXNlY3AyNTZrMaECI1jqAzkQ0JRkwL-UBP2TBUfUdLyTaqAXtey82CTysdCDdGNwgiMrg3VkcILOyg",
}

var hemiCLStaticPeers = []string{
	"/ip4/34.90.21.246/tcp/9003/p2p/16Uiu2HAmNGgNTgiFBAqH58aCT3iXWMnetYMtQgH21Ydjq2R7QRbt",
	"/ip4/34.13.162.152/tcp/9003/p2p/16Uiu2HAm33YRmCya94zRXddxaWj25QAXW5MhuJkaEvfMLXkB4GCK",
	"/ip4/34.13.171.139/tcp/9003/p2p/16Uiu2HAm5d71wTbQPkBA3VW9suge2afCKtrGdk7UapRHR4va8jTY",
	"/ip4/34.91.216.121/tcp/9003/p2p/16Uiu2HAmK7s7F1ALmtXKH3LxeEENstqw8jiDzUtifasS4LkUKGVE",
	"/ip4/34.141.148.19/tcp/9003/p2p/16Uiu2HAkwoetK83q3WNRQ4t4eV8B3DosnwcFqd9VHxz24ZZzzEgo",
}
