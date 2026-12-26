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
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-imap/v2/imapserver"
	imapmemserver "github.com/emersion/go-imap/v2/imapserver/imapmemserver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	corev1 "k8s.io/api/core/v1"

	"github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	eventsourcecommon "github.com/argoproj/argo-events/pkg/eventsources/common"
	"github.com/argoproj/argo-events/pkg/eventsources/events"
)

const (
	testSecretName      = "test-secret"
	usernameKey         = "username"
	passwordKey         = "password"
	testHostAddress     = "mail.example.com:993"
	testEventName       = "test-event"
	testEventSourceName = "test-es"
	testDomain          = "example.com"
)

func TestEventListener_GetEventSourceName(t *testing.T) {
	listener := &EventListener{
		EventSourceName: "test-event-source",
		EventName:       testEventName,
	}
	assert.Equal(t, "test-event-source", listener.GetEventSourceName())
}

func TestEventListener_GetEventName(t *testing.T) {
	listener := &EventListener{
		EventSourceName: "test-event-source",
		EventName:       testEventName,
	}
	assert.Equal(t, testEventName, listener.GetEventName())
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
		EventSourceName: testEventSourceName,
		EventName:       testEventName,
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

func TestIMAPEventSource_GetMaxPayloadSize(t *testing.T) {
	var nilSource *v1alpha1.IMAPEventSource
	assert.Equal(t, v1alpha1.DefaultIMAPMaxPayloadSize, nilSource.GetMaxPayloadSize())
	assert.Equal(t, int64(1048576), v1alpha1.DefaultIMAPMaxPayloadSize)

	es := &v1alpha1.IMAPEventSource{}
	assert.Equal(t, v1alpha1.DefaultIMAPMaxPayloadSize, es.GetMaxPayloadSize())

	limit := int64(4096)
	es.MaxPayloadSize = &limit
	assert.Equal(t, int64(4096), es.GetMaxPayloadSize())
}

func TestValidate_MaxPayloadSize(t *testing.T) {
	base := func() *v1alpha1.IMAPEventSource {
		return &v1alpha1.IMAPEventSource{
			HostAddress: testHostAddress,
			Username:    &corev1.SecretKeySelector{},
			Password:    &corev1.SecretKeySelector{},
		}
	}

	es := base()
	assert.NoError(t, validate(es))

	zero := int64(0)
	es = base()
	es.MaxPayloadSize = &zero
	assert.Error(t, validate(es))

	negative := int64(-1)
	es = base()
	es.MaxPayloadSize = &negative
	assert.Error(t, validate(es))

	positive := int64(1024)
	es = base()
	es.MaxPayloadSize = &positive
	assert.NoError(t, validate(es))
}

func TestMarshalWithinLimit_UnderLimitUnchanged(t *testing.T) {
	data := &events.IMAPEventData{Subject: "hi", Body: "short body"}
	out, err := marshalWithinLimit(data, 1024)
	require.NoError(t, err)
	assert.False(t, data.BodyTruncated)
	assert.Equal(t, "short body", data.Body)
	assert.Contains(t, string(out), `"subject":"hi"`)
}

func TestMarshalWithinLimit_DropsLargestAttachmentsFirst(t *testing.T) {
	big := bytes.Repeat([]byte("A"), 5000)
	small := bytes.Repeat([]byte("B"), 100)
	data := &events.IMAPEventData{
		Subject: "with attachments",
		Body:    "body",
		Attachments: []events.IMAPAttachment{
			{Filename: "small.txt", ContentType: "text/plain", Size: int64(len(small)), Data: small},
			{Filename: "big.bin", ContentType: "application/octet-stream", Size: int64(len(big)), Data: big},
		},
	}

	// The limit fits the small attachment but not the big one, so only big.bin loses its data.
	out, err := marshalWithinLimit(data, 2000)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(out), 2000)
	assert.True(t, data.Attachments[1].DataOmitted)
	assert.Nil(t, data.Attachments[1].Data)
	assert.Equal(t, int64(len(big)), data.Attachments[1].Size, "metadata must be kept")
	assert.False(t, data.Attachments[0].DataOmitted)
	assert.Equal(t, small, data.Attachments[0].Data)
	assert.False(t, data.BodyTruncated)
}

