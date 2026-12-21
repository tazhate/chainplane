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
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
	"github.com/tazhate/chainplane/internal/adapters"
)

func auroraContainers(t *testing.T) (inits, sidecars []corev1.Container) {
	t.Helper()
	a := adapters.MustGet(chainsv1alpha2.ChainAurora)
	spec := chainsv1alpha2.ChainInstanceSpec{}
	return a.(adapters.InitContainerProvider).InitContainers(spec), a.(adapters.SidecarProvider).Sidecars(spec)
}

func TestAuroraInitOrder(t *testing.T) {
	inits, _ := auroraContainers(t)
	var names []string
	for _, c := range inits {
		names = append(names, c.Name)
	}
	// aurora-config edits the config.json that near-init downloads.
	if want := []string{"near-init", "aurora-config", "aurora-snapshots"}; !slices.Equal(names, want) {
		t.Errorf("init containers = %v, want %v", names, want)
	}
}

// TestAuroraNearcoreVersion: the refiner embeds nearcore, and near-init must
// write the config with the same version.
func TestAuroraNearcoreVersion(t *testing.T) {
	inits, sidecars := auroraContainers(t)
	_, initVersion, _ := strings.Cut(inits[0].Image, ":")
	refiner := sidecars[0].Image
	if embedded := refiner[strings.LastIndex(refiner, "-")+1:]; embedded != initVersion {
		t.Errorf("near-init runs nearcore %s, refiner %s embeds %s", initVersion, refiner, embedded)
	}
}

// TestAuroraSharedPaths: the relayer reads what the refiner writes.
func TestAuroraSharedPaths(t *testing.T) {
	inits, sidecars := auroraContainers(t)
	_, relayer, err := adapters.MustGet(chainsv1alpha2.ChainAurora).ConfigTemplate(chainsv1alpha2.ChainInstanceSpec{})
	if err != nil {
		t.Fatal(err)
	}
	refiner := inits[1].Command[2]
	for _, path := range []string{"/data/sockets/refiner.sock", "/data/refiner"} {
		if !strings.Contains(relayer, path) || !strings.Contains(refiner, path) {
			t.Errorf("%s is not in both the relayer and the refiner config", path)
		}
	}
	for _, c := range slices.Concat(inits, sidecars) {
		if !slices.ContainsFunc(c.VolumeMounts, func(m corev1.VolumeMount) bool { return m.Name == "data" && m.MountPath == "/data" }) {
			t.Errorf("%s does not mount the data volume", c.Name)
		}
	}
}
