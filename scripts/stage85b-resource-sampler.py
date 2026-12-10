#!/usr/bin/env python3
"""Read-only disposable benchmark sampler; stdlib only, no monitoring service.

Sequential collection may exceed --interval. Each sample retains actual UTC and
monotonic times. Docker CPU is its own sampled interval; observed maxima are not
continuous peaks. No environment values, request payloads or tokens are collected.
"""
import argparse
import ctypes
from ctypes import wintypes
import json
import os
from pathlib import Path
import re
import subprocess
import shutil
import time
import urllib.request
from datetime import datetime, timezone


def utc():
    return datetime.now(timezone.utc).isoformat()


def command(args, timeout=15):
    try:
        p = subprocess.run(args, capture_output=True, text=True, errors="replace", timeout=timeout)
        return {"stdout": p.stdout, "returncode": p.returncode} if p.returncode == 0 else {"error": "command_failed", "returncode": p.returncode}
    except subprocess.TimeoutExpired:
        return {"error": "command_timeout"}


def metrics(port):
    try:
        with urllib.request.urlopen(f"http://127.0.0.1:{port}/metrics", timeout=3) as response:
            lines = response.read().decode().splitlines()
        values = {}
        for line in lines:
            if line.startswith("#"):
                continue
            pieces = line.split()
            if len(pieces) != 2:
                continue
            name = pieces[0].split("{", 1)[0]
            if name.endswith("_bucket") or name.endswith("_created"):
                continue
            if name.startswith(("go_", "process_", "postgres_pool_", "outbox_", "kafka_", "matching_", "discovery_", "dispatch_", "driver_location_", "driver_offers_", "http_", "realtime_", "heartbeat_", "projection_", "h3_", "demand_", "surge_", "offer_expiration_", "postgres_transaction_", "event_transaction_")):
                values[pieces[0]] = float(pieces[1])
        return values
    except Exception as e:
        return {"error": type(e).__name__}


def windows_resource(pid=None):
    if os.name != "nt":
        return {"error": "Windows host sampler required"}
    kernel = ctypes.WinDLL("kernel32", use_last_error=True)
    class FT(ctypes.Structure):
        _fields_ = [("lo", wintypes.DWORD), ("hi", wintypes.DWORD)]
    class Memory(ctypes.Structure):
        _fields_ = [("length", wintypes.DWORD), ("load", wintypes.DWORD)] + [(x, ctypes.c_ulonglong) for x in ("total", "available", "page_total", "page_available", "virtual_total", "virtual_available", "extended")]
    def seconds(value):
        return ((value.hi << 32) | value.lo) / 1e7
    memory = Memory(); memory.length = ctypes.sizeof(memory)
    result = {}
    if kernel.GlobalMemoryStatusEx(ctypes.byref(memory)):
        result.update(memory_total_bytes=memory.total, memory_available_bytes=memory.available)
    idle, sys, user = FT(), FT(), FT()
    if kernel.GetSystemTimes(ctypes.byref(idle), ctypes.byref(sys), ctypes.byref(user)):
        result.update(host_idle_cpu_seconds=seconds(idle), host_total_cpu_seconds=seconds(sys)+seconds(user))
    if not pid:
        return result
    kernel.OpenProcess.argtypes = [wintypes.DWORD, wintypes.BOOL, wintypes.DWORD]
    kernel.OpenProcess.restype = wintypes.HANDLE
    kernel.CloseHandle.argtypes = [wintypes.HANDLE]
    kernel.GetProcessTimes.argtypes = [wintypes.HANDLE, ctypes.POINTER(FT), ctypes.POINTER(FT), ctypes.POINTER(FT), ctypes.POINTER(FT)]
    handle = kernel.OpenProcess(0x410, False, int(pid))
    if not handle:
        result["generator_error"] = "process_unavailable"
        return result
    try:
        created, ended, sys, user = FT(), FT(), FT(), FT()
        if kernel.GetProcessTimes(handle, ctypes.byref(created), ctypes.byref(ended), ctypes.byref(sys), ctypes.byref(user)):
            result.update(generator_pid=int(pid), generator_cpu_seconds=seconds(sys)+seconds(user))
        class ProcessMemory(ctypes.Structure):
            _fields_ = [("cb", wintypes.DWORD), ("faults", wintypes.DWORD)] + [(x, ctypes.c_size_t) for x in ("peak_working", "working", "peak_paged", "paged", "peak_nonpaged", "nonpaged", "pagefile", "peak_pagefile", "private")]
        pm = ProcessMemory(); pm.cb = ctypes.sizeof(pm)
        psapi = ctypes.WinDLL("psapi", use_last_error=True)
        psapi.GetProcessMemoryInfo.argtypes = [wintypes.HANDLE, ctypes.POINTER(ProcessMemory), wintypes.DWORD]
        if psapi.GetProcessMemoryInfo(handle, ctypes.byref(pm), pm.cb):
            result.update(generator_working_set_bytes=pm.working, generator_private_bytes=pm.private)
    finally:
        kernel.CloseHandle(handle)
    return result


