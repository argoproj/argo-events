# ConfigMap cache scale validation (fork only)

This branch is **not the upstream PR head**. The upstream fix stays at `fix/configmap-informer-cache` (current `72328b901dd9af4c63ac4c987bc5eb0acfeefb9e`). The already-running benchmark is pinned to `cb047d312ec0efd6db64c4626aab0bc6aa6c4bd4`; the subsequent commits change only test string constants and RESTMapper fixture setup, not production code. Baseline is `57185e782f11b8f5b9e9fa7a9d7558619c168d3f`.

## Run on a disposable local environment

Prerequisites: Git, the Go toolchain from upstream go.mod, Docker, Kind, kubectl, GNU make and Python 3. Docker and the machine should have enough RAM/disk for two sequential image builds and the temporary Kubernetes workload. Allow time to pull the upstream container images. Do not point the experiment at a production cluster.

```bash
git clone --branch validation/configmap-cache-scale https://github.com/menglingwei/argo-events.git
cd argo-events
python3 hack/configmap-cache-validation/benchmark.py --output configmap-cache-results
```

This command creates two independently named, disposable Kind clusters, one at a time. It uses the existing upstream `make start` path and an explicit temporary kubeconfig; it does not deploy to an existing cluster. It builds local images without pushing. Both runs use one JetStream 2.14.4 EventBus, one controller replica, a 1 GiB controller memory limit, 0/1,000/5,000/10,000 unrelated ConfigMaps and 16 KiB deterministic unique payloads per object. The benchmark checks each stage's unrelated ConfigMap count, restarts the controller to exercise initial cache sync, and verifies EventBus-managed ConfigMap recreation before taking five memory samples ten seconds apart. It skips subsequent stages when an earlier one fails and still attempts the other version.

For a quick real cluster smoke run, use `--counts 0,20 --payload-bytes 1024 --samples 2`. For repeatability, supply the same immutable Kind node image via `--node-image`. The actual Kubernetes version and commit are recorded by the script. Increase the timeout and resources as appropriate for repeated large-scale experiments.

## Evidence and pass/fail

- `samples.csv`: actual kubelet container working set, optional RSS and usage, pod identity, restart count, timestamps.
- `summary.csv`: per-version count, stage status, median, and maximum working-set MiB for successful samples.
- `comparison.csv`: matched-stage median reduction, only when both stages are measured. OOM is not a numeric value; failed and unmeasured stages stay blank.
- `*-pods.json`, events and controller logs: diagnostic evidence; OOMKilled is reported only when recorded by Kubernetes.
- `parameters.json`, cluster versions and build/install logs: reproduction metadata.

A baseline OOM can be an observed result (not a failure of the fixed build); unexpected baseline failures or any fixed failure cause nonzero exit. The benchmark **does not enforce a preselected numerical memory reduction**. Examine baseline/fixed trends, ensure the fixed controller remains stable and functional, and report measurements without extrapolating beyond the tested configuration. The benchmark does not prove general absence of OOM or isolate the effect of other resource informers.

## CI

The validation branch's push-only benchmark workflow runs separately from the upstream fix. The community's original CI is also triggered on that branch; no workflow changes are included on the upstream fix branch. The initial CI and benchmark workflows have started successfully. Test-only and documentation changes trigger the community CI without restarting a long-running benchmark. If this environment lacks Actions, execute the above locally and retain the generated files.

## Upstream submission

Issue and PR bodies are provided in this folder. Creation through the current GitHub integration returned HTTP 403. The official base is `argoproj/argo-events:master` and compare is `menglingwei:fix/configmap-informer-cache`, **not** this validation branch.

## Verification status

The Python syntax and deterministic payload/count/summary arithmetic were checked locally. Go compiler, Docker and Kind are not available in the current editing environment, so no real cluster benchmark or Go CI has yet completed. No measured reduction is claimed.
