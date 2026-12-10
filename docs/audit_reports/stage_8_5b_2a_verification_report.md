# Stage 8.5B.2A verification report

**Status: COMPLETE — LOCALLY VERIFIED for the disposable prelaunch scope. Normal-path latency improvement is not demonstrated.**

## Policy compliance correction - 2026-12-06

This review supersedes the December 5 policy description and its broad closure claim. Five seconds was an unsupported implementation choice; the approved values are ten seconds, five total attempts and 120 seconds. Historical measurements below describe the earlier implementation and are retained unchanged.

| Review item | Confirmed previous behavior | Correction / verified boundary |
| --- | --- | --- |
| Five attempts including initial | Offer-row count limited some attempts while the generation cutoff only handled empty attempts. | Persisted matching_max_attempts=5 governs ClaimMatchingAttemptTx for every committed business generation. Five attempts each creating three offers succeed; sixth claim returns ErrMatchingBudgetExhausted without increment. Empty fifth attempts terminate directly; pending final offers remain valid until their capped expiration. |
| 120-second overall deadline | Absent. | matching_deadline_at is written once using PostgreSQL clock at ride insertion plus 120 seconds. |
| Restart/replay/configuration stability | Generation persisted, policy depended on live MAX_DRIVER_ATTEMPTS. | matching_max_attempts, matching_retry_interval_ms and matching_deadline_at persist per ride. Claims/updates never refresh them; process configuration is not consulted for these bounds. Reconstructed repositories, stale claims, configuration differing from persisted limits and unchanged deadline after five claims are tested. |
| Offer deadline | Independent timeout could exceed overall wait. | SQL uses LEAST(ride deadline, database now + offer timeout); acceptance and eligible-offer delivery queries also check the overall deadline. An oversized ten-minute timeout was capped exactly; a future-dated offer could not be accepted after ride deadline. |
| Independent termination | Zero-offer exhaustion required events; no overall watchdog. | Existing OfferExpirationWorker now scans due REQUESTED/MATCHING rides using a partial index. Ride lock, conditional state update, pending-offer expiry and one terminal outbox row commit together. It needs neither an offer nor Kafka input. Concurrent workers, duplicate scans, cancellation and a late original ride request are covered. Advisory reservations remain ownership-safe and can age out by TTL after terminal deadline expiry. |
| Delayed retries and cancellation | Future retry row blocks later same-aggregate publications. | Ordering is preserved. Cancellation state and its outbox insertion commit within a three-second test context despite an earlier ten-second retry. Its notification cannot overtake that retry. Matching/acceptance observes cancellation immediately after commit; there is no public cancellation endpoint in this repository, so no complete rider cancellation API is claimed. Broker outage can delay notifications further. |
| Retry interval | Five seconds hard-coded for empty retries; offer-expiration retries immediate. | Persisted interval defaults to 10000 ms. Both empty-attempt and offer-expiration retry producers use it. No polling/producer optimization was made. |
| Migration history | Stage 8.5A report referred to the former 000012 sequence. | December 3 consolidation replaced the former 000006-000012 files with committed 000006 (verified with git ls-files and session record). New 000007 adds reservation ownership; this correction adds 000008. Former version-12 databases are incompatible with this chain and must be rebuilt as prelaunch data, never force-versioned. 000008 up/down reject active rides to prevent granting a fresh policy window on migration. |

Targeted verification uses disposable PostgreSQL/PostGIS and Redis with RIDEFORGE_REQUIRE_POSTGRES_TESTS=1 and RIDEFORGE_REQUIRE_REDIS_TESTS=1. Full PostgreSQL/Redis package tests and relevant application package regressions passed after updating the old one-hour offer-deadline expectation to the approved overall cap. go vet ./... and pinned actionlint passed. Migration 000008 up/down/up passed on an idle disposable database; active-ride migration guards have explicit tests. Pinned sqlc regeneration is required and checked. Targeted Linux races passed serially against a fresh disposable database, including concurrent deadline scans, active-ride migration reset guards, cancellation ordering, delayed request handling and reservation regression tests. The first attempt collided with another fixture suite's synthetic geography and was not counted as passed. No new full Kafka/four-process benchmark or remote CI result is claimed for this policy correction.

Actual review commands (service addresses loaded from an ignored environment file):

