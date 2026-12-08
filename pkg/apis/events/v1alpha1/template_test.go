package v1alpha1

import (
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	resource "k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/intstr"
)

var (
	testContainer = &Container{
		Resources: corev1.ResourceRequirements{
			Requests: corev1.ResourceList{
				"cpu": resource.MustParse("100m"),
			},
		},
	}
)

func Test_ApplyToContainer(t *testing.T) {
	c := &corev1.Container{}
	testContainer.ApplyToContainer(c)
	assert.Equal(t, "", string(c.ImagePullPolicy))
	assert.Equal(t, testContainer.Resources, c.Resources)
	c.Resources.Limits = corev1.ResourceList{
		"cpu": resource.MustParse("200m"),
	}
	testContainer.ApplyToContainer(c)
	assert.Equal(t, resource.MustParse("200m"), *c.Resources.Limits.Cpu())
	c.Resources.Limits = corev1.ResourceList{
		"memory": resource.MustParse("32Mi"),
	}
	assert.Equal(t, resource.MustParse("32Mi"), *c.Resources.Limits.Memory())
	testContainer.ImagePullPolicy = corev1.PullAlways
	testContainer.ApplyToContainer(c)
	assert.Equal(t, corev1.PullAlways, c.ImagePullPolicy)
	c.ImagePullPolicy = corev1.PullIfNotPresent
	testContainer.ApplyToContainer(c)
	assert.Equal(t, corev1.PullIfNotPresent, c.ImagePullPolicy)
	testContainer.SecurityContext = &corev1.SecurityContext{}
	testContainer.ApplyToContainer(c)
	assert.NotNil(t, c.SecurityContext)
	testContainer.Env = []corev1.EnvVar{{Name: "a", Value: "b"}}
	testContainer.EnvFrom = []corev1.EnvFromSource{{Prefix: "a", ConfigMapRef: &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "b"}}}}
	testContainer.ApplyToContainer(c)
	envs := []string{}
	for _, e := range c.Env {
		envs = append(envs, e.Name)
	}
	assert.Contains(t, envs, "a")
	envFroms := []string{}
	for _, e := range c.EnvFrom {
		envFroms = append(envFroms, e.Prefix)
	}
	assert.Contains(t, envFroms, "a")
	testContainer.VolumeMounts = []corev1.VolumeMount{{Name: testName, MountPath: "/test"}}
	testContainer.ApplyToContainer(c)
	assert.Equal(t, 1, len(c.VolumeMounts))
	assert.Equal(t, testName, c.VolumeMounts[0].Name)
}

func Test_ApplyToContainerProbes(t *testing.T) {
	builtIn := &corev1.Probe{PeriodSeconds: 1}
	c := &corev1.Container{LivenessProbe: builtIn}
	(&Container{}).ApplyToContainer(c)
	assert.Equal(t, builtIn, c.LivenessProbe)
	assert.Nil(t, c.ReadinessProbe)
	assert.Nil(t, c.StartupProbe)

	tcp := corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromInt32(12000)}}
	custom := &Container{
		LivenessProbe:  &corev1.Probe{ProbeHandler: tcp, PeriodSeconds: 10},
		ReadinessProbe: &corev1.Probe{ProbeHandler: tcp, PeriodSeconds: 5},
		StartupProbe:   &corev1.Probe{ProbeHandler: tcp, FailureThreshold: 30},
	}
	custom.ApplyToContainer(c)
	assert.Equal(t, custom.LivenessProbe, c.LivenessProbe)
	assert.Equal(t, custom.ReadinessProbe, c.ReadinessProbe)
	assert.Equal(t, custom.StartupProbe, c.StartupProbe)
	custom.ReadinessProbe.PeriodSeconds = 99
	assert.Equal(t, int32(5), c.ReadinessProbe.PeriodSeconds)

	c = &corev1.Container{ReadinessProbe: builtIn}
	(&Container{
		ReadinessProbe: &corev1.Probe{ProbeHandler: corev1.ProbeHandler{Exec: &corev1.ExecAction{Command: []string{"true"}}}},
		LivenessProbe:  &corev1.Probe{ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Host: "169.254.169.254", Port: intstr.FromInt32(80)}}},
		StartupProbe:   &corev1.Probe{ProbeHandler: corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Host: "10.0.0.1", Port: intstr.FromInt32(22)}}},
	}).ApplyToContainer(c)
	assert.Equal(t, builtIn, c.ReadinessProbe)
	assert.Equal(t, "", c.LivenessProbe.HTTPGet.Host)
	assert.Equal(t, "", c.StartupProbe.TCPSocket.Host)
}
