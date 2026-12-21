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
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"go.uber.org/zap"

	"github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	eventsourcecommon "github.com/argoproj/argo-events/pkg/eventsources/common"
	"github.com/argoproj/argo-events/pkg/eventsources/events"
	"github.com/argoproj/argo-events/pkg/eventsources/sources"
	metrics "github.com/argoproj/argo-events/pkg/metrics"
	"github.com/argoproj/argo-events/pkg/shared/logging"
	sharedutil "github.com/argoproj/argo-events/pkg/shared/util"
)

// EventListener implements Eventing for IMAP event source
type EventListener struct {
	EventSourceName string
	EventName       string
	IMAPEventSource v1alpha1.IMAPEventSource
	Metrics         *metrics.Metrics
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
	return v1alpha1.IMAPEvent
}

// StartListening starts listening events
func (el *EventListener) StartListening(ctx context.Context, dispatch func([]byte, ...eventsourcecommon.Option) error) error {
	log := logging.FromContext(ctx).
		With(logging.LabelEventSourceType, el.GetEventSourceType(), logging.LabelEventName, el.GetEventName())
	defer sources.Recover(el.GetEventName())

	es := &el.IMAPEventSource

	username, err := sharedutil.GetSecretFromVolume(es.Username)
	if err != nil {
		return err
	}
	password, err := sharedutil.GetSecretFromVolume(es.Password)
	if err != nil {
		return err
	}

	mailbox := es.Mailbox
	if mailbox == "" {
		mailbox = "INBOX"
	}

	pollInterval := 30 * time.Second
	if es.PollInterval != "" {
		if d, err := time.ParseDuration(es.PollInterval); err == nil {
			pollInterval = d
		} else {
			log.Warn("invalid pollInterval, using default", zap.Error(err))
		}
	}

	for {
		if ctx.Err() != nil {
			return nil
		}
		if err := el.run(ctx, dispatch, log, es, username, password, mailbox, pollInterval); err != nil {
			log.Error("IMAP event source failed, reconnecting", zap.Error(err))
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(5 * time.Second):
			}
			continue
		}
		return nil
	}
}

// run performs a single connection session.
func (el *EventListener) run(ctx context.Context, dispatch func([]byte, ...eventsourcecommon.Option) error, log *zap.SugaredLogger, es *v1alpha1.IMAPEventSource, username, password, mailbox string, pollInterval time.Duration) error {
	updateCh := make(chan struct{}, 1)
	opts := &imapclient.Options{
		UnilateralDataHandler: &imapclient.UnilateralDataHandler{
			Mailbox: func(data *imapclient.UnilateralDataMailbox) {
				select {
				case updateCh <- struct{}{}:
				default:
				}
			},
		},
	}

	var c *imapclient.Client
	var err error
	if err := sharedutil.DoWithRetry(es.ConnectionBackoff, func() error {
		if es.StartTLS {
			c, err = imapclient.DialTLS(es.HostAddress, opts)
		} else {
			c, err = imapclient.DialInsecure(es.HostAddress, opts)
		}
		if err != nil {
			return fmt.Errorf("failed to dial IMAP server: %w", err)
		}
		if err := c.Login(username, password).Wait(); err != nil {
			c.Close()
			return fmt.Errorf("failed to login: %w", err)
		}
		return nil
	}); err != nil {
		return err
	}
	defer c.Close()

	mbox, err := c.Select(mailbox, nil).Wait()
	if err != nil {
		return fmt.Errorf("failed to select mailbox %s: %w", mailbox, err)
	}
	log.Info("connected to IMAP server", zap.String("mailbox", mailbox), zap.Uint32("numMessages", mbox.NumMessages))

	// Determine starting UID. For UnseenOnly, process existing unseen; otherwise ignore existing.
	lastUID := imap.UID(0)
	if !es.UnseenOnly {
		if data, err := c.UIDSearch(&imap.SearchCriteria{}, &imap.SearchOptions{ReturnMax: true}).Wait(); err == nil {
			lastUID = imap.UID(data.Max)
		}
	}

	idleSupported := true

	for {
		if ctx.Err() != nil {
			return nil
		}

		if err := el.fetchNew(ctx, c, dispatch, log, es, lastUID, &lastUID); err != nil {
			return err
		}

		if idleSupported {
			idleCmd, err := c.Idle()
			if err != nil {
				idleSupported = false
				log.Warn("IDLE not supported, falling back to polling", zap.Error(err))
			} else {
				select {
				case <-ctx.Done():
					_ = idleCmd.Close()
					return nil
				case <-updateCh:
				case <-time.After(pollInterval):
				}
				if err := idleCmd.Close(); err != nil {
					log.Debug("idle close", zap.Error(err))
				}
				continue
			}
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(pollInterval):
		}
	}
}

