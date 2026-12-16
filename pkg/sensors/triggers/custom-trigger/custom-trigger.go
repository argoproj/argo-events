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
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/ghodss/yaml"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"
	"k8s.io/apimachinery/pkg/util/wait"

	"github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	"github.com/argoproj/argo-events/pkg/sensors/triggers"
	"github.com/argoproj/argo-events/pkg/shared/logging"
	sharedutil "github.com/argoproj/argo-events/pkg/shared/util"
)

const defaultAuthHeader = "authorization"

const (
	headerSensorName      = "x-argo-events-sensor"
	headerTriggerName     = "x-argo-events-trigger"
	headerActionTimestamp = "x-argo-events-action-timestamp"
)

type bearerToken struct {
	header                   string
	token                    func() (string, error)
	requireTransportSecurity bool
}

func (b bearerToken) GetRequestMetadata(ctx context.Context, uri ...string) (map[string]string, error) {
	header := b.header
	if header == "" {
		header = defaultAuthHeader
	}

	token, err := b.token()
	if err != nil {
		return nil, fmt.Errorf("failed to read the auth token, %w", err)
	}

	return map[string]string{
		strings.ToLower(header): "Bearer " + token,
	}, nil
}

func (b bearerToken) RequireTransportSecurity() bool {
	return b.requireTransportSecurity
}

// CustomTrigger implements Trigger interface for custom trigger resource
type CustomTrigger struct {
	// Sensor object
	Sensor *v1alpha1.Sensor
	// Trigger definition
	Trigger *v1alpha1.Trigger
	// logger to log stuff
	Logger *zap.SugaredLogger
	// triggerClient is the gRPC client for the custom trigger server
	triggerClient triggers.TriggerClient
}

// NewCustomTrigger returns a new custom trigger
func NewCustomTrigger(sensor *v1alpha1.Sensor, trigger *v1alpha1.Trigger, logger *zap.SugaredLogger, customTriggerClients sharedutil.StringKeyedMap[*grpc.ClientConn]) (*CustomTrigger, error) {
	customTrigger := &CustomTrigger{
		Sensor:  sensor,
		Trigger: trigger,
		Logger:  logger.With(logging.LabelTriggerType, v1alpha1.TriggerTypeCustom),
	}

	ct := trigger.Template.CustomTrigger

	if err := checkAuthSettings(sensor, trigger.Template.Name, ct); err != nil {
		return nil, err
	}

	if conn, ok := customTriggerClients.Load(trigger.Template.Name); ok {
		if conn.GetState() == connectivity.Ready {
			logger.Info("trigger client connection is ready...")
			customTrigger.triggerClient = triggers.NewTriggerClient(conn)
			return customTrigger, nil
		}

		logger.Info("trigger client connection is closed, creating new one...")
		customTriggerClients.Delete(trigger.Template.Name)
	}

	logger.Infow("instantiating trigger client...", zap.Any("server-url", ct.ServerURL))

	opt := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                5 * time.Minute,
			Timeout:             20 * time.Second,
			PermitWithoutStream: true,
		}),
	}

	if ct.Secure {
		var creds credentials.TransportCredentials
		switch {
		case ct.CertSecret != nil:
			certFilePath, err := sharedutil.GetSecretVolumePath(ct.CertSecret)
			if err != nil {
				return nil, err
			}
			creds, err = credentials.NewClientTLSFromFile(certFilePath, ct.ServerNameOverride)
			if err != nil {
				return nil, err
			}
		default:
			creds = credentials.NewTLS(&tls.Config{
				ServerName: ct.ServerNameOverride,
				MinVersion: tls.VersionTLS12,
			})
		}
		opt = append(opt, grpc.WithTransportCredentials(creds))
	}

	if ct.AuthToken != nil {
		authToken := ct.AuthToken
		readToken := func() (string, error) {
			return sharedutil.GetSecretFromVolume(authToken)
		}
		if _, err := readToken(); err != nil {
			return nil, fmt.Errorf("failed to retrieve the auth token, %w", err)
		}
		if !ct.Secure {
			logger.Warn("sending the auth token over an insecure connection, consider enabling 'secure' to protect the credentials in transit")
		}
		opt = append(opt, grpc.WithPerRPCCredentials(bearerToken{header: ct.AuthHeader, token: readToken, requireTransportSecurity: ct.Secure}))
	}

	conn, err := grpc.NewClient(
		ct.ServerURL,
		opt...,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to trigger server: %w", err)
	}

	backoff, err := sharedutil.Convert2WaitBackoff(&sharedutil.DefaultBackoff)
	if err != nil {
		return nil, fmt.Errorf("failed to convert wait backoff: %w", err)
	}

	if err = wait.ExponentialBackoff(*backoff, func() (done bool, err error) {
		logger.Debugw("waiting for trigger client connection...", "server-url", ct.ServerURL, "err", err, "state", conn.GetState().String())
		if conn.GetState() == connectivity.Idle {
			conn.Connect()
		}
		if conn.GetState() == connectivity.Ready {
			return true, nil
		}
		return false, nil
	}); err != nil {
		return nil, fmt.Errorf("failed to connect to trigger server: %w", err)
	}

	customTrigger.triggerClient = triggers.NewTriggerClient(conn)
	customTriggerClients.Store(trigger.Template.Name, conn)

	logger.Info("successfully setup the trigger client...")
	return customTrigger, nil
}

