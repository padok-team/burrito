package v1alpha1

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
)

func TestMergeEnvFromSkipsNilRefsWithoutPanic(t *testing.T) {
	a := []corev1.EnvFromSource{
		{},
		{Prefix: "CM_", ConfigMapRef: &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "cfg"}}},
	}
	b := []corev1.EnvFromSource{
		{},
		{Prefix: "SEC_", SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "sec"}}},
	}
	got := mergeEnvFrom(a, b)
	if len(got) != 2 {
		t.Fatalf("mergeEnvFrom len = %d, want 2", len(got))
	}
}
