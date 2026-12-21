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
	_ "embed"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
)

// Linea runs an execution client driven by Maru, its consensus client, as
// the linea-mainnet docker-compose in Consensys/linea-monorepo does. The
// execution client is upstream geth on the Linea genesis
// (--override.genesis), so versioncheck tracks ethereum/client-go. Maru is a
// sidecar tracked under the lineaMaruClient key. Maru syncs from its static
// peers and needs no L1 endpoint; its optional [linea] section, which reads
// the finalized L2 block from L1, is left out.

// --------------------------------------------------------------------------
// Constants
// --------------------------------------------------------------------------

const (
	lineaGethDataDir = "/data/geth"
	lineaMaruDataDir = "/data/maru"
	lineaJWTPath     = "/data/jwt.hex"
	lineaGenesisPath = "/config/genesis.json"
	lineaEnginePort  = 8550
	lineaMetricsPort = 6060
	lineaMaruP2PPort = 9000
	lineaMaruAPIPort = 8080
	lineaMaruMetrics = 9090
	lineaMaruClient  = "maru"
	lineaMaruConfig  = lineaMaruDataDir + "/maru-config.toml"
	lineaMaruLog4j   = lineaMaruDataDir + "/log4j.xml"
	lineaMaruJar     = "/opt/lineth/maru/maru.jar"
	lineaMaruNetwork = "linea-mainnet"
)

// lineaGenesis is docs/getting-started/linea-mainnet/geth/geth-genesis.json
// from Consensys/linea-monorepo at cac5f4b56569c009e87279150f5da9bb2aa5f581,
// sha256 d6e87e994c082fdced1bb8f6cab0dfbb6146983252cc91f0f2b12ea18134ea5a.
//
//go:embed linea_genesis.json
var lineaGenesis string

// lineaBootnodes are the execution-layer bootnodes of the same compose file.
var lineaBootnodes = []string{
	"enode://069800db9e6e0ec9cadca670994ef1aea2cfd3d88133e63ecadbc1cdbd1a5847b09838ee08d8b5f02a9c32ee13abeb4d4104bb5514e5322c9d7ee19f41ff3e51@3.132.73.210:31002",
	"enode://97706526cf79df9d930003644f9156805f6c8bd964fc79e083444f7014ce10c9bdd2c5049e63b58040dca1d4c82ebef970822198cf0714de830cff4111534ff1@18.223.198.165:31004",
	"enode://328a18615d5bd7993b2d6af452fd316be6e3a85716faedf4448b3f77713383a872d9f8f62f36407053b368872b109f65c3a74069a71204d3242aa283ff33312e@18.223.198.165:31000",
	"enode://228e1b8a4931e46f383e30721dac21fb8fb4e5e1b32c870e13b25478c82db3dc1cd9e7ceb93d302a766466b55638cc9c5cbfc43aa48fa41ced19baf365951f76@3.1.142.64:31002",
	"enode://c22eb0d40fc3ad5ea710aeddea906567778166bfe18c157955e8c39b23a46c45db18a0fa2ba07f2b64c81178a8c796aec2a29151533920ead06fcdfc6d8d03c6@47.128.192.57:31004",
	"enode://b7c1b2bed65a855f7a2104aac9a14674dfdf018fdac763415b373b29ce18cdb81d36328ba4e5c9f12629f3a50c3e8f9ee048f22dbdbe93a82813da89c6b81334@51.20.235.126:31004",
	"enode://c92b454bed3028c8dfafe0251cd00fc6bc5462a091c03c53569651c17782df88edc7722b29925e66c60bf8c516be00a47f252d9007cd1805653150f492527573@13.50.94.193:31000",
}

// lineaMaruPeers are Maru's static peers from maru/maru-config.toml of the
// same compose setup.
var lineaMaruPeers = []string{
	"/ip4/18.223.198.165/tcp/31005/p2p/16Uiu2HAmSJSpgBxVoMcRZ4u8CQbTgfPrbw6u7xH1BnMgwAQZAm91",
	"/ip4/18.190.136.59/tcp/31006/p2p/16Uiu2HAm5DpcTYVLzZf45unDDrY9wYVbqeFnPo4CrpnF3tyXV3o8",
	"/ip4/13.50.94.193/tcp/31003/p2p/16Uiu2HAmVcX8oB9KxmJdVAGybMyxuqtbY959i6uaew1agDBv9wk3",
	"/ip4/3.1.142.64/tcp/31000/p2p/16Uiu2HAkuaxfz8ftqSSfG6hKG7B7MCUD9boXvawxKXz9eq7R6Tmi",
	"/ip4/52.77.66.99/tcp/31001/p2p/16Uiu2HAmGNP9fqUnfCb5v8VAWczW12qmsEnYhNUw2v652Px9Kz5V",
}

