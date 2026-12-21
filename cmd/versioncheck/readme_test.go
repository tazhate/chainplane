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

package main

import (
	"os"
	"strings"
	"testing"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
	"github.com/tazhate/chainplane/internal/adapters"
)

func TestSyncReadme(t *testing.T) {
	images := map[chainsv1alpha2.Chain]map[string]string{
		"ethereum": {
			"":           "nethermind/nethermind:2.3.0",
			"nethermind": "nethermind/nethermind:2.3.0",
			"reth":       "ghcr.io/paradigmxyz/reth:v2.12.1",
		},
		"bitcoin": {"": "lncm/bitcoind:v29.0"},
		"swell":   {"": ""},
		"polygon": {"": "ghcr.io/0xpolygon/bor:v2.13.1"},
	}
	in := "| `ethereum` | nethermind | `nethermind/nethermind:1.36.1` | 8545 |\n" +
		"| `ethereum` | reth | `ghcr.io/paradigmxyz/reth:v1.3.10` | 8545 |\n" +
		"| `bitcoin` | `lncm/bitcoind:v28.0` | 8332 | 600+ GiB |\n" +
		"| `swell` | none, set `spec.image` | 8545 |\n" +
		"| `polygon` | none | 8545 |\n" +
		"| `client` | string | `geth` |\n" +
		"text `bitcoin` `lncm/bitcoind:v1.0`\n"
	want := "| `ethereum` | nethermind | `nethermind/nethermind:2.3.0` | 8545 |\n" +
		"| `ethereum` | reth | `ghcr.io/paradigmxyz/reth:v2.12.1` | 8545 |\n" +
		"| `bitcoin` | `lncm/bitcoind:v29.0` | 8332 | 600+ GiB |\n" +
		"| `swell` | none, set `spec.image` | 8545 |\n" +
		"| `polygon` | none | 8545 |\n" +
		"| `client` | string | `geth` |\n" +
		"text `bitcoin` `lncm/bitcoind:v1.0`\n"
	out, changes, problems := syncReadme(in, images)
	if out != want {
		t.Errorf("syncReadme:\n%s\nwant:\n%s", out, want)
	}
	if len(changes) != 3 {
		t.Errorf("changes = %q, want 3", changes)
	}
	if len(problems) != 1 || !strings.HasSuffix(problems[0], "names no image") {
		t.Errorf("problems = %q, want the polygon row without an image", problems)
	}
}

// TestReadmeImagesMatchDefaults keeps the README image tables in step with
// versions_gen.go. Run `go run ./cmd/versioncheck -update` (or fix the row
// by hand) when it fails.
func TestReadmeImagesMatchDefaults(t *testing.T) {
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, changes, problems := syncReadme(string(data), adapters.DefaultImages())
	for _, c := range changes {
		t.Errorf("README out of date: %s", c)
	}
	for _, p := range problems {
		t.Errorf("README: %s", p)
	}
}
