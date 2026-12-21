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

// wemixAdapter runs WEMIX3.0 mainnet on our own image: see images/wemix.
// Genesis and bootnodes are built into gwemix. The node syncs from genesis.
type wemixAdapter struct {
	protocolAdapter
}

func init() {
	Register(chainsv1alpha2.ChainWemix, &wemixAdapter{
		protocolAdapter: protocolAdapter{livenessPort: 8588},
	})
}

func (a *wemixAdapter) DefaultImage(client string) string {
	return DefaultImageFor(chainsv1alpha2.ChainWemix, client)
}

func (a *wemixAdapter) ConfigTemplate(_ chainsv1alpha2.ChainInstanceSpec) (string, string, error) {
	return "", "", nil
}

func (a *wemixAdapter) HealthCheck(ctx context.Context, rpcURL string) (SyncStatus, error) {
	return evmHealthCheck(ctx, rpcURL)
}

func (a *wemixAdapter) ContainerPorts(_ chainsv1alpha2.ChainInstanceSpec) []corev1.ContainerPort {
	return []corev1.ContainerPort{
		{Name: "rpc", ContainerPort: 8588, Protocol: corev1.ProtocolTCP},
		{Name: "ws", ContainerPort: 8598, Protocol: corev1.ProtocolTCP},
		{Name: "p2p-tcp", ContainerPort: 8589, Protocol: corev1.ProtocolTCP},
		{Name: "p2p-udp", ContainerPort: 8589, Protocol: corev1.ProtocolUDP},
		{Name: "metrics", ContainerPort: 6060, Protocol: corev1.ProtocolTCP},
	}
}

// ContainerCommand creates the database in a separate offline run. On the
// run that writes the genesis block gwemix keeps a chain config without any
// fork blocks, and every peer is dropped with "fork ID rejected".
func (a *wemixAdapter) ContainerCommand(_ chainsv1alpha2.ChainInstanceSpec) []string {
	return []string{"sh", "-c", `set -e
if [ ! -f /data/.genesis-written ]; then
  gwemix --datadir /data --nodiscover --maxpeers 0 --exec eth.blockNumber console
  touch /data/.genesis-written
fi
exec gwemix "$@"`, "--"}
}

func (a *wemixAdapter) ContainerArgs(spec chainsv1alpha2.ChainInstanceSpec) []string {
	args := []string{
		"--datadir", "/data", "--syncmode", "full",
		"--http", "--http.addr", "0.0.0.0", "--http.port", "8588",
		"--http.api", "eth,net,web3,txpool", "--http.vhosts", "*", "--http.corsdomain", "*",
		"--ws", "--ws.addr", "0.0.0.0", "--ws.port", "8598", "--ws.api", "eth,net,web3,txpool", "--ws.origins", "*",
		"--metrics", "--metrics.addr", "0.0.0.0", "--metrics.port", "6060",
	}
	if spec.NodeType == chainsv1alpha2.NodeTypeArchive {
		args = append(args, "--gcmode", "archive")
	}
	return args
}

func (a *wemixAdapter) DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		CPURequest:    resource.MustParse("4"),
		MemoryRequest: resource.MustParse("16Gi"),
		Storage:       resource.MustParse("2Ti"),
	}
}
