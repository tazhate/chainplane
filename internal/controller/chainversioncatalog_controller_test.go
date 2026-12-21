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

package controller

import (
	"context"
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
)

// TestCatalogSkipsFrozenChain checks that a catalog for a chain with frozen
// images (lisk, a shut-down network) reports VersionTrackingDisabled and does
// not requeue, instead of polling a registry with an empty repository.
func TestCatalogSkipsFrozenChain(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := chainsv1alpha2.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	catalog := &chainsv1alpha2.ChainVersionCatalog{
		ObjectMeta: metav1.ObjectMeta{Name: "lisk", Namespace: "default"},
		Spec:       chainsv1alpha2.ChainVersionCatalogSpec{Chain: chainsv1alpha2.ChainLisk},
	}
	cl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(catalog).
		WithStatusSubresource(catalog).
		Build()
	r := &ChainVersionCatalogReconciler{Client: cl, Scheme: scheme}

	key := types.NamespacedName{Name: "lisk", Namespace: "default"}
	res, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: key})
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if res.RequeueAfter != 0 {
		t.Errorf("RequeueAfter = %s, want 0", res.RequeueAfter)
	}

	got := &chainsv1alpha2.ChainVersionCatalog{}
	if err := cl.Get(context.Background(), key, got); err != nil {
		t.Fatal(err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, chainsv1alpha2.ConditionRegistryReachable)
	if cond == nil || cond.Reason != "VersionTrackingDisabled" {
		t.Errorf("condition = %+v, want reason VersionTrackingDisabled", cond)
	}
	if got.Status.CheckedAt != nil {
		t.Errorf("CheckedAt = %v, want nil: no registry was polled", got.Status.CheckedAt)
	}
}