// fetchNew fetches and dispatches messages with UID greater than lastUID.
func (el *EventListener) fetchNew(ctx context.Context, c *imapclient.Client, dispatch func([]byte, ...eventsourcecommon.Option) error, log *zap.SugaredLogger, es *v1alpha1.IMAPEventSource, lastUID imap.UID, lastUIDPtr *imap.UID) error {
	criteria := &imap.SearchCriteria{}
	if lastUID > 0 {
		uidSet := imap.UIDSet{}
		uidSet.AddRange(lastUID+1, 0)
		criteria.UID = []imap.UIDSet{uidSet}
	}
	if es.UnseenOnly {
		criteria.NotFlag = []imap.Flag{imap.FlagSeen}
	}

	data, err := c.UIDSearch(criteria, nil).Wait()
	if err != nil {
		return fmt.Errorf("uid search failed: %w", err)
	}
	uidSet, _ := data.All.(imap.UIDSet)
	nums, _ := uidSet.Nums()
	if len(nums) == 0 {
		return nil
	}

	// Only fetch what the event will carry: the full message for body mode, headers only for envelope mode.
	fetchOpts := &imap.FetchOptions{
		Envelope:     true,
		UID:          true,
		InternalDate: true,
	}
	if es.GetContent() == v1alpha1.IMAPContentBody {
		fetchOpts.BodyStructure = &imap.FetchItemBodyStructure{}
		// Peek so the server does not set \Seen on fetch: a message is only marked seen after
		// it is dispatched successfully (postProcess), so a failed dispatch is retried on the next poll.
		fetchOpts.BodySection = []*imap.FetchItemBodySection{{Peek: true}}
	} else {
		fetchOpts.BodySection = []*imap.FetchItemBodySection{{Specifier: imap.PartSpecifierHeader, Peek: true}}
	}

	messages, err := c.Fetch(uidSet, fetchOpts).Collect()
	if err != nil {
		return fmt.Errorf("fetch failed: %w", err)
	}

	for _, msg := range messages {
		if msg == nil {
			continue
		}

		var attachments []events.IMAPAttachment
		if es.IncludeAttachments && es.GetContent() == v1alpha1.IMAPContentBody && msg.BodyStructure != nil {
			attachments = el.fetchAttachments(c, msg, log, es.GetMaxPayloadSize())
		}

		if err := el.processMessage(ctx, msg, dispatch, log, es, attachments); err != nil {
			log.Error("failed to process message", zap.Error(err))
			if el.Metrics != nil {
				el.Metrics.EventProcessingFailed(el.GetEventSourceName(), el.GetEventName())
			}
			continue
		}
		if msg.UID > *lastUIDPtr {
			*lastUIDPtr = msg.UID
		}
		el.postProcess(c, msg, es, log)
	}
	return nil
}

