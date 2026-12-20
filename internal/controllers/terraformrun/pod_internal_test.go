package terraformrun

import (
	"testing"

	configv1alpha1 "github.com/padok-team/burrito/api/v1alpha1"
	"github.com/padok-team/burrito/internal/burrito/config"
	corev1 "k8s.io/api/core/v1"
)

func TestGetPodImagePullPolicy(t *testing.T) {
	cfg := config.TestConfig()
	cfg.Runner.Image.PullPolicy = string(corev1.PullAlways)
	reconciler := &Reconciler{Config: cfg}

	for _, tc := range []struct {
		name       string
		repository corev1.PullPolicy
		layer      corev1.PullPolicy
		want       corev1.PullPolicy
	}{
		{"configured default", "", "", corev1.PullAlways},
		{"repository override", corev1.PullIfNotPresent, "", corev1.PullIfNotPresent},
		{"layer override", corev1.PullIfNotPresent, corev1.PullNever, corev1.PullNever},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repository := &configv1alpha1.TerraformRepository{}
			repository.Spec.OverrideRunnerSpec.ImagePullPolicy = tc.repository
			layer := &configv1alpha1.TerraformLayer{}
			layer.Spec.OverrideRunnerSpec.ImagePullPolicy = tc.layer

			pod := reconciler.getPod(&configv1alpha1.TerraformRun{}, layer, repository)
			if got := pod.Spec.Containers[0].ImagePullPolicy; got != tc.want {
				t.Fatalf("image pull policy = %q, want %q", got, tc.want)
			}
		})
	}
}
