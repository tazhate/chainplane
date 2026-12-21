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
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHemiTBCStatus(t *testing.T) {
	const head = `# HELP tbc_block_height x
tbc_block_height{hash="00ab",timestamp="1510399784"} 800000
tbc_peers_connected 42
tbc_utxo_sync_height 200000
`
	tests := []struct {
		name, body   string
		wantOK       bool
		wantProgress float64
	}{
		{"syncing", head + "tbc_running 1\ntbc_synced 0\n", true, 25},
		{"synced, so a closed RPC is a failure", head + "tbc_running 1\ntbc_synced 1\n", false, 0},
		{"not running", head + "tbc_running 0\n", false, 0},
		{"no metrics", "", false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, tt.body)
			}))
			defer srv.Close()
			got, ok := hemiTBCStatus(t.Context(), srv.URL)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if ok && (!got.IsSyncing || !got.StallExempt || got.Peers != 42 || got.Progress != tt.wantProgress) {
				t.Errorf("status = %+v", got)
			}
		})
	}
}
