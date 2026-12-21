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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
)

// TestLineaGenesisPinned checks the embedded genesis against the pinned
// sha256 and the Linea chain ID.
func TestLineaGenesisPinned(t *testing.T) {
	sum := sha256.Sum256([]byte(lineaGenesis))
	if got := hex.EncodeToString(sum[:]); got != "d6e87e994c082fdced1bb8f6cab0dfbb6146983252cc91f0f2b12ea18134ea5a" {
		t.Errorf("linea_genesis.json sha256 = %s", got)
	}
	var g struct {
		Config struct {
			ChainID int `json:"chainId"`
		} `json:"config"`
	}
	if err := json.Unmarshal([]byte(lineaGenesis), &g); err != nil {
		t.Fatal(err)
	}
	if g.Config.ChainID != 59144 {
		t.Errorf("chainId = %d, want 59144", g.Config.ChainID)
	}
}

// TestLineaGethAndMaru checks the wiring between geth and the Maru sidecar:
// both use the same engine API port and the secret at the volume root, and
// the default images resolve for geth and Maru.
func TestLineaGethAndMaru(t *testing.T) {
	a := &lineaAdapter{}
	spec := chainsv1alpha2.ChainInstanceSpec{Chain: chainsv1alpha2.ChainLinea, Network: chainsv1alpha2.NetworkMainnet}

	file, content, err := a.ConfigTemplate(spec)
	if err != nil || file != "genesis.json" || content != lineaGenesis {
		t.Errorf("ConfigTemplate = %q, %d bytes, %v", file, len(content), err)
	}
	args := a.ContainerArgs(spec)
	for _, pair := range [][2]string{
		{"--override.genesis", lineaGenesisPath},
		{"--authrpc.port", "8550"},
		{"--authrpc.jwtsecret", lineaJWTPath},
		{"--authrpc.addr", "127.0.0.1"},
	} {
		i := slices.Index(args, pair[0])
		if i < 0 || i+1 >= len(args) || args[i+1] != pair[1] {
			t.Errorf("geth args lack %s %s: %q", pair[0], pair[1], args)
		}
	}
	if cmd := a.ContainerCommand(spec); len(cmd) < 3 || !strings.Contains(cmd[2], "chmod 0644") {
		t.Errorf("geth command does not write a readable engine secret: %q", cmd)
	}

	sidecars := a.Sidecars(spec)
	if len(sidecars) != 1 || sidecars[0].Name != "maru" {
		t.Fatalf("sidecars = %+v, want maru", sidecars)
	}
	script := sidecars[0].Command[2]
	for _, want := range []string{
		"until [ -s " + lineaJWTPath + " ]",
		`endpoint = "http://127.0.0.1:8550", jwt-secret-path = "` + lineaJWTPath + `"`,
		"--network linea-mainnet",
		"-Dlog4j2.configurationFile=",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("maru script lacks %q", want)
		}
	}

	if img := a.DefaultImage(""); !strings.HasPrefix(img, "ethereum/client-go:") {
		t.Errorf("DefaultImage = %q, want geth", img)
	}
	if img := a.DefaultImage("maru"); img != a.DefaultImage("") {
		t.Errorf("DefaultImage(maru) = %q, want the geth fallback", img)
	}
	maru := DefaultImageFor(chainsv1alpha2.ChainLinea, lineaMaruClient)
	tag := maru[strings.LastIndex(maru, ":")+1:]
	if !regexp.MustCompile(a.ClientVersionPolicies()[lineaMaruClient].TagPattern).MatchString(tag) {
		t.Errorf("maru tag %q does not match its version policy", tag)
	}
}
