package terraformlayer

import (
	"testing"

	configv1alpha1 "github.com/padok-team/burrito/api/v1alpha1"
	"github.com/padok-team/burrito/internal/annotations"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestGetRunApplyActionHandlesMissingOrMalformedLastPlanRun(t *testing.T) {
	r := &Reconciler{}
	cases := []struct {
		name        string
		annotations map[string]string
		wantRun     string
		wantAttempt string
	}{
		{name: "nil annotations", annotations: nil},
		{name: "missing annotation", annotations: map[string]string{}},
		{name: "malformed no slash", annotations: map[string]string{annotations.LastPlanRun: "plan-only"}},
		{name: "valid annotation", annotations: map[string]string{annotations.LastPlanRun: "run-1/2"}, wantRun: "run-1", wantAttempt: "2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			layer := &configv1alpha1.TerraformLayer{
				ObjectMeta: metav1.ObjectMeta{
					Name:        "test-layer",
					Namespace:   "default",
					Annotations: tc.annotations,
				},
			}
			got := r.getRun(layer, "abc123", ApplyAction)
			if got.Spec.Artifact.Run != tc.wantRun || got.Spec.Artifact.Attempt != tc.wantAttempt {
				t.Fatalf("artifact = (%q, %q), want (%q, %q)", got.Spec.Artifact.Run, got.Spec.Artifact.Attempt, tc.wantRun, tc.wantAttempt)
			}
		})
	}
}
