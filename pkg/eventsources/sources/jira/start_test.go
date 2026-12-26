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
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	"github.com/argoproj/argo-events/pkg/eventsources/common/webhook"
	"github.com/argoproj/argo-events/pkg/eventsources/events"
)

const testSecret = "It's a Secret to Everybody"

func sign(payload []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(payload)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestVerifySignature(t *testing.T) {
	// Test vector published by Atlassian:
	// https://developer.atlassian.com/cloud/jira/platform/webhooks/#secure-admin-webhooks
	payload := []byte("Hello World!")
	valid := "sha256=a4771c39fbe90f317c7824e83ddef3caae9cb3d976c214ace1f2937e133263c9"

	tests := []struct {
		name    string
		header  string
		payload []byte
		secret  string
		wantErr bool
	}{
		{name: "atlassian test vector", header: valid, payload: payload, secret: testSecret},
		{name: "missing header", header: "", payload: payload, secret: testSecret, wantErr: true},
		{name: "no method prefix", header: "a4771c39", payload: payload, secret: testSecret, wantErr: true},
		{name: "unsupported method", header: "sha1=a4771c39", payload: payload, secret: testSecret, wantErr: true},
		{name: "invalid hex", header: "sha256=zz", payload: payload, secret: testSecret, wantErr: true},
		{name: "tampered payload", header: valid, payload: []byte("Hello World?"), secret: testSecret, wantErr: true},
		{name: "wrong secret", header: valid, payload: payload, secret: "wrong", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := verifySignature(tt.header, tt.payload, []byte(tt.secret))
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// newTestRouter returns an active router whose dispatched events are sent on the returned channel.
func newTestRouter(t *testing.T, eventSource *v1alpha1.JiraEventSource, secret string) (*Router, <-chan []byte) {
	t.Helper()
	route := webhook.GetFakeRoute()
	route.Active = true
	route.DispatchChan = make(chan *webhook.Dispatch)
	dispatched := make(chan []byte, 1)
	go func() {
		for d := range route.DispatchChan {
			dispatched <- d.Data
			d.SuccessChan <- true
		}
	}()
	t.Cleanup(func() { close(route.DispatchChan) })
	return &Router{route: route, jiraEventSource: eventSource, hookSecret: secret}, dispatched
}

func newRequest(body []byte, signature string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/jira", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if signature != "" {
		req.Header.Set(signatureHeader, signature)
	}
	return req
}

func TestHandleRoute(t *testing.T) {
	payload := []byte(`{"webhookEvent":"jira:issue_created","issue":{"key":"TEST-42"}}`)
	eventSource := &v1alpha1.JiraEventSource{
		Events:   []string{"jira:issue_created"},
		Metadata: map[string]string{"team": "platform"},
	}

	t.Run("inactive route is rejected", func(t *testing.T) {
		router, _ := newTestRouter(t, eventSource, "")
		router.route.Active = false
		rec := httptest.NewRecorder()
		router.HandleRoute(rec, newRequest(payload, ""))
		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("missing signature is rejected", func(t *testing.T) {
		router, dispatched := newTestRouter(t, eventSource, testSecret)
		rec := httptest.NewRecorder()
		router.HandleRoute(rec, newRequest(payload, ""))
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
		assert.Empty(t, dispatched)
	})

	t.Run("invalid signature is rejected", func(t *testing.T) {
		router, dispatched := newTestRouter(t, eventSource, testSecret)
		rec := httptest.NewRecorder()
		router.HandleRoute(rec, newRequest(payload, sign(payload, "wrong")))
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
		assert.Empty(t, dispatched)
	})

	t.Run("invalid json is rejected", func(t *testing.T) {
		body := []byte(`not json`)
		router, dispatched := newTestRouter(t, eventSource, testSecret)
		rec := httptest.NewRecorder()
		router.HandleRoute(rec, newRequest(body, sign(body, testSecret)))
		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Empty(t, dispatched)
	})

	t.Run("unsubscribed event is acknowledged but not dispatched", func(t *testing.T) {
		body := []byte(`{"webhookEvent":"jira:issue_deleted"}`)
		router, dispatched := newTestRouter(t, eventSource, testSecret)
		rec := httptest.NewRecorder()
		router.HandleRoute(rec, newRequest(body, sign(body, testSecret)))
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Empty(t, dispatched)
	})

	t.Run("signed event is dispatched with raw body, headers and metadata", func(t *testing.T) {
		router, dispatched := newTestRouter(t, eventSource, testSecret)
		rec := httptest.NewRecorder()
		router.HandleRoute(rec, newRequest(payload, sign(payload, testSecret)))
		require.Equal(t, http.StatusOK, rec.Code)

		var event events.JiraEventData
		require.NoError(t, json.Unmarshal(<-dispatched, &event))
		assert.JSONEq(t, string(payload), string(*event.Body))
		assert.Equal(t, sign(payload, testSecret), event.Headers.Get(signatureHeader))
		assert.Equal(t, map[string]string{"team": "platform"}, event.Metadata)
	})

	t.Run("unsigned event is dispatched when no secret is configured", func(t *testing.T) {
		router, dispatched := newTestRouter(t, &v1alpha1.JiraEventSource{}, "")
		rec := httptest.NewRecorder()
		router.HandleRoute(rec, newRequest(payload, ""))
		require.Equal(t, http.StatusOK, rec.Code)
		assert.NotEmpty(t, <-dispatched)
	})
}
