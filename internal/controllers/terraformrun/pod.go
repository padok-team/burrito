package terraformrun

import (
	"context"
	"fmt"
	"strings"

	configv1alpha1 "github.com/padok-team/burrito/api/v1alpha1"
	"github.com/padok-team/burrito/internal/burrito/config"
	"github.com/padok-team/burrito/internal/utils"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/selection"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type Action string

const (
	PlanAction  Action = "plan"
	ApplyAction Action = "apply"
)

const managedByLabel = "burrito/managed-by"

func getDefaultLabels(run *configv1alpha1.TerraformRun) map[string]string {
	return map[string]string{
		"burrito/component": "runner",
		managedByLabel:      managedByLabelValue(run),
		"burrito/action":    string(run.Spec.Action),
	}
}

func managedByLabelValue(run *configv1alpha1.TerraformRun) string {
	// Kubernetes label values max out at 63 bytes; a stable hash keeps long
	// run names valid while still linking created pods back to the run.
	return fmt.Sprintf("run-%s", utils.ShortHash(fmt.Sprintf("%s/%s", run.Namespace, run.Name)))
}

// managedByLabelSelectorValues returns every "burrito/managed-by" value a pod
// belonging to this run may carry: the current hash-based value, plus the
// legacy raw run name for pods created before that hashing was introduced.
// The legacy value is only included when it's a valid label value, since a
// run name that isn't (the case this hashing fixes) could never have been
// used as a label before either.
func managedByLabelSelectorValues(run *configv1alpha1.TerraformRun) []string {
	values := []string{managedByLabelValue(run)}
	if len(validation.IsValidLabelValue(run.Name)) == 0 {
		values = append(values, run.Name)
	}
	return values
}

func getLabelSelector(run *configv1alpha1.TerraformRun) labels.Selector {
	selector := labels.NewSelector()
	for key, value := range map[string]string{
		"burrito/component": "runner",
		"burrito/action":    string(run.Spec.Action),
	} {
		requirement, err := labels.NewRequirement(key, selection.Equals, []string{value})
		if err != nil {
			return selector
		}
		selector = selector.Add(*requirement)
	}
	managedByRequirement, err := labels.NewRequirement(managedByLabel, selection.In, managedByLabelSelectorValues(run))
	if err != nil {
		return selector
	}
	return selector.Add(*managedByRequirement)
}

func (r *Reconciler) GetLinkedPods(run *configv1alpha1.TerraformRun) (*corev1.PodList, error) {
	list := &corev1.PodList{}
	selector := getLabelSelector(run)
	err := r.Client.List(context.Background(), list, client.MatchingLabelsSelector{Selector: selector}, &client.ListOptions{
		Namespace: run.Namespace,
	})
	if err != nil {
		return list, err
	}
	return list, nil
}

func (r *Reconciler) ensureCertificateAuthoritySecret(tenantNamespace, caSecretName string) error {
	secret := &corev1.Secret{}
	err := r.Client.Get(context.Background(), client.ObjectKey{
		Namespace: r.Config.Controller.MainNamespace,
		Name:      caSecretName,
	}, secret)
	if err != nil {
		return err
	}
	if _, ok := secret.Data["ca.crt"]; !ok {
		return fmt.Errorf("ca.crt not found in secret %s", caSecretName)
	}
	secret = &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      caSecretName,
			Namespace: tenantNamespace,
		},
		Data: map[string][]byte{
			"ca.crt": secret.Data["ca.crt"],
		},
	}
	err = r.Client.Create(context.Background(), secret)
	if err != nil && apierrors.IsAlreadyExists(err) {
		err = r.Client.Update(context.Background(), secret)
		if err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	log.Infof("CA certificate is available in namespace %s", tenantNamespace)
	return nil
}

func mountCA(podSpec *corev1.PodSpec, caSecretName, caName string) {
	volumeName := fmt.Sprintf("%s-cert", caName)
	mountPath := fmt.Sprintf("/etc/ssl/certs/%s.crt", caName)
	caFilename := fmt.Sprintf("%s.crt", caName)

	podSpec.Volumes = append(podSpec.Volumes, corev1.Volume{
		Name: volumeName,
		VolumeSource: corev1.VolumeSource{
			Secret: &corev1.SecretVolumeSource{
				SecretName: caSecretName,
				Items: []corev1.KeyToPath{
					{
						Key:  "ca.crt",
						Path: caFilename,
					},
				},
			},
		},
	})
	podSpec.Containers[0].VolumeMounts = append(podSpec.Containers[0].VolumeMounts, corev1.VolumeMount{
		MountPath: mountPath,
		Name:      volumeName,
		SubPath:   caFilename,
	})
}

