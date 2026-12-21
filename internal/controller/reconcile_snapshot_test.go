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
package controller

import (
	"testing"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
	"github.com/tazhate/chainplane/internal/adapters"
)

func TestSnapshotInitContainers(t *testing.T) {
	const upstream = "upstream-snapshot"
	tests := []struct {
		name  string
		chain chainsv1alpha2.Chain
		minio string
		snap  *chainsv1alpha2.SnapshotSpec
		want  string // "" none, upstream, or "minio" for any other container
	}{
		{"operator snapshot by default", chainsv1alpha2.ChainMantle, "", nil, upstream},
		{"operator snapshot wins over a bare MinIO", chainsv1alpha2.ChainMantle, "http://minio", nil, upstream},
		{"own copy in MinIO", chainsv1alpha2.ChainMantle, "http://minio", &chainsv1alpha2.SnapshotSpec{Key: "k"}, "minio"},
		{"disabled", chainsv1alpha2.ChainMantle, "http://minio", &chainsv1alpha2.SnapshotSpec{Disabled: true}, ""},
		{"no source, no MinIO", chainsv1alpha2.ChainBitcoin, "", nil, ""},
		{"no source, MinIO", chainsv1alpha2.ChainBitcoin, "http://minio", nil, "minio"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MINIO_ENDPOINT", tt.minio)
			adapter, ok := adapters.Get(tt.chain)
			if !ok {
				t.Fatalf("no adapter for %s", tt.chain)
			}
			node := &chainsv1alpha2.ChainInstance{Spec: chainsv1alpha2.ChainInstanceSpec{Chain: tt.chain, Snapshot: tt.snap}}
			got := ""
			if cs := snapshotInitContainers(node, adapter); len(cs) > 0 {
				got = "minio"
				if cs[0].Name == upstream {
					got = upstream
				}
			}
			if got != tt.want {
				t.Errorf("init container = %q, want %q", got, tt.want)
			}
		})
	}
}
