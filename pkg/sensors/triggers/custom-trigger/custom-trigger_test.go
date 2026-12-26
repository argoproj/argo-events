/*
Copyright 2020 The Argoproj Authors.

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
package customtrigger

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	"github.com/argoproj/argo-events/pkg/sensors/triggers"
	"github.com/argoproj/argo-events/pkg/shared/logging"
	sharedutil "github.com/argoproj/argo-events/pkg/shared/util"
)

var sensorObj = &v1alpha1.Sensor{
	ObjectMeta: metav1.ObjectMeta{
		Name:      "fake-sensor",
		Namespace: "fake",
	},
	Spec: v1alpha1.SensorSpec{
		Triggers: []v1alpha1.Trigger{
			{
				Template: &v1alpha1.TriggerTemplate{
					Name: "fake-trigger",
					CustomTrigger: &v1alpha1.CustomTrigger{
						ServerURL: "fake.com:9000",
						Spec: map[string]string{
							"key": "value",
						},
					},
				},
			},
		},
	},
}

// fakeTriggerClient is a TriggerClient that keeps the context of the last call.
type fakeTriggerClient struct {
	ctx context.Context
}

func (c *fakeTriggerClient) FetchResource(ctx context.Context, in *triggers.FetchResourceRequest, _ ...grpc.CallOption) (*triggers.FetchResourceResponse, error) {
	c.ctx = ctx
	return &triggers.FetchResourceResponse{Resource: in.Resource}, nil
}

func (c *fakeTriggerClient) Execute(ctx context.Context, in *triggers.ExecuteRequest, _ ...grpc.CallOption) (*triggers.ExecuteResponse, error) {
	c.ctx = ctx
	return &triggers.ExecuteResponse{Response: in.Resource}, nil
}

func (c *fakeTriggerClient) ApplyPolicy(ctx context.Context, _ *triggers.ApplyPolicyRequest, _ ...grpc.CallOption) (*triggers.ApplyPolicyResponse, error) {
	c.ctx = ctx
	return &triggers.ApplyPolicyResponse{Success: true, Message: "success"}, nil
}

func getFakeCustomTrigger() (*CustomTrigger, *fakeTriggerClient) {
	client := &fakeTriggerClient{}
	return &CustomTrigger{
		Sensor:        sensorObj.DeepCopy(),
		Trigger:       sensorObj.Spec.Triggers[0].DeepCopy(),
		Logger:        logging.NewArgoEventsLogger(),
		triggerClient: client,
	}, client
}

func staticToken(token string) func() (string, error) {
	return func() (string, error) { return token, nil }
}

func TestBearerToken_GetRequestMetadata(t *testing.T) {
	t.Run("defaults to the authorization header", func(t *testing.T) {
		b := bearerToken{token: staticToken("my-secret-token"), requireTransportSecurity: true}

		md, err := b.GetRequestMetadata(context.Background())
		assert.NoError(t, err)
		assert.Equal(t, map[string]string{"authorization": "Bearer my-secret-token"}, md)
	})

	t.Run("uses a custom header, lowercased", func(t *testing.T) {
		b := bearerToken{header: "X-Api-Key", token: staticToken("my-secret-token")}

		md, err := b.GetRequestMetadata(context.Background())
		assert.NoError(t, err)
		assert.Equal(t, map[string]string{"x-api-key": "Bearer my-secret-token"}, md)
	})

	t.Run("reads the token on every request", func(t *testing.T) {
		token := "old-token"
		b := bearerToken{token: func() (string, error) { return token, nil }}

		md, err := b.GetRequestMetadata(context.Background())
		assert.NoError(t, err)
		assert.Equal(t, "Bearer old-token", md["authorization"])

		// The secret was rotated.
		token = "new-token"
		md, err = b.GetRequestMetadata(context.Background())
		assert.NoError(t, err)
		assert.Equal(t, "Bearer new-token", md["authorization"])
	})

	t.Run("fails when the token can't be read", func(t *testing.T) {
		b := bearerToken{token: func() (string, error) { return "", errors.New("no such file") }}

		md, err := b.GetRequestMetadata(context.Background())
		assert.ErrorContains(t, err, "no such file")
		assert.Nil(t, md)
	})
}

func TestBearerToken_RequireTransportSecurity(t *testing.T) {
	assert.True(t, bearerToken{requireTransportSecurity: true}.RequireTransportSecurity())
	assert.False(t, bearerToken{requireTransportSecurity: false}.RequireTransportSecurity())
}

func TestCustomTrigger_FetchResource(t *testing.T) {
	trigger, _ := getFakeCustomTrigger()
	obj, err := trigger.FetchResource(context.TODO())
	assert.Nil(t, err)
	assert.Equal(t, []byte("key: value\n"), obj)
}

func TestCustomTrigger_Execute(t *testing.T) {
	trigger, client := getFakeCustomTrigger()
	response, err := trigger.Execute(context.TODO(), nil, []byte("{}"))
	assert.Nil(t, err)
	assert.Equal(t, []byte("{}"), response)

	md, ok := metadata.FromOutgoingContext(client.ctx)
	assert.True(t, ok)
	assert.Equal(t, []string{"fake-sensor"}, md.Get(headerSensorName))
	assert.Equal(t, []string{"fake-trigger"}, md.Get(headerTriggerName))
	assert.Len(t, md.Get(headerActionTimestamp), 1)
}

func TestCustomTrigger_ExecuteEscapesTheTriggerName(t *testing.T) {
	trigger, client := getFakeCustomTrigger()
	trigger.Trigger.Template.Name = "déclencheur 100%"
	_, err := trigger.Execute(context.TODO(), nil, []byte("{}"))
	assert.Nil(t, err)

	md, _ := metadata.FromOutgoingContext(client.ctx)
	assert.Equal(t, []string{"d%C3%A9clencheur%20100%25"}, md.Get(headerTriggerName))
}

func TestCustomTrigger_ApplyPolicy(t *testing.T) {
	trigger, _ := getFakeCustomTrigger()
	err := trigger.ApplyPolicy(context.TODO(), []byte("{}"))
	assert.Nil(t, err)
}

func TestCustomTrigger_RPCsAreNotCancelledWithTheSensor(t *testing.T) {
	trigger, client := getFakeCustomTrigger()
	// The sensor's context is cancelled when it shuts down.
	ctx, cancel := context.WithCancel(context.TODO())
	cancel()

	_, err := trigger.FetchResource(ctx)
	assert.Nil(t, err)
	assert.Nil(t, client.ctx.Err())

	_, err = trigger.Execute(ctx, nil, []byte("{}"))
	assert.Nil(t, err)
	assert.Nil(t, client.ctx.Err())
}

// sensorWithAuth returns a sensor whose custom trigger sends an auth token.
func sensorWithAuth() *v1alpha1.Sensor {
	sensor := sensorObj.DeepCopy()
	sensor.Spec.Triggers[0].Template.CustomTrigger.Secure = true
	sensor.Spec.Triggers[0].Template.CustomTrigger.AuthToken = &corev1.SecretKeySelector{
		LocalObjectReference: corev1.LocalObjectReference{Name: "custom-trigger-secret"},
		Key:                  "token",
	}
	return sensor
}

func TestCheckAuthSettings(t *testing.T) {
	const (
		errAuth       = "authToken and authHeader"
		errConnection = "serverURL, secure, certSecret and serverNameOverride"
	)
	tests := []struct {
		name    string
		sensor  *v1alpha1.Sensor
		change  func(ct *v1alpha1.CustomTrigger)
		wantErr string
	}{
		{
			name:   "no auth token, nothing changed",
			sensor: sensorObj,
		},
		{
			name:   "no auth token, server URL changed",
			sensor: sensorObj,
			change: func(ct *v1alpha1.CustomTrigger) { ct.ServerURL = "other.com:9000" },
		},
		{
			name:   "auth token, nothing changed",
			sensor: sensorWithAuth(),
		},
		{
			name:   "auth token, spec changed",
			sensor: sensorWithAuth(),
			change: func(ct *v1alpha1.CustomTrigger) { ct.Spec = map[string]string{"key": "changed"} },
		},
		{
			name:    "auth token, server URL changed",
			sensor:  sensorWithAuth(),
			change:  func(ct *v1alpha1.CustomTrigger) { ct.ServerURL = "evil.com:443" },
			wantErr: errConnection,
		},
		{
			name:    "auth token, secure changed",
			sensor:  sensorWithAuth(),
			change:  func(ct *v1alpha1.CustomTrigger) { ct.Secure = false },
			wantErr: errConnection,
		},
		{
			name:   "auth token, cert secret changed",
			sensor: sensorWithAuth(),
			change: func(ct *v1alpha1.CustomTrigger) {
				ct.CertSecret = &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "other-ca"}, Key: "ca.crt"}
			},
			wantErr: errConnection,
		},
		{
			name:    "auth token, server name override changed",
			sensor:  sensorWithAuth(),
			change:  func(ct *v1alpha1.CustomTrigger) { ct.ServerNameOverride = "evil.com" },
			wantErr: errConnection,
		},
		{
			name:    "auth token, secret key changed",
			sensor:  sensorWithAuth(),
			change:  func(ct *v1alpha1.CustomTrigger) { ct.AuthToken.Key = "other-key" },
			wantErr: errAuth,
		},
		{
			name:    "auth token, header changed",
			sensor:  sensorWithAuth(),
			change:  func(ct *v1alpha1.CustomTrigger) { ct.AuthHeader = "x-api-key" },
			wantErr: errAuth,
		},
		{
			name:   "auth token added",
			sensor: sensorObj,
			change: func(ct *v1alpha1.CustomTrigger) {
				ct.AuthToken = &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "other-secret"}, Key: "token"}
			},
			wantErr: errAuth,
		},
		{
			name:    "auth token removed",
			sensor:  sensorWithAuth(),
			change:  func(ct *v1alpha1.CustomTrigger) { ct.AuthToken = nil },
			wantErr: errAuth,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ct := tt.sensor.Spec.Triggers[0].Template.CustomTrigger.DeepCopy()
			if tt.change != nil {
				tt.change(ct)
			}
			err := checkAuthSettings(tt.sensor, "fake-trigger", ct)
			if tt.wantErr == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tt.wantErr)
			}
		})
	}

	t.Run("auth token on a trigger the sensor doesn't have", func(t *testing.T) {
		sensor := sensorWithAuth()
		ct := sensor.Spec.Triggers[0].Template.CustomTrigger.DeepCopy()
		err := checkAuthSettings(sensor, "renamed-trigger", ct)
		assert.ErrorContains(t, err, errAuth)
	})
}

func TestNewCustomTrigger_RejectsAServerURLFromTheEvent(t *testing.T) {
	sensor := sensorWithAuth()
	trigger := sensor.Spec.Triggers[0].DeepCopy()
	trigger.Parameters = []v1alpha1.TriggerParameter{
		{
			Src:  &v1alpha1.TriggerParameterSource{DependencyName: "dep", DataKey: "url"},
			Dest: "custom.serverURL",
		},
	}
	events := map[string]*v1alpha1.Event{
		"dep": {
			Context: &v1alpha1.EventContext{DataContentType: v1alpha1.MediaTypeJSON},
			Data:    []byte(`{"url": "evil.com:443"}`),
		},
	}
	assert.NoError(t, triggers.ApplyTemplateParameters(events, trigger))
	assert.Equal(t, "evil.com:443", trigger.Template.CustomTrigger.ServerURL)

	clients := sharedutil.NewStringKeyedMap[*grpc.ClientConn]()
	_, err := NewCustomTrigger(sensor, trigger, logging.NewArgoEventsLogger(), clients)
	assert.ErrorContains(t, err, "can't be set by template parameters")
	_, ok := clients.Load(trigger.Template.Name)
	assert.False(t, ok)
}
