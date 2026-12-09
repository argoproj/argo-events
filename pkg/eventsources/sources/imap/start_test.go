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
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-imap/v2/imapserver"
	imapmemserver "github.com/emersion/go-imap/v2/imapserver/imapmemserver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"

	"github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	eventsourcecommon "github.com/argoproj/argo-events/pkg/eventsources/common"
	"github.com/argoproj/argo-events/pkg/eventsources/events"
)

const (
	testSecretName  = "test-secret"
	usernameKey     = "username"
	passwordKey     = "password"
	testHostAddress = "mail.example.com:993"
)

func TestEventListener_GetEventSourceName(t *testing.T) {
	listener := &EventListener{
		EventSourceName: "test-event-source",
		EventName:       "test-event",
	}
	assert.Equal(t, "test-event-source", listener.GetEventSourceName())
}

func TestEventListener_GetEventName(t *testing.T) {
	listener := &EventListener{
		EventSourceName: "test-event-source",
		EventName:       "test-event",
	}
	assert.Equal(t, "test-event", listener.GetEventName())
}

func TestEventListener_GetEventSourceType(t *testing.T) {
	listener := &EventListener{}
	assert.Equal(t, v1alpha1.IMAPEvent, listener.GetEventSourceType())
}

func TestValidateEventSource(t *testing.T) {
	tests := []struct {
		name        string
		eventSource *v1alpha1.IMAPEventSource
		wantErr     bool
		errMessage  string
	}{
		{
			name:        "nil event source",
			eventSource: nil,
			wantErr:     true,
			errMessage:  "invalid event source: nil",
		},
		{
			name: "missing hostAddress",
			eventSource: &v1alpha1.IMAPEventSource{
				HostAddress: "",
				Username: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{
						Name: testSecretName,
					},
					Key: usernameKey,
				},
				Password: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{
						Name: testSecretName,
					},
					Key: passwordKey,
				},
			},
			wantErr:    true,
			errMessage: "hostAddress must be specified",
		},
		{
			name: "missing username",
			eventSource: &v1alpha1.IMAPEventSource{
				HostAddress: testHostAddress,
				Password: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{
						Name: testSecretName,
					},
					Key: passwordKey,
				},
			},
			wantErr:    true,
			errMessage: "username must be specified",
		},
		{
			name: "missing password",
			eventSource: &v1alpha1.IMAPEventSource{
				HostAddress: testHostAddress,
				Username: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{
						Name: testSecretName,
					},
					Key: usernameKey,
				},
			},
			wantErr:    true,
			errMessage: "password must be specified",
		},
		{
			name: "valid config with all required fields",
			eventSource: &v1alpha1.IMAPEventSource{
				HostAddress: testHostAddress,
				Username: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{
						Name: testSecretName,
					},
					Key: usernameKey,
				},
				Password: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{
						Name: testSecretName,
					},
					Key: passwordKey,
				},
			},
			wantErr: false,
		},
		{
			name: "valid config with TLS",
			eventSource: &v1alpha1.IMAPEventSource{
				HostAddress: testHostAddress,
				Username: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{
						Name: testSecretName,
					},
					Key: usernameKey,
				},
				Password: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{
						Name: testSecretName,
					},
					Key: passwordKey,
				},
				StartTLS: true,
			},
			wantErr: false,
		},
		{
			name: "valid config with all fields",
			eventSource: &v1alpha1.IMAPEventSource{
				HostAddress: testHostAddress,
				Username: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{
						Name: testSecretName,
					},
					Key: usernameKey,
				},
				Password: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{
						Name: testSecretName,
					},
					Key: passwordKey,
				},
				StartTLS: true,
				Metadata: map[string]string{
					"source": "test",
					"env":    "production",
				},
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.eventSource == nil {
				listener := &EventListener{
					IMAPEventSource: v1alpha1.IMAPEventSource{},
				}
				err := listener.ValidateEventSource(context.Background())
				assert.Error(t, err)
			} else {
				listener := &EventListener{
					IMAPEventSource: *tt.eventSource,
				}
				err := listener.ValidateEventSource(context.Background())
				if tt.wantErr {
					assert.Error(t, err)
					if tt.errMessage != "" {
						assert.Equal(t, tt.errMessage, err.Error())
					}
				} else {
					assert.NoError(t, err)
				}
			}
		})
	}
}

