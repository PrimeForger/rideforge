#!/usr/bin/env python3
"""Isolated local fault diagnostics using the existing guarded workload runner.

Never targets another project or lowers the runner's resource guards. A workload
error during an injected outage is recorded, not relabeled a healthy-load pass.
"""
import argparse
from datetime import datetime, timezone
import json
from pathlib import Path
import subprocess
import time
import urllib.request

PROJECT = "rideforge-readiness"
QUERY = """BEGIN READ ONLY; SET LOCAL statement_timeout='2s';
SELECT json_build_object('at',clock_timestamp(),
'rides',(SELECT json_agg(row_to_json(t)) FROM (SELECT id,status,dispatch_attempt,created_at,updated_at FROM rides ORDER BY created_at) t),
'offers',(SELECT json_agg(row_to_json(t)) FROM (SELECT ride_id,driver_id,status,attempt,created_at,expires_at FROM ride_driver_offers ORDER BY created_at) t),
'outbox',(SELECT json_agg(row_to_json(t)) FROM (SELECT aggregate_id,event_type,created_at,processed_at,published,claim_token,claimed_until,next_attempt_at FROM outbox_events ORDER BY publication_order) t),
'conflicts',(SELECT count(*) FROM (SELECT driver_id FROM rides WHERE status IN ('ACCEPTED','ARRIVED','STARTED') GROUP BY driver_id HAVING count(*)>1) t));COMMIT;"""


def utc():
    return datetime.now(timezone.utc).isoformat()


def command(args, timeout=15):
    try:
        p = subprocess.run(args, capture_output=True, text=True, timeout=timeout)
        return {"exit_code": p.returncode, "stdout": p.stdout.strip(), "stderr": p.stderr.strip()}
    except subprocess.TimeoutExpired:
        return {"error": "command_timeout"}


