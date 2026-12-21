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

// domaAdapter runs Doma, an OP Stack L2 operated by Conduit with Celestia for
// data availability. Its snapshot needs snapshot.gcs in the Helm values.
//
// The Celestia namespace is not published. With CELESTIA_RPC and
// CELESTIA_NAMESPACE (and CELESTIA_AUTH_TOKEN if the bridge node wants one) in
// spec.extraEnv the pod runs op-alt-da; without them op-node follows the tip
// over gossip and cannot derive safe blocks.
type domaAdapter struct {
	opStackNode
}

func init() {
	node := newConduitNode(chainsv1alpha2.ChainDoma, "doma-mainnet-qvzsfv8nv0",
		"eef446b8e6de4a77518f09597fe332993d7aaa82e02e8a9c6a84f7536b1596ee", "doma-rollup.json",
		"16Uiu2HAkvqtmZZc6mmhHCS6U4VVkpdQT8wfFEzDMYqkJBkyG71an",
		"621630799f058536d7100b2cd54fc54f44ba9cac1408cd695a7d51773d8e3610"+
			"c87568443acddffe81e8770c5ab76d1ac300012a6ff103f304be1c1341f94030")
	node.altDA = celestiaProxy
	node.extraPolicies = map[string]ChainVersionPolicy{celestiaProxyClient: {
		Registry: "ghcr.io", Repository: "celestiaorg/op-alt-da", TagPattern: `^\d+\.\d+\.\d+$`,
	}}
	Register(chainsv1alpha2.ChainDoma, &domaAdapter{opStackNode: node})
}

func (a *domaAdapter) DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		CPURequest:    resource.MustParse("2"),
		MemoryRequest: resource.MustParse("8Gi"),
		Storage:       resource.MustParse("500Gi"),
	}
}
