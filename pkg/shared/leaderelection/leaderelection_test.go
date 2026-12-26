package leaderelection

import (
	"context"
	"os"
	"testing"
	"time"

	aev1 "github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	eventbuscommon "github.com/argoproj/argo-events/pkg/eventbus/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	v1 "k8s.io/api/core/v1"
)

func TestNatsEventBusElectorOptions(t *testing.T) {
	noAuth := &eventbuscommon.Auth{Strategy: aev1.AuthStrategyNone}

	t.Run("no TLS settings leave TLS off", func(t *testing.T) {
		// A plaintext bus (NATS Streaming, or JetStream without TLS) must not get a
		// TLSConfig: nats.go v1.56+ treats one as requiring TLS and fails to connect.
		e := &natsEventBusElector{url: "nats://eventbus:4222", auth: noAuth}
		opts, err := e.natsOptions()
		require.NoError(t, err)
		assert.Nil(t, opts.TLSConfig)
		assert.False(t, opts.Secure)
		assert.Equal(t, "nats://eventbus:4222", opts.Url)
		assert.Equal(t, -1, opts.MaxReconnect)
	})

	t.Run("TLS settings turn TLS on", func(t *testing.T) {
		e := &natsEventBusElector{auth: noAuth, tls: &aev1.TLSConfig{InsecureSkipVerify: true}}
		opts, err := e.natsOptions()
		require.NoError(t, err)
		require.NotNil(t, opts.TLSConfig)
		assert.True(t, opts.TLSConfig.InsecureSkipVerify)
	})

	t.Run("invalid TLS settings are an error", func(t *testing.T) {
		e := &natsEventBusElector{auth: noAuth, tls: &aev1.TLSConfig{}}
		_, err := e.natsOptions()
		assert.ErrorContains(t, err, "failed to load tls configuration")
	})

	t.Run("token auth", func(t *testing.T) {
		e := &natsEventBusElector{auth: &eventbuscommon.Auth{
			Strategy:   aev1.AuthStrategyToken,
			Credential: &eventbuscommon.AuthCredential{Token: "secret-token"},
		}}
		opts, err := e.natsOptions()
		require.NoError(t, err)
		assert.Equal(t, "secret-token", opts.Token)
	})

	t.Run("basic auth", func(t *testing.T) {
		e := &natsEventBusElector{auth: &eventbuscommon.Auth{
			Strategy:   aev1.AuthStrategyBasic,
			Credential: &eventbuscommon.AuthCredential{Username: "user", Password: "pass"},
		}}
		opts, err := e.natsOptions()
		require.NoError(t, err)
		assert.Equal(t, "user", opts.User)
		assert.Equal(t, "pass", opts.Password)
	})
}

var (
	configs = []aev1.BusConfig{
		{NATS: &aev1.NATSConfig{}},
		{JetStream: &aev1.JetStreamConfig{}},
		{JetStream: &aev1.JetStreamConfig{AccessSecret: &v1.SecretKeySelector{}}},
	}
)

func TestLeaderElectionWithInvalidEventBus(t *testing.T) {
	elector, err := NewElector(context.TODO(), aev1.BusConfig{}, "", 0, "", "", "")

	assert.Nil(t, elector)
	assert.EqualError(t, err, "invalid event bus")
}

func TestLeaderElectionWithEventBusElector(t *testing.T) {
	eventBusAuthFileMountPath = "test"

	for _, config := range configs {
		elector, err := NewElector(context.TODO(), config, "", 0, "", "", "")
		assert.Nil(t, err)

		_, ok := elector.(*natsEventBusElector)
		assert.True(t, ok)
	}
}

func TestLeaderElectionWithKubernetesElector(t *testing.T) {
	eventBusAuthFileMountPath = "test"

	os.Setenv(aev1.EnvVarLeaderElection, "k8s")

	for _, config := range configs {
		elector, err := NewElector(context.TODO(), config, "", 0, "", "", "")
		assert.Nil(t, err)

		_, ok := elector.(*kubernetesElector)
		assert.True(t, ok)
	}
}

func TestDurationFromEnv(t *testing.T) {
	d := durationFromEnv("SOME_VAR", 5*time.Second)
	assert.Equal(t, 5*time.Second, d)

	t.Setenv("SOME_VAR", "10s")
	d = durationFromEnv("SOME_VAR", 5*time.Second)
	assert.Equal(t, 10*time.Second, d)

	t.Setenv("SOME_VAR", "abc")
	d = durationFromEnv("SOME_VAR", 5*time.Second)
	assert.Equal(t, 5*time.Second, d)
}