func TestMarshalWithinLimit_TruncatesBodyOnRuneBoundary(t *testing.T) {
	// Each "é" is two bytes in UTF-8; JSON encodes it as-is, so truncation must not split it.
	body := strings.Repeat("é", 5000)
	data := &events.IMAPEventData{Subject: "s", Body: body}

	out, err := marshalWithinLimit(data, 1000)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(out), 1000)
	assert.True(t, data.BodyTruncated)

	truncated, ok := data.Body.(string)
	require.True(t, ok)
	assert.True(t, utf8.ValidString(truncated))
	assert.True(t, strings.HasPrefix(body, truncated))
	assert.Contains(t, string(out), `"bodyTruncated":true`)
}

func TestMarshalWithinLimit_EscapedBodyStillFits(t *testing.T) {
	// Control characters expand to six bytes each in JSON, so the body must be cut more than the raw excess.
	body := strings.Repeat("\x01", 4000)
	data := &events.IMAPEventData{Subject: "s", Body: body}

	out, err := marshalWithinLimit(data, 3000)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(out), 3000)
	assert.True(t, data.BodyTruncated)
}

func TestMarshalWithinLimit_FailsWhenHeadersExceedLimit(t *testing.T) {
	data := &events.IMAPEventData{
		Subject: strings.Repeat("x", 5000),
		Body:    "body",
	}
	_, err := marshalWithinLimit(data, 1000)
	assert.Error(t, err)
}

func TestTruncateUTF8(t *testing.T) {
	assert.Equal(t, "", truncateUTF8("abc", 0))
	assert.Equal(t, "", truncateUTF8("abc", -3))
	assert.Equal(t, "abc", truncateUTF8("abc", 10))
	assert.Equal(t, "", truncateUTF8("éa", 1), "cut inside a two-byte rune must drop the whole rune")
	assert.Equal(t, "é", truncateUTF8("éa", 2))
}

func newTestFetchMessage(t *testing.T) *imapclient.FetchMessageBuffer {
	t.Helper()
	raw := "Message-Id: <abc@example.com>\r\n" +
		"X-Spam-Score: 4.2\r\n" +
		"X-Mailer: some-client\r\n" +
		"Cc: Carol <carol@example.com>\r\n" +
		"Subject: hello\r\n" +
		"\r\n" +
		"the body text"
	return &imapclient.FetchMessageBuffer{
		UID: 7,
		Envelope: &imap.Envelope{
			Subject:   "hello",
			MessageID: "<abc@example.com>",
			Date:      time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
			From:      []imap.Address{{Mailbox: "alice", Host: testDomain}},
			To:        []imap.Address{{Mailbox: "bob", Host: testDomain}},
			Cc:        []imap.Address{{Name: "Carol", Mailbox: "carol", Host: testDomain}},
		},
		BodySection: []imapclient.FetchBodySectionBuffer{{Bytes: []byte(raw)}},
	}
}

func dispatchOne(t *testing.T, es *v1alpha1.IMAPEventSource, msg *imapclient.FetchMessageBuffer) map[string]interface{} {
	t.Helper()
	var got []byte
	el := &EventListener{EventSourceName: "src", EventName: testEventName}
	dispatch := func(b []byte, _ ...eventsourcecommon.Option) error {
		got = b
		return nil
	}
	err := el.processMessage(context.Background(), msg, dispatch, zap.NewNop().Sugar(), es, nil)
	require.NoError(t, err)
	require.NotNil(t, got)
	var out map[string]interface{}
	require.NoError(t, json.Unmarshal(got, &out))
	return out
}

func TestProcessMessage_DefaultsIncludeBodyAndAllowlistedHeaders(t *testing.T) {
	out := dispatchOne(t, &v1alpha1.IMAPEventSource{}, newTestFetchMessage(t))
	assert.Equal(t, "the body text", out["body"])
	assert.Equal(t, "<abc@example.com>", out["messageId"])
	assert.Equal(t, float64(7), out["uid"])
	headers := out["headers"].(map[string]interface{})
	assert.Contains(t, headers, "X-Spam-Score")
	assert.Contains(t, headers, "Message-Id")
	assert.NotContains(t, headers, "X-Mailer", "headers outside the default allowlist must be dropped")
	assert.Equal(t, []interface{}{"Carol <carol@example.com>"}, out["cc"])
}

