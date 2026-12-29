# fix: restrict EventBus ConfigMap informer cache

## Summary

The EventBus controller currently watches ConfigMaps using the manager cache without a per-kind selector. In cluster-scoped installations this includes unrelated ConfigMaps across all namespaces. Owner-based enqueue filtering takes place after the informer has received and cached the objects, which can cause excessive memory usage in large clusters.

This change:
- Applies the existing `controller=eventbus-controller` label to ConfigMap List/Watch requests via controller-runtime's `cache.Options.ByObject`, inheriting the existing namespace restriction. Other resource kinds are unchanged.
- Keeps explicit ConfigMap reads uncached so a filtered cache miss does not lead to attempts to create an already-existing object.
- Restores management labels on owned STAN and JetStream ConfigMaps when labels drift, preserving unrelated labels when only management labels need repair. STAN falls back to the deterministic name with an ownership check.
- Adds HTTP-level regression tests for List/Watch selectors and namespace paths, plus installer tests for label drift and ownership.

## Verification

- [x] Inspected relevant upstream controller and installer code at `57185e782f11b8f5b9e9fa7a9d7558619c168d3f`.
- [x] `git diff --check` on the changed files.
- [x] Go compilation, lint, unit tests, code generation, and E2E tests for STAN, JetStream and Kafka passed: [community CI](https://github.com/menglingwei/argo-events/actions/runs/52428730744).
- [x] Actual Kubernetes controlled before/after memory benchmark passed.

**Measured reproduction (Kubernetes v1.34.0, kind v0.30.0, JetStream EventBus)**

Two isolated kind clusters were used with identical workloads and a 1 GiB controller-manager limit. Each unrelated ConfigMap had 16 KiB of data. At each scale, the controller was restarted, cache synchronization was allowed to settle, EventBus ConfigMap recreation was checked, and five container working-set samples were collected at 10-second intervals. Median working set:

| Unrelated ConfigMaps | Upstream (MiB) | Fixed (MiB) | Reduction |
|---:|---:|---:|---:|
| 0 | 20.18 | 20.94 | -3.77% |
| 1,000 | 49.10 | 20.62 | 58.00% |
| 5,000 | 151.61 | 20.68 | 86.36% |
| 10,000 | 259.82 | 20.50 | 92.11% |

All eight stages passed. No OOMKilled occurred at this 1 GiB limit, and all 40 samples reported zero controller restarts; the experiment establishes the excessive memory scaling, not an OOM threshold. Baseline: `57185e782f11b8f5b9e9fa7a9d7558619c168d3f`. Fixed production code: `cb047d312ec0efd6db64c4626aab0bc6aa6c4bd4` (later changes were test-only). [Raw benchmark logs and CSV artifact](https://github.com/menglingwei/argo-events/actions/runs/52427601042), [reproduction script](https://github.com/menglingwei/argo-events/tree/validation/configmap-cache-scale/hack/configmap-cache-validation).


Checklist:

* [ ] My organization is added to [USERS.md](https://github.com/argoproj/argo-events/blob/master/USERS.md). (Not changed as part of this bug fix.)