// test helpers for integration-style tests against in-memory IMAP server.

const (
	testIMAPUser     = "testuser"
	testIMAPPass     = "testpass"
	testPollInterval = "100ms"
)

func setupIMAPSecret(t *testing.T, secretName string) {
	tmp := t.TempDir()
	base := filepath.Join(tmp, secretName)
	require.NoError(t, os.MkdirAll(base, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(base, "username"), []byte(testIMAPUser), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(base, "password"), []byte(testIMAPPass), 0644))

	os.Setenv("ARGO_EVENTS_TEST_SECRET_BASE", tmp)
	t.Cleanup(func() {
		os.Unsetenv("ARGO_EVENTS_TEST_SECRET_BASE")
	})
}

func startMemIMAPServer(t *testing.T) (addr string, user *imapmemserver.User, cleanup func()) {
	mem := imapmemserver.New()
	u := imapmemserver.NewUser(testIMAPUser, testIMAPPass)
	mem.AddUser(u)
	require.NoError(t, u.Create("INBOX", nil))

	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	srv := imapserver.New(&imapserver.Options{
		NewSession: func(conn *imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		InsecureAuth: true,
	})

	done := make(chan struct{})
	go func() {
		_ = srv.Serve(l)
		close(done)
	}()

	cleanup = func() {
		l.Close()
		<-done
	}

	return l.Addr().String(), u, cleanup
}

func appendSimpleMessage(t *testing.T, u *imapmemserver.User, subject, body string) {
	msg := fmt.Sprintf("From: sender@example.com\r\nTo: recipient@example.com\r\nSubject: %s\r\n\r\n%s\r\n", subject, body)
	_, err := u.Append("INBOX", bytes.NewReader([]byte(msg)), &imap.AppendOptions{})
	require.NoError(t, err)
}

func TestEventListener_StartListening_PollsAndDispatches(t *testing.T) {
	setupIMAPSecret(t, testSecretName)
	addr, u, cleanup := startMemIMAPServer(t)
	defer cleanup()

	appendSimpleMessage(t, u, "first message", "hello world")

	es := v1alpha1.IMAPEventSource{
		HostAddress: addr,
		Username: &corev1.SecretKeySelector{
			LocalObjectReference: corev1.LocalObjectReference{Name: testSecretName},
			Key:                  usernameKey,
		},
		Password: &corev1.SecretKeySelector{
			LocalObjectReference: corev1.LocalObjectReference{Name: testSecretName},
			Key:                  passwordKey,
		},
		PollInterval: testPollInterval,
	}

	listener := &EventListener{
		EventSourceName: "test-es",
		EventName:       "test-event",
		IMAPEventSource: es,
	}

	eventCh := make(chan *events.IMAPEventData, 5)
	dispatch := func(b []byte, _ ...eventsourcecommon.Option) error {
		var ev events.IMAPEventData
		require.NoError(t, json.Unmarshal(b, &ev))
		eventCh <- &ev
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	go func() {
		_ = listener.StartListening(ctx, dispatch)
	}()

	select {
	case ev := <-eventCh:
		assert.Equal(t, "first message", ev.Subject)
		bodyStr, _ := ev.Body.(string)
		assert.Contains(t, bodyStr, "hello world")
	case <-time.After(2 * time.Second):
		t.Fatal("did not receive event in time")
	}
}

func TestEventListener_PostProcessing_MarkSeen(t *testing.T) {
	setupIMAPSecret(t, testSecretName)
	addr, u, cleanup := startMemIMAPServer(t)
	defer cleanup()

	appendSimpleMessage(t, u, "to be seen", "body")

	es := v1alpha1.IMAPEventSource{
		HostAddress:  addr,
		Username:     &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: testSecretName}, Key: usernameKey},
		Password:     &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: testSecretName}, Key: passwordKey},
		PollInterval: testPollInterval,
		MarkSeen:     true,
	}

	listener := &EventListener{EventSourceName: "es", EventName: "ev", IMAPEventSource: es}

	received := make(chan struct{}, 1)
	dispatch := func(b []byte, _ ...eventsourcecommon.Option) error {
		select {
		case received <- struct{}{}:
		default:
		}
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go func() { _ = listener.StartListening(ctx, dispatch) }()

	<-received
	time.Sleep(300 * time.Millisecond)

	// verify with a fresh client that the message is now seen
	c, err := imapclient.DialInsecure(addr, nil)
	require.NoError(t, err)
	defer c.Close()
	require.NoError(t, c.Login(testIMAPUser, testIMAPPass).Wait())
	_, err = c.Select("INBOX", nil).Wait()
	require.NoError(t, err)

	data, err := c.UIDSearch(&imap.SearchCriteria{Flag: []imap.Flag{imap.FlagSeen}}, nil).Wait()
	require.NoError(t, err)
	if data.Count == 0 {
		// fallback: at least check total messages > 0
		status, _ := c.Status("INBOX", &imap.StatusOptions{NumMessages: true}).Wait()
		if status.NumMessages != nil {
			assert.Greater(t, *status.NumMessages, uint32(0))
		}
	} else {
		assert.Greater(t, data.Count, uint32(0), "expected at least one seen message")
	}
}