- `go test -ldflags='-linkmode=internal' -count=1 ./internal/infrastructure/postgres ./internal/infrastructure/redis` with PostgreSQL and Redis requirement flags enabled: passed.
- Relevant application package tests with real PostgreSQL/Redis: passed; final `go vet ./...`: passed.
- Linux `go test -race -p 1 -count=1 -v ./internal/infrastructure/postgres ./internal/infrastructure/redis -run 'TestPersistedMatchingPolicy|TestMatchingDeadline|TestDelayedRetry|TestMatchingPolicyMigration|TestMatchingOutcome|TestMatchingContinues|TestDriverLockerContention'`: passed, all seven selected tests executed.
- Pinned sqlc v1.30.0 repeat generation: zero drift. Pinned actionlint v1.7.7: passed. gofmt and git diff --check: passed.
- `docker compose ... -p rideforge-policy ... run --rm migrate` through version 8, then guarded `down 1` and `up`: passed. Separate tests reject both up and down with active rides. No migration force operation was used.

An existing one-hour offer-deadline assertion initially failed because the corrected cap is 120 seconds; it was updated to compare expiration exactly with the persisted ride deadline, then the full PostgreSQL package passed. This is a changed policy expectation, not a skipped failure. Deploy through migration 000008 on drained/recreated prelaunch active data. The existing deadline worker must run in worker roles; if workers are unavailable, SQL still rejects new matching/offers/acceptance after the deadline and the durable scan recovers on restart. No new scheduler, polling optimization or publication priority was introduced.


## Historical implementation and verification (2026-12-05)

The independent Redis-client reproduction failed with `normal conflict returned error: redis: nil` before the correction and passed afterward. Reserve now distinguishes acquired, ordinary conflict and execution failure. The existing ranked candidate loop continues on ordinary misses without changing search budgets or batch size. A fresh acquisition UUID is stored on each offer and compared atomically during cleanup. An expired owner's release cannot delete a newer acquisition; failed acquisition never triggers release. Offline events leave unknown-owner reservations to TTL.

Empty matching attempts commit a five-second delayed matching.retry row and their processed marker in the existing event transaction. MAX_DRIVER_ATTEMPTS (default five) provisionally caps empty generations. Exhaustion or revoked route support commits MATCHING_FAILED plus ride.matching_failed. The terminal notification uses the existing PostgreSQL-state/version-fenced demand projection. The user approved this provisional prelaunch policy; it is not a production rider waiting SLA. Pending offers, non-MATCHING states and stale generations cannot claim new work. Actual dependency/persistence failures propagate and roll back the event transaction.

EventRouter collects exact-owner rollback cleanup and runs it after transaction/commit errors under a two-second context independent of request cancellation. Cleanup failure or process death still relies on TTL; Redis does not authorize assignments. Successful offers retain the existing durable expiration lifecycle. No H3/GEO, relay cadence, broker batching, pool or CompleteRide optimization was made.

## Changed areas

- Redis locker, reservation port and integration tests: normal NX misses, unique acquisition identity, invalid-input/response checks, owner comparison, duplicate and stale release tests.
- Matching engine and event router: bounded business outcomes, delayed retry/terminal event persistence, rollback cleanup, no unconditional offline unlock.
- Driver response and offer expiration: load/use persisted acquisition owner for cleanup.
- Ride domain, outbox event and repository: terminal state and database-clock initial publication delay.
- PostgreSQL ports/repositories, grouped SQL, generated sqlc files and schema snapshot: conditional terminal write and acquisition token storage; migration 000007 up/down.
- Demand projection and Kafka metric allowlist: ride.matching_failed integration.
- Benchmark, runner, bounded metrics, package READMEs, migration workflow, ADR-0031, runbook and project state. Stage 8.5B.1 files and measurements remain preserved.

## Verification executed

Commands ran from the repository root. Local secrets were loaded from ignored `.tmp/stage85b.env`; no credential-bearing connection string is retained here. Required-service runs set RIDEFORGE_REQUIRE_POSTGRES_TESTS, RIDEFORGE_REQUIRE_REDIS_TESTS and RIDEFORGE_REQUIRE_KAFKA_TESTS to 1, with the corresponding disposable service addresses.

