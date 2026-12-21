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

// --------------------------------------------------------------------------
// Type
// --------------------------------------------------------------------------

// superseedAdapter runs Superseed on op-reth with an op-node sidecar; flags,
// ports and the sidecar come from opRethProtocolAdapter.
type superseedAdapter struct {
	opRethProtocolAdapter
}

// --------------------------------------------------------------------------
// Registration
// --------------------------------------------------------------------------

func init() {
	// Superseed was shut down and removed from the superchain registry on
	// 2026-11-17 (superchain-registry #1416); op-reth dropped it after v2.9,
	// so the images stay on op-reth v2.5.0 and op-node v1.19.8.
	base := newOpRethProtocolAdapter(
		chainsv1alpha2.ChainSuperseed, "sseed", "sseed-mainnet", "https://mainnet.superseed.xyz",
	)
	base.sunset = true
	Register(chainsv1alpha2.ChainSuperseed, &superseedAdapter{opRethProtocolAdapter: base})
}

// --------------------------------------------------------------------------
// Interface methods
// --------------------------------------------------------------------------

func (a *superseedAdapter) DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		CPURequest:    resource.MustParse("2"),
		MemoryRequest: resource.MustParse("4Gi"),
		Storage:       resource.MustParse("100Gi"),
	}
}
