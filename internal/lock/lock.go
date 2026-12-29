package lock

import (
	"context"
	"fmt"
	"hash/fnv"

	configv1alpha1 "github.com/padok-team/burrito/api/v1alpha1"
	coordination "k8s.io/api/coordination/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const lockPrefix string = "burrito-layer-lock"

func hash(s string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(s))
	return h.Sum32()
}

func getLeaseName(layer *configv1alpha1.TerraformLayer) string {
	return fmt.Sprintf("%s-%d", lockPrefix, hash(layer.Spec.Repository.Name+layer.Spec.Repository.Namespace+layer.Spec.Path+layer.Spec.Branch))
}

func getLeaseLock(layer *configv1alpha1.TerraformLayer, run *configv1alpha1.TerraformRun) *coordination.Lease {
	identity := "burrito-controller"
	name := getLeaseName(layer)
	lease := &coordination.Lease{
		Spec: coordination.LeaseSpec{
			HolderIdentity: &identity,
		},
	}
	lease.SetName(name)
	lease.SetNamespace(layer.Namespace)
	lease.SetOwnerReferences([]metav1.OwnerReference{
		{
			APIVersion: run.GetAPIVersion(),
			Kind:       run.GetKind(),
			Name:       run.Name,
			UID:        run.UID,
		},
	})
	return lease
}

func IsLayerLocked(ctx context.Context, c client.Client, layer *configv1alpha1.TerraformLayer) (bool, error) {
	err := c.Get(ctx, types.NamespacedName{
		Name:      getLeaseName(layer),
		Namespace: layer.Namespace,
	}, &coordination.Lease{})
	if errors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func CreateLock(ctx context.Context, c client.Client, layer *configv1alpha1.TerraformLayer, run *configv1alpha1.TerraformRun) error {
	leaseLock := getLeaseLock(layer, run)
	err := c.Create(ctx, leaseLock)
	// A run saved as Initial may already hold the lock, if it is waiting for a free runner slot.
	// With no saved state, the lock may come from a reconciliation whose status is not visible yet.
	if errors.IsAlreadyExists(err) && run.Status.State == "Initial" {
		return checkLockOwner(ctx, c, leaseLock, run, err)
	}
	return err
}

// checkLockOwner returns nil if run owns the existing lock, and alreadyExists otherwise.
func checkLockOwner(ctx context.Context, c client.Client, leaseLock *coordination.Lease, run *configv1alpha1.TerraformRun, alreadyExists error) error {
	current := &coordination.Lease{}
	if err := c.Get(ctx, client.ObjectKeyFromObject(leaseLock), current); err != nil {
		return err
	}
	for _, owner := range current.GetOwnerReferences() {
		if owner.UID == run.UID {
			return nil
		}
	}
	return alreadyExists
}

func DeleteLock(ctx context.Context, c client.Client, layer *configv1alpha1.TerraformLayer, run *configv1alpha1.TerraformRun) error {
	leaseLock := getLeaseLock(layer, run)
	return c.Delete(ctx, leaseLock)
}
