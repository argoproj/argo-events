#!/usr/bin/env python3
"""Compare controller-manager memory on two isolated, disposable kind clusters."""
import argparse
import concurrent.futures
import csv
import hashlib
import json
import os
from pathlib import Path
import shutil
import statistics
import subprocess
import tempfile
import time
import uuid

BASE = "57185e782f11b8f5b9e9fa7a9d7558619c168d3f"
FIX = "cb047d312ec0efd6db64c4626aab0bc6aa6c4bd4"
NS = "argo-events"
LOAD_NS = "cm-benchmark"
LABEL = "argo-events-cache-benchmark=unrelated"
SELECTOR = "app=controller-manager"
CM = "eventbus-benchmark-js-config"
DEPLOY = "deployment/controller-manager"


def run(args, *, env=None, cwd=None, input_text=None, log=None, check=True):
    if log is not None:
        with log.open("a") as out:
            return subprocess.run(args, env=env, cwd=cwd, input=input_text,
                                  text=True, stdout=out, stderr=subprocess.STDOUT,
                                  check=check)
    return subprocess.run(args, env=env, cwd=cwd, input=input_text, text=True,
                          capture_output=True, check=check)


def k(env, *args, input_text=None, check=True):
    return run(["kubectl", "--request-timeout=240s", *args], env=env, input_text=input_text, check=check)


def kjson(env, *args):
    return json.loads(k(env, *args).stdout)


