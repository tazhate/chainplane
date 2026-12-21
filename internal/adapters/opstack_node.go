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
	"embed"
	"slices"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
	"github.com/tazhate/chainplane/internal/snapshot"
)

// opStackFiles holds the rollup configs, and the genesis files small enough
// to embed, of OP Stack chains outside the bundled superchain registry.
//
//go:embed opstack/*.json
var opStackFiles embed.FS

const (
	// opStackConfigDir is where the config sidecar puts genesis.json,
	// rollup.json and the engine API secret.
	opStackConfigDir   = "/data/chainplane"
	opStackGenesisPath = opStackConfigDir + "/genesis.json"
	opStackRollupPath  = opStackConfigDir + "/rollup.json"
	opStackReadyPath   = opStackConfigDir + "/ready"

	// altDAPort serves the data availability proxy to op-node on loopback.
	altDAPort = 3100

	conduitSnapshotBucket = "conduit-networks-snapshots"
	conduitELRepository   = "conduitxyz/conduit-op-reth"

	eigenDAProxyClient  = "eigenda-proxy"
	celestiaProxyClient = "op-alt-da"
)

// opStackNode is an OP Stack chain that op-reth and op-node cannot run from
// their built-in configs: it brings its own genesis or rollup config,
// execution client build, static peers, data availability proxy or
// published snapshot. Everything else is shared with opRethProtocolAdapter.
type opStackNode struct {
	opRethProtocolAdapter

	// genesisURL is a genesis file too large for a ConfigMap, checked
	// against genesisSHA256 on every start. genesisFile is an embedded one.
	// With neither set, rethChain names a chain built into the client.
	genesisURL    string
	genesisSHA256 string
	genesisFile   string
	// rollupFile is the embedded rollup config. With none set, nodeNetwork
	// names a network built into op-node.
	rollupFile string

	// elArgs and nodeArgs are appended to the shared flags.
	elArgs   []string
	nodeArgs []string
	// prune runs non-archive nodes with --full. Chains whose published
	// snapshot is an archive datadir keep it as is.
	prune bool

	// source is the published snapshot, if the chain has one.
	source *snapshot.Source
	// altDA returns the data availability proxy, or nil.
	altDA func(b *opStackNode, spec chainsv1alpha2.ChainInstanceSpec) *corev1.Container

	elPolicy, nodePolicy ChainVersionPolicy
	extraPolicies        map[string]ChainVersionPolicy
}

func mustOPStackFile(name string) string {
	data, err := opStackFiles.ReadFile("opstack/" + name)
	if err != nil {
		panic("adapters: " + err.Error())
	}
	return string(data)
}

// SnapshotSource returns the snapshot published by the chain's operator.
func (b *opStackNode) SnapshotSource() *snapshot.Source { return b.source }

// DefaultImage resolves the execution client. Sidecar images live in the same
// map under their own keys and are not selectable clients.
func (b *opStackNode) DefaultImage(string) string { return DefaultImageFor(b.chain, "") }

// mainImage is the image of the main container, spec.image included.
func (b *opStackNode) mainImage(spec chainsv1alpha2.ChainInstanceSpec) string {
	if spec.Image != nil && spec.Image.Repository != "" {
		return spec.Image.Repository + ":" + spec.Image.Tag
	}
	return b.DefaultImage("")
}

func (b *opStackNode) ContainerArgs(spec chainsv1alpha2.ChainInstanceSpec) []string {
	chain := b.rethChain
	if b.genesisURL != "" || b.genesisFile != "" {
		chain = opStackGenesisPath
	}
	if !b.prune {
		spec.NodeType = chainsv1alpha2.NodeTypeArchive
	}
	return slices.Concat(rethNodeArgs(chain, b.sequencerURL, spec),
		[]string{"--rollup.disable-tx-pool-gossip"}, b.elArgs)
}

// InitContainers returns the config sidecar: a native sidecar, like the
// Cosmos toolbox, so its files are in place before the clients start.
func (b *opStackNode) InitContainers(_ chainsv1alpha2.ChainInstanceSpec) []corev1.Container {
	return opStackConfigContainers(b.genesisURL, b.genesisSHA256, b.genesisFile, b.rollupFile)
}

