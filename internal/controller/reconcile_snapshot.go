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
/*
Copyright 2026.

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
	"os"

	corev1 "k8s.io/api/core/v1"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
	"github.com/tazhate/chainplane/internal/adapters"
	"github.com/tazhate/chainplane/internal/snapshot"
)

const (
	// defaultSnapshotType is used when the user does not specify a snapshot
	// variant in the CR.
	defaultSnapshotType = "full"
)

// snapshotInitContainers returns the snapshot restore init container(s) for
// the node pod:
//   - none when spec.snapshot.disabled is true;
//   - the chain operator's published snapshot when the adapter names one,
//     unless spec.snapshot.bucket or key points at an own copy in MinIO;
//   - otherwise the MinIO restore, if MINIO_ENDPOINT is set on the
//     controller pod.
func snapshotInitContainers(node *chainsv1alpha2.ChainInstance, adapter adapters.ChainAdapter) []corev1.Container {
	snap := node.Spec.Snapshot
	if snap != nil && snap.Disabled {
		return nil
	}
	endpoint := os.Getenv("MINIO_ENDPOINT")
	ownCopy := endpoint != "" && snap != nil && (snap.Bucket != "" || snap.Key != "")
	if sp, ok := adapter.(adapters.SnapshotSourceProvider); ok && !ownCopy {
		if src := sp.SnapshotSource(); src != nil {
			return []corev1.Container{snapshot.BuildUpstreamContainer(*src)}
		}
	}
	if endpoint == "" {
		return nil
	}

	cfg := snapshot.Config{
		Endpoint: endpoint,
	}
	if node.Spec.Snapshot != nil {
		cfg.Bucket = node.Spec.Snapshot.Bucket
		cfg.Key = node.Spec.Snapshot.Key
		cfg.SnapshotType = string(node.Spec.Snapshot.Type)
	}
	if cfg.SnapshotType == "" {
		cfg.SnapshotType = defaultSnapshotType
	}

	return []corev1.Container{
		snapshot.BuildInitContainer(node.Spec.Chain, cfg),
	}
}
