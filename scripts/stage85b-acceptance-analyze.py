#!/usr/bin/env python3
"""Consolidate equivalent Stage E trials and timestamped resource observations.

Reuses the existing baseline quantile/cohort helpers. No p99, summed component
percentiles, continuous-peak or production capacity inference is emitted.
"""
from collections import defaultdict
import argparse
from datetime import datetime
import json
import math
from pathlib import Path
import re
import runpy
import statistics
import sys

BASE = Path(__file__).with_name("stage85b-analyze.py")
saved_argv = sys.argv
sys.argv = [str(BASE)]
api = runpy.run_path(str(BASE))
sys.argv = saved_argv
ROOT = Path(__file__).resolve().parents[1]
DIR = ROOT / "docs/audit_reports"


def load(path):
    return json.loads(Path(path).read_text(encoding="utf-8-sig"))


def date(value):
    return datetime.fromisoformat(value.replace("Z", "+00:00"))


def numeric(value):
    return isinstance(value, (int, float)) and math.isfinite(value)


def distribution(values):
    values = [v for v in values if numeric(v)]
    return {"n": len(values), "mean": round(statistics.mean(values), 4) if values else None,
            "p50": api["percentile"](values,.5), "p95": api["percentile"](values,.95),
            "observed_max": max(values, default=None)}


def size(value):
    m = re.fullmatch(r"([\d.]+)\s*([KMGT]?i?B)", value.strip())
    if not m:
        return None
    scale = {"B":1,"kB":1000,"KB":1000,"MB":1e6,"GB":1e9,"TB":1e12,
             "KiB":1024,"MiB":1024**2,"GiB":1024**3,"TiB":1024**4}
    return float(m[1])*scale[m[2]]