// checkAuthSettings makes sure template parameters don't change where or how
// a trigger with an authToken connects, so an event can't steal the token.
func checkAuthSettings(sensor *v1alpha1.Sensor, triggerName string, ct *v1alpha1.CustomTrigger) error {
	written := &v1alpha1.CustomTrigger{}
	for _, t := range sensor.Spec.Triggers {
		if t.Template != nil && t.Template.Name == triggerName {
			if t.Template.CustomTrigger != nil {
				written = t.Template.CustomTrigger
			}
			break
		}
	}

	if written.AuthToken == nil && ct.AuthToken == nil {
		return nil
	}

	if !reflect.DeepEqual(written.AuthToken, ct.AuthToken) || written.AuthHeader != ct.AuthHeader {
		return fmt.Errorf("authToken and authHeader of trigger %s can't be set by template parameters", triggerName)
	}

	if written.ServerURL != ct.ServerURL ||
		written.Secure != ct.Secure ||
		!reflect.DeepEqual(written.CertSecret, ct.CertSecret) ||
		written.ServerNameOverride != ct.ServerNameOverride {
		return fmt.Errorf("serverURL, secure, certSecret and serverNameOverride of trigger %s can't be set by template parameters when it has an authToken", triggerName)
	}

	return nil
}

// GetTriggerType returns the type of the trigger
func (ct *CustomTrigger) GetTriggerType() v1alpha1.TriggerType {
	return v1alpha1.TriggerTypeCustom
}

// FetchResource fetches the trigger resource from external source
func (ct *CustomTrigger) FetchResource(ctx context.Context) (interface{}, error) {
	specBody, err := yaml.Marshal(ct.Trigger.Template.CustomTrigger.Spec)
	if err != nil {
		return nil, fmt.Errorf("failed to parse the custom trigger spec body, %w", err)
	}

	ct.Logger.Debugw("trigger spec body", zap.Any("spec", string(specBody)))

	resource, err := ct.triggerClient.FetchResource(context.WithoutCancel(ctx), &triggers.FetchResourceRequest{
		Resource: specBody,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to fetch the custom trigger resource for %s, %w", ct.Trigger.Template.Name, err)
	}

	ct.Logger.Debugw("fetched resource", zap.Any("resource", string(resource.Resource)))
	return resource.Resource, nil
}

// ApplyResourceParameters applies parameters to the trigger resource
func (ct *CustomTrigger) ApplyResourceParameters(events map[string]*v1alpha1.Event, resource interface{}) (interface{}, error) {
	obj, ok := resource.([]byte)
	if !ok {
		return nil, fmt.Errorf("failed to interpret the trigger resource for resource parameters application")
	}
	parameters := ct.Trigger.Template.CustomTrigger.Parameters

	if len(parameters) > 0 {
		// only JSON formatted resource body is eligible for parameters
		var temp map[string]interface{}
		if err := json.Unmarshal(obj, &temp); err != nil {
			return nil, fmt.Errorf("fetched resource body is not valid JSON for trigger %s, %w", ct.Trigger.Template.Name, err)
		}

		result, err := triggers.ApplyParams(obj, ct.Trigger.Template.CustomTrigger.Parameters, events)
		if err != nil {
			return nil, fmt.Errorf("failed to apply the parameters to the custom trigger resource for %s, %w", ct.Trigger.Template.Name, err)
		}

		ct.Logger.Debugw("resource after parameterization", zap.Any("resource", string(result)))
		return result, nil
	}

	return resource, nil
}

// Execute executes the trigger
func (ct *CustomTrigger) Execute(ctx context.Context, events map[string]*v1alpha1.Event, resource interface{}) (interface{}, error) {
	obj, ok := resource.([]byte)
	if !ok {
		return nil, fmt.Errorf("failed to interpret the trigger resource for the execution")
	}

	ct.Logger.Debugw("resource to execute", zap.Any("resource", string(obj)))

	trigger := ct.Trigger.Template.CustomTrigger

	var payload []byte
	var err error

	if trigger.Payload != nil {
		payload, err = triggers.ConstructPayload(events, trigger.Payload)
		if err != nil {
			return nil, err
		}

		ct.Logger.Debugw("payload for the trigger execution", zap.Any("payload", string(payload)))
	}

	ctx = metadata.AppendToOutgoingContext(context.WithoutCancel(ctx),
		headerSensorName, ct.Sensor.Name,
		headerTriggerName, url.PathEscape(ct.Trigger.Template.Name),
		headerActionTimestamp, strconv.FormatInt(time.Now().UnixMilli(), 10),
	)

	result, err := ct.triggerClient.Execute(ctx, &triggers.ExecuteRequest{
		Resource: obj,
		Payload:  payload,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to execute the custom trigger resource for %s, %w", ct.Trigger.Template.Name, err)
	}

	ct.Logger.Debugw("trigger execution response", zap.Any("response", string(result.Response)))
	return result.Response, nil
}

// ApplyPolicy applies the policy on the trigger
func (ct *CustomTrigger) ApplyPolicy(ctx context.Context, resource interface{}) error {
	obj, ok := resource.([]byte)
	if !ok {
		return fmt.Errorf("failed to interpret the trigger resource for the policy application")
	}

	ct.Logger.Debugw("resource to apply policy on", zap.Any("resource", string(obj)))

	result, err := ct.triggerClient.ApplyPolicy(ctx, &triggers.ApplyPolicyRequest{
		Request: obj,
	})
	if err != nil {
		return fmt.Errorf("failed to apply the policy for the custom trigger resource for %s, %w", ct.Trigger.Template.Name, err)
	}
	ct.Logger.Infow("policy application result", zap.Any("success", result.Success), zap.Any("message", result.Message))
	return err
}
