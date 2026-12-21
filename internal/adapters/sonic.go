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

const sonicDataDir = "/data/sonic"

// sonicAdapter runs Sonic mainnet on our own image: see images/sonic. A node
// cannot start on an empty datadir, so an init container primes it from the
// genesis file Sonic Labs publishes every few weeks.
type sonicAdapter struct {
	protocolAdapter
}

func init() {
	Register(chainsv1alpha2.ChainSonic, &sonicAdapter{
		protocolAdapter: protocolAdapter{livenessPort: 18545},
	})
}

func (a *sonicAdapter) DefaultImage(client string) string {
	return DefaultImageFor(chainsv1alpha2.ChainSonic, client)
}

func (a *sonicAdapter) ConfigTemplate(_ chainsv1alpha2.ChainInstanceSpec) (string, string, error) {
	return "", "", nil
}

func (a *sonicAdapter) HealthCheck(ctx context.Context, rpcURL string) (SyncStatus, error) {
	return evmHealthCheck(ctx, rpcURL)
}

func (a *sonicAdapter) ContainerPorts(_ chainsv1alpha2.ChainInstanceSpec) []corev1.ContainerPort {
	return []corev1.ContainerPort{
		{Name: "rpc", ContainerPort: 18545, Protocol: corev1.ProtocolTCP},
		{Name: "ws", ContainerPort: 18546, Protocol: corev1.ProtocolTCP},
		{Name: "p2p-tcp", ContainerPort: 5050, Protocol: corev1.ProtocolTCP},
		{Name: "p2p-udp", ContainerPort: 5050, Protocol: corev1.ProtocolUDP},
		{Name: "metrics", ContainerPort: 6060, Protocol: corev1.ProtocolTCP},
	}
}

func (a *sonicAdapter) ContainerArgs(_ chainsv1alpha2.ChainInstanceSpec) []string {
	return []string{
		"--datadir", sonicDataDir, "--cache", "12000",
		"--http", "--http.addr", "0.0.0.0", "--http.port", "18545",
		"--http.api", "eth,net,web3,sonic", "--http.vhosts", "*", "--http.corsdomain", "*",
		"--ws", "--ws.addr", "0.0.0.0", "--ws.port", "18546", "--ws.api", "eth,net,web3,sonic", "--ws.origins", "*",
		"--metrics", "--metrics.addr", "0.0.0.0", "--metrics.port", "6060",
	}
}

// sonicPrimeScript downloads the genesis file and imports it. The resolved
// URL is kept, so that a restarted download resumes the same file; if that
// file is gone upstream, the next try takes the latest one. The import cannot
// resume and starts over. A datadir without the import marker is not ours: it
// was restored or synced some other way, and is left alone.
const sonicPrimeScript = `set -euo pipefail
d=` + sonicDataDir + `
g=/data/sonic-genesis
if [ -f "$d.primed" ]; then exit 0; fi
if [ -d "$d" ] && [ ! -f "$g.importing" ]; then
  echo "$d exists, nothing to import"
  exit 0
fi
if [ ! -s "$g.url" ]; then
  curl -fsSIL -o /dev/null -w '%{url_effective}' "$GENESIS_URL" > "$g.url.tmp"
  mv "$g.url.tmp" "$g.url"
fi
url=$(cat "$g.url")
f=$g-$(basename "$url")
if [ ! -f "$g.ok" ]; then
  if ! want=$(curl -fsSL --retry 5 "$url.md5" | cut -d' ' -f1); then
    echo "no checksum for $url" >&2
    rm -f "$g.url"
    exit 1
  fi
  find /data -maxdepth 1 -name 'sonic-genesis-*' ! -path "$f" -delete
  echo "downloading $url"
  curl -fsSL --retry 20 --retry-all-errors -C - -o "$f" "$url"
  if ! echo "$want  $f" | md5sum -c -; then
    rm -f "$f" "$g.url"
    exit 1
  fi
  touch "$g.ok"
fi
touch "$g.importing"
rm -rf "$d"
sonictool --datadir "$d" --cache "$CACHE_MB" genesis "$f"
touch "$d.primed"
rm -f "$f" "$g.url" "$g.ok" "$g.importing"
`

// InitContainers primes the datadir from the pruned genesis, or from the
// archive one (190 GB) for nodeType archive.
func (a *sonicAdapter) InitContainers(spec chainsv1alpha2.ChainInstanceSpec) []corev1.Container {
	url := "https://genesis.soniclabs.com/latest-sonic-pruned.g"
	if spec.NodeType == chainsv1alpha2.NodeTypeArchive {
		url = "https://genesis.soniclabs.com/latest-sonic-archive.g"
	}
	return []corev1.Container{{
		Name:    "sonic-genesis",
		Image:   imageFromSpec(a, spec),
		Command: []string{"bash", "-c", sonicPrimeScript},
		Env: []corev1.EnvVar{
			{Name: "GENESIS_URL", Value: url},
			{Name: "CACHE_MB", Value: "6000"},
			{Name: "GOMEMLIMIT", Value: "12GiB"},
		},
		VolumeMounts: []corev1.VolumeMount{{Name: "data", MountPath: "/data"}},
	}}
}

// imageFromSpec is the image of the main container, spec.image included.
func imageFromSpec(a ChainAdapter, spec chainsv1alpha2.ChainInstanceSpec) string {
	if spec.Image != nil && spec.Image.Repository != "" {
		return spec.Image.Repository + ":" + spec.Image.Tag
	}
	return a.DefaultImage(spec.Client)
}

func (a *sonicAdapter) DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		CPURequest:    resource.MustParse("4"),
		MemoryRequest: resource.MustParse("32Gi"),
		Storage:       resource.MustParse("1Ti"),
	}
}
