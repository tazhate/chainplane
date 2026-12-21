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
package snapshot

import (
	_ "embed"
	"os"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
)

// upstreamRestorePy restores a chain operator's published snapshot. It runs
// in the snapshot-restore image.
//
//go:embed upstream_restore.py
var upstreamRestorePy string

// GCSCredentialsKey is the key of the service account JSON in the Secret
// named by SNAPSHOT_GCS_CREDENTIALS_SECRET.
const GCSCredentialsKey = "credentials.json"

// Source describes a snapshot published by the chain's operator. Exactly one
// of GCSBucket, ManifestURL and URL is set.
type Source struct {
	// GCSBucket and GCSObject locate an archive in a requester-pays bucket.
	// The billing project and credentials come from the operator environment
	// (Helm values snapshot.gcs).
	GCSBucket string
	GCSObject string

	// ManifestURL is a JSON document with "url" and "sha256" of the archive.
	ManifestURL string

	// URL is the archive itself. "{version}" is replaced by the content of
	// VersionURL, and SHA256Suffix appended to URL yields its checksum file.
	URL          string
	VersionURL   string
	SHA256Suffix string

	// StripComponents drops leading path components, as in tar.
	StripComponents int
	// Exclude lists top-level entries (after stripping) that are not needed.
	Exclude []string
	// TargetDir is the datadir the archive is extracted into. The restore is
	// skipped once TargetDir/db exists.
	TargetDir string
}

// BuildUpstreamContainer returns the init container that restores src.
func BuildUpstreamContainer(src Source) corev1.Container {
	env := []corev1.EnvVar{
		{Name: "TARGET_DIR", Value: src.TargetDir},
		{Name: "STRIP_COMPONENTS", Value: strconv.Itoa(src.StripComponents)},
		{Name: "EXCLUDE", Value: strings.Join(src.Exclude, ",")},
	}
	switch {
	case src.GCSBucket != "":
		env = append(env,
			corev1.EnvVar{Name: "GCS_BUCKET", Value: src.GCSBucket},
			corev1.EnvVar{Name: "GCS_OBJECT", Value: src.GCSObject},
			corev1.EnvVar{Name: "GCS_BILLING_PROJECT", Value: os.Getenv("SNAPSHOT_GCS_BILLING_PROJECT")},
		)
		if secret := os.Getenv("SNAPSHOT_GCS_CREDENTIALS_SECRET"); secret != "" {
			env = append(env, corev1.EnvVar{
				Name: "GCS_CREDENTIALS_JSON",
				ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: secret},
					Key:                  GCSCredentialsKey,
				}},
			})
		}
	case src.ManifestURL != "":
		env = append(env, corev1.EnvVar{Name: "MANIFEST_URL", Value: src.ManifestURL})
	default:
		env = append(env,
			corev1.EnvVar{Name: "SNAPSHOT_URL", Value: src.URL},
			corev1.EnvVar{Name: "VERSION_URL", Value: src.VersionURL},
			corev1.EnvVar{Name: "SHA256_SUFFIX", Value: src.SHA256Suffix},
		)
	}
	return corev1.Container{
		Name:            "upstream-snapshot",
		Image:           restoreImage(),
		ImagePullPolicy: corev1.PullIfNotPresent,
		Command:         []string{"python3", "-c", upstreamRestorePy},
		Env:             env,
		VolumeMounts:    []corev1.VolumeMount{{Name: "data", MountPath: "/data"}},
		Resources: corev1.ResourceRequirements{
			Requests: corev1.ResourceList{
				corev1.ResourceCPU:    mustParseQuantity("500m"),
				corev1.ResourceMemory: mustParseQuantity("512Mi"),
			},
			Limits: corev1.ResourceList{
				corev1.ResourceCPU:    mustParseQuantity("2"),
				corev1.ResourceMemory: mustParseQuantity("4Gi"),
			},
		},
	}
}