// processMessage processes a single IMAP message and dispatches an event
func (el *EventListener) processMessage(ctx context.Context, msg *imapclient.FetchMessageBuffer, dispatch func([]byte, ...eventsourcecommon.Option) error, log *zap.SugaredLogger, es *v1alpha1.IMAPEventSource, attachments []events.IMAPAttachment) error {
	defer func(start time.Time) {
		if el.Metrics != nil {
			el.Metrics.EventProcessingDuration(el.GetEventSourceName(), el.GetEventName(), float64(time.Since(start)/time.Millisecond))
		}
	}(time.Now())

	envelope := msg.Envelope
	if envelope == nil {
		return fmt.Errorf("message envelope is nil")
	}

	var toAddresses []string
	for _, addr := range envelope.To {
		if addr.Name != "" {
			toAddresses = append(toAddresses, fmt.Sprintf("%s <%s>", addr.Name, addr.Addr()))
		} else {
			toAddresses = append(toAddresses, addr.Addr())
		}
	}

	var fromAddress string
	if len(envelope.From) > 0 {
		addr := envelope.From[0]
		if addr.Name != "" {
			fromAddress = fmt.Sprintf("%s <%s>", addr.Name, addr.Addr())
		} else {
			fromAddress = addr.Addr()
		}
	}

	// Parse body and headers from fetched RFC822 content.
	wantBody := es.GetContent() == v1alpha1.IMAPContentBody
	var body string
	headers := make(map[string][]string)
	for _, section := range msg.BodySection {
		data := section.Bytes
		if len(data) == 0 {
			continue
		}
		mr, err := mail.ReadMessage(bytes.NewReader(data))
		if err == nil {
			allowed := allowedHeaderSet(es.GetHeaders())
			for k, v := range mr.Header {
				if allowed[textproto.CanonicalMIMEHeaderKey(k)] {
					headers[k] = v
				}
			}
			if wantBody {
				b, _ := io.ReadAll(mr.Body)
				body = string(b)
			}
		} else if wantBody {
			body = string(data)
		}
		break
	}

	var ccAddresses []string
	for _, addr := range envelope.Cc {
		if addr.Name != "" {
			ccAddresses = append(ccAddresses, fmt.Sprintf("%s <%s>", addr.Name, addr.Addr()))
		} else {
			ccAddresses = append(ccAddresses, addr.Addr())
		}
	}

	eventData := &events.IMAPEventData{
		MessageID:   envelope.MessageID,
		UID:         uint32(msg.UID),
		Subject:     envelope.Subject,
		From:        fromAddress,
		To:          toAddresses,
		Cc:          ccAddresses,
		Headers:     headers,
		Timestamp:   envelope.Date.Format(time.RFC3339),
		Metadata:    es.Metadata,
		Attachments: attachments,
	}
	if wantBody {
		eventData.Body = body
		if es.MaxBodySize != nil && int64(len(body)) > *es.MaxBodySize {
			eventData.Body = truncateUTF8(body, int(*es.MaxBodySize))
			eventData.BodyTruncated = true
		}
	}

	eventBody, err := marshalWithinLimit(eventData, es.GetMaxPayloadSize())
	if err != nil {
		log.Error("failed to marshal the event data", zap.Error(err))
		return err
	}
	if eventData.BodyTruncated || hasOmittedAttachmentData(eventData.Attachments) {
		log.Warn("IMAP event exceeded maxPayloadSize and was reduced",
			zap.String("subject", envelope.Subject),
			zap.Int64("maxPayloadSize", es.GetMaxPayloadSize()),
			zap.Bool("bodyTruncated", eventData.BodyTruncated))
	}

	log.Info("dispatching IMAP event", zap.String("subject", envelope.Subject), zap.String("from", fromAddress))
	if err = dispatch(eventBody); err != nil {
		log.Error("failed to dispatch IMAP event", zap.Error(err))
		return err
	}

	return nil
}

// postProcess performs mailbox post-processing actions (mark seen, delete, move)
// after a message has been successfully dispatched.
func (el *EventListener) postProcess(c *imapclient.Client, msg *imapclient.FetchMessageBuffer, es *v1alpha1.IMAPEventSource, log *zap.SugaredLogger) {
	uidSet := imap.UIDSetNum(msg.UID)

	if es.MarkSeen {
		if _, err := c.Store(uidSet, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagSeen}}, nil).Collect(); err != nil {
			log.Warn("failed to mark message seen", zap.Error(err))
		}
	}

	if es.MoveToMailbox != "" {
		cmd := c.Move(uidSet, es.MoveToMailbox)
		if _, err := cmd.Wait(); err != nil {
			log.Warn("failed to move message", zap.String("mailbox", es.MoveToMailbox), zap.Error(err))
		}
		return // moved message is no longer in this mailbox; skip delete
	}

	if es.Delete {
		if _, err := c.Store(uidSet, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}, nil).Collect(); err != nil {
			log.Warn("failed to mark message deleted", zap.Error(err))
		}
		// We intentionally do not EXPUNGE here to avoid affecting other concurrent sessions.
	}
}