PG_QUERY = """SELECT json_build_object(
'settings',json_build_object('track_io_timing',current_setting('track_io_timing'),'max_connections',current_setting('max_connections')),
'database',(SELECT row_to_json(d) FROM (SELECT xact_commit,xact_rollback,blks_read,blks_hit,tup_returned,tup_fetched,tup_inserted,tup_updated,tup_deleted,temp_files,temp_bytes,deadlocks,blk_read_time,blk_write_time,stats_reset FROM pg_stat_database WHERE datname=current_database()) d),
'activity',(SELECT json_build_object('connections',count(*),'active',count(*) FILTER(WHERE state='active'),'idle',count(*) FILTER(WHERE state='idle'),'idle_in_transaction',count(*) FILTER(WHERE state='idle in transaction'),'blocked',count(*) FILTER(WHERE cardinality(pg_blocking_pids(pid))>0),'max_transaction_age_ms',coalesce(max(extract(epoch FROM clock_timestamp()-xact_start)*1000),0)) FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid()),
'driver_states',(SELECT json_object_agg(status,n) FROM (SELECT status,count(*) n FROM drivers GROUP BY status) states),
'rows',json_build_object('drivers',(SELECT count(*) FROM drivers),'rides',(SELECT count(*) FROM rides),'offers',(SELECT count(*) FROM ride_driver_offers),'outbox',(SELECT count(*) FROM outbox_events),'processed_events',(SELECT count(*) FROM processed_events)),
'tables',(SELECT json_agg(row_to_json(t)) FROM (SELECT relname,seq_scan,seq_tup_read,idx_scan,idx_tup_fetch,n_tup_ins,n_tup_upd,n_tup_del,n_live_tup FROM pg_stat_user_tables WHERE relname IN ('drivers','rides','ride_driver_offers','outbox_events','processed_events')) t));"""


