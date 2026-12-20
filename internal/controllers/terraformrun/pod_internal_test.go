package terraformrun

import (
	"testing"

	configv1alpha1 "github.com/padok-team/burrito/api/v1alpha1"
	"github.com/padok-team/burrito/internal/burrito/config"
	corev1 "k8s.io/api/core/v1"
)

func TestGetPodKeepsConfiguredImagePullPolicyWithoutOverride(t *testing.T) {
	cfg := config.TestConfig()
	cfg.Runner.Image.PullPolicy = string(corev1.PullAlways)
	reconciler := &Reconciler{Config: cfg}

	pod := reconciler.getPod(
		&configv1alpha1.TerraformRun{},
		&configv1alpha1.TerraformLayer{},
		&configv1alpha1.TerraformRepository{},
	)

	if got := pod.Spec.Containers[0].ImagePullPolicy; got != corev1.PullAlways {
		t.Fatalf("expected configured image pull policy %q to be kept, got %q", corev1.PullAlways, got)
	}
}
