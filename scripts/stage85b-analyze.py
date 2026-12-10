#!/usr/bin/env python3
"""Summarize Stage 8.5B raw runs without combining per-process percentiles."""

import json
import math
import re
import sys
from collections import Counter
from datetime import datetime


def percentile(values, fraction):
    ordered = sorted(values)
    if not ordered:
        return None
    position = (len(ordered) - 1) * fraction
    lower = math.floor(position)
    upper = math.ceil(position)
    return round(ordered[lower] + (ordered[upper] - ordered[lower]) * (position - lower), 3)


def counter_reset_roles(run):
    resets = []
    before_roles = run.get("metrics_before", {})
    after_roles = run.get("metrics_after", {})
    for role in sorted(set(before_roles) | set(after_roles)):
        before, after = before_roles.get(role, {}), after_roles.get(role, {})
        identity = before.get("process_start_time_seconds")
        if identity is None or after.get("process_start_time_seconds") != identity:
            resets.append(role)
            continue
        if any(re.search(r"_(?:count|sum|total)(?:\{|$)|_bucket\{", key)
               and after.get(key, 0) < value for key, value in before.items()):
            resets.append(role)
    return resets


def metric_delta(run, role, metric):
    if role not in run.get("metrics_before", {}) or role not in run.get("metrics_after", {}) or role in counter_reset_roles(run):
        return None
    before = run.get("metrics_before", {}).get(role, {})
    after = run.get("metrics_after", {}).get(role, {})
    return round(after.get(metric, 0) - before.get(metric, 0), 6)


def histogram_summary(run, name):
    if counter_reset_roles(run):
        return {"n": None, "p50_upper_ms": None, "p95_upper_ms": None,
                "invalid_reason": "process_counters_reset_or_missing"}
    buckets = {}
    for role in sorted(set(run.get("metrics_before",{})) | set(run.get("metrics_after",{}))):
        before = run.get("metrics_before", {}).get(role, {})
        after = run.get("metrics_after", {}).get(role, {})
        for key, value in after.items():
            if not key.startswith(name + "_bucket{"):
                continue
            match = re.search(r'le="([^\"]+)"', key)
            if match:
                boundary = float(match.group(1))
                buckets[boundary] = buckets.get(boundary, 0) + value - before.get(key, 0)
    count = buckets.get(math.inf, 0)
    if not count:
        return {"n": 0, "p50_upper_ms": None, "p95_upper_ms": None}
    def bound(q):
        return next((round(le * 1000, 3) for le in sorted(buckets) if buckets[le] >= q * count), None)
    return {"n": int(count), "p50_upper_ms": bound(.5), "p95_upper_ms": bound(.95)}


def ensure_poolable(runs):
    """Seeds may differ; workload shape and measurement semantics must match."""
    keys = set()
    for run in runs:
        cfg = {key: value for key, value in run["config"].items() if key != "seed"}
        geometry = run["config"]["seed"] % 100 if run.get("measurement_version", 1) >= 2 else None
        semantics = {k:run.get(k) for k in ("kind","pickup_time","trip_time","post_time","accept_delay","balanced_ingress","distributed_fixture","moving_gps","gps_workers","command_workers","gps_slot_wait")}
        replicas = sorted(set(run.get("metrics_before",{})) | set(run.get("metrics_after",{})))
        keys.add((json.dumps(cfg, sort_keys=True), run.get("measurement_version", 1), run.get("source_revision"), geometry, json.dumps(semantics,sort_keys=True), tuple(replicas)))
    if len(keys) > 1:
        raise ValueError("Refusing to pool different workload configurations, measurement versions or source revisions")


def request_observations(run, kind):
    samples = [s for s in run.get("request_observations", []) if s["kind"] == kind]
    if kind == "gps":
        begin = datetime.fromisoformat(run["measured_start_utc"].replace("Z", "+00:00"))
        end = datetime.fromisoformat(run["measured_end_utc"].replace("Z", "+00:00"))
        samples = [s for s in samples if begin <= datetime.fromisoformat(s["started_utc"].replace("Z", "+00:00")) < end]
    return samples


def observation_summary(samples, accepted_status=None):
    selected = [s for s in samples if accepted_status is None or s["http_status"] == accepted_status]
    latencies = [s["latency_ms"] for s in selected]
    slips = [s.get("schedule_slip_ms", 0) for s in samples]
    return {"requests": len(samples), "latency_samples": len(selected),
            "http_statuses": dict(Counter(str(s["http_status"]) for s in samples)),
            "errors": dict(Counter(s["error_category"] for s in samples if s.get("error_category"))),
            "p50_ms": percentile(latencies, .5), "p95_ms": percentile(latencies, .95),
            "scheduling_slip_p95_ms": percentile(slips, .95), "scheduling_slip_max_ms": max(slips, default=None)}