def payload(index, size):
    # Unique, deterministic, ASCII data; avoids artificially compressible payloads.
    return hashlib.shake_256(str(index).encode()).hexdigest((size + 1) // 2)[:size]


def get_items(start, end, size):
    return {
        "apiVersion": "v1",
        "kind": "List",
        "items": [{
            "apiVersion": "v1",
            "kind": "ConfigMap",
            "metadata": {
                "name": f"unrelated-{i:06d}", "namespace": LOAD_NS,
                "labels": {"argo-events-cache-benchmark": "unrelated"}
            },
            "data": {"payload": payload(i, size)},
        } for i in range(start, end)]
    }


def create_unrelated(env, start, count, size, workers):
    def batch(a, b):
        k(env, "-n", LOAD_NS, "create", "-f", "-",
          input_text=json.dumps(get_items(a, b, size)))
    with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as pool:
        jobs = [pool.submit(batch, a, min(a + 100, count))
                for a in range(start, count, 100)]
        for job in jobs:
            job.result()
    # Server-side table presentation; avoid materializing ConfigMap payloads in Python.
    actual = k(env, "-n", LOAD_NS, "get", "configmaps", "-l", LABEL,
               "--no-headers").stdout.splitlines()
    actual = len([row for row in actual if row.strip()])
    if actual != count:
        raise RuntimeError(f"Expected {count} load ConfigMaps, observed {actual}")


def pod_status(env):
    return kjson(env, "-n", NS, "get", "pods", "-l", SELECTOR, "-o", "json")


def controller_state(pods):
    active = [p for p in pods["items"] if not p["metadata"].get("deletionTimestamp")]
    if len(active) != 1:
        raise RuntimeError(f"Expected one active controller pod; found {len(active)}")
    pod = active[0]
    containers = [c for c in pod.get("status", {}).get("containerStatuses", [])
                  if c["name"] == "controller-manager"]
    if not containers or not containers[0].get("ready"):
        raise RuntimeError("Controller container is not ready")
    return pod, containers[0]


def oom_observed(pods):
    for pod in pods.get("items", []):
        for c in pod.get("status", {}).get("containerStatuses", []):
            if c.get("name") != "controller-manager":
                continue
            for state in ("state", "lastState"):
                if c.get(state, {}).get("terminated", {}).get("reason") == "OOMKilled":
                    return True
    return False


def read_memory(env, pod):
    node = pod["spec"]["nodeName"]
    uid = pod["metadata"]["uid"]
    stats = kjson(env, "get", "--raw", f"/api/v1/nodes/{node}/proxy/stats/summary")
    for p in stats["pods"]:
        if p["podRef"]["uid"] != uid:
            continue
        for container in p["containers"]:
            if container["name"] == "controller-manager":
                mem = container["memory"]
                if "workingSetBytes" not in mem:
                    raise RuntimeError("Kubelet did not report workingSetBytes")
                return mem
    raise RuntimeError("Controller pod/container not present in kubelet stats")


def confirm_reconcile(env):
    # Readiness is only a health probe, not proof of informer sync. Force a
    # managed CM deletion and require its re-creation as a functional barrier.
    old = kjson(env, "-n", NS, "get", "cm", CM, "-o", "json")
    k(env, "-n", NS, "delete", "cm", CM, "--wait=true")
    deadline = time.monotonic() + 180
    while time.monotonic() < deadline:
        p = k(env, "-n", NS, "get", "cm", CM, "-o", "json", check=False)
        if p.returncode == 0:
            new = json.loads(p.stdout)
            if (new["metadata"]["uid"] != old["metadata"]["uid"] and
                    new["metadata"].get("labels", {}).get("controller") == "eventbus-controller" and
                    any(o.get("kind") == "EventBus" and o.get("controller")
                        for o in new["metadata"].get("ownerReferences", []))):
                return
        time.sleep(2)
    raise RuntimeError("EventBus-managed ConfigMap was not restored after deletion")


def write_csv(path, fields, rows):
    with path.open("w", newline="") as fh:
        writer = csv.DictWriter(fh, fieldnames=fields)
        writer.writeheader()
        writer.writerows(rows)


def diagnostics(env, out, prefix):
    for suffix, args in [
        ("pods.json", ["-n", NS, "get", "pods", "-l", SELECTOR, "-o", "json"]),
        ("events.txt", ["-n", NS, "get", "events", "--sort-by=.lastTimestamp"]),
        ("controller.log", ["-n", NS, "logs", DEPLOY, "-c", "controller-manager", "--tail=300"]),
        ("controller-previous.log", ["-n", NS, "logs", DEPLOY, "-c", "controller-manager",
                                     "--previous", "--tail=300"]),
    ]:
        p = k(env, *args, check=False)
        (out / f"{prefix}-{suffix}").write_text(p.stdout + p.stderr)


def run_variant(args, repo, work, out, variant, sha, samples, stages):
    cluster = f"cm-cache-{variant}-{uuid.uuid4().hex[:8]}"
    source = work / variant
    cfg = work / (cluster + ".kubeconfig")
    env = dict(os.environ, KUBECONFIG=str(cfg))
    added = created = False
    stage_count = None
    try:
        run(["git", "worktree", "add", "--detach", str(source), sha], cwd=repo)
        added = True
        # A new isolated cluster for each version; never use a user's current context.
        if cluster in run(["kind", "get", "clusters"]).stdout.splitlines():
            raise RuntimeError("Cluster name collision")
        command = ["kind", "create", "cluster", "--name", cluster,
                   "--kubeconfig", str(cfg), "--wait", "180s"]
        if args.node_image:
            command += ["--image", args.node_image]
        created = True
        run(command, log=out / f"{variant}-cluster.log")
        if k(env, "config", "current-context").stdout.strip() != f"kind-{cluster}":
            raise RuntimeError("Unexpected kubeconfig context; refusing to mutate it")
        (out / f"{variant}-versions.json").write_text(
            k(env, "version", "-o", "json").stdout)
        # Use exactly the community's developer install path, but only local images.
        run(["make", "start", f"VERSION=bench-{variant}-{sha[:12]}",
             "IMAGE_NAMESPACE=local", "DOCKER_PUSH=false",
             f"IMAGE_IMPORT_CMD=kind load docker-image --name {cluster}"],
            env=env, cwd=source, log=out / f"{variant}-build-install.log")
        k(env, "-n", NS, "set", "resources", DEPLOY, "-c", "controller-manager",
          "--requests=memory=64Mi", f"--limits=memory={args.memory_limit}")
        k(env, "-n", NS, "rollout", "status", DEPLOY, "--timeout=180s")
        k(env, "create", "namespace", LOAD_NS)
        bus = {
            "apiVersion": "argoproj.io/v1alpha1", "kind": "EventBus",
            "metadata": {"name": "benchmark", "namespace": NS},
            "spec": {"jetstream": {"version": "2.14.4"}},
        }
        k(env, "create", "-f", "-", input_text=json.dumps(bus))
        k(env, "-n", NS, "wait", "--for=condition=Deployed",
          "eventbus/benchmark", "--timeout=180s")
        k(env, "-n", NS, "rollout", "status", "statefulset/eventbus-benchmark-js",
          "--timeout=180s")

        previous = 0
        for count in args.counts:
            stage_count = count
            print(f"{variant}: {count} unrelated ConfigMaps", flush=True)
            create_unrelated(env, previous, count, args.payload_bytes, args.workers)
            before = pod_status(env)
            if oom_observed(before):
                raise RuntimeError("OOMKilled observed while loading ConfigMaps")
            # Re-list all objects on a cold start to compare the initial informer cache.
            k(env, "-n", NS, "rollout", "restart", DEPLOY)
            k(env, "-n", NS, "rollout", "status", DEPLOY, "--timeout=180s")
            confirm_reconcile(env)
            time.sleep(args.settle)
            snapshot = pod_status(env)
            if oom_observed(snapshot):
                raise RuntimeError("OOMKilled observed after controller restart")
            pod, status = controller_state(snapshot)
            pod_uid, restarts = pod["metadata"]["uid"], status["restartCount"]
            for index in range(args.samples):
                snapshot = pod_status(env)
                if oom_observed(snapshot):
                    raise RuntimeError("OOMKilled observed during measurement")
                current_pod, current = controller_state(snapshot)
                if current_pod["metadata"]["uid"] != pod_uid or current["restartCount"] != restarts:
                    raise RuntimeError("Controller restarted during measurement")
                # Kubelet may have no sample immediately after pod creation.
                for attempt in range(6):
                    try:
                        memory = read_memory(env, current_pod)
                        break
                    except RuntimeError:
                        if attempt == 5:
                            raise
                        time.sleep(5)
                samples.append({
                    "variant": variant, "commit": sha, "configmaps": count,
                    "payload_bytes": args.payload_bytes, "sample": index + 1,
                    "timestamp": memory.get("time", ""),
                    "pod_uid": pod_uid, "restarts": restarts,
                    "working_set_bytes": memory["workingSetBytes"],
                    "rss_bytes": memory.get("rssBytes", ""),
                    "usage_bytes": memory.get("usageBytes", ""),
                })
                if index < args.samples - 1:
                    time.sleep(args.interval)
            stages.append({"variant": variant, "configmaps": count, "status": "PASS", "detail": ""})
            diagnostics(env, out, f"{variant}-{count}")
            previous = count
            stage_count = None
    except Exception as exc:
        print(f"{variant} failed: {exc}", flush=True)
        is_oom = "OOMKilled observed" in str(exc)
        if created and cfg.exists():
            try:
                is_oom = is_oom or oom_observed(pod_status(env))
                diagnostics(env, out, f"{variant}-{stage_count}-failure")
            except Exception as diag_exc:
                print(f"Diagnostics failed: {diag_exc}", flush=True)
        stages.append({"variant": variant, "configmaps": stage_count if stage_count is not None else "",
                       "status": "OOM_KILLED" if is_oom else "FAILED", "detail": str(exc)})
        if stage_count is not None:
            for count in args.counts:
                if count > stage_count:
                    stages.append({"variant": variant, "configmaps": count,
                                   "status": "SKIPPED", "detail": "Earlier stage failed"})
    finally:
        if created:
            run(["kind", "delete", "cluster", "--name", cluster],
                log=out / f"{variant}-cleanup.log", check=False)
        if added:
            run(["git", "worktree", "remove", "--force", str(source)],
                cwd=repo, log=out / f"{variant}-cleanup.log", check=False)


def summarize(samples, stages):
    result = []
    for stage in stages:
        row = dict(stage)
        values = [int(s["working_set_bytes"]) / 1048576 for s in samples
                  if s["variant"] == stage["variant"] and s["configmaps"] == stage["configmaps"]]
        if stage["status"] == "PASS" and values:
            row.update(samples=len(values), median_working_set_mib=round(statistics.median(values), 2),
                       max_working_set_mib=round(max(values), 2))
        else:
            row.update(samples=len(values), median_working_set_mib="", max_working_set_mib="")
        result.append(row)
    return result


def compare_summaries(summaries):
    table = {(r["variant"], r["configmaps"]): r for r in summaries}
    counts = sorted({r["configmaps"] for r in summaries if isinstance(r["configmaps"], int)})
    comparison = []
    for count in counts:
        baseline = table.get(("baseline", count), {})
        fixed = table.get(("fixed", count), {})
        b = baseline.get("median_working_set_mib", "")
        f = fixed.get("median_working_set_mib", "")
        comparison.append({
            "configmaps": count,
            "baseline_status": baseline.get("status", "UNMEASURED"),
            "fixed_status": fixed.get("status", "UNMEASURED"),
            "baseline_median_mib": b, "fixed_median_mib": f,
            "reduction_percent": round(100 * (b - f) / b, 2) if b and f != "" else "",
        })
    return comparison


def parse_counts(value):
    try:
        counts = [int(x) for x in value.split(",")]
    except ValueError as exc:
        raise argparse.ArgumentTypeError("counts must be comma-separated integers") from exc
    if not counts or counts[0] != 0 or counts != sorted(set(counts)) or counts[-1] > 20000:
        raise argparse.ArgumentTypeError("counts must start at 0, strictly increase, and be <= 20000")
    return counts


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base", default=BASE)
    parser.add_argument("--fix", default=FIX)
    parser.add_argument("--counts", type=parse_counts, default=parse_counts("0,1000,5000,10000"))
    parser.add_argument("--payload-bytes", type=int, default=16384)
    parser.add_argument("--workers", type=int, default=4)
    parser.add_argument("--samples", type=int, default=5)
    parser.add_argument("--interval", type=int, default=10)
    parser.add_argument("--settle", type=int, default=30)
    parser.add_argument("--memory-limit", default="1Gi")
    parser.add_argument("--node-image", default="")
    parser.add_argument("--output", required=True, type=Path)
    args = parser.parse_args()
    if not 1 <= args.payload_bytes <= 65536 or not 1 <= args.workers <= 8:
        parser.error("payload-bytes must be 1..65536; workers must be 1..8")
    if args.samples < 1 or args.interval < 10 or args.settle < 0:
        parser.error("samples >= 1, interval >= 10 seconds, settle >= 0 seconds")
    for exe in ("git", "go", "docker", "kind", "kubectl", "make"):
        if not shutil.which(exe):
            parser.error(f"{exe} is required")
    run(["go", "version"])
    repo = Path(run(["git", "rev-parse", "--show-toplevel"]).stdout.strip())
    for sha in (args.base, args.fix):
        run(["git", "cat-file", "-e", sha + "^{commit}"], cwd=repo)
    out = args.output.resolve()
    out.mkdir(parents=True, exist_ok=False)
    (out / "parameters.json").write_text(json.dumps(vars(args), default=str, indent=2))
    samples, stages = [], []
    with tempfile.TemporaryDirectory(prefix="argo-cm-cache-") as tmp:
        work = Path(tmp)
        for variant, sha in [("baseline", args.base), ("fixed", args.fix)]:
            run_variant(args, repo, work, out, variant, sha, samples, stages)
            write_csv(out / "samples.csv",
                      ["variant", "commit", "configmaps", "payload_bytes", "sample", "timestamp",
                       "pod_uid", "restarts", "working_set_bytes", "rss_bytes", "usage_bytes"], samples)
            summaries = summarize(samples, stages)
            write_csv(out / "summary.csv",
                      ["variant", "configmaps", "status", "detail", "samples",
                       "median_working_set_mib", "max_working_set_mib"], summaries)
            write_csv(out / "comparison.csv",
                      ["configmaps", "baseline_status", "fixed_status", "baseline_median_mib",
                       "fixed_median_mib", "reduction_percent"], compare_summaries(summaries))
    fixed_pass = [s["configmaps"] for s in stages if s["variant"] == "fixed" and s["status"] == "PASS"]
    baseline_errors = [s for s in stages if s["variant"] == "baseline" and s["status"] == "FAILED"]
    return 0 if fixed_pass == args.counts and not baseline_errors else 1


if __name__ == "__main__":
    raise SystemExit(main())
