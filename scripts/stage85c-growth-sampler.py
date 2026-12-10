#!/usr/bin/env python3
"""Read-only persistent-size observations for the owned local endurance fixture."""
import argparse
from datetime import datetime, timezone
import json
from pathlib import Path
import subprocess
import time

QUERY = """BEGIN READ ONLY; SET LOCAL statement_timeout='5s';
SELECT json_build_object('database_bytes',pg_database_size(current_database()),
'wal_bytes',(SELECT wal_bytes FROM pg_stat_wal),
'relations',(SELECT json_agg(row_to_json(t)) FROM
(SELECT relname,pg_relation_size(oid) heap_bytes,pg_indexes_size(oid) index_bytes,
pg_total_relation_size(oid) total_bytes FROM pg_class
WHERE relname IN ('rides','ride_driver_offers','outbox_events','processed_events','drivers')) t),
'rows',json_build_object('rides',(SELECT count(*) FROM rides),'offers',(SELECT count(*) FROM ride_driver_offers),
'outbox',(SELECT count(*) FROM outbox_events),'markers',(SELECT count(*) FROM processed_events)));
COMMIT;"""


def command(args):
    try:
        p = subprocess.run(args, capture_output=True, text=True, timeout=10)
        if p.returncode:
            return {"error": "command_failed", "returncode": p.returncode}
        return {"stdout": p.stdout.strip()}
    except subprocess.TimeoutExpired:
        return {"error": "command_timeout"}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--result", type=Path, required=True)
    parser.add_argument("--stop-file", type=Path, required=True)
    parser.add_argument("--seconds", type=int, default=4200)
    args = parser.parse_args()
    if not 1 <= args.seconds <= 5100:
        parser.error("duration must be within the existing 85-minute lifetime")
    owned = command(["docker", "inspect", "--format", "{{json .Config.Labels}}", "rideforge-readiness-postgres-1"])
    if json.loads(owned.get("stdout", "{}" )).get("com.docker.compose.project") != "rideforge-readiness":
        parser.error("owned disposable PostgreSQL not found")
    end = time.monotonic() + args.seconds
    with args.result.open("x", encoding="utf-8") as output:
        while time.monotonic() < end and not args.stop_file.exists():
            item = {"started_utc": datetime.now(timezone.utc).isoformat()}
            item["postgres"] = command(["docker", "exec", "rideforge-readiness-postgres-1", "psql", "-U", "postgres", "-d", "rideforge", "-qAt", "-v", "ON_ERROR_STOP=1", "-c", QUERY])
            item["broker_data_kib"] = command(["docker", "exec", "rideforge-readiness-redpanda-1", "du", "-sk", "/var/lib/redpanda/data"])
            item["ended_utc"] = datetime.now(timezone.utc).isoformat()
            output.write(json.dumps(item) + "\n")
            output.flush()
            for _ in range(60):
                if args.stop_file.exists() or time.monotonic() >= end:
                    return
                time.sleep(1)


if __name__ == "__main__":
    main()
