"""Capacity accounting checks; stdlib only, no services or fixture mutations."""
import copy
import json
from pathlib import Path
import runpy
import tempfile
import unittest

ROOT = Path(__file__).resolve().parent
analysis = runpy.run_path(str(ROOT / "stage85b-acceptance-analyze.py"))
api = runpy.run_path(str(ROOT / "stage85b-analyze.py"))
readiness = runpy.run_path(str(ROOT / "stage853-readiness-analyze.py"))


class ReplicaAccounting(unittest.TestCase):
    def test_resource_restart_censors_relay_totals(self):
        samples = [{"started_utc":f"2026-12-08T00:00:{i*10:02d}Z",
                    "ended_utc":f"2026-12-08T00:00:{i*10+1:02d}Z",
                    "collection_seconds":1,"host_generator":{},
                    "roles":{"worker1":{"process_start_time_seconds":i+1,
                             "process_cpu_seconds_total":i+10,
                             "outbox_claim_duration_seconds_count":i+10}}}
                   for i in range(2)]
        with tempfile.TemporaryDirectory() as directory:
            path=Path(directory)/"samples.jsonl"
            path.write_text("\n".join(json.dumps(s) for s in samples))
            result=analysis["resource_summary"](path)
        self.assertIsNone(result["relay"]["claim_calls"])
        self.assertEqual(result["relay"]["invalid_roles"],["worker1"])
        self.assertIsNone(result["roles"]["worker1"]["process_cpu_mean_core_percent"])

    def test_restart_invalidates_increasing_boundary_counters(self):
        run = {"metrics_before": {"worker1": {"process_start_time_seconds": 1,
                  "outbox_claimed_total": 10}},
               "metrics_after": {"worker1": {"process_start_time_seconds": 2,
                  "outbox_claimed_total": 20}}}
        self.assertEqual(api["counter_reset_roles"](run), ["worker1"])
        self.assertIsNone(api["metric_delta"](run, "worker1", "outbox_claimed_total"))
        self.assertIsNone(analysis["histogram_pool"]([run], "matching_duration_seconds")["n"])

    def test_missing_boundary_lineage_is_censored(self):
        run = {"metrics_before": {"worker1": {"outbox_claimed_total": 10}},
               "metrics_after": {"worker1": {"outbox_claimed_total": 20}}}
        self.assertEqual(api["counter_reset_roles"](run), ["worker1"])
        self.assertIsNone(api["metric_delta"](run, "worker1", "outbox_claimed_total"))

    def test_assignment_total_does_not_invent_missing_or_unassigned_values(self):
        result = readiness["assignment_total_summary"]([
            {"assigned": True, "request_to_assignment_observation_ms": 400},
            {"assigned": True},
            {"assigned": False, "request_to_assignment_observation_ms": 0},
        ])
        self.assertEqual(result["latency_ms"]["n"], 1)
        self.assertEqual(result["latency_ms"]["p95"], 400)
        self.assertEqual(result["missing_assigned_observations"], 1)

    def test_worker_four_counts_and_histograms(self):
        samples = []
        for i in range(2):
            roles = {role: {"outbox_claim_duration_seconds_count": i * n,
                            "process_cpu_seconds_total": i, "process_start_time_seconds": 1}
                     for role, n in (("worker1", 1), ("worker4", 10), ("api4", 0))}
            samples.append({"started_utc": f"2026-12-08T00:00:{i*10:02d}Z",
                            "ended_utc": f"2026-12-08T00:00:{i*10+1:02d}Z",
                            "collection_seconds": 1, "roles": roles,
                            "host_generator": {"memory_available_bytes": 3*1024**3},
                            "postgres": {}, "redis": {}, "kafka": {}})
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "samples.jsonl"
            path.write_text("\n".join(json.dumps(x) for x in samples))
            result = analysis["resource_summary"](path)
        self.assertIn("api4", result["roles"])
        self.assertEqual(result["relay"]["claim_calls"], 11)
        run = {"metrics_before": {"worker4": {"process_start_time_seconds": 1}}, "metrics_after": {"worker4": {"process_start_time_seconds": 1,
            'matching_duration_seconds_bucket{le="0.1"}': 4,
            'matching_duration_seconds_bucket{le="+Inf"}': 4}}}
        self.assertEqual(api["histogram_summary"](run, "matching_duration_seconds")["n"], 4)

    def test_refuses_mixed_capacity_semantics(self):
        run = {"config": {"seed": 4501, "drivers": 1000}, "measurement_version": 4,
               "source_revision": "same", "metrics_before": {"api1": {}},
               "gps_slot_wait": "0s", "kind": "accelerated"}
        changed = copy.deepcopy(run)
        changed["gps_slot_wait"] = "1s"
        with self.assertRaises(ValueError):
            api["ensure_poolable"]([run, changed])
        changed = copy.deepcopy(run)
        changed["metrics_before"]["api4"] = {}
        with self.assertRaises(ValueError):
            api["ensure_poolable"]([run, changed])


if __name__ == "__main__":
    unittest.main()