def last_sample(path):
    try:
        for line in reversed(path.read_text(encoding="utf-8-sig").splitlines()[-2:]):
            try:
                return json.loads(line)
            except ValueError:
                pass
    except OSError:
        pass
    return None


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--fault", choices=["worker_kill", "worker_restart", "both_pause", "broker", "redis", "postgres", "redis_delay", "both_stop", "overlap"], required=True)
    p.add_argument("--disposable", action="store_true")
    p.add_argument("--attempt", type=int, choices=[1, 2, 3], default=1)
    args = p.parse_args()
    if not args.disposable:
        p.error("explicit --disposable required")
    directory = Path(f".tmp/stage85c-fault-{args.fault}" + (f"-attempt{args.attempt}" if args.attempt > 1 else ""))
    directory.mkdir(exist_ok=False)
    container = {"worker_kill": "worker-1-1", "worker_restart": "worker-1-1", "broker": "redpanda-1", "redis": "redis-1", "postgres": "postgres-1", "redis_delay": "redis-1", "both_pause": "worker-1-1", "both_stop": "worker-1-1", "overlap": "worker-1-1"}[args.fault]
    targets = [f"{PROJECT}-{container}"]
    if args.fault in ("both_pause", "both_stop"):
        targets.append(f"{PROJECT}-worker-2-1")
    if args.fault == "overlap":
        targets.append(f"{PROJECT}-redpanda-1")
    campaign_started_ns = time.time_ns()
    # Ownership is checked again after the guarded runner has created fresh volumes.
    with (directory / "orchestration.log").open("x", encoding="utf-8") as log:
        bench = subprocess.Popen(["powershell", "-NoProfile", "-File", "scripts/stage853-readiness-run.ps1", "-Mode", "capacity", "-Disposable", "-OutputDirectory", str(directory), "-TestBinary", ".tmp/stage85c-final.test.exe", "-DriverCount", "50", "-RideCount", "40", "-RideRatePerMinute", "20", "-MeasurementSeconds", "120", "-GPSWorkers", "16", "-CommandWorkers", "16", "-GPSSlotWait", "1s"], stdout=log, stderr=subprocess.STDOUT)
        resources = directory / "stage_8_5b_3_readiness_capacity_resources.jsonl"
        timeline, injected, restored = [], False, False
        injection_attempted = False
        cleanup_restore = None
        restore_due = None
        started = time.monotonic()
        try:
            with (directory / "timeline.jsonl").open("x", encoding="utf-8") as observations:
                while bench.poll() is None:
                    sample = last_sample(resources)
                    if not injected and sample and sample.get("postgres", {}).get("rows", {}).get("rides", 0) >= 5:
                        age = (datetime.now(timezone.utc) - datetime.fromisoformat(sample["ended_utc"])).total_seconds()
                        if age > 30 or sample["host_generator"]["memory_available_bytes"] < 1073741824 or sample.get("container_oom_killed"):
                            raise RuntimeError("fresh safe resource barrier unavailable")
                        for target in targets:
                            labels = command(["docker", "inspect", "--format", "{{json .Config.Labels}}", target])
                            if json.loads(labels.get("stdout", "{}")).get("com.docker.compose.project") != PROJECT:
                                raise RuntimeError("owned fault target not found")
                        timeline.append({"fault": args.fault, "injection_started_utc": utc(), "targets": targets})
                        action = ["docker", "pause", *targets] if args.fault == "both_pause" else ["docker", "kill", "--signal", "KILL", *targets] if args.fault == "worker_kill" else ["docker", "exec", targets[0], "redis-cli", "CLIENT", "PAUSE", "5000", "ALL"] if args.fault == "redis_delay" else ["docker", "stop", "-t", "2", *targets]
                        # Record restoration responsibility before any command can
                        # partially mutate the prevalidated owned targets.
                        injection_attempted = True
                        if args.fault == "overlap":
                            killed = command(["docker", "kill", "--signal", "KILL", targets[0]])
                            timeline[-1]["worker_kill_result"] = killed
                            if killed.get("exit_code") != 0:
                                raise RuntimeError("owned worker kill failed")
                            action = ["docker", "stop", "-t", "2", targets[1]]
                        result = command(action)
                        timeline[-1]["stop_result"] = result
                        if result.get("exit_code") != 0:
                            raise RuntimeError("fault injection failed")
                        injected = True
                        timeline[-1]["fault_established_utc"] = utc()
                        timeline[-1]["target_states_after_injection"] = command(["docker", "inspect", "--format", "{{.Name}} {{.State.Status}} {{.State.ExitCode}} {{.RestartCount}}", *targets])
                        restore_due = time.monotonic() + 5
                    if injected and not restored and time.monotonic() >= restore_due:
                        restore = ["docker", "unpause", *targets] if args.fault == "both_pause" else ["docker", "start", *targets]
                        if args.fault != "redis_delay":
                            result = command(restore)
                            timeline[-1]["restore_result"] = result
                            if result.get("exit_code") != 0:
                                raise RuntimeError("fault restoration failed")
                        else:
                            timeline[-1]["automatic_pause_end_probe"] = command(["docker", "exec", targets[0], "redis-cli", "PING"])
                        timeline[-1]["restoration_step_completed_utc"] = utc()
                        restored = True
                    if injected:
                        row = {"utc": utc(), "readiness": {}}
                        for port in [28082, 28084, 28085, 28086]:
                            try:
                                with urllib.request.urlopen(f"http://127.0.0.1:{port}/readyz", timeout=.5) as r:
                                    row["readiness"][str(port)] = r.status
                            except Exception:
                                row["readiness"][str(port)] = "unready"
                        row["postgres"] = command(["docker", "exec", "rideforge-readiness-postgres-1", "psql", "-U", "postgres", "-d", "rideforge", "-qAt", "-v", "ON_ERROR_STOP=1", "-c", QUERY], 5)
                        observations.write(json.dumps(row) + "\n")
                        observations.flush()
                    if time.monotonic() - started > 480:
                        raise RuntimeError("bounded diagnostic lifetime exceeded")
                    time.sleep(2)
        finally:
            if injection_attempted and not restored and args.fault != "redis_delay":
                cleanup_restore = command(["docker", "unpause" if args.fault == "both_pause" else "start", *targets])
            if bench.poll() is None:
                # Ask the existing guarded runner to stop scheduling and drain.
                if resources.exists():
                    sample = last_sample(resources)
                    phase = sample.get("phase", {}) if sample else {}
                    (directory / "controller-abort.json").write_text(json.dumps({"utc": utc(), "phase": phase}))
                    pid = phase.get("pid")
                    for candidate in Path(".tmp").glob("stage853-*.phase.json"):
                        try:
                            if json.loads(candidate.read_text(encoding="utf-8-sig")).get("pid") == pid:
                                candidate.with_name(candidate.name.replace(".phase.json", ".work-stop")).write_text("stop")
                        except (OSError, ValueError):
                            pass
                try:
                    bench.wait(timeout=75)
                except subprocess.TimeoutExpired:
                    if resources.exists() and sample and isinstance(phase.get("pid"), int):
                        owned_pid = phase["pid"]
                        # A reused PID of the same executable must not authorize
                        # killing a later campaign. Both bounds are validated
                        # numeric values, never interpolated arbitrary JSON text.
                        phase_time = datetime.fromisoformat(phase["utc"].replace("Z", "+00:00"))
                        earliest_ms = campaign_started_ns // 1000000 - 2000
                        latest_ms = int(phase_time.timestamp() * 1000) + 2000
                        command(["powershell", "-NoProfile", "-Command", f"$p=Get-Process -Id {owned_pid} -ErrorAction SilentlyContinue;if($p -and $p.Path -eq [IO.Path]::GetFullPath('.tmp/stage85c-final.test.exe') -and $p.StartTime.ToUniversalTime() -ge [DateTimeOffset]::FromUnixTimeMilliseconds({earliest_ms}).UtcDateTime -and $p.StartTime.ToUniversalTime() -le [DateTimeOffset]::FromUnixTimeMilliseconds({latest_ms}).UtcDateTime){{Stop-Process -Id {owned_pid} -Force}}"])
                    try:
                        bench.wait(timeout=20)
                    except subprocess.TimeoutExpired:
                        bench.terminate()
                        bench.wait(timeout=10)
            for source, name in [(Path(".tmp/stage_8_5b_3_readiness_capacity.log"), "benchmark.log"), (Path(".tmp/stage_8_5b_3_readiness_capacity.err"), "benchmark.err"), (Path(".tmp/stage_8_5b_3_readiness_capacity-sampler.log"), "sampler.log"), (Path(".tmp/stage_8_5b_3_readiness_capacity-sampler.err"), "sampler.err"), (Path(".tmp/stage853-last-reset.log"), "reset.log"), (Path(".tmp/stage853-last-start.log"), "start.log")]:
                if source.exists() and source.stat().st_mtime_ns >= campaign_started_ns:
                    (directory / name).write_bytes(source.read_bytes())
            (directory / "fault.json").write_text(json.dumps({"events": timeline, "injection_attempted": injection_attempted, "cleanup_restore_result": cleanup_restore, "benchmark_controller_exit_code": bench.returncode, "injected": injected, "restored": restored, "finished_utc": utc()}, indent=2))
    if not injected or not restored:
        raise SystemExit("fault gate was not executed")


if __name__ == "__main__":
    main()