def sample(compose, project, phase_file):
    begin = time.monotonic()
    phase = {}
    if phase_file and phase_file.exists():
        try:
            phase = json.loads(phase_file.read_text(encoding="utf-8-sig"))
        except (ValueError, OSError):
            phase = {"error": "phase_read_failed"}
    api_count = int(os.getenv("STAGE853_API_COUNT", "2"))
    worker_count = int(os.getenv("STAGE853_WORKER_COUNT", "2"))
    if api_count not in (1,2,3,4) or worker_count not in (1,2,3,4): raise ValueError("invalid replica counts")
    api_ports = [28082,28084,28091,28093]
    worker_ports = [28085,28086,28087,28088]
    role_ports = [(f"api{i+1}",api_ports[i]) for i in range(api_count)] + [(f"worker{i+1}",worker_ports[i]) for i in range(worker_count)]
    item = {"started_utc": utc(), "monotonic_start": begin, "phase": phase,
            "host_generator": windows_resource(phase.get("pid")),
            "roles": {role: metrics(port) for role, port in role_ports}}
    services = [f"api-{i+1}" for i in range(api_count)] + [f"worker-{i+1}" for i in range(worker_count)] + ["postgres","redis","redpanda"]
    if os.getenv("STAGE853_CAPACITY_DIAGNOSTICS") == "1":
        item["host_disk_free_bytes"] = shutil.disk_usage(Path.cwd()).free
        vm = command(compose + ["exec", "-T", "postgres", "sh", "-c", "cat /proc/meminfo /proc/vmstat"])
        selected = {"MemAvailable", "MemTotal", "SwapTotal", "SwapFree", "pswpin", "pswpout", "pgmajfault", "oom_kill"}
        item["docker_vm"] = {parts[0].rstrip(":"): int(parts[1]) for line in vm.get("stdout", "").splitlines() if len(parts := line.split()) >= 2 and parts[0].rstrip(":") in selected}
        state = command(["docker", "inspect", "--format", "{{.State.OOMKilled}}", *[f"{project}-{s}-1" for s in services]])
        item["container_oom_killed"] = "true" in state.get("stdout", "").splitlines()
    result = command(["docker", "stats", "--no-stream", "--format", "{{json .}}"] + [f"{project}-{s}-1" for s in services])
    item["containers"] = [json.loads(line) for line in result["stdout"].splitlines()] if "stdout" in result else result
    result = command(compose + ["exec", "-T", "postgres", "psql", "-U", "postgres", "-d", "rideforge", "-At", "-c", PG_QUERY])
    try:
        item["postgres"] = json.loads(result["stdout"]) if "stdout" in result else result
    except ValueError:
        item["postgres"] = {"error": "invalid_query_json"}
    result = command(compose + ["exec", "-T", "redis", "redis-cli", "--raw", "INFO"])
    if "stdout" in result:
        selected = ("used_memory", "used_memory_rss", "connected_clients", "total_connections_received", "total_commands_processed", "instantaneous_ops_per_sec", "total_net_input_bytes", "total_net_output_bytes", "used_cpu_sys", "used_cpu_user", "evicted_keys", "rejected_connections", "total_error_replies", "db0", "uptime_in_seconds")
        values = {}
        for line in result["stdout"].splitlines():
            key, sep, value = line.partition(":")
            if sep and key in selected:
                try: values[key] = float(value)
                except ValueError: values[key] = value
        item["redis"] = values
    else:
        item["redis"] = result
    result = command(compose + ["exec", "-T", "redpanda", "rpk", "group", "describe", "matching-group", "-X", "brokers=redpanda:9092"])
    if "stdout" in result:
        raw = result["stdout"]
        lag = re.search(r"TOTAL-LAG\s+(\d+)", raw)
        item["kafka"] = {"raw": raw, "total_lag": int(lag.group(1)) if lag else None}
    else:
        item["kafka"] = result
    item.update(ended_utc=utc(), collection_seconds=time.monotonic()-begin)
    return item


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--project", required=True)
    p.add_argument("--result", required=True, type=Path)
    p.add_argument("--phase-file", type=Path)
    p.add_argument("--stop-file", type=Path)
    p.add_argument("--completion-file", type=Path)
    p.add_argument("--seconds", type=float, default=600)
    p.add_argument("--interval", type=float, default=5)
    args = p.parse_args()
    if args.interval < 1 or args.seconds <= 0 or args.seconds > 5100:
        p.error("interval must be >=1s; duration must be 0..5100s")
    compose = ["docker", "compose", "--env-file", ".tmp/stage85b.env", "-p", args.project, "-f", "docker-compose.stage84.yml", "-f", "docker-compose.stage85b.yml"]
    end = time.monotonic()+args.seconds
    samples = 0
    with args.result.open("x", encoding="utf-8") as output:
        while time.monotonic() < end and not (args.stop_file and args.stop_file.exists()):
            started = time.monotonic()
            output.write(json.dumps(sample(compose,args.project,args.phase_file))+"\n")
            output.flush()
            samples += 1
            time.sleep(max(0,args.interval-(time.monotonic()-started)))
    if args.completion_file:
        with args.completion_file.open("x", encoding="utf-8") as output:
            json.dump({"status":"completed","samples":samples,"ended_utc":utc()},output)


if __name__ == "__main__":
    main()
