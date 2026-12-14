"""Publish complete host/VM resource evidence; stop when the task-owned stop file appears."""
import json
import os
import sys
import time
import importlib.util
import shutil
from pathlib import Path

spec = importlib.util.spec_from_file_location("rideforge_resource_sampler", Path(__file__).with_name("stage85b-resource-sampler.py"))
sampler = importlib.util.module_from_spec(spec)
spec.loader.exec_module(sampler)


def host_resource():
    if os.name == "nt":
        return sampler.windows_resource()
    values = {}
    for line in Path("/proc/meminfo").read_text().splitlines():
        key, _, value = line.partition(":")
        if key in {"MemTotal", "MemAvailable"}:
            values[key] = int(value.strip().split()[0]) * 1024
    if {"MemTotal", "MemAvailable"} - values.keys():
        return {}
    return {
        "memory_total_bytes": values["MemTotal"],
        "memory_available_bytes": values["MemAvailable"],
    }


def main():
    target = Path(sys.argv[1])
    stop = Path(sys.argv[2])
    previous_swap = None
    paging_samples = 0
    initial_oom = None
    containers = [f"rideforge-stage9-{role}-1" for role in ("api-1", "api-2", "worker-1", "worker-2", "postgres", "redis", "redpanda")]
    while not stop.exists():
        data = host_resource()
        data["sampled_unix"] = time.time()
        data["host_disk_free_bytes"] = shutil.disk_usage(Path.cwd()).free
        vm = sampler.command(["docker", "exec", "rideforge-stage9-postgres-1", "sh", "-c", "cat /proc/meminfo /proc/vmstat"], timeout=3)
        selected = {"SwapTotal", "SwapFree", "pswpin", "pswpout", "oom_kill"}
        values = {parts[0].rstrip(":"): int(parts[1]) for line in vm.get("stdout", "").splitlines() if len(parts := line.split()) >= 2 and parts[0].rstrip(":") in selected}
        oom = sampler.command(["docker", "inspect", "--format", "{{.State.OOMKilled}}", *containers], timeout=3)
        states = oom.get("stdout", "").splitlines()
        valid = selected.issubset(values) and len(states) == len(containers) and all(state in {"true", "false"} for state in states)
        if valid:
            swap = values["pswpin"] + values["pswpout"]
            paging_samples = paging_samples + 1 if previous_swap is not None and swap - previous_swap > 10240 else 0
            previous_swap = swap
            if initial_oom is None:
                initial_oom = values["oom_kill"]
        data["resource_evidence_valid"] = valid
        data["docker_vm"] = values
        data["container_oom_killed"] = "true" in states or (valid and values["oom_kill"] > initial_oom)
        data["sustained_swap_pressure"] = paging_samples >= 3
        temporary = target.with_suffix(".tmp")
        temporary.write_text(json.dumps(data), encoding="utf-8")
        try:
            temporary.replace(target)
        except PermissionError:
            # Windows readers may briefly deny delete-sharing during replacement.
            # In-place fallback is parsed strictly by the fail-closed reader.
            try:
                target.write_text(json.dumps(data), encoding="utf-8")
            except PermissionError:
                time.sleep(0.1)
                continue
        with target.with_suffix(".jsonl").open("a", encoding="utf-8") as history:
            history.write(json.dumps(data) + "\n")
        time.sleep(2)


if __name__ == "__main__":
    main()