// opStackConfigScript writes the embedded files and downloads the genesis
// unless the copy on the volume already has the pinned digest. A mismatch
// stops the pod: genesis is consensus-critical.
const opStackConfigScript = `set -eu
dir=` + opStackConfigDir + `
mkdir -p "$dir"
rm -f "$dir/ready"
if [ -n "${ROLLUP_JSON:-}" ]; then printf '%s' "$ROLLUP_JSON" > "$dir/rollup.json"; fi
if [ -n "${GENESIS_JSON:-}" ]; then printf '%s' "$GENESIS_JSON" > "$dir/genesis.json"; fi
if [ -n "${GENESIS_URL:-}" ]; then
  if ! echo "$GENESIS_SHA256  $dir/genesis.json" | sha256sum -c -s 2>/dev/null; then
    echo "downloading $GENESIS_URL"
    wget -q -T 60 -O "$dir/genesis.json.tmp" "$GENESIS_URL"
    if ! echo "$GENESIS_SHA256  $dir/genesis.json.tmp" | sha256sum -c -s; then
      echo "genesis SHA-256 mismatch: want $GENESIS_SHA256, got $(sha256sum "$dir/genesis.json.tmp")" >&2
      exit 1
    fi
    mv "$dir/genesis.json.tmp" "$dir/genesis.json"
  fi
fi
if [ ! -s "$dir/jwt.hex" ]; then
  head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n' > "$dir/jwt.hex"
fi
chmod 644 "$dir"/*.json "$dir/jwt.hex" 2>/dev/null || true
touch "$dir/ready"
trap 'exit 0' TERM INT
while :; do sleep 3600 & wait $!; done
`

func opStackConfigContainers(genesisURL, genesisSHA256, genesisFile, rollupFile string) []corev1.Container {
	var env []corev1.EnvVar
	if rollupFile != "" {
		env = append(env, corev1.EnvVar{Name: "ROLLUP_JSON", Value: mustOPStackFile(rollupFile)})
	}
	if genesisFile != "" {
		env = append(env, corev1.EnvVar{Name: "GENESIS_JSON", Value: mustOPStackFile(genesisFile)})
	}
	if genesisURL != "" {
		env = append(env,
			corev1.EnvVar{Name: "GENESIS_URL", Value: genesisURL},
			corev1.EnvVar{Name: "GENESIS_SHA256", Value: genesisSHA256})
	}
	if env == nil {
		return nil
	}
	return []corev1.Container{{
		Name:          "opstack-config",
		Image:         cosmosToolboxImage,
		RestartPolicy: new(corev1.ContainerRestartPolicyAlways),
		Command:       []string{"sh", "-c", opStackConfigScript},
		Env:           env,
		StartupProbe: &corev1.Probe{
			ProbeHandler: corev1.ProbeHandler{
				Exec: &corev1.ExecAction{Command: []string{"test", "-f", opStackReadyPath}},
			},
			PeriodSeconds:    2,
			FailureThreshold: 300,
		},
		VolumeMounts: []corev1.VolumeMount{{Name: "data", MountPath: "/data"}},
	}}
}

// Sidecars adds op-node and, for alt-DA chains, the DA proxy.
func (b *opStackNode) Sidecars(spec chainsv1alpha2.ChainInstanceSpec) []corev1.Container {
	sidecars := b.opRethProtocolAdapter.Sidecars(spec)
	node := &sidecars[0]
	if b.rollupFile != "" {
		i := slices.Index(node.Args, "--network")
		node.Args = slices.Replace(node.Args, i, i+2, "--rollup.config", opStackRollupPath)
	}
	node.Args = append(node.Args, b.nodeArgs...)
	if b.altDA != nil {
		node.Args = append(node.Args, "--altda.enabled",
			"--altda.da-server", "http://127.0.0.1:"+strconv.Itoa(altDAPort))
		if proxy := b.altDA(b, spec); proxy != nil {
			sidecars = append(sidecars, *proxy)
		}
	}
	return sidecars
}

func (b *opStackNode) VersionPolicy() ChainVersionPolicy { return b.elPolicy }

func (b *opStackNode) ClientVersionPolicies() map[string]ChainVersionPolicy {
	policies := map[string]ChainVersionPolicy{opNodeClient: b.nodePolicy}
	if b.nodePolicy.Repository == "" {
		policies = b.opRethProtocolAdapter.ClientVersionPolicies()
	}
	for client, policy := range b.extraPolicies {
		policies[client] = policy
	}
	return policies
}

