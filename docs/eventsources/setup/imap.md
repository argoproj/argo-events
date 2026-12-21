# IMAP

IMAP event-source monitors email messages in an IMAP mailbox and triggers workloads when new emails arrive.

## Event Structure

The structure of an event dispatched by the event-source over the eventbus looks like following,

        {
            "context": {
              "type": "type_of_event_source",
              "specversion": "cloud_events_version",
              "source": "name_of_the_event_source",
              "id": "unique_event_id",
              "time": "event_time",
              "datacontenttype": "type_of_data",
              "subject": "name_of_the_configuration_within_event_source"
            },
            "data": {
              "subject": "Email subject line",
              "messageId": "<message-id@example.com>",
              "uid": 1234,
              "from": "sender@example.com",
              "to": ["recipient1@example.com", "recipient2@example.com"],
              "cc": ["copy@example.com"],
              "body": "",
              "bodyTruncated": false,
              "headers": {},
              "timestamp": "2025-07-01T13:45:30Z",
              "metadata": {}
            }
        }

`messageId` and `uid` identify the message on the server. `uid` is unique within the mailbox. With `content: envelope`, `body` is `null` and `bodyTruncated` is absent. `bodyTruncated` is only set when `maxBodySize` cut the body short. Attachments are included only with `content: body`, and `dataOmitted` is set on any attachment whose data was dropped to meet `maxPayloadSize`.

## Specification

IMAP event-source specification is available [here](../../APIs.md#argoproj.io/v1alpha1.IMAPEventSource).

## Setup

1. Create a secret to store IMAP credentials.

        kubectl apply -n argo-events -f https://raw.githubusercontent.com/argoproj/argo-events/stable/examples/event-sources/imap-secret.yaml

   **Note**: Update the secret with your actual credentials. For Gmail, you'll need to use an App Password instead of your regular password. See [Gmail App Passwords](https://support.google.com/accounts/answer/185833) for details.

1. Install the event source in the `argo-events` namespace.

        kubectl apply -n argo-events -f https://raw.githubusercontent.com/argoproj/argo-events/stable/examples/event-sources/imap.yaml

1. The event-source will start monitoring the INBOX for new emails. It uses IMAP IDLE for real-time notifications when supported, otherwise falls back to polling every 30 seconds. Let's create the sensor.

        kubectl apply -n argo-events -f https://raw.githubusercontent.com/argoproj/argo-events/stable/examples/sensors/imap.yaml

1. Once the sensor pod is in running state, send an email to the configured email address to trigger the workflow.

## Configuration

### Required Fields

- `hostAddress`: IMAP server address with port (e.g., `mail.gmail.com:993`)
- `username`: Reference to Kubernetes secret containing the email username
- `password`: Reference to Kubernetes secret containing the email password

### Optional Fields

- `startTLS`: Enable TLS connection (default: `false`)
- `mailbox`: Mailbox to monitor (default: `INBOX`)
- `pollInterval`: Interval between polls, e.g. `30s` (default: `30s`)
- `markSeen`: Mark messages as seen after they are processed (default: `false`)
- `unseenOnly`: Only process messages that are not yet seen (default: `false`)
- `delete`: Delete the message (set \Deleted flag) after successful dispatch (default: `false`)
- `moveToMailbox`: Move the message to this mailbox after successful dispatch (default: none)
- `includeAttachments`: Fetch and include attachment data (base64) in the event (default: `false`; use sparingly for large files)
- `content`: What each event carries: `body` (default) or `envelope`. `envelope` sends identifiers and headers only, with no body and no attachments.
- `maxBodySize`: Maximum size in bytes of the body when `content` is `body`. Longer bodies are truncated on a UTF-8 boundary and the event gets `bodyTruncated: true` (default: unset, limited only by `maxPayloadSize`)
- `headers`: Allowlist of message headers, matched case-insensitively, included in each event. An empty list includes no headers. (default: `Message-Id`, `In-Reply-To`, `References`, `Date`, `Reply-To`, `Content-Type`, `X-Spam-Score`, `X-Spam-Flag`, `X-Spam-Status`, `X-Spam-Level`, `Authentication-Results`)
- `maxPayloadSize`: Maximum size in bytes of a dispatched event; see [Payload Size Limit](#payload-size-limit) (default: `1048576` (1MB))
- `connectionBackoff`: Backoff configuration for connection retries
- `metadata`: Static metadata to include in all events
- `filter`: Event filtering configuration

### Payload Size Limit

Every dispatched event is kept within `maxPayloadSize` bytes so it fits the event bus. The default of 1MB matches the default maximum payload of NATS and JetStream; set a lower value if your event bus is configured with a smaller limit.

When an email's event exceeds the limit, the event source reduces it in this order:

1. Attachment data is dropped, largest attachment first. The attachment keeps its `filename`, `contentType` and `size`, and gets `dataOmitted: true`.
2. The body is truncated and the event gets `bodyTruncated: true`.

Attachments larger than `maxPayloadSize` are not downloaded at all. If the subject and headers alone exceed the limit, the message is not dispatched and the failure is logged.

### Real-time Notifications

The IMAP event source automatically uses **IMAP IDLE** for real-time email notifications when the server supports it. This provides immediate event triggering when new emails arrive, rather than waiting for the next polling interval.

- **IDLE supported**: Events are triggered instantly when emails arrive
- **IDLE not supported**: Falls back to polling every 30 seconds
- **Automatic detection**: No configuration needed - the event source detects server capabilities

### Example Configuration

```yaml
apiVersion: argoproj.io/v1alpha1
kind: EventSource
metadata:
  name: imap
spec:
  imap:
    example:
      hostAddress: mail.gmail.com:993
      startTLS: true
      username:
        name: imap-secret
        key: username
      password:
        name: imap-secret
        key: password
      metadata:
        source: imap-eventsource
```

## Provider-Specific Configuration

### Gmail
- **Host**: `imap.gmail.com:993`
- **TLS**: Required (`startTLS: true`)
- **Authentication**: Use App Passwords (not regular password)

### Outlook/Hotmail
- **Host**: `outlook.office365.com:993`
- **TLS**: Required (`startTLS: true`)

### Yahoo Mail
- **Host**: `imap.mail.yahoo.com:993`
- **TLS**: Required (`startTLS: true`)

## Security Considerations

1. **Always use TLS**: Set `startTLS: true` for production deployments
2. **Use App Passwords**: For Gmail and other providers that support 2FA
3. **Secret Management**: Store credentials in Kubernetes secrets, never in plain text
4. **Limited Scope**: Consider using dedicated email accounts for automation

## Troubleshoot

1. **Connection Issues**: Verify the hostname and port are correct for your email provider
2. **Authentication Failures**:
    - Ensure you're using the correct credentials
   - For Gmail, use App Passwords instead of regular passwords
   - Check if 2FA is enabled and properly configured
3. **No Events Generated**:
    - Check if new emails are actually arriving in the INBOX
   - Verify the event source pod logs for any errors
   - Ensure the sensor is properly configured to listen for IMAP events

Please read the [FAQ](https://argoproj.github.io/argo-events/FAQ/) for additional troubleshooting guidance.