all_runs = []
for path in sys.argv[1:]:
    with open(path, encoding="utf-8") as stream:
        run = json.load(stream)
    all_runs.append(run)
    rides = run["rides"]
    offered = [r["request_to_offer_ms"] for r in rides if r["offer_received"]]
    accepted = [r["request_to_accept_ms"] for r in rides if r["accepted"]]
    committed = [r["request_to_committed_assignment_ms"] for r in rides if r.get("request_to_committed_assignment_ms")]
    http = [r["http_ms"] for r in rides]
    slips = [r["schedule_slip_ms"] for r in rides]
    began = datetime.fromisoformat(run.get("measured_start_utc", run["started_utc"]).replace("Z", "+00:00"))
    ended = datetime.fromisoformat(run.get("measured_end_utc", run["ended_utc"]).replace("Z", "+00:00"))
    seconds = max((ended - began).total_seconds(), 0.001)
    print(json.dumps({
        "file": path,
        "measurement_version": run.get("measurement_version", 1),
        "counter_reset_roles": counter_reset_roles(run),
        "seed": run["config"]["seed"],
        "drivers": run["config"]["drivers"],
        "markets": run["config"]["markets"],
        "scheduled_rides": run["config"]["rides"],
        "requested_ride_rate_per_min": run["config"]["ride_rate_per_min"],
        "elapsed_s": round(seconds, 3),
        "achieved_ride_rate_per_min": round(run["created_rides"] / seconds * 60, 3),
        "gps_attempts": run["gps_attempts"],
        "gps_successes": run["gps_successes"],
        "achieved_gps_per_s": round(run["gps_successes"] / seconds, 3),
        "created": run["created_rides"],
        "offers_received": run["received_offers"],
        "accepted": run["accepted_rides"],
        "unauthorized_offer_rows": sum(r["unauthorized_offer_rows"] for r in rides),
        "schedule_slip_ms_max": max(slips, default=None),
        "http_ms": {"n": len(http), "p50": percentile(http, .5), "p95": percentile(http, .95)},
        "request_to_offer_ms": {"n": len(offered), "p50": percentile(offered, .5), "p95": percentile(offered, .95)},
        "request_to_accept_ms": {"n": len(accepted), "p50": percentile(accepted, .5), "p95": percentile(accepted, .95)},
        "request_to_committed_assignment_ms": {"n": len(committed), "p50": percentile(committed, .5), "p95": percentile(committed, .95)},
        "interface_observations": {
            kind: observation_summary(request_observations(run, kind), 202 if kind == "gps" else None)
            for kind in ("online", "online_projection", "websocket_connect", "websocket_session", "initial_gps", "gps", "acceptance")
        } if run.get("measurement_version", 1) >= 2 else None,
        "client_receipt_to_ack_write_ms": {"n": len([r for r in rides if "offer_receipt_to_ack_write_ms" in r]),
            "p95": percentile([r["offer_receipt_to_ack_write_ms"] for r in rides if "offer_receipt_to_ack_write_ms" in r], .95)},
        "histogram_bucket_bounds": {
            name: histogram_summary(run, name)
            for name in [
                "ride_creation_duration_seconds", "geography_resolution_duration_seconds",
                "driver_location_update_duration_seconds", "offer_expiration_delay_seconds",
                "postgres_transaction_duration_seconds", "event_transaction_duration_seconds",
                "outbox_claim_age_seconds", "outbox_due_age_seconds", "outbox_claim_duration_seconds",
                "outbox_publication_duration_seconds", "kafka_handler_duration_seconds",
                "authorization_filter_duration_seconds", "offer_persistence_duration_seconds",
                "matching_duration_seconds", "dispatch_candidate_lookup_duration_seconds",
                "dispatch_reservation_duration_seconds", "websocket_offer_queue_duration_seconds",
                "websocket_offer_write_duration_seconds",
            ]
        },
        "role_deltas": {
            role: {
                metric: metric_delta(run, role, metric)
                for metric in [
                    "outbox_claim_age_seconds_count", "outbox_claim_age_seconds_sum",
                    "outbox_publication_duration_seconds_count", "outbox_publication_duration_seconds_sum",
                    "matching_duration_seconds_count", "matching_duration_seconds_sum",
                    "postgres_pool_wait_count", "postgres_pool_wait_duration_seconds",
                    "websocket_offer_write_duration_seconds_count", "websocket_offer_write_duration_seconds_sum",
                ]
            }
            for role in sorted(set(run.get("metrics_before",{})) | set(run.get("metrics_after",{})))
        },
    }, indent=2))

if len(all_runs) > 1:
    ensure_poolable(all_runs)
    pooled = [ride for run in all_runs for ride in run["rides"]]
    offers = [ride["request_to_offer_ms"] for ride in pooled if ride["offer_received"]]
    accepts = [ride["request_to_accept_ms"] for ride in pooled if ride["accepted"]]
    committed = [ride["request_to_committed_assignment_ms"] for ride in pooled if ride.get("assignment_verified")]
    print(json.dumps({
        "scope": "pooled runs; descriptive only, not an independent capacity estimate",
        "runs": len(all_runs),
        "rides": len(pooled),
        "created": sum(run["created_rides"] for run in all_runs),
        "offers_received": len(offers),
        "accepted": len(accepts),
        "offer_ms": {"p50": percentile(offers, .5), "p95": percentile(offers, .95)},
        "accept_command_ms": {"p50": percentile(accepts, .5), "p95": percentile(accepts, .95)},
        "committed_assignment_ms": {"p50": percentile(committed, .5), "p95": percentile(committed, .95)},
        "interface_observations": {
            kind: observation_summary([s for run in all_runs for s in request_observations(run, kind)], 202 if kind == "gps" else None)
            for kind in ("online", "online_projection", "websocket_connect", "websocket_session", "initial_gps", "gps", "acceptance")
        } if all_runs[0].get("measurement_version", 1) >= 2 else None,
    }, indent=2))
