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
package adapters_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
	"github.com/tazhate/chainplane/internal/adapters"
)

// ownImageChains run on images built from images/<chain>.
var ownImageChains = []chainsv1alpha2.Chain{
	chainsv1alpha2.ChainBitTorrent,
	chainsv1alpha2.ChainCronos,
	chainsv1alpha2.ChainHyperliquid,
	chainsv1alpha2.ChainSonic,
	chainsv1alpha2.ChainWemix,
}

func TestOwnImages(t *testing.T) {
	for _, chain := range ownImageChains {
		t.Run(string(chain), func(t *testing.T) {
			image := adapters.MustGet(chain).DefaultImage("")
			if want := "ghcr.io/tazhate/chainplane/" + string(chain) + ":"; !strings.HasPrefix(image, want) {
				t.Errorf("default image = %q, want prefix %q", image, want)
			}
		})
	}
}

// TestOwnImageHelpersFollowSpecImage checks that sidecars and init containers
// run spec.image, not the default, when one is set.
func TestOwnImageHelpersFollowSpecImage(t *testing.T) {
	tests := []struct {
		chain     chainsv1alpha2.Chain
		container string
	}{
		{chainsv1alpha2.ChainBitTorrent, "delivery"},
		{chainsv1alpha2.ChainHyperliquid, "pruner"},
		{chainsv1alpha2.ChainSonic, "sonic-genesis"},
	}
	for _, tt := range tests {
		t.Run(string(tt.chain), func(t *testing.T) {
			a := adapters.MustGet(tt.chain)
			helper := func(spec chainsv1alpha2.ChainInstanceSpec) corev1.Container {
				var all []corev1.Container
				if p, ok := a.(adapters.SidecarProvider); ok {
					all = append(all, p.Sidecars(spec)...)
				}
				if p, ok := a.(adapters.InitContainerProvider); ok {
					all = append(all, p.InitContainers(spec)...)
				}
				i := slices.IndexFunc(all, func(c corev1.Container) bool { return c.Name == tt.container })
				if i < 0 {
					t.Fatalf("no container %q", tt.container)
				}
				return all[i]
			}
			if got, want := helper(chainsv1alpha2.ChainInstanceSpec{}).Image, a.DefaultImage(""); got != want {
				t.Errorf("image = %q, want the default %q", got, want)
			}
			spec := chainsv1alpha2.ChainInstanceSpec{Image: &chainsv1alpha2.ImageSpec{Repository: "example.com/node", Tag: "v9"}}
			if got, want := helper(spec).Image, "example.com/node:v9"; got != want {
				t.Errorf("image with spec.image = %q, want %q", got, want)
			}
		})
	}
}

func TestOwnImageArchiveMode(t *testing.T) {
	archive := chainsv1alpha2.ChainInstanceSpec{NodeType: chainsv1alpha2.NodeTypeArchive}
	for _, chain := range []chainsv1alpha2.Chain{chainsv1alpha2.ChainBitTorrent, chainsv1alpha2.ChainWemix} {
		p := adapters.MustGet(chain).(adapters.ContainerArgsProvider)
		if args := p.ContainerArgs(archive); !slices.Contains(args, "--gcmode") {
			t.Errorf("%s: archive args lack --gcmode: %v", chain, args)
		}
		if args := p.ContainerArgs(chainsv1alpha2.ChainInstanceSpec{}); slices.Contains(args, "--gcmode") {
			t.Errorf("%s: rpc args set --gcmode: %v", chain, args)
		}
	}

	sonic := adapters.MustGet(chainsv1alpha2.ChainSonic).(adapters.InitContainerProvider)
	for spec, want := range map[chainsv1alpha2.NodeType]string{
		chainsv1alpha2.NodeTypeRPC:     "latest-sonic-pruned.g",
		chainsv1alpha2.NodeTypeArchive: "latest-sonic-archive.g",
	} {
		env := sonic.InitContainers(chainsv1alpha2.ChainInstanceSpec{NodeType: spec})[0].Env
		if !slices.ContainsFunc(env, func(e corev1.EnvVar) bool {
			return e.Name == "GENESIS_URL" && strings.HasSuffix(e.Value, "/"+want)
		}) {
			t.Errorf("%s: genesis env = %v, want %s", spec, env, want)
		}
	}
}

// TestCronosTrustDepth: Cronos peers snapshot every 50000 blocks, so the trust
// height has to be further back than that.
func TestCronosTrustDepth(t *testing.T) {
	p := adapters.MustGet(chainsv1alpha2.ChainCronos).(adapters.ContainerCommandProvider)
	script := strings.Join(p.ContainerCommand(chainsv1alpha2.ChainInstanceSpec{}), " ")
	if !strings.Contains(script, "TRUST=$((TIP - 110000))") {
		t.Error("trust height is not 110000 blocks below the tip")
	}
}

func TestHyperliquidHealthCheck(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		time    time.Time
		syncing bool
		wantErr bool
	}{
		{name: "at the tip", status: http.StatusOK, time: time.Now()},
		{name: "behind", status: http.StatusOK, time: time.Now().Add(-time.Hour), syncing: true},
		{name: "no state yet", status: http.StatusOK, syncing: true},
		{name: "server error", status: http.StatusInternalServerError, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/info" {
					t.Errorf("request = %s %s, want POST /info", r.Method, r.URL.Path)
				}
				var ms int64
				if !tt.time.IsZero() {
					ms = tt.time.UnixMilli()
				}
				w.WriteHeader(tt.status)
				_ = json.NewEncoder(w).Encode(map[string]int64{"time": ms})
			}))
			defer srv.Close()

			got, err := adapters.MustGet(chainsv1alpha2.ChainHyperliquid).HealthCheck(t.Context(), srv.URL)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && got.IsSyncing != tt.syncing {
				t.Errorf("IsSyncing = %v, want %v", got.IsSyncing, tt.syncing)
			}
		})
	}
}