// fetchAttachments finds attachment parts via BodyStructure and fetches their content.
func (el *EventListener) fetchAttachments(c *imapclient.Client, msg *imapclient.FetchMessageBuffer, log *zap.SugaredLogger, maxPayload int64) []events.IMAPAttachment {
	if msg.BodyStructure == nil {
		return nil
	}

	var atts []events.IMAPAttachment
	msg.BodyStructure.Walk(func(path []int, part imap.BodyStructure) bool {
		sp, ok := part.(*imap.BodyStructureSinglePart)
		if !ok {
			return true
		}
		filename := sp.Filename()
		if filename == "" {
			if d := sp.Disposition(); d != nil {
				filename = d.Params["filename"]
			}
		}
		if filename == "" {
			return true
		}

		// An attachment larger than the whole payload limit can never be dispatched, so do not download it.
		if int64(sp.Size) > maxPayload {
			log.Debug("skipping attachment larger than maxPayloadSize", zap.String("filename", filename), zap.Uint32("size", sp.Size))
			atts = append(atts, events.IMAPAttachment{
				Filename:    filename,
				ContentType: sp.MediaType(),
				Size:        int64(sp.Size),
				DataOmitted: true,
			})
			return true
		}

		// fetch this part's body section
		sect := &imap.FetchItemBodySection{Part: path, Peek: true}
		opts := &imap.FetchOptions{BodySection: []*imap.FetchItemBodySection{sect}}
		uidSet := imap.UIDSetNum(msg.UID)
		fetched, err := c.Fetch(uidSet, opts).Collect()
		if err != nil || len(fetched) == 0 {
			log.Debug("failed to fetch attachment section", zap.Error(err), zap.String("filename", filename))
			// still record metadata
			atts = append(atts, events.IMAPAttachment{
				Filename:    filename,
				ContentType: sp.MediaType(),
				Size:        int64(sp.Size),
			})
			return true
		}
		var data []byte
		for _, fmsg := range fetched {
			for _, b := range fmsg.BodySection {
				data = b.Bytes
				break
			}
			if len(data) > 0 {
				break
			}
		}
		decoded, err := decodeTransfer(sp.Encoding, data)
		if err != nil {
			log.Debug("decode attachment failed, using raw", zap.Error(err))
			decoded = data
		}
		atts = append(atts, events.IMAPAttachment{
			Filename:    filename,
			ContentType: sp.MediaType(),
			Size:        int64(sp.Size),
			Data:        decoded,
		})
		return true
	})
	return atts
}

// marshalWithinLimit encodes the event. If the encoding exceeds maxSize it shrinks the event in place:
// attachment data is dropped largest first, then the body is truncated. It returns an error when the
// event still does not fit (for example when the headers alone exceed the limit).
func marshalWithinLimit(data *events.IMAPEventData, maxSize int64) ([]byte, error) {
	eventBody, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	if int64(len(eventBody)) <= maxSize {
		return eventBody, nil
	}

	order := make([]int, len(data.Attachments))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		return len(data.Attachments[order[a]].Data) > len(data.Attachments[order[b]].Data)
	})
	for _, i := range order {
		if int64(len(eventBody)) <= maxSize {
			break
		}
		if len(data.Attachments[i].Data) == 0 {
			continue
		}
		data.Attachments[i].Data = nil
		data.Attachments[i].DataOmitted = true
		if eventBody, err = json.Marshal(data); err != nil {
			return nil, err
		}
	}

	if s, ok := data.Body.(string); ok {
		for int64(len(eventBody)) > maxSize && len(s) > 0 {
			// Removing n raw bytes removes at least n bytes of JSON, so this converges quickly.
			excess := int(int64(len(eventBody)) - maxSize)
			s = truncateUTF8(s, len(s)-excess)
			data.Body = s
			data.BodyTruncated = true
			if eventBody, err = json.Marshal(data); err != nil {
				return nil, err
			}
		}
	}

	if int64(len(eventBody)) > maxSize {
		return nil, fmt.Errorf("event payload is %d bytes after reduction, exceeding maxPayloadSize of %d bytes", len(eventBody), maxSize)
	}
	return eventBody, nil
}

// truncateUTF8 returns at most n bytes of s without splitting a multi-byte character.
func truncateUTF8(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if n >= len(s) {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// allowedHeaderSet returns the canonical header names in the allowlist.
func allowedHeaderSet(names []string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[textproto.CanonicalMIMEHeaderKey(n)] = true
	}
	return set
}

// hasOmittedAttachmentData reports whether any attachment had its data dropped.
func hasOmittedAttachmentData(atts []events.IMAPAttachment) bool {
	for _, a := range atts {
		if a.DataOmitted {
			return true
		}
	}
	return false
}

// decodeTransfer decodes body section data according to Content-Transfer-Encoding.
func decodeTransfer(encoding string, data []byte) ([]byte, error) {
	enc := strings.ToLower(strings.TrimSpace(encoding))
	switch enc {
	case "", "7bit", "8bit", "binary":
		return data, nil
	case "base64":
		// data from fetch may include newlines etc.
		return base64.StdEncoding.DecodeString(string(data))
	case "quoted-printable":
		return io.ReadAll(quotedprintable.NewReader(bytes.NewReader(data)))
	default:
		return data, fmt.Errorf("unknown transfer encoding: %s", encoding)
	}
}
