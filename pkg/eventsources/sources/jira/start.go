/*
Copyright 2026 The Argoproj Authors.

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

package jira

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	eventsourcecommon "github.com/argoproj/argo-events/pkg/eventsources/common"
	"github.com/argoproj/argo-events/pkg/eventsources/common/webhook"
	"github.com/argoproj/argo-events/pkg/eventsources/events"
	"github.com/argoproj/argo-events/pkg/eventsources/sources"
	"github.com/argoproj/argo-events/pkg/shared/logging"
	sharedutil "github.com/argoproj/argo-events/pkg/shared/util"
)

// signatureHeader carries the payload HMAC in "method=hexdigest" form, e.g. "sha256=4a77...".
// Refer https://developer.atlassian.com/cloud/jira/platform/webhooks/#secure-admin-webhooks
const signatureHeader = "X-Hub-Signature"

// controller controls the webhook operations
var (
	controller = webhook.NewController()
)

// set up the activation and inactivation channels to control the state of routes.
func init() {
	go webhook.ProcessRouteStatus(controller)
}

// GetEventSourceName returns name of event source
func (el *EventListener) GetEventSourceName() string {
	return el.EventSourceName
}

// GetEventName returns name of event
func (el *EventListener) GetEventName() string {
	return el.EventName
}

// GetEventSourceType return type of event server
func (el *EventListener) GetEventSourceType() v1alpha1.EventSourceType {
	return v1alpha1.JiraEvent
}

// Implement Router
// 1. GetRoute
// 2. HandleRoute
// 3. PostActivate
// 4. PostDeactivate

// GetRoute returns the route
func (rc *Router) GetRoute() *webhook.Route {
	return rc.route
}

// HandleRoute handles incoming requests on the route
func (rc *Router) HandleRoute(writer http.ResponseWriter, request *http.Request) {
	route := rc.route

	logger := route.Logger.With(
		logging.LabelEndpoint, route.Context.Endpoint,
		logging.LabelPort, route.Context.Port,
		logging.LabelHTTPMethod, route.Context.Method,
	)

	logger.Info("received a request, processing it...")

	if !route.Active {
		logger.Info("endpoint is not active, won't process the request")
		sharedutil.SendErrorResponse(writer, "endpoint is inactive")
		return
	}

	defer func(start time.Time) {
		route.Metrics.EventProcessingDuration(route.EventSourceName, route.EventName, float64(time.Since(start)/time.Millisecond))
	}(time.Now())

	request.Body = http.MaxBytesReader(writer, request.Body, route.Context.GetMaxPayloadSize())
	body, err := io.ReadAll(request.Body)
	if err != nil {
		logger.Errorw("failed to read request body", zap.Error(err))
		sharedutil.SendErrorResponse(writer, "failed to read request body")
		route.Metrics.EventProcessingFailed(route.EventSourceName, route.EventName)
		return
	}

	if rc.hookSecret != "" {
		if err := verifySignature(request.Header.Get(signatureHeader), body, []byte(rc.hookSecret)); err != nil {
			logger.Errorw("failed to verify the request signature", zap.Error(err))
			sharedutil.SendResponse(writer, http.StatusUnauthorized, "invalid signature")
			route.Metrics.EventProcessingFailed(route.EventSourceName, route.EventName)
			return
		}
	}

	var payload struct {
		WebhookEvent string `json:"webhookEvent"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		logger.Errorw("failed to parse request body", zap.Error(err))
		sharedutil.SendErrorResponse(writer, "failed to parse the event")
		route.Metrics.EventProcessingFailed(route.EventSourceName, route.EventName)
		return
	}

	// Acknowledge events that are not subscribed to so that Jira does not retry them.
	if len(rc.jiraEventSource.Events) > 0 && !slices.Contains(rc.jiraEventSource.Events, payload.WebhookEvent) {
		logger.Infow("event is not in the configured events, discarding it", "webhookEvent", payload.WebhookEvent)
		sharedutil.SendSuccessResponse(writer, "event ignored")
		return
	}

	event := &events.JiraEventData{
		Headers:  request.Header,
		Body:     (*json.RawMessage)(&body),
		Metadata: rc.jiraEventSource.Metadata,
	}

	eventBody, err := json.Marshal(event)
	if err != nil {
		logger.Errorw("failed to marshal event data", zap.Error(err))
		sharedutil.SendErrorResponse(writer, "invalid event")
		route.Metrics.EventProcessingFailed(route.EventSourceName, route.EventName)
		return
	}

	webhook.DispatchEvent(route, eventBody, logger, writer)
}

// PostActivate performs operations once the route is activated and ready to consume requests
func (rc *Router) PostActivate() error {
	return nil
}

// PostInactivate performs operations after the route is inactivated
func (rc *Router) PostInactivate() error {
	return nil
}

// StartListening starts an event source
func (el *EventListener) StartListening(ctx context.Context, dispatch func([]byte, ...eventsourcecommon.Option) error) error {
	logger := logging.FromContext(ctx).
		With(logging.LabelEventSourceType, el.GetEventSourceType(), logging.LabelEventName, el.GetEventName())
	logger.Info("started processing the Jira event source...")
	defer sources.Recover(el.GetEventName())

	jiraEventSource := &el.JiraEventSource
	route := webhook.NewRoute(jiraEventSource.Webhook, logger, el.GetEventSourceName(), el.GetEventName(), el.Metrics)
	router := &Router{
		route:           route,
		jiraEventSource: jiraEventSource,
	}

	if jiraEventSource.WebhookSecret != nil {
		logger.Info("retrieving webhook secret...")
		secret, err := sharedutil.GetSecretFromVolume(jiraEventSource.WebhookSecret)
		if err != nil {
			return fmt.Errorf("failed to retrieve webhook secret, %w", err)
		}
		// Fail closed: an empty secret would otherwise silently disable signature verification.
		if secret == "" {
			return fmt.Errorf("webhook secret %s/%s is empty", jiraEventSource.WebhookSecret.Name, jiraEventSource.WebhookSecret.Key)
		}
		router.hookSecret = secret
	}

	return webhook.ManageRoute(ctx, router, controller, dispatch)
}

// verifySignature checks a "method=hexdigest" signature header against the HMAC of the raw payload.
func verifySignature(header string, payload, secret []byte) error {
	if header == "" {
		return fmt.Errorf("missing %s header", signatureHeader)
	}
	method, digest, ok := strings.Cut(header, "=")
	if !ok {
		return fmt.Errorf("malformed %s header", signatureHeader)
	}
	if method != "sha256" {
		return fmt.Errorf("unsupported signature method %q", method)
	}
	got, err := hex.DecodeString(digest)
	if err != nil {
		return fmt.Errorf("signature is not valid hex, %w", err)
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(payload)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return fmt.Errorf("signature mismatch")
	}
	return nil
}
