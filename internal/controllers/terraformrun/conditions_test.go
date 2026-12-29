package terraformrun_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	configv1alpha1 "github.com/padok-team/burrito/api/v1alpha1"
	"github.com/padok-team/burrito/internal/lock"
)

var _ = Describe("Run waiting for its first pod", func() {
	podCount := func(run *configv1alpha1.TerraformRun) int {
		pods, err := reconciler.GetLinkedPods(run)
		Expect(err).NotTo(HaveOccurred())
		return len(pods.Items)
	}

	Describe("When another TerraformRun holds the lock of the layer", Ordered, func() {
		holder := types.NamespacedName{Name: "waiting-case-lock-1", Namespace: "default"}
		waiting := types.NamespacedName{Name: "waiting-case-lock-2", Namespace: "default"}
		BeforeAll(func() {
			_, run, reconcileError, err := getResult(holder)
			Expect(err).NotTo(HaveOccurred())
			Expect(reconcileError).NotTo(HaveOccurred())
			Expect(podCount(run)).To(Equal(1))
		})
		It("should not create a pod, however often it is reconciled", func() {
			for range 3 {
				result, run, reconcileError, err := getResult(waiting)
				Expect(err).NotTo(HaveOccurred())
				Expect(reconcileError).NotTo(HaveOccurred())
				Expect(podCount(run)).To(Equal(0))
				Expect(run.Status.State).To(Equal("Initial"))
				Expect(result.RequeueAfter).To(Equal(reconciler.Config.Controller.Timers.OnError))
			}
		})
		It("should create its first pod once the lock is released", func() {
			Expect(updatePodPhase(holder, corev1.PodSucceeded)).To(Succeed())
			_, run, reconcileError, err := getResult(holder)
			Expect(err).NotTo(HaveOccurred())
			Expect(reconcileError).NotTo(HaveOccurred())
			Expect(run.Status.State).To(Equal("Succeeded"))

			_, run, reconcileError, err = getResult(waiting)
			Expect(err).NotTo(HaveOccurred())
			Expect(reconcileError).NotTo(HaveOccurred())
			Expect(run.Status.State).To(Equal("Initial"))
			Expect(run.Status.Retries).To(Equal(0))
			Expect(podCount(run)).To(Equal(1))

			layer := &configv1alpha1.TerraformLayer{}
			Expect(k8sClient.Get(context.TODO(), types.NamespacedName{
				Name:      run.Spec.Layer.Name,
				Namespace: run.Spec.Layer.Namespace,
			}, layer)).To(Succeed())
			Expect(lock.IsLayerLocked(context.TODO(), k8sClient, layer)).To(BeTrue())
		})
	})

	Describe("When maxConcurrentRunnerPods is reached", Ordered, func() {
		name := types.NamespacedName{Name: "waiting-case-slot", Namespace: "default"}
		BeforeAll(func() {
			removeRunnerPods()
			for range reconcilerMaxConcurrentPods.Config.Controller.MaxConcurrentRunnerPods {
				Expect(k8sClient.Create(context.TODO(), &corev1.Pod{
					ObjectMeta: metav1.ObjectMeta{
						GenerateName: "waiting-case-",
						Namespace:    "default",
						Labels:       map[string]string{"burrito/component": "runner"},
					},
					Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "runner", Image: "runner"}}},
				})).To(Succeed())
			}
		})
		It("should wait, even on a layer that allows no retry", func() {
			for range 3 {
				result, run, reconcileError, err := getResultCustomConfig(name, reconcilerMaxConcurrentPods)
				Expect(err).NotTo(HaveOccurred())
				Expect(reconcileError).NotTo(HaveOccurred())
				Expect(podCount(run)).To(Equal(0))
				Expect(run.Status.State).To(Equal("Initial"))
				Expect(result.RequeueAfter).To(Equal(reconciler.Config.Controller.Timers.WaitAction))
			}
		})
		It("should not count its first pod as a retry", func() {
			removeRunnerPods()
			_, run, reconcileError, err := getResultCustomConfig(name, reconcilerMaxConcurrentPods)
			Expect(err).NotTo(HaveOccurred())
			Expect(reconcileError).NotTo(HaveOccurred())
			Expect(run.Status.Retries).To(Equal(0))
			Expect(run.Status.Attempts).To(HaveLen(1))
			Expect(run.Status.Attempts[0].Number).To(Equal(0))
			Expect(podCount(run)).To(Equal(1))
		})
	})
})
