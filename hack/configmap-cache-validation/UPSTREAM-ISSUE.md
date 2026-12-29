# Controller-manager caches all ConfigMaps, causing excessive memory use in large clusters

**Describe the bug**

In clusters with many ConfigMaps, the Argo Events controller-manager can consume excessive memory and potentially be OOMKilled even when the number of EventBuses is small. The controller currently watches all ConfigMaps in its configured cache scope, although it only needs to enqueue events for ConfigMaps managed by EventBus.

**Root cause (source inspection)**

- [Controller manager cache options](https://github.com/argoproj/argo-events/blob/57185e782f11b8f5b9e9fa7a9d7558619c168d3f/pkg/reconciler/cmd/start.go#L60-L72): namespace scoping is supported, but there is no ConfigMap-specific selector.
- [EventBus ConfigMap watch](https://github.com/argoproj/argo-events/blob/57185e782f11b8f5b9e9fa7a9d7558619c168d3f/pkg/reconciler/cmd/start.go#L137-L142): the watch uses the manager's shared cache. The owner handler filters reconcile requests, not the underlying List/Watch or stored objects. The initial list and ongoing watch therefore include unrelated ConfigMaps across the cluster (or the managed namespace in namespaced mode).
- [EventBus resource labels](https://github.com/argoproj/argo-events/blob/57185e782f11b8f5b9e9fa7a9d7558619c168d3f/pkg/reconciler/eventbus/installer/installer.go#L57-L63): both built-in NATS Streaming and JetStream installers already receive `controller=eventbus-controller` and `eventbus-name` labels, which are applied to generated ConfigMaps.

**To reproduce (proposed controlled test)**

1. Install Argo Events in a disposable Kubernetes cluster in cluster-scoped mode with a fixed controller-manager memory limit.
2. Create a small number of valid EventBuses and record baseline controller memory.
3. Gradually create unrelated ConfigMaps in one or more namespaces, varying their count and payload size. Do not use a ConfigMap resource EventSource for this test.
4. Observe the controller's memory after cache synchronization, and compare it with the number of unrelated ConfigMaps. Repeat with namespaced installation.
5. Compare against a build that limits the ConfigMap cache to EventBus-managed objects.

The unfiltered cache is confirmed by source inspection; quantitative memory measurements and the OOM threshold still need to be established in a reproducible test.

**Expected behavior**

Controller memory attributable to ConfigMap watches should scale primarily with EventBus-managed ConfigMaps, not with the total ConfigMap population of the cluster. EventBus reconciliation and recreation of deleted managed ConfigMaps should continue to work.

**Proposed fix**

Scope only the manager's ConfigMap informer using controller-runtime's per-object cache label selector (e.g. `cache.Options.ByObject` with `controller=eventbus-controller`), while preserving the existing namespace restriction and owner-based enqueue logic. Reuse the existing management label to avoid a new label migration. Carefully validate both STAN and JetStream reconciliation, including existing resources, missing/modified labels and cache-miss behavior, and ensure other resource watches are unchanged.

I would like to work on a fix and add regression coverage.

**Environment**

- Argo Events: current master source at `57185e782f11b8f5b9e9fa7a9d7558619c168d3f`
- Kubernetes version and measured memory profile: to be established in the reproduction.

---
<!-- Issue Author: Don't delete this message to encourage other users to support your issue! -->
**Message from the maintainers**:

If you wish to see this enhancement implemented please add a 👍 reaction to this issue! We often sort issues this way to know what to prioritize.