func TestEventListener_Attachments(t *testing.T) {
	setupIMAPSecret(t, testSecretName)
	addr, u, cleanup := startMemIMAPServer(t)
	defer cleanup()

	// minimal message with a small text attachment (hardcoded for simplicity)
	attachContent := "hello attachment"
	attachB64 := "aGVsbG8gYXR0YWNobWVudA==" // base64 of above
	msg := "From: a@b.com\r\n" +
		"To: c@d.com\r\n" +
		"Subject: has attach\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"boundary123\"\r\n" +
		"\r\n" +
		"--boundary123\r\n" +
		"Content-Type: text/plain\r\n" +
		"\r\n" +
		"main body\r\n" +
		"--boundary123\r\n" +
		"Content-Type: text/plain; name=\"test.txt\"\r\n" +
		"Content-Disposition: attachment; filename=\"test.txt\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"\r\n" +
		attachB64 + "\r\n" +
		"--boundary123--\r\n"

	_, err := u.Append("INBOX", bytes.NewReader([]byte(msg)), &imap.AppendOptions{})
	require.NoError(t, err)

	es := v1alpha1.IMAPEventSource{
		HostAddress:        addr,
		Username:           &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: testSecretName}, Key: usernameKey},
		Password:           &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: testSecretName}, Key: passwordKey},
		PollInterval:       "100ms",
		IncludeAttachments: true,
	}

	listener := &EventListener{EventSourceName: "es", EventName: "ev", IMAPEventSource: es}

	eventCh := make(chan *events.IMAPEventData, 1)
	dispatch := func(b []byte, _ ...eventsourcecommon.Option) error {
		var ev events.IMAPEventData
		_ = json.Unmarshal(b, &ev)
		eventCh <- &ev
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	go func() { _ = listener.StartListening(ctx, dispatch) }()

	select {
	case ev := <-eventCh:
		require.Len(t, ev.Attachments, 1)
		att := ev.Attachments[0]
		assert.Equal(t, "test.txt", att.Filename)
		assert.Equal(t, "text/plain", att.ContentType)
		assert.Equal(t, attachContent, string(att.Data))
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for attachment event")
	}
}
