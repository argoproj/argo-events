# Jira

Jira event-source listens to Jira webhook notifications and helps sensor trigger the workloads on events.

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
                   "body": "Body is the Jira webhook payload",
                   "headers": "Headers from the Jira webhook request",
                   "metadata": "Metadata configured on the event source, if any"
                }
            }

## Specification

Jira event-source specification is available [here](../../APIs.md#argoproj.io/v1alpha1.JiraEventSource). <br />
Example event-source yaml file is [here](https://github.com/argoproj/argo-events/blob/master/examples/event-sources/jira.yaml).

## Setup

1.  Generate a webhook secret and store it in a K8s secret called `jira-webhook`.

        kubectl create secret generic jira-webhook -n argo-events --from-literal=secret=<webhook-secret>

1.  The event-source for Jira creates a pod and exposes it via service.
    The name for the service is in `<event-source-name>-eventsource-svc` format.
    You will need to create an Ingress or OpenShift Route for the event-source service so that it can be reached from Jira.
    You can find more information on Ingress or Route online.

1.  Create the event source by running the following command.

        kubectl apply -n argo-events -f https://raw.githubusercontent.com/argoproj/argo-events/stable/examples/event-sources/jira.yaml

1.  In Jira, go to **Settings > System > WebHooks** and create a webhook.
    Set the URL to the externally reachable address of the event-source endpoint (e.g. `https://<host>/jira`),
    paste the same value into the **Secret** field, and select the events you want to receive.
    Refer to the [Jira webhook documentation](https://developer.atlassian.com/cloud/jira/platform/webhooks/) for details.

1.  Create the sensor by running the following command. It logs every issue created or updated event.

        kubectl apply -n argo-events -f https://raw.githubusercontent.com/argoproj/argo-events/stable/examples/sensors/jira.yaml

1.  Create or update an issue in Jira and inspect the sensor pod logs.

## Signature verification

When `webhookSecret` is set, Jira signs the raw request body with HMAC-SHA256 and sends it in the
`X-Hub-Signature` header as `sha256=<hex digest>`. Requests with a missing or invalid signature are rejected
with `401 Unauthorized`. If the referenced secret is empty, the event-source fails to start rather than
accepting unsigned requests.

Only Jira admin webhooks are signed this way. Webhooks registered by Connect apps or OAuth 2.0 apps authenticate
with a JWT instead and are not supported.

## Troubleshoot

Please read the [FAQ](https://argoproj.github.io/argo-events/FAQ/).