// --------------------------------------------------------------------------
// Conduit
// --------------------------------------------------------------------------

// newConduitNode describes a chain run by Conduit after
// conduitxyz/conduit-optimism-external-node. Its archive snapshot sits in a
// requester-pays GCS bucket. There is no discovery network for external
// nodes: op-node gossips with one static peer and op-reth closes gaps from
// one trusted peer on the same host.
func newConduitNode(
	chain chainsv1alpha2.Chain, slug, genesisSHA256, rollupFile, nodePeerID, elPeerKey string,
) opStackNode {
	host := slug + ".el-peer.conduit.xyz"
	return opStackNode{
		opRethProtocolAdapter: newOpRethProtocolAdapter(chain, "", "", "https://rpc-"+slug+".t.conduit.xyz"),
		genesisURL:            "https://api.conduit.xyz/file/v1/optimism/genesis/" + slug,
		genesisSHA256:         genesisSHA256,
		rollupFile:            rollupFile,
		elArgs:                []string{"--trusted-peers", "enode://" + elPeerKey + "@" + host + ":30303"},
		nodeArgs: []string{
			"--p2p.static", "/dns4/" + host + "/tcp/9222/p2p/" + nodePeerID,
			"--p2p.no-discovery",
			"--verifier.l1-confs", "4",
		},
		source: &snapshot.Source{
			GCSBucket: conduitSnapshotBucket, GCSObject: slug + "/latest.tar",
			StripComponents: 1, TargetDir: opRethDataDir,
		},
		elPolicy: ChainVersionPolicy{
			Registry: "ghcr.io", Repository: conduitELRepository, TagPattern: `^v\d+\.\d+\.\d+$`,
		},
	}
}

// --------------------------------------------------------------------------
// Data availability proxies
// --------------------------------------------------------------------------

// altDAEnv resolves the L1 RPC like op-node does and passes through
// spec.extraEnv entries starting with prefix.
func altDAEnv(spec chainsv1alpha2.ChainInstanceSpec, prefix string) []corev1.EnvVar {
	env := l1Env(spec.ExtraEnv, "L1_RPC_URL", "L1_BEACON_URL", prefix)
	return slices.Delete(env, 1, 2) // the proxies do not read the beacon API
}

func eigenDAProxy(args ...string) func(*opStackNode, chainsv1alpha2.ChainInstanceSpec) *corev1.Container {
	return func(b *opStackNode, spec chainsv1alpha2.ChainInstanceSpec) *corev1.Container {
		return &corev1.Container{
			Name:  eigenDAProxyClient,
			Image: DefaultImageFor(b.chain, eigenDAProxyClient),
			Args:  append([]string{"--addr=127.0.0.1", "--port=" + strconv.Itoa(altDAPort)}, args...),
			Env:   altDAEnv(spec, "EIGENDA_PROXY_"),
		}
	}
}

// celestiaProxy needs a Celestia bridge node and the chain's namespace, both
// from spec.extraEnv. Without a namespace it is left out: op-node then
// follows the tip over gossip but cannot derive safe blocks.
func celestiaProxy(b *opStackNode, spec chainsv1alpha2.ChainInstanceSpec) *corev1.Container {
	var env []corev1.EnvVar
	configured := false
	for _, e := range spec.ExtraEnv {
		if strings.HasPrefix(e.Name, "CELESTIA_") {
			env = append(env, e)
			configured = configured || e.Name == "CELESTIA_NAMESPACE"
		}
	}
	if !configured {
		return nil
	}
	args := []string{
		"--addr=127.0.0.1", "--port=" + strconv.Itoa(altDAPort),
		"--celestia.server=$(CELESTIA_RPC)", "--celestia.namespace=$(CELESTIA_NAMESPACE)",
	}
	if slices.ContainsFunc(env, func(e corev1.EnvVar) bool { return e.Name == "CELESTIA_AUTH_TOKEN" }) {
		args = append(args, "--celestia.auth-token=$(CELESTIA_AUTH_TOKEN)")
	}
	return &corev1.Container{
		Name: celestiaProxyClient, Image: DefaultImageFor(b.chain, celestiaProxyClient), Args: args, Env: env,
	}
}

// HealthCheck is the shared EVM check.
func (b *opStackNode) HealthCheck(ctx context.Context, rpcURL string) (SyncStatus, error) {
	return evmHealthCheck(ctx, rpcURL)
}
