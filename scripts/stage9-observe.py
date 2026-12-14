"""Read-only Stage 9 measurements. Contains no credentials, request bodies or IDs."""
import argparse
import importlib.util
import json
import time
import math
import urllib.request
from pathlib import Path

guard_spec = importlib.util.spec_from_file_location("stage9_guard", Path(__file__).with_name("stage9-memory-guard.py"))
guard = importlib.util.module_from_spec(guard_spec)
guard_spec.loader.exec_module(guard)

spec = importlib.util.spec_from_file_location("rideforge_sampler", Path(__file__).with_name("stage85b-resource-sampler.py"))
sampler = importlib.util.module_from_spec(spec)
spec.loader.exec_module(sampler)


def collect(database):
    item = {"sampled_unix": time.time(), "host": guard.host_resource(), "roles": {}}
    for role, port in [("api1", 18191), ("api2", 18192), ("worker1", 18193), ("worker2", 18194)]:
        try:
            with urllib.request.urlopen(f"http://127.0.0.1:{port}/metrics", timeout=2) as response:
                lines = response.read().decode().splitlines()
            item["roles"][role] = {parts[0]: (value if math.isfinite(value := float(parts[1])) else None) for line in lines if not line.startswith("#") and len(parts := line.split()) == 2 and not parts[0].split("{")[0].endswith("_created")}
        except Exception as error:
            item["roles"][role] = {"error": type(error).__name__}
    result = sampler.command(["docker", "stats", "--no-stream", "--format", "{{json .}}", *[f"rideforge-stage9-{role}-1" for role in ("api-1", "api-2", "worker-1", "worker-2", "postgres", "redis", "redpanda")]])
    item["containers"] = [json.loads(line) for line in result.get("stdout", "").splitlines()]
    result = sampler.command(["docker", "exec", "rideforge-stage9-postgres-1", "psql", "-U", "postgres", "-d", database, "-Atc", sampler.PG_QUERY])
    try:
        item["postgres"] = json.loads(result["stdout"])
    except (KeyError, ValueError):
        item["postgres"] = {"error": "query_failed"}
    result = sampler.command(["docker", "exec", "rideforge-stage9-redis-1", "redis-cli", "INFO"])
    selected = {"used_memory", "used_memory_rss", "connected_clients", "total_commands_processed", "instantaneous_ops_per_sec", "used_cpu_sys", "used_cpu_user", "evicted_keys", "rejected_connections", "total_error_replies"}
    item["redis"] = {key: value.strip() for line in result.get("stdout", "").splitlines() if (key := line.partition(":")[0]) in selected for value in [line.partition(":")[2]]}
    item["collection_seconds"] = time.time() - item["sampled_unix"]
    return item


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--database", required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--stop", type=Path, required=True)
    args = parser.parse_args()
    if not args.database.startswith("stage9_"):
        raise ValueError("only disposable Stage 9 databases are supported")
    with args.output.open("x", encoding="utf-8") as output:
        while not args.stop.exists():
            output.write(json.dumps(collect(args.database)) + "\n")
            output.flush()
            time.sleep(3)


if __name__ == "__main__":
    main()
