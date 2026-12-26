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
	"github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	"github.com/argoproj/argo-events/pkg/eventsources/common/webhook"
	metrics "github.com/argoproj/argo-events/pkg/metrics"
)

// EventListener implements Eventing for Jira event source
type EventListener struct {
	EventSourceName string
	EventName       string
	JiraEventSource v1alpha1.JiraEventSource
	Metrics         *metrics.Metrics
}

// Router contains information about a REST endpoint
type Router struct {
	// route holds information to process an incoming request
	route *webhook.Route
	// jiraEventSource is the event source which refers to configuration required to consume events from Jira
	jiraEventSource *v1alpha1.JiraEventSource
	// hookSecret is the secret used to verify the X-Hub-Signature header, empty if verification is disabled
	hookSecret string
}