func (r *Reconciler) getPod(run *configv1alpha1.TerraformRun, layer *configv1alpha1.TerraformLayer, repository *configv1alpha1.TerraformRepository) corev1.Pod {
	defaultSpec := defaultPodSpec(r.Config, layer, run)

	if r.Config.Hermitcrab.Enabled {
		err := r.ensureCertificateAuthoritySecret(layer.Namespace, r.Config.Hermitcrab.CertificateSecretName)
		if err != nil {
			log.Errorf("failed to ensure HermitCrab secret in namespace %s: %s", layer.Namespace, err)
		} else {
			mountCA(&defaultSpec, r.Config.Hermitcrab.CertificateSecretName, "burrito-hermitcrab-ca")
			defaultSpec.Containers[0].Env = append(defaultSpec.Containers[0].Env,
				corev1.EnvVar{
					Name:  "BURRITO_HERMITCRAB_ENABLED",
					Value: "true",
				},
				corev1.EnvVar{
					Name:  "BURRITO_HERMITCRAB_URL",
					Value: fmt.Sprintf("https://burrito-hermitcrab.%s.svc.cluster.local/v1/providers/", r.Config.Controller.MainNamespace),
				},
			)
		}
	}
	if r.Config.Datastore.TLS {
		err := r.ensureCertificateAuthoritySecret(layer.Namespace, r.Config.Datastore.CertificateSecretName)
		if err != nil {
			log.Errorf("failed to ensure Datastore secret in namespace %s: %s", layer.Namespace, err)
		} else {
			mountCA(&defaultSpec, r.Config.Datastore.CertificateSecretName, "burrito-datastore-ca")
			defaultSpec.Containers[0].Env = append(defaultSpec.Containers[0].Env, corev1.EnvVar{
				Name:  "BURRITO_DATASTORE_TLS",
				Value: "true",
			})
		}
	}
	switch Action(run.Spec.Action) {
	case PlanAction:
		defaultSpec.Containers[0].Env = append(defaultSpec.Containers[0].Env, corev1.EnvVar{
			Name:  "BURRITO_RUNNER_ACTION",
			Value: "plan",
		})
	case ApplyAction:
		defaultSpec.Containers[0].Env = append(defaultSpec.Containers[0].Env, corev1.EnvVar{
			Name:  "BURRITO_RUNNER_ACTION",
			Value: "apply",
		})
	}

	overrideSpec := configv1alpha1.GetOverrideRunnerSpec(repository, layer)

	defaultSpec.Tolerations = overrideSpec.Tolerations
	defaultSpec.Affinity = overrideSpec.Affinity
	defaultSpec.Containers[0].Args = configv1alpha1.ChooseSlice(defaultSpec.Containers[0].Args, overrideSpec.Args)
	defaultSpec.Containers[0].Command = configv1alpha1.ChooseSlice(defaultSpec.Containers[0].Command, overrideSpec.Command)
	defaultSpec.NodeSelector = overrideSpec.NodeSelector
	defaultSpec.Containers[0].Env = append(defaultSpec.Containers[0].Env, overrideSpec.Env...)
	defaultSpec.InitContainers = overrideSpec.InitContainers
	defaultSpec.Volumes = append(defaultSpec.Volumes, overrideSpec.Volumes...)
	defaultSpec.Containers[0].VolumeMounts = append(defaultSpec.Containers[0].VolumeMounts, overrideSpec.VolumeMounts...)
	defaultSpec.Containers[0].Resources = overrideSpec.Resources
	defaultSpec.Containers[0].EnvFrom = append(defaultSpec.Containers[0].EnvFrom, overrideSpec.EnvFrom...)
	defaultSpec.ImagePullSecrets = append(defaultSpec.ImagePullSecrets, overrideSpec.ImagePullSecrets...)
	if overrideSpec.ImagePullPolicy != "" {
		defaultSpec.Containers[0].ImagePullPolicy = overrideSpec.ImagePullPolicy
	}

	if len(overrideSpec.ServiceAccountName) > 0 {
		defaultSpec.ServiceAccountName = overrideSpec.ServiceAccountName
	}
	if len(overrideSpec.Image) > 0 {
		defaultSpec.Containers[0].Image = overrideSpec.Image
	}
	if overrideSpec.PodSecurityContext != nil {
		defaultSpec.SecurityContext = overrideSpec.PodSecurityContext
	}
	if overrideSpec.SecurityContext != nil {
		defaultSpec.Containers[0].SecurityContext = overrideSpec.SecurityContext
	}

	if len(overrideSpec.ExtraInitArgs) > 0 {
		defaultSpec.Containers[0].Env = append(defaultSpec.Containers[0].Env, corev1.EnvVar{
			Name:  "TF_CLI_ARGS_init",
			Value: strings.Join(overrideSpec.ExtraInitArgs, " "),
		})
	}
	if len(overrideSpec.ExtraPlanArgs) > 0 {
		defaultSpec.Containers[0].Env = append(defaultSpec.Containers[0].Env, corev1.EnvVar{
			Name:  "TF_CLI_ARGS_plan",
			Value: strings.Join(overrideSpec.ExtraPlanArgs, " "),
		})
	}
	if len(overrideSpec.ExtraApplyArgs) > 0 {
		defaultSpec.Containers[0].Env = append(defaultSpec.Containers[0].Env, corev1.EnvVar{
			Name:  "TF_CLI_ARGS_apply",
			Value: strings.Join(overrideSpec.ExtraApplyArgs, " "),
		})
	}

	pod := corev1.Pod{
		Spec: defaultSpec,
		ObjectMeta: metav1.ObjectMeta{
			Labels:      mergeMaps(overrideSpec.Metadata.Labels, getDefaultLabels(run)),
			Annotations: overrideSpec.Metadata.Annotations,
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion: run.GetAPIVersion(),
					Kind:       run.GetKind(),
					Name:       run.Name,
					UID:        run.UID,
				},
			},
		},
	}
	pod.SetNamespace(layer.Namespace)
	pod.SetGenerateName(fmt.Sprintf("%s-%s-", layer.Name, run.Spec.Action))

	return pod
}

