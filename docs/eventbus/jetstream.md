## Jetstream

[Jetstream](https://docs.nats.io/nats-concepts/jetstream) is the latest streaming server implemented by the NATS community, with improvements from the original NATS Streaming, which [reached end-of-life in June 2023](../eventbus/stan.md) and is deprecated in favor of JetStream.

A simplest Jetstream EventBus example:

```yaml
apiVersion: argoproj.io/v1alpha1
kind: EventBus
metadata:
  name: default
spec:
  jetstream:
    version:
      latest # Do NOT use "latest" but a specific version in your real deployment
      # See: https://argoproj.github.io/argo-events/eventbus/jetstream/#version
```

The example above brings up a Jetstream
[StatefulSet](https://kubernetes.io/docs/concepts/workloads/controllers/statefulset/)
with 3 replicas in the namespace.

## Properties

Check
[here](../APIs.md#argoproj.io/v1alpha1.JetStreamBus)
for the full spec of `jetstream`.

### version

The version number specified in the example above is the release number for the NATS server. We will support some subset of these as we've tried them out and only plan to upgrade them as needed. The list of available versions is managed by the controller manager ConfigMap, which can be updated to support new versions.

```
kubectl get configmap argo-events-controller-config -o yaml
```

Check [here](https://docs.nats.io/nats-concepts/jetstream/streams#configuration) for a list of configurable features per version.

### A more involved example

Another example with more configuration:

```
apiVersion: argoproj.io/v1alpha1
kind: EventBus
metadata:
  name: default
spec:
  jetstream:
    version: latest # Do NOT use "latest" but a specific version in your real deployment
    replicas: 5
    persistence: # optional
        storageClassName: standard
        accessMode: ReadWriteOnce
        volumeSize: 10Gi
    streamConfig: |             # see default values in argo-events-controller-config
      maxAge: 24h
    settings: |
      max_file_store: 1GB       # see default values in argo-events-controller-config
    startArgs:
      - "-D"                    # debug-level logs
```

### Advertising a different client address

By default the NATS servers advertise their pod IPs to clients. If clients reach the EventBus through another
address, for example a load balancer in front of the NATS service when a `jetstreamExotic` EventBus in another
cluster connects to it, set `clientAdvertise` to that `host:port`. It is written to the server configuration
as [`client_advertise`](https://docs.nats.io/running-a-nats-service/configuration#connection-and-domain-settings).

```
apiVersion: argoproj.io/v1alpha1
kind: EventBus
metadata:
  name: default
spec:
  jetstream:
    version: latest # Do NOT use "latest" but a specific version in your real deployment
    clientAdvertise: my-loadbalancer.example.com:4222
```

## Security

For Jetstream, TLS is turned on for all client-server communication as well as between Jetstream nodes. In addition, for client-server communication we by default use password authentication (and because TLS is turned on, the password is encrypted).

The JetStream store on disk is encrypted with a key the controller generates and keeps in the `eventbus-<name>-js-server` Secret. On NATS 2.10 and later the server reads that key from the Secret; a server that was created by an earlier controller release encrypted its store with the literal string `$JS_KEY`, and the configuration names it as `prev_key`, so the store is re-encrypted with the real key on the first start after the upgrade. NATS 2.8 and 2.9 have no `prev_key`, so on those versions the configuration keeps the literal key to leave existing stores readable; move to 2.10 or later to have the generated key used.

### Providing the auth secrets yourself

By default the controller generates the credentials, TLS certificates and encryption key in two Secrets, `eventbus-<name>-js-server` and `eventbus-<name>-js-client-auth`. If both Secrets already exist in the EventBus namespace and aren't owned by the EventBus, for example because they're synced by an external secrets operator, the controller uses them as they are and never regenerates or deletes them. This keeps the credentials stable, so they can be shared with `jetstreamExotic` EventBuses in other clusters.

The two Secrets need the same keys as the generated ones: `auth`, `encryption`, `private-key`, `cert`, `ca-cert`, `cluster-private-key`, `cluster-cert` and `cluster-ca-cert` in the server Secret, and `client-auth` in the client Secret, with the same user and password as in the server's `auth` config. Providing only one of them is an error.

## How it works under the hood

Jetstream has the concept of a Stream, and Subjects (i.e. topics) which are used on a Stream. From the documentation: “Each Stream defines how messages are stored and what the limits (duration, size, interest) of the retention are.” For Argo Events, we have one Stream called "default" with a single set of settings, but we have multiple subjects, each of which is named `default.<eventsourcename>.<eventname>`. Sensors subscribe to the subjects they need using durable consumers.

### Exotic

To use an existing JetStream service instead of having Argo Events manage one,
use `jetstreamExotic`. This is useful when you already have a NATS JetStream
cluster and want Argo Events to connect to it as a client.

```yaml
apiVersion: argoproj.io/v1alpha1
kind: EventBus
metadata:
  name: default
spec:
  jetstreamExotic:
    url: nats://my-nats-server:4222
    accessSecret:
      name: my-secret-name
      key: secret-key
    streamConfig: ""
```

#### Authentication

The `accessSecret` field references a Kubernetes Secret containing the
credentials used to authenticate with the NATS server. When specified, Argo
Events uses basic (username and password) authentication.

The referenced Secret key is mounted into the EventSource and Sensor pods as
`auth.yaml` and parsed as YAML, so it must contain a YAML document with
`username` and `password` fields, not a plain password string:

```yaml
username: argo-events
password: my-nats-password
```

For example, create the Secret:

```bash
cat <<EOF > auth.yaml
username: argo-events
password: my-nats-password
EOF

kubectl create secret generic nats-auth \
  --from-file=auth.yaml=auth.yaml \
  -n argo-events
```

Then reference it in the EventBus:

```yaml
spec:
  jetstreamExotic:
    url: nats://my-nats-server:4222
    accessSecret:
      name: nats-auth
      key: auth.yaml
```

If your NATS server does not require authentication (e.g., running in a
service mesh that provides mTLS, or in a development environment), you can
omit the `accessSecret` field entirely.

#### TLS

When `tls` is configured, Argo Events connects to the NATS server over TLS:

```yaml
spec:
  jetstreamExotic:
    url: nats://my-nats-server:4222
    tls:
      caCertSecret:
        name: nats-tls
        key: ca.crt
      clientCertSecret:
        name: nats-tls
        key: tls.crt
      clientKeySecret:
        name: nats-tls
        key: tls.key
```

#### Stream Configuration

The `streamConfig` field allows you to override the default JetStream stream
settings (e.g., retention policy, max age). If left empty, Argo Events uses
its default stream configuration. See the
[NATS JetStream stream configuration](https://docs.nats.io/nats-concepts/jetstream/streams#configuration)
for available options.