def resource_summary(path, run=None, project="rideforge-acceptance"):
    samples = [json.loads(line) for line in Path(path).read_text(encoding="utf-8-sig").splitlines() if line.strip()]
    if run:
        begin,end = date(run["measured_start_utc"]),date(run["measured_end_utc"])
        samples = [s for s in samples if begin <= date(s["started_utc"]) and date(s["ended_utc"]) <= end]
    if len(samples)<2:
        return {"error":"insufficient_contained_samples","samples":len(samples)}
    first,last = samples[0],samples[-1]
    seconds=(date(last["started_utc"])-date(first["started_utc"])).total_seconds()
    containers=defaultdict(lambda:{"cpu":[],"memory":[]})
    for s in samples:
        for c in s.get("containers",[]) if isinstance(s.get("containers"),list) else []:
            name=c["Name"].removeprefix(project+"-").removesuffix("-1")
            containers[name]["cpu"].append(float(c["CPUPerc"].rstrip("%")))
            containers[name]["memory"].append(size(c["MemUsage"].split("/")[0]))
    roles={}
    observed_roles = sorted({role for s in samples for role in s.get("roles",{})})
    for role in observed_roles:
        before,after=first["roles"].get(role,{}),last["roles"].get(role,{})
        starts={s.get("roles",{}).get(role,{}).get("process_start_time_seconds") for s in samples}
        valid=None not in starts and len(starts)==1 and not any("error" in s.get("roles",{}).get(role,{}) for s in samples)
        delta={k:v-before.get(k,0) for k,v in after.items() if numeric(v) and numeric(before.get(k,0)) and (k.endswith(("_total","_count","_sum")) or "_total{" in k or "_count{" in k or "_sum{" in k or k.startswith("postgres_pool_wait"))}
        valid=valid and not any(v<0 for v in delta.values())
        roles[role]={"deltas":delta if valid else {},"counter_interval_valid":valid,
                     "sampled_pool_in_use_max":max((s["roles"].get(role,{}).get("postgres_pool_in_use_connections",0) for s in samples),default=0),
                     "rss_bytes":distribution([s["roles"].get(role,{}).get("process_resident_memory_bytes") for s in samples]),
                     "heap_alloc_bytes":distribution([s["roles"].get(role,{}).get("go_memstats_heap_alloc_bytes") for s in samples]),
                     "goroutines":distribution([s["roles"].get(role,{}).get("go_goroutines") for s in samples]),
                     "process_cpu_mean_core_percent":(after.get("process_cpu_seconds_total",0)-before.get("process_cpu_seconds_total",0))/seconds*100 if valid else None}
    def relay(name):
        return sum(v["deltas"].get(name,0) for r,v in roles.items() if r.startswith("worker"))
    claims,empty,success = relay("outbox_claim_duration_seconds_count"),relay("outbox_empty_claims_total"),relay("outbox_claimed_total")
    invalid_workers=[r for r,v in roles.items() if r.startswith("worker") and not v["counter_interval_valid"]]
    relay_result={"client_sql_attempts_per_second":(relay("outbox_polls_total")+claims+relay("outbox_finalize_duration_seconds_count"))/seconds,
                  "backlog_calls_per_second":relay("outbox_polls_total")/seconds,"claim_calls":claims,"claims_succeeded":success,"empty_claims":empty,
                  "empty_claim_fraction":empty/claims if claims else None,"claim_success_fraction":success/claims if claims else None}
    if invalid_workers:
        relay_result={k:None for k in relay_result}
        relay_result.update(invalid_reason="process_restart_or_missing_counter_samples",invalid_roles=invalid_workers)
    redis_first,redis_last=first.get("redis",{}),last.get("redis",{})
    redis_delta={k:v-redis_first.get(k,0) for k,v in redis_last.items() if numeric(v) and numeric(redis_first.get(k,0)) and k.startswith(("total_","used_cpu_","evicted_","rejected_"))}
    host_cpu=[]
    generator_cpu=[]
    for a,b in zip(samples,samples[1:]):
        ah,bh=a["host_generator"],b["host_generator"]
        total=bh.get("host_total_cpu_seconds",0)-ah.get("host_total_cpu_seconds",0)
        idle=bh.get("host_idle_cpu_seconds",0)-ah.get("host_idle_cpu_seconds",0)
        if total>0: host_cpu.append((1-idle/total)*100)
        dt=(date(b["started_utc"])-date(a["started_utc"])).total_seconds()
        if ah.get("generator_pid") and ah.get("generator_pid")==bh.get("generator_pid") and dt>0:
            generator_cpu.append((bh["generator_cpu_seconds"]-ah["generator_cpu_seconds"])/dt*100)
    errors=[]
    for s in samples:
        for key in ("postgres","redis","kafka"):
            if "error" in s.get(key,{}): errors.append(key+":"+s[key]["error"])
        for role,v in s.get("roles",{}).items():
            if "error" in v: errors.append(role+":"+v["error"])
    partitions={}
    for side,s in (("first",first),("last",last)):
        offsets={}
        for line in s.get("kafka",{}).get("raw","").splitlines():
            f=line.split()
            if len(f)>=6 and f[0]=="ride.events" and f[1].isdigit():
                offsets[f[1]]={key:int(value) if value.isdigit() else None for key,value in zip(("committed","log_start","log_end","lag"),f[2:6])}
        partitions[side]=offsets
    lag_values=[s.get("kafka",{}).get("total_lag") for s in samples if numeric(s.get("kafka",{}).get("total_lag"))]
    return {"samples":len(samples),"first_utc":first["started_utc"],"last_utc":last["started_utc"],"counter_interval_seconds":seconds,
            "collection_seconds":distribution([s["collection_seconds"] for s in samples]),
            "sample_interval_seconds":distribution([(date(b["started_utc"])-date(a["started_utc"])).total_seconds() for a,b in zip(samples,samples[1:])]),
            "containers":{k:{"cpu_core_percent":distribution(v["cpu"]),"docker_memory_bytes":distribution(v["memory"])} for k,v in containers.items()},
            "roles":roles,"relay":relay_result,
            "postgres":{"first":first.get("postgres"),"last":last.get("postgres"),"blocked_snapshot_max":max((s.get("postgres",{}).get("activity",{}).get("blocked",0) for s in samples),default=0),
                        "transaction_age_ms_observed_max":max((s.get("postgres",{}).get("activity",{}).get("max_transaction_age_ms",0) for s in samples),default=0)},
            "redis":{"counter_deltas":redis_delta,"commands_per_second":redis_delta.get("total_commands_processed",0)/seconds,"cpu_mean_core_percent":sum(redis_delta.get(k,0) for k in ("used_cpu_sys","used_cpu_user"))/seconds*100,
                     "memory_bytes":distribution([s.get("redis",{}).get("used_memory") for s in samples]),"first":redis_first,"last":redis_last},
            "kafka":{"sampled_lag_max":max(lag_values,default=None),"valid_lag_samples":len(lag_values),"partition_offsets":partitions},
            "host_cpu_normalized_percent":distribution(host_cpu),"generator_cpu_core_percent":distribution(generator_cpu),
            "host_available_memory_min_bytes":min((s["host_generator"].get("memory_available_bytes",math.inf) for s in samples),default=None),
            "generator_working_set_bytes":distribution([s["host_generator"].get("generator_working_set_bytes") for s in samples]),
            "errors":errors,"limits":"Fully contained sample collections only. CPU distributions are sampled intervals; maxima are observed, not continuous peaks. Sampler I/O and co-resident host work are included."}