func mergeMaps(a, b map[string]string) map[string]string {
	result := map[string]string{}
	for k, v := range a {
		result[k] = v
	}
	for k, v := range b {
		result[k] = v
	}
	return result
}

func defaultPodSpec(config *config.Config, layer *configv1alpha1.TerraformLayer, run *configv1alpha1.TerraformRun) corev1.PodSpec {
	return corev1.PodSpec{
		Volumes: []corev1.Volume{
			{
				Name: "ssh-known-hosts",
				VolumeSource: corev1.VolumeSource{
					ConfigMap: &corev1.ConfigMapVolumeSource{
						LocalObjectReference: corev1.LocalObjectReference{
							Name: config.Runner.SSHKnownHostsConfigMapName,
						},
						Optional: &[]bool{true}[0],
					},
				},
			},
			{
				Name: "burrito-token",
				VolumeSource: corev1.VolumeSource{
					Projected: &corev1.ProjectedVolumeSource{
						Sources: []corev1.VolumeProjection{
							{
								ServiceAccountToken: &corev1.ServiceAccountTokenProjection{
									Audience:          "burrito",
									ExpirationSeconds: &[]int64{3600}[0],
									Path:              "burrito",
								},
							},
						},
					},
				},
			},
		},
		RestartPolicy:      corev1.RestartPolicyNever,
		ServiceAccountName: "burrito-runner",
		Containers: []corev1.Container{
			{
				Name:            "runner",
				Image:           fmt.Sprintf("%s:%s", config.Runner.Image.Repository, config.Runner.Image.Tag),
				ImagePullPolicy: corev1.PullPolicy(config.Runner.Image.PullPolicy),
				Args:            config.Runner.Args,
				Command:         config.Runner.Command,
				VolumeMounts: []corev1.VolumeMount{
					{
						MountPath: "/home/burrito/.ssh/known_hosts",
						Name:      "ssh-known-hosts",
						SubPath:   "known_hosts",
					},
					{
						MountPath: "/var/run/secrets/token",
						Name:      "burrito-token",
					},
				},
				Env: []corev1.EnvVar{
					{
						Name:  "BURRITO_RUNNER_LAYER_NAME",
						Value: layer.Name,
					},
					{
						Name:  "BURRITO_RUNNER_LAYER_NAMESPACE",
						Value: layer.Namespace,
					},
					{
						Name:  "BURRITO_RUNNER_RUN",
						Value: run.Name,
					},
					{
						Name:  "SSH_KNOWN_HOSTS",
						Value: "/home/burrito/.ssh/known_hosts",
					},
					{
						Name:  "BURRITO_DATASTORE_HOSTNAME",
						Value: config.Datastore.Hostname,
					},
				},
			},
		},
	}
}
