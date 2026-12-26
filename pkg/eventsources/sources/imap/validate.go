/*
Copyright 2018 The Argoproj Authors.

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

package imap

import (
	"context"
	"fmt"
	"strings"

	"github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
)

// ValidateEventSource validates imap event source
func (listener *EventListener) ValidateEventSource(ctx context.Context) error {
	return validate(&listener.IMAPEventSource)
}

func validate(eventSource *v1alpha1.IMAPEventSource) error {
	if eventSource == nil {
		return v1alpha1.ErrNilEventSource
	}
	if eventSource.HostAddress == "" {
		return fmt.Errorf("hostAddress must be specified")
	}
	if eventSource.Username == nil {
		return fmt.Errorf("username must be specified")
	}
	if eventSource.Password == nil {
		return fmt.Errorf("password must be specified")
	}
	if eventSource.MaxPayloadSize != nil && *eventSource.MaxPayloadSize <= 0 {
		return fmt.Errorf("maxPayloadSize must be greater than 0")
	}
	switch eventSource.Content {
	case "", v1alpha1.IMAPContentEnvelope, v1alpha1.IMAPContentBody:
	default:
		return fmt.Errorf("content must be %q or %q, got %q", v1alpha1.IMAPContentEnvelope, v1alpha1.IMAPContentBody, eventSource.Content)
	}
	if eventSource.MaxBodySize != nil && *eventSource.MaxBodySize <= 0 {
		return fmt.Errorf("maxBodySize must be greater than 0")
	}
	for _, h := range eventSource.Headers {
		if strings.TrimSpace(h) == "" {
			return fmt.Errorf("headers must not contain empty names")
		}
	}
	return nil
}
