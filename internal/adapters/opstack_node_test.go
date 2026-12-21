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
	"encoding/json"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
)

func mustAdapter(t *testing.T, chain chainsv1alpha2.Chain) ChainAdapter {
	t.Helper()
	a, ok := Get(chain)
	if !ok {
		t.Fatalf("no adapter for %s", chain)
	}
	return a
}

func containerNames(cs []corev1.Container) []string {
	var names []string
	for _, c := range cs {
		names = append(names, c.Name)
	}
	return names
}

func TestOPStackRollupConfigs(t *testing.T) {
	// L2 chain IDs as published by each network.
	for file, want := range map[string]int64{
		"ronin-rollup.json": 2020, "zircuit-rollup.json": 48900, "doma-rollup.json": 97477,
		"katana-rollup.json": 747474, "boba-eth-rollup.json": 288, "mantle-rollup.json": 5000,
		"hemi-rollup.json": 43111,
	} {
		var cfg struct {
			L1 int64 `json:"l1_chain_id"`
			L2 int64 `json:"l2_chain_id"`
		}
		if err := json.Unmarshal([]byte(mustOPStackFile(file)), &cfg); err != nil {
			t.Errorf("%s: %v", file, err)
			continue
		}
		if cfg.L1 != 1 || cfg.L2 != want {
			t.Errorf("%s: L1 %d L2 %d, want 1 and %d", file, cfg.L1, cfg.L2, want)
		}
	}
}

func TestOPStackSnapshotSources(t *testing.T) {
	for chain, gcs := range map[chainsv1alpha2.Chain]bool{
		chainsv1alpha2.ChainRonin: true, chainsv1alpha2.ChainZircuit: true, chainsv1alpha2.ChainDoma: true,
		chainsv1alpha2.ChainKatana: false, chainsv1alpha2.ChainBobaEth: false, chainsv1alpha2.ChainMantle: false,
	} {
		p, ok := mustAdapter(t, chain).(SnapshotSourceProvider)
		if !ok || p.SnapshotSource() == nil {
			t.Errorf("%s: no snapshot source", chain)
			continue
		}
		src := p.SnapshotSource()
		if (src.GCSBucket != "") != gcs {
			t.Errorf("%s: GCS bucket %q, want requester-pays=%v", chain, src.GCSBucket, gcs)
		}
		if src.TargetDir != opRethDataDir {
			t.Errorf("%s: target %q", chain, src.TargetDir)
		}
	}
}

func TestOPStackNodeUsesOwnConfig(t *testing.T) {
	spec := chainsv1alpha2.ChainInstanceSpec{Chain: chainsv1alpha2.ChainRonin}
	a := mustAdapter(t, spec.Chain)
	args := a.(ContainerArgsProvider).ContainerArgs(spec)
	if i := slices.Index(args, "--chain"); i < 0 || args[i+1] != opStackGenesisPath {
		t.Errorf("--chain does not point at the downloaded genesis: %v", args)
	}
	sidecars := a.(SidecarProvider).Sidecars(spec)
	if got := containerNames(sidecars); !slices.Equal(got, []string{opNodeClient, eigenDAProxyClient}) {
		t.Fatalf("sidecars = %v", got)
	}
	node := sidecars[0].Args
	if slices.Contains(node, "--network") || !slices.Contains(node, "--rollup.config") {
		t.Errorf("op-node does not use the rollup file: %v", node)
	}
	if !slices.Contains(node, "--altda.enabled") {
		t.Errorf("op-node has no alt-DA flags: %v", node)
	}
}

func TestDomaCelestiaProxyNeedsNamespace(t *testing.T) {
	a := mustAdapter(t, chainsv1alpha2.ChainDoma).(SidecarProvider)
	if got := containerNames(a.Sidecars(chainsv1alpha2.ChainInstanceSpec{})); slices.Contains(got, celestiaProxyClient) {
		t.Errorf("proxy without a namespace: %v", got)
	}
	spec := chainsv1alpha2.ChainInstanceSpec{ExtraEnv: []corev1.EnvVar{
		{Name: "CELESTIA_RPC", Value: "http://celestia:26658"}, {Name: "CELESTIA_NAMESPACE", Value: "00ff"},
	}}
	sidecars := a.Sidecars(spec)
	i := slices.IndexFunc(sidecars, func(c corev1.Container) bool { return c.Name == celestiaProxyClient })
	if i < 0 {
		t.Fatalf("no proxy: %v", containerNames(sidecars))
	}
	if args := strings.Join(sidecars[i].Args, " "); strings.Contains(args, "auth-token") {
		t.Errorf("auth token flag without CELESTIA_AUTH_TOKEN: %s", args)
	}
}

func TestCeloSnapshotDownload(t *testing.T) {
	a := mustAdapter(t, chainsv1alpha2.ChainCelo).(InitContainerProvider)
	tests := []struct {
		name string
		spec chainsv1alpha2.ChainInstanceSpec
		want string
	}{
		{"rpc", chainsv1alpha2.ChainInstanceSpec{NodeType: chainsv1alpha2.NodeTypeRPC}, "--full"},
		{"archive", chainsv1alpha2.ChainInstanceSpec{NodeType: chainsv1alpha2.NodeTypeArchive}, "--archive"},
		{"disabled", chainsv1alpha2.ChainInstanceSpec{Snapshot: &chainsv1alpha2.SnapshotSpec{Disabled: true}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.spec.Image = &chainsv1alpha2.ImageSpec{Repository: "example.com/op-reth", Tag: "x"}
			cs := a.InitContainers(tt.spec)
			if tt.want == "" {
				if len(cs) != 0 {
					t.Errorf("init containers = %v", containerNames(cs))
				}
				return
			}
			if len(cs) != 1 || !strings.Contains(cs[0].Command[2], "--chain=celo "+tt.want) {
				t.Fatalf("init containers = %+v", cs)
			}
			if cs[0].Image != "example.com/op-reth:x" {
				t.Errorf("image %q ignores spec.image", cs[0].Image)
			}
		})
	}
}