| Check | Result |
| --- | --- |
| `go test -ldflags='-linkmode=internal' ./internal/infrastructure/redis -run TestDriverLockerContention -count=1` with real Redis | Failed before correction; passed afterward. Independent clients produced one winner; losing-owner/duplicate/stale release, expiry/reacquisition, cancelled context and closed-client failure passed. |
| Focused `TestMatchingOutcomeDurableRetryAndTerminal` and `TestMatchingContinuesAfterRealReservationConflict` with real PostgreSQL/Redis | Passed for durable retry/terminal persistence, stale generations, and candidate B's authoritative offer after candidate A was pre-reserved. Final dependency-backed Linux race run also passed concurrent ride transactions, rollback and cancelled-retry assertions. |
| `go test -ldflags='-linkmode=internal' -p 1 ./...` with all services required | Passed. |
| `go test -cover -ldflags='-linkmode=internal' -p 1 ./...` with all services required | Passed. Coverage includes packages with low/zero coverage; no overall coverage threshold claim. |
| `go vet ./...` and `go vet -tags=integration ./cmd/api` | Passed, including the final rerun. |
| Linux `go test -race -p 1 ./...` with real services | Passed with all three dependency requirement flags enabled. Initial run failed the location package's existing loopback-address guard; the corrected run used permitted host.docker.internal:26380 for REDIS_TEST_ADDR and passed every package. PostgreSQL tests used a separate migrated disposable database. |
| Migration 000007 up/down/up | Passed on a separate disposable integration database; ownership column count was zero after down and migration reapplied. |
| sqlc v1.30.0 regeneration/drift | Passed; generated file hashes unchanged on repeat generation. |
| `go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.7 .github/workflows/postgres-schema.yml` | Passed after approved dependency download. |
| `git diff --check` | Passed after removing an extra SQL EOF blank line. |
| Final Compose configuration | `docker compose --env-file .tmp/stage85b.env -p rideforge-perf -f docker-compose.stage84.yml -f docker-compose.stage85b.yml config --quiet` passed. |
| Stage 8.4/8.5A tagged regressions | Passed with RIDEFORGE_REQUIRE_STAGE84_TESTS=1: TestStage84RealAPIWorkerOfferFlow (10.37 s; first socket offer 5.896 s) and TestStage85TwoMarkets (18.14 s). |

The host disk filled while formatting a test. Only verified generated Go caches and an empty gofmt temporary file were removed; source and raw measurements were preserved. Docker subsequently stopped answering API/status calls. The user explicitly approved a global Desktop restart, which restored the engine. Corrected Linux races and tagged regressions then passed. No skipped test is counted as a passed dependency gate.

## Actual four-process results

All scenarios used two APIs, two workers, real PostgreSQL/PostGIS, Redis, Redpanda, authenticated WebSockets, fenced GPS, synthetic routes/grants, real ACKs and PostgreSQL assignment verification.

| Scenario | Observed result |
| --- | --- |
| 50 drivers, two markets, five rides at 5/minute, seed 301 | 5/5 creations, offers, ACKs and committed assignments; 567/567 measured GPS successes; zero unauthorized offers and pool waits. This used the already-exercised database and is a regression probe, not a fresh-volume baseline. |
| Fresh volumes, final binary, historical seed 201, 50 drivers/two markets/five rides at 5/minute | 5/5 creations, offers, ACKs and committed assignments; 573/573 measured GPS successes, 5 assignments/minute over 60 seconds, zero unauthorized rows and pool waits. All 15 offer rows contained acquisition owners; both fresh DLQ partitions had high watermark zero. |
| 12 drivers, one market, two arrivals at 120/minute, seed 302 | 2/2 offered and assigned; 43/43 measured GPS successes. Six successful reservations and three ordinary reservation misses demonstrate progress under contention. |
| No region grants, seed 303 | One created ride, zero offers/assignments, 168/168 GPS successes. After observing a delayed retry, both workers were stopped; one retry row remained unpublished in PostgreSQL; workers restarted and the ride reached MATCHING_FAILED with inactive Redis demand. Metrics reset across restart, so naive before/after counter subtraction is invalid for this run. |
| One authorized driver for two overlapping rides, seed 304 | One authoritative assignment and one MATCHING_FAILED ride; 155/155 GPS successes; no unauthorized offer. |
| Genuine Redis interruption | Redis was paused during an actual ride event and restored. Counter deltas recorded one matching.started Kafka retry, two ride.requested retries, one ride.requested retry exhaustion and one acknowledged infrastructure DLQ publication. The ride later reached MATCHING_FAILED at generation five with four retry rows, one terminal row and zero offers. |

Raw files: stage_8_5b_2a_clean_raw.json, stage_8_5b_2a_fresh_baseline_raw.json, stage_8_5b_2a_overlap_raw.json, stage_8_5b_2a_no_supply_raw.json, stage_8_5b_2a_insufficient_raw.json, stage_8_5b_2a_dependency_fault_counters.json, stage_8_5b_2a_fault_outcome.json, stage_8_5b_2a_fresh_outbox_timing.json and stage_8_5b_2a_redis_resource_sample.json. The analyzer detects decreased process counters, reports affected roles, and suppresses invalid deltas/histogram summaries. This was checked against the actual worker-restart raw run and the fresh baseline.