def histogram_pool(runs,name,label=None):
    if any(api["counter_reset_roles"](r) for r in runs):
        return {"n":None,"p50_upper_ms":None,"p95_upper_ms":None,"invalid_reason":"process_counters_reset_or_missing"}
    merged={"metrics_before":{},"metrics_after":{}}
    for role in sorted({role for r in runs for role in set(r.get("metrics_before",{})) | set(r.get("metrics_after",{}))}):
        merged["metrics_before"][role]={}
        totals=defaultdict(float)
        for r in runs:
            for k,v in r["metrics_after"].get(role,{}).items():
                if k.startswith(name+"_") and (label is None or label in k): totals[k]+=v-r["metrics_before"].get(role,{}).get(k,0)
        merged["metrics_after"][role]=dict(totals)
    return api["histogram_summary"](merged,name)


def workload(runs):
    api["ensure_poolable"](runs)
    rides=[ride for r in runs for ride in r["rides"]]
    seconds=sum((date(r["measured_end_utc"])-date(r["measured_start_utc"])).total_seconds() for r in runs)
    def delta(prefix):
        if any(api["counter_reset_roles"](r) for r in runs): return None
        return sum(v-r["metrics_before"].get(role,{}).get(k,0) for r in runs for role,a in r["metrics_after"].items() for k,v in a.items() if k.startswith(prefix))
    return {"runs":len(runs),"samples":len(rides),"measured_seconds_sum":seconds,
            "offered":sum(r["offered_rides"] for r in runs),"created":sum(r["created_rides"] for r in runs),"offers":sum(r["received_offers"] for r in runs),"assignments":sum(r["accepted_rides"] for r in runs),
            "actual_created_per_minute":sum(r["created_rides"] for r in runs)/seconds*60,"actual_assigned_per_minute":sum(r["accepted_rides"] for r in runs)/seconds*60,
            "gps_attempts":sum(r["gps_attempts"] for r in runs),"gps_successes":sum(r["gps_successes"] for r in runs),"gps_accepted_cohort_per_second":sum(r["gps_successes"] for r in runs)/seconds,
            "http_ms":distribution([x["http_ms"] for x in rides]),"offer_ms":distribution([x["request_to_offer_ms"] for x in rides if x["offer_received"]]),
            "assignment_observation_ms":distribution([x["request_to_committed_assignment_ms"] for x in rides if x.get("assignment_verified")]),
            # Go's omitempty drops valid zero durations on coarse Windows clocks.
            # Older measurement versions did not collect this field at all.
            "client_ack_write_ms":distribution([x.get("offer_receipt_to_ack_write_ms",0) for r in runs if r.get("measurement_version",1)>=2 for x in r["rides"] if x.get("ack_sent")]),
            "ride_schedule_slip_ms":distribution([x["schedule_slip_ms"] for x in rides]),
            "interface_observations":{kind:api["observation_summary"]([s for r in runs for s in api["request_observations"](r,kind)],202 if kind=="gps" else None) for kind in ("online","online_projection","websocket_connect","websocket_session","initial_gps","gps","acceptance")},
            "histograms":{name:histogram_pool(runs,name) for name in ("matching_duration_seconds","postgres_transaction_duration_seconds","outbox_due_age_seconds","outbox_publication_duration_seconds","dispatch_candidate_lookup_duration_seconds","dispatch_ranking_duration_seconds","dispatch_reservation_duration_seconds","authorization_filter_duration_seconds","offer_persistence_duration_seconds","websocket_offer_queue_duration_seconds","websocket_offer_write_duration_seconds")},
            "matching_started_handler_histogram":histogram_pool(runs,"event_transaction_duration_seconds",'event_type="matching.started"'),
            "normal_reservation_misses":delta('dispatch_reservation_duration_seconds_count{result="skipped"}'),"kafka_retries":delta("kafka_consumer_retries_total"),"dlq_successes":delta('kafka_consumer_dlq_publications_total{result="success"}'),"pool_waits":delta("postgres_pool_wait_count"),
            "unauthorized_offers":sum(x["unauthorized_offer_rows"] for x in rides),"ride_errors":[x["error"] for x in rides if x.get("error")],"observation_drops":sum(r.get("observation_drops",0) for r in runs),
            "counter_resets":{str(r["config"]["seed"]):api["counter_reset_roles"](r) for r in runs if api["counter_reset_roles"](r)}}


