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
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
)

// readmeRowRe matches a README table row whose first cell is a backticked
// name, as in "| `ethereum` | nethermind | `nethermind/nethermind:2.3.0` |".
var readmeRowRe = regexp.MustCompile("^\\| `([a-z0-9-]+)` \\|")

// imageRefRe matches a backticked image reference with a tag.
var imageRefRe = regexp.MustCompile("`([a-z0-9][a-z0-9./_-]*/[a-z0-9./_-]+:[A-Za-z0-9._+-]+)`")

// syncReadme points every README table row of a chain at its current default
// image. A row belongs to a chain when its first cell is the chain name; its
// client is the second cell when that names one of the chain's clients, else
// the chain default. The first backticked image reference in the row is
// replaced. It returns the new text, the rows it changed and the rows it
// cannot fix: a row without an image for a chain that has a default, or a
// row with an image for a chain that has none.
func syncReadme(
	text string, images map[chainsv1alpha2.Chain]map[string]string,
) (out string, changes, problems []string) {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		m := readmeRowRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		chain := chainsv1alpha2.Chain(m[1])
		clients, ok := images[chain]
		if !ok {
			continue
		}
		client := ""
		if cells := strings.Split(line, "|"); len(cells) > 3 {
			if c := strings.TrimSpace(cells[2]); c != "" {
				if _, ok := clients[c]; ok {
					client = c
				}
			}
		}
		want := clients[client]
		name := string(chain)
		if client != "" {
			name += "/" + client
		}

		loc := imageRefRe.FindStringSubmatchIndex(line)
		if loc == nil {
			if want != "" {
				problems = append(problems, fmt.Sprintf(
					"README line %d: %s has default %s but the row names no image", i+1, name, want))
			}
			continue
		}
		have := line[loc[2]:loc[3]]
		switch {
		case want == "":
			problems = append(problems, fmt.Sprintf(
				"README line %d: %s has no default image but the row names %s", i+1, name, have))
		case have != want:
			changes = append(changes, fmt.Sprintf("%s: %s -> %s", name, have, want))
			lines[i] = line[:loc[2]] + want + line[loc[3]:]
		}
	}
	return strings.Join(lines, "\n"), changes, problems
}

// updateReadme rewrites README.md at the repository root from the images in
// versions_gen.go.
func updateReadme() error {
	genPath, err := versionsGenPath()
	if err != nil {
		return err
	}
	images, err := parseVersionsGen(genPath)
	if err != nil {
		return fmt.Errorf("parsing versions_gen.go: %w", err)
	}
	readme := filepath.Join(filepath.Dir(genPath), "..", "..", "README.md")
	data, err := os.ReadFile(readme)
	if err != nil {
		return err
	}
	out, changes, problems := syncReadme(string(data), images)
	for _, p := range problems {
		fmt.Fprintln(os.Stderr, "README: "+p)
	}
	if len(changes) == 0 {
		return nil
	}
	if err := os.WriteFile(readme, []byte(out), 0o644); err != nil {
		return err
	}
	fmt.Printf("\nUpdated %d image(s) in README.md\n", len(changes))
	for _, c := range changes {
		fmt.Println("  " + c)
	}
	return nil
}