// --------------------------------------------------------------------------
// Type
// --------------------------------------------------------------------------

type lineaAdapter struct {
	protocolAdapter
}

// --------------------------------------------------------------------------
// Registration
// --------------------------------------------------------------------------

func init() {
	Register(chainsv1alpha2.ChainLinea, &lineaAdapter{
		protocolAdapter: protocolAdapter{livenessPort: 8545},
	})
}

// --------------------------------------------------------------------------
// Interface methods
// --------------------------------------------------------------------------

// DefaultImage resolves the geth image. The lineaMaruClient entry is the
// sidecar image, so spec.client "maru" falls back to geth.
func (a *lineaAdapter) DefaultImage(client string) string {
	if strings.EqualFold(client, lineaMaruClient) {
		client = ""
	}
	return DefaultImageFor(chainsv1alpha2.ChainLinea, client)
}

// ConfigTemplate mounts the Linea genesis that geth loads with
// --override.genesis.
func (a *lineaAdapter) ConfigTemplate(_ chainsv1alpha2.ChainInstanceSpec) (string, string, error) {
	return "genesis.json", lineaGenesis, nil
}

func (a *lineaAdapter) HealthCheck(ctx context.Context, rpcURL string) (SyncStatus, error) {
	return evmHealthCheck(ctx, rpcURL)
}

// ContainerCommand writes the engine API secret before geth starts. geth
// would create it itself, but mode 0600 inside its 0700 datadir, which Maru
// (UID 1000, sharing only the pod's fsGroup) cannot read. The secret goes
// to the volume root with mode 0644 instead.
func (a *lineaAdapter) ContainerCommand(_ chainsv1alpha2.ChainInstanceSpec) []string {
	return []string{"sh", "-c", `J=` + lineaJWTPath + `
if [ ! -s $J ]; then
  head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n' > $J.tmp
  chmod 0644 $J.tmp
  mv $J.tmp $J
fi
exec geth "$@"`, "--"}
}

// ContainerArgs runs geth with snap sync on the Linea genesis. The engine
// API listens on loopback for Maru.
func (a *lineaAdapter) ContainerArgs(_ chainsv1alpha2.ChainInstanceSpec) []string {
	return []string{
		"--datadir", lineaGethDataDir,
		"--override.genesis", lineaGenesisPath,
		"--syncmode", "snap",
		"--bootnodes", strings.Join(lineaBootnodes, ","),
		"--port", "30303",
		"--http", "--http.addr", "0.0.0.0", "--http.port", "8545", "--http.vhosts", "*",
		"--http.api", "eth,net,web3,txpool",
		"--ws", "--ws.addr", "0.0.0.0", "--ws.port", "8546",
		"--authrpc.addr", "127.0.0.1", "--authrpc.port", strconv.Itoa(lineaEnginePort),
		"--authrpc.jwtsecret", lineaJWTPath,
		"--metrics", "--metrics.addr", "0.0.0.0", "--metrics.port", strconv.Itoa(lineaMetricsPort),
	}
}

func (a *lineaAdapter) ContainerPorts(_ chainsv1alpha2.ChainInstanceSpec) []corev1.ContainerPort {
	return append(evmPorts(30303), corev1.ContainerPort{
		Name: "metrics", ContainerPort: lineaMetricsPort, Protocol: corev1.ProtocolTCP,
	})
}

// Sidecars adds Maru. It waits for the engine API secret, writes its config
// to the data volume and drives geth over the engine API on loopback.
func (a *lineaAdapter) Sidecars(_ chainsv1alpha2.ChainInstanceSpec) []corev1.Container {
	return []corev1.Container{{
		Name:    "maru",
		Image:   DefaultImageFor(chainsv1alpha2.ChainLinea, lineaMaruClient),
		Command: []string{"sh", "-c", lineaMaruScript()},
		Env:     []corev1.EnvVar{{Name: "JAVA_OPTS", Value: "-Xmx2g"}},
		Ports: []corev1.ContainerPort{
			{Name: "maru-p2p-tcp", ContainerPort: lineaMaruP2PPort, Protocol: corev1.ProtocolTCP},
			{Name: "maru-p2p-udp", ContainerPort: lineaMaruP2PPort, Protocol: corev1.ProtocolUDP},
			{Name: "maru-api", ContainerPort: lineaMaruAPIPort, Protocol: corev1.ProtocolTCP},
			{Name: "maru-metrics", ContainerPort: lineaMaruMetrics, Protocol: corev1.ProtocolTCP},
		},
		VolumeMounts: []corev1.VolumeMount{{Name: "data", MountPath: "/data"}},
	}}
}

