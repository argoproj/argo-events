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
- [ ] Go compilation, lint, unit tests and existing functional CI.
- [ ] Real Kubernetes reproduction and before/after memory profile with increasing unrelated ConfigMap counts.

The original fork validation Codegen job passed; the initial lint job reported repeated test literals (goconst), addressed in the follow-up test-only commit. The first unit run passed both ConfigMap request-selector tests and the STAN/JetStream management-label tests, but the Service test fixture was missing the ConfigMap REST mapping. The fixture now registers both types. Revalidation and the benchmark are pending. This upstream draft is for CI and review; it does not claim an observed memory reduction. A corresponding issue is pending because issue creation through the current integration returned HTTP 403.

Checklist:

* [ ] My organization is added to [USERS.md](https://github.com/argoproj/argo-events/blob/master/USERS.md). (Not changed as part of this bug fix.)