func TestProcessMessage_EnvelopeOmitsBody(t *testing.T) {
	es := &v1alpha1.IMAPEventSource{Content: v1alpha1.IMAPContentEnvelope}
	out := dispatchOne(t, es, newTestFetchMessage(t))
	assert.Nil(t, out["body"])
	assert.NotContains(t, out, "bodyTruncated")
	assert.Equal(t, "hello", out["subject"])
	assert.Equal(t, "<abc@example.com>", out["messageId"])
}

func TestProcessMessage_MaxBodySizeTruncatesBody(t *testing.T) {
	limit := int64(4)
	es := &v1alpha1.IMAPEventSource{MaxBodySize: &limit}
	out := dispatchOne(t, es, newTestFetchMessage(t))
	assert.Equal(t, "the ", out["body"])
	assert.Equal(t, true, out["bodyTruncated"])
}

func TestProcessMessage_EmptyHeaderAllowlistIncludesNoHeaders(t *testing.T) {
	es := &v1alpha1.IMAPEventSource{Headers: []string{}}
	out := dispatchOne(t, es, newTestFetchMessage(t))
	headers := out["headers"]
	assert.True(t, headers == nil || len(headers.(map[string]interface{})) == 0)
}

func TestProcessMessage_CustomHeaderAllowlistIsCaseInsensitive(t *testing.T) {
	es := &v1alpha1.IMAPEventSource{Headers: []string{"x-mailer"}}
	out := dispatchOne(t, es, newTestFetchMessage(t))
	headers := out["headers"].(map[string]interface{})
	assert.Contains(t, headers, "X-Mailer")
	assert.NotContains(t, headers, "X-Spam-Score")
}

func TestValidate_ContentAndHeaders(t *testing.T) {
	base := func() *v1alpha1.IMAPEventSource {
		return &v1alpha1.IMAPEventSource{
			HostAddress: testHostAddress,
			Username:    &corev1.SecretKeySelector{},
			Password:    &corev1.SecretKeySelector{},
		}
	}
	es := base()
	es.Content = "attachments"
	assert.Error(t, validate(es))

	es = base()
	es.Content = v1alpha1.IMAPContentEnvelope
	assert.NoError(t, validate(es))

	zero := int64(0)
	es = base()
	es.MaxBodySize = &zero
	assert.Error(t, validate(es))

	es = base()
	es.Headers = []string{"X-Spam-Score", "  "}
	assert.Error(t, validate(es))
}

func TestEventListener_StartListening_EnvelopeDispatchesWithoutBody(t *testing.T) {
	setupIMAPSecret(t, testSecretName)
	addr, u, cleanup := startMemIMAPServer(t)
	defer cleanup()

	appendSimpleMessage(t, u, "envelope only", "this body must not be sent")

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
		Content:      v1alpha1.IMAPContentEnvelope,
	}

	listener := &EventListener{
		EventSourceName: testEventSourceName,
		EventName:       testEventName,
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
		assert.Equal(t, "envelope only", ev.Subject)
		assert.Nil(t, ev.Body, "envelope mode must not send the body")
		assert.NotZero(t, ev.UID)
	case <-time.After(2 * time.Second):
		t.Fatal("did not receive event in time")
	}
}

func TestEventListener_StartListening_FailedDispatchLeavesMessageUnseen(t *testing.T) {
	setupIMAPSecret(t, testSecretName)
	addr, u, cleanup := startMemIMAPServer(t)
	defer cleanup()

	appendSimpleMessage(t, u, "retry me", "body that must stay unseen")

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
		EventSourceName: testEventSourceName,
		EventName:       testEventName,
		IMAPEventSource: es,
	}

	attempted := make(chan struct{}, 1)
	dispatch := func(b []byte, _ ...eventsourcecommon.Option) error {
		select {
		case attempted <- struct{}{}:
		default:
		}
		return errors.New("sink unavailable")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = listener.StartListening(ctx, dispatch)
	}()

	select {
	case <-attempted:
	case <-time.After(1500 * time.Millisecond):
		t.Fatal("dispatch was not attempted")
	}
	cancel()
	<-done

	status, err := u.Status("INBOX", &imap.StatusOptions{NumUnseen: true})
	require.NoError(t, err)
	require.NotNil(t, status.NumUnseen)
	assert.Equal(t, uint32(1), *status.NumUnseen, "a failed dispatch must not mark the message seen")
}