The overlap run made nine reservation attempts: six acquisitions and three misses, yielding six authoritative offers and two assignments. Its Kafka retry and DLQ publication deltas were zero. Configured burst spacing was 120 arrivals/minute; completed throughput over the full 20-second observation was 6 assignments/minute. The insufficient-supply observation lasted 70 seconds, with 1.714 created rides/minute and 0.857 assignments/minute; no-supply completed zero assignments. These tiny workloads are correctness probes, not capacity measurements.

Before fault injection, the runtime DLQ had two records. Bounded reads attributed both to unrelated integration-fixture matching.retry events whose synthetic geography was removed; neither referenced a benchmark ride. The deliberate Redis fault later generated an infrastructure DLQ record, as required. Do not describe the entire shared test broker as having an empty DLQ.

## Performance comparison

Historical Stage 8.5B.1 pooled request-to-offer p50/p95 was 4.868/4.890 seconds over 15 rides on fresh volumes. The final fresh-volume repeat used the same seed geometry, driver count, cadence, role count, image versions, warm-up and 60-second window. It measured **6.716/6.741 seconds** over five rides, which is slower. HTTP creation p50/p95 was 24.294/31.872 ms; request-to-committed-assignment p50/p95 was 9.858/9.913 seconds. Matching averaged 36.817 ms with a 100 ms p95 bucket upper bound; transaction p95 bucket upper bound was 64 ms. PostgreSQL pool waits remained zero. The host had undergone a Docker restart; this single small comparison does not establish causal attribution or a reliable tail. No normal-path speed improvement is claimed.

Read-only per-ride outbox timestamp aggregation measured mean insertion-to-publication durations of 2.698 seconds for ride.requested, 2.001 seconds for matching.started and 1.967 seconds for the first driver.offered row. Request insertion to first-offer publication averaged 6.697 seconds. Across all 35 published events, publication averaged 1.002 seconds/event. These observations locate most final-run latency in the durable publication path, but do not establish the cause of the historical difference. Outbox/publisher optimization remains Stage 8.5B.2B.

An instantaneous Redis sample four seconds into the measured window showed 1,825,216 used bytes (1.74 MiB), 26 commands/s at that instant, zero rejected connections and zero evictions. It is neither RSS nor an average/peak rate. Its error-reply counter was nine; a later error-category inspection showed ERR and NOSCRIPT replies, so this report does not claim zero Redis protocol errors or infer a failed ride from that counter. Fresh application warning summaries contained stale-heartbeat notices after GPS shutdown, with no structured application error. All measured GPS requests and assignments passed.

The earlier seed-301 run used an already-exercised database and measured 6.152/6.155 seconds; it remains a diagnostic, not pooled with the fresh comparison. No clean quantitative old-code contention baseline was constructed; the earlier contaminated diagnostic is not used as a throughput comparator. The adapter's failing/passing test supplies the direct defect reproduction, and the actual overlap run supplies corrected progress evidence.

## Remaining scope and limitations

All listed local correctness gates, final Compose validation and the fresh-volume comparison completed. Remote CI has not run. Process SIGKILL at each commit boundary and every requested PostgreSQL insertion-failure window have not been independently exercised; existing transactional replay tests and direct rollback tests must not be described as those exact fault injections. The existing incomplete CompleteRide path still prevents recycling accepted drivers for sustained capacity tests. Provisional retry policy, the observed latency slowdown, H3/GEO recall limits, mobile delivery and production legal market activation remain separate concerns. No production capacity or complete ride lifecycle claim is made.

## Deployment and rollback

Use disposable prelaunch environments only. Drain old API/worker processes, apply migration 000007 and clear old advisory driver:lock:* keys before starting the token-aware binary. New application offers persist owners transactionally; nullable rows exist for migration/test fixtures and cannot authorize deleting an unknown owner. Pending delayed retries preserve aggregate order and can defer later same-ride events by the initial delay. Restart recovery uses PostgreSQL/outbox state, not memory timers. Rollback requires a clean prelaunch database and cleared advisory keys because old binaries do not understand MATCHING_FAILED or the acquisition-token protocol. Do not remove ownership storage while token-aware workers are active.