def main():
    parser=argparse.ArgumentParser()
    parser.add_argument('--index',type=Path,default=DIR/"stage_8_5b_2e_run_index.json")
    parser.add_argument('--output',type=Path)
    args=parser.parse_args()
    records=load(args.index)
    by_name={r["name"]:r for r in records}
    names={"small":["small_run1_verified","small_run2","small_run3"],"moderate":["moderate_run1","moderate_run2","moderate_run3"]}
    result={"per_run":{},"pooled":{},"resources":{},"missing_principal_runs":[]}
    for group,expected in names.items():
        available=[]
        for name in expected:
            record=by_name.get(name)
            if not record or record.get("exit_code")!=0 or record.get("sampler_completion",{}).get("status")!="completed":
                result["missing_principal_runs"].append(name);continue
            raw=load(ROOT/record["result"]);available.append(raw)
            result["per_run"][name]=workload([raw])
            result["resources"][name]=resource_summary(ROOT/record["resources"],raw)
        if available: result["pooled"][group]=workload(available)
    idle=args.index.parent/"stage_8_5b_2e_idle_resources.jsonl"
    if idle.exists():result["resources"]["idle"]=resource_summary(idle)
    for name in ("background_cycle","launch_probe"):
        if name in by_name and by_name[name].get("exit_code")==0:
            record=by_name[name];raw=load(ROOT/record["result"])
            result["per_run"][name]=workload([raw]);result["resources"][name]=resource_summary(ROOT/record["resources"],raw)
    result["scope"]="Descriptive local synthetic evidence; workload levels and diagnostics are not pooled together. Exact production capacity/p99/continuous peaks are not inferred."
    target=args.output or args.index.parent/"stage_8_5b_2e_measurement_summary.json"
    target.write_text(json.dumps(result,indent=2,allow_nan=False)+"\n",encoding="utf-8")
    print(json.dumps({"summary":str(target),"available":list(result["per_run"]),"missing":result["missing_principal_runs"]}))


if __name__=="__main__":main()