// lineaMaruScript waits for geth's engine API secret, writes Maru's config
// from the linea-mainnet compose file (data under /data/maru, engine API on
// loopback) and starts Maru on its built-in linea-mainnet network.
func lineaMaruScript() string {
	peers := make([]string, len(lineaMaruPeers))
	for i, p := range lineaMaruPeers {
		peers[i] = `  "` + p + `"`
	}
	config := `[persistence]
data-path = "` + lineaMaruDataDir + `"
private-key-path = "` + lineaMaruDataDir + `/private-key"

[p2p]
port = ` + strconv.Itoa(lineaMaruP2PPort) + `
ip-address = "0.0.0.0"
static-peers = [
` + strings.Join(peers, ",\n") + `
]
reconnect-delay = "500ms"

[payload-validator]
engine-api-endpoint = { endpoint = "http://127.0.0.1:` + strconv.Itoa(lineaEnginePort) +
		`", jwt-secret-path = "` + lineaJWTPath + `" }
payload-validation-enabled = false

[observability]
port = ` + strconv.Itoa(lineaMaruMetrics) + `
jvm-metrics-enabled = true
prometheus-metrics-enabled = true

[api]
port = ` + strconv.Itoa(lineaMaruAPIPort) + `

[syncing]
peer-chain-height-polling-interval = "5s"
el-sync-status-refresh-interval = "5s"
sync-target-selection = "Highest"
desync-tolerance = 0

[syncing.download]
block-range-request-timeout = "10s"
blocks-batch-size = 10
blocks-parallelism = 10
max-retries = 5
backoff-delay = "1s"
use-unconditional-random-download-peer = false
`
	return `until [ -s ` + lineaJWTPath + ` ]; do sleep 1; done
mkdir -p ` + lineaMaruDataDir + `
cat > ` + lineaMaruConfig + ` <<'MARU'
` + config + `MARU
cat > ` + lineaMaruLog4j + ` <<'MARU'
` + lineaMaruLog4jXML + `MARU
exec java $JAVA_OPTS -Dlog4j2.configurationFile=` + lineaMaruLog4j + ` -jar ` + lineaMaruJar +
		` --network ` + lineaMaruNetwork + ` --config ` + lineaMaruConfig
}

// lineaMaruLog4jXML logs INFO to stdout, as the compose setup does. Without
// it Maru prints only errors.
const lineaMaruLog4jXML = `<?xml version="1.0" encoding="UTF-8"?>
<Configuration status="warn">
  <Appenders>
    <Console name="console" target="SYSTEM_OUT">
      <PatternLayout pattern="%d{yyyy-MM-dd HH:mm:ss.SSSZZZ} | %t | %-5level | %c{1} | %msg %throwable%n" />
    </Console>
  </Appenders>
  <Loggers>
    <Root level="INFO">
      <AppenderRef ref="console"/>
    </Root>
  </Loggers>
</Configuration>
`

func (a *lineaAdapter) DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		CPURequest:    resource.MustParse("4"),
		MemoryRequest: resource.MustParse("8Gi"),
		Storage:       resource.MustParse("1Ti"),
	}
}

// VersionPolicy tracks geth; ClientVersionPolicies tracks the Maru sidecar.
func (a *lineaAdapter) VersionPolicy() ChainVersionPolicy {
	return ChainVersionPolicy{
		Registry:   "docker.io",
		Repository: "ethereum/client-go",
		TagPattern: `^v\d+\.\d+\.\d+$`,
	}
}

func (a *lineaAdapter) ClientVersionPolicies() map[string]ChainVersionPolicy {
	return map[string]ChainVersionPolicy{
		lineaMaruClient: {
			Registry:   "docker.io",
			Repository: "consensys/maru",
			// Releases are tagged <version>-<yyyymmdd>-<short commit>.
			TagPattern: `^(?P<version>\d+\.\d+\.\d+)-\d{8}-[0-9a-f]{7}$`,
		},
	}
}
