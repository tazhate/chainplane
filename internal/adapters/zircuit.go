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
	"k8s.io/apimachinery/pkg/api/resource"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
)

// zircuitAdapter runs Zircuit, an OP Stack L2 operated by Conduit since the
// migration at block 32,956,468. The genesis file has no pre-migration state,
// so the node starts from Conduit's snapshot, which needs snapshot.gcs in the
// Helm values.
type zircuitAdapter struct {
	opStackNode
}

func init() {
	node := newConduitNode(chainsv1alpha2.ChainZircuit, "zircuit-mainnet",
		"e67b2cb978922b6c78b9e2fb5097c1466891b28bdeec2b75771a7b9a6132caae", "zircuit-rollup.json",
		"16Uiu2HAmKiCKGNiBbHurYYZidW4PgKz4xp8fYEGnv7HMYQMmdA2U",
		"7d674ac536401198b6f33bf0b01a06b4777e39d6b71976e9ce9c73396638d995"+
			"3a62865e2722dbd0ccc4b5dba23b1d6949119c9e8c398d0b886938bab0335ea3")
	Register(chainsv1alpha2.ChainZircuit, &zircuitAdapter{opStackNode: node})
}

func (a *zircuitAdapter) DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		CPURequest:    resource.MustParse("4"),
		MemoryRequest: resource.MustParse("16Gi"),
		Storage:       resource.MustParse("500Gi"),
	}
}
