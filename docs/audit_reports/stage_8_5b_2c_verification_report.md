# Stage 8.5B.2C verification report

Date: 2026-12-06. **COMPLETE — LOCALLY VERIFIED** for the documented disposable synthetic scope. Remote CI and production activation have not run.

## Implemented changes

The accepted audit reproduced two independent defects: H3 rings zero/one did not cover the advertised five-kilometer radius, and a nearest-50 GEO limit hid an authorized driver at rank51. It also found unbounded whole-radius H3 refinement and H3 scanning until enough valid members appeared.

Production now composes the existing H3 and GEO strategies with one per-attempt work ledger. Positive-count SRANDMEMBER samples raw H3 members; there is no scan-until-valid loop. GEOSEARCH ASC COUNT progressively retrieves bounded nearest prefixes. Rejected, duplicate and malformed identities are tracked before metadata/authorization work; repeated prefixes still consume transfer allowance. No offset pagination or COUNT ANY is used.

Both paths use the same bounded read-only Lua refinement over supplied IDs: accepted coordinates, positive location sequence, accepted/current session equality, ONLINE state, heartbeat, Redis-clock freshness and actual spherical pickup distance. Outside-radius/stale/obsolete candidates are rejected before eligible-target consumption. The whole-radius refinement query is removed. The regional authorization callback remains batched and separate from spatial validation.

H3 examines intervening rings, charges cell work before Redis calls, and reserves raw/time capacity for justified fallback. Final review also bounded density SCARD probes: density and membership operations both consume spatial capacity. The first density probe is charged before initial profile selection, and consumed work survives tightening. Existing used adapter methods remain available with bounded semantics; no required driver/location/recovery operation was removed.

Changed surfaces: discovery search state/budgets/strategies/lookup/density/policy/expansion; Redis GEO/H3 adapters; composition/configuration; bounded observability; targeted tests and benchmark tooling. No production SQL/schema, ranking, reservation protocol, matching transaction structure, producer, polling or topic partition change was made.

## Budget and geographic semantics

| Responsibility | Effective behavior |
| --- | --- |
| Geographic radius | Persisted ride pickup and existing retry policy: default5 km, expanding up to configured25 km. Spherical distance uses the Redis-compatible Earth radius; it is not road distance or polygon authorization. |
| Spatial work | Existing profiles tighten ring/cell limits. Global cap150 cell operations; SCARD probes and membership reads both count, including repeat operations on one geographical cell. Ring generation is capped at20 before calling H3. |
| Unique raw inspection | DISCOVERY_MAX_RAW_CANDIDATES defaults200, accepted1–2000. Stale, unauthorized and malformed raw identities consume inspection capacity. Duplicates do not trigger repeated effective evaluation. |
| Raw transferred members | At most4× raw allowance across H3/GEO, including overlapping GEO prefixes. This is a member-count bound, not a protocol-byte bound or a count of validation replies. |
| Eligible target | Existing candidate target/profile limit after freshness, radius and business filtering. Default initial target50; profile limits can tighten it. Offer count remains independently selected by existing matching policy. |
| H3 allocation | Half the raw allowance, at most twice that allocation in raw transfers, and half the between-operation execution window. A one-member allowance uses GEO directly. |
| GEO rounds | At most four increasing nearest prefixes, initially at least50 or the smaller raw cap. Ends on eligible target, raw/transfer/round/execution exhaustion or a raw short prefix. |
| Execution | DISCOVERY_TIMEOUT defaults2s, accepted100ms–10s, bounded by parent context. Between-operation budget exits are separate from dependency errors. In-flight I/O deadline/cancellation errors propagate; they are not silently relabeled no supply. |

SRANDMEMBER gives an unordered bounded sample, not nearest/exhaustive H3 membership. GEO COUNT bounds response members but not Redis's internal geographical computation. Density pipelines and Lua internal reads also cost server work. Raw transfer counters exclude validation reply elements, density integers, script-cache fallback and wire retries. Logical spatial calls and density batches are recorded separately; actual network round trips and server CPU bounds are not inferred.

A finite budget can miss eligible supply. A short GEO prefix describes that observation, not a consistent snapshot of moving supply. Previously rejected drivers are not reevaluated after movement/grant changes within the attempt; later durable attempts may observe them again. Ranking is over the discovered eligible pool, not a globally optimal set. Existing RingStep settings cannot cause traversal to skip intervening rings.

## Architectural and lifecycle review

- H3/GEO discover proximity and validate accepted location evidence.
- PostGIS still resolves configured boundaries.
- Service-area policy still checks route support.
- The original batched PostgreSQL grant callback authorizes drivers.
- PostgreSQL still fences matching generations, offers, deadlines and assignments.
- Redis reservations remain advisory, acquisition-owned and safe under stale cleanup.

No new geographic ownership, market-specific matching branch, legal abstraction, database table, distributed scheduler or authorization cache was added. Five total matching attempts, persisted10000 ms retry interval and120-second deadline remain unchanged. Search expansion/fallback occurs within one business attempt. Actual failures roll back transaction outcomes/processed markers under the established Kafka protocol; normal bounded exhaustion uses the existing durable unsuccessful policy.

## Actual workload results

Two APIs/two dispatch workers shared PostGIS15/3.5, Redis7.4.4 and Redpanda24.3.10, two topic partitions, existing10/5 PostgreSQL pool caps, synchronous BatchSize1/RequireAll and100 ms relay polling. All data is synthetic. Each ride uses fresh authenticated WebSocket/location-session evidence and verifies authoritative offers and assignments. Drivers are not recycled through an incomplete completion path.

| Fixture | Requests | Socket offers / assignments | Offer p50 / p95 ms | Discovery p95 bucket upper ms |
| --- | ---: | ---: | ---: | ---: |
| Accepted before dense, seed501 | 5 | 5 / 5 | 217.794 / 299.872 | 10 |
| Clean after dense repeat, seed801 | 5 | 5 / 5 | 257.897 / 288.191 | 5 |
| Sparse, seed603 | 2 | 2 / 2 | 234.971 / 267.285 | 5 |
| Mixed about1.3 km, seed612 | 2 | 2 / 2 | 212.046 / 229.103 | 5 |
| GEO-only rank51, seed607 | 1 | 1 / 1 | 310.931 / 310.931 | 5 |
| Overlap, seed606 | 2 | 2 / 2 | 171.678 / 174.968 | 5 |
| No authorized supply, seed605 | 1 | 0 / 0, terminal failure | not applicable | 5 |

The before and clean after dense trials both use50 drivers, two markets, five arrivals/minute, five-second GPS cadence/warm-up and a60-second window on fresh volumes. Seeds501/801 use identical physical coordinates. Both measured563/563 GPS successes; the final repeat additionally recorded563 HTTP202 GPS responses. Offer p95 decreased3.9%; p50 increased18.4%. Five samples do not support statistical significance or a reliable p99. No latency SLA or capacity claim is made.

Committed-assignment p95 was438.007 ms before and397.689 ms after. Matching execution p95 histogram upper bound was50 ms in both. The matching.started transaction-handler p95 upper bound was64 ms in both (five samples), a handler/transaction boundary measurement, not isolated SQL-only duration. Pool-wait increments were zero.

The earlier dense seed502 trial measured324.728 ms offer p95. Seed601 measured399.701 ms during concurrent test/build activity and is diagnostic, not the clean quantitative comparator. The isolated seed701 repeat measured281.871 ms but had562/563 GPS successes with one unattributed miss; it is retained separately and not pooled with the all-success repeat. No historical raw artifacts were overwritten or censored.

Historical B1 mixed-distance evidence offered one of two rides; the corrected fixture offered/assigned both and collected all eight intended authorized drivers across its two static markets. The unit H3 geometry test still documents why ring count alone does not promise radius coverage. The corrected combined pipeline finds the intended supply via remaining-budget GEO. This is fixture recall, not exhaustive regional recall.

Rank51 has fifty closer unauthorized drivers and one farther authorized driver with fresh accepted GPS and durable grant. With H3 disabled only in the disposable workers, two GEO prefixes transferred101 members, inspected51 unique identities, skipped50 repeated observations, executed two authorization batches and produced one valid PostgreSQL offer/assignment. The old characterization returned zero eligible candidates.

## Work and resource observations

Totals below are per workload, not per ride. No-supply covers five business generations.

| Fixture | Unique inspected | Raw transferred | Collected eligible | Cell operations / density portion | GEO rounds | Spatial adapter calls | Density batches | Grant batches |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Clean dense, five attempts | 121 | 242 | 121 | 70 / 35 | 5 | 45 | 10 | 5 |
| Sparse, two attempts | 12 | 20 | 12 | 28 / 14 | 2 | 21 | 4 | 5 |
| Mixed-distance, two attempts | 12 | 20 | 8 | 28 / 14 | 2 | 20 | 4 | 4 |
| Rank51, one attempt | 51 | 101 | 1 | 0 / 0 | 2 | 4 | 0 | 2 |
| Overlap, two attempts | 24 | 48 | 24 | 28 / 14 | 2 | 18 | 4 | 2 |
| No supply, five attempts | 60 | 120 | 0 | 70 / 35 | 5 | 45 | 10 | 5 |

Dense search averaged24.2 unique identities,48.4 raw transferred members,14 cell operations and one grant batch. The logical command count is16/search when adding seven density SCARD commands to nine spatial calls; logical batches are11/search when adding two density pipelines. These exclude commands inside validation Lua and script-cache/wire retries. Exact measured wire round trips and comparable before-change command counts are unavailable, not estimated.

The one-cell profile runtime probe collected twelve valid candidates through GEO after one density cell operation, with zero H3 membership reads, then committed an assignment. Its counters show one cell/density operation, one GEO round and two spatial calls. This directly verifies first-profile accounting.

A resource snapshot during an isolated dense repeat recorded PostgreSQL2.33% CPU/76.82 MiB, Redis0.20%/10.36 MiB, broker0.32%/331.9 MiB, APIs0.06%/23.34 MiB and0.05%/16.66 MiB, workers0.88%/17.09 MiB and4.01%/16.55 MiB. Pool waits were zero. These are single Docker samples, not means/peaks. A separate scenario snapshot recorded Redis2247032 used bytes,16617472 RSS bytes, zero evictions/rejected connections and one instantaneous operation/s; it is not dense average throughput. Raw resource files retain timestamps/context. No same-method before CPU/command sample exists for a causal resource comparison.

## Concurrency, failures and replay

The overlap fixture committed both rides while skipping three normal reservations. Both happened to hash to one worker; this alone was not presented as cross-worker concurrency. An additional queued-burst probe stopped only the two disposable workers after supply readiness, queued four HTTP requests, then started both. All four assigned: each fresh worker handled two matching attempts, with twenty normal reservation misses combined and twelve successful acquisitions. This run deliberately resets processes, so latency/counter deltas are invalid; absolute fresh-process counters and control evidence supply correctness proof.

Redis tests cover a10000-member stale population with a17-member raw sample, malformed/duplicate identities, no premature eligible-target consumption, context cancellation, wrong-type execution failure, closed Redis client, deterministic accepted movement between cell capture and refinement, independent clients, session replacement and5 km inside/outside boundaries at latitudes0,+60,-60. No server-wide Redis interruption is claimed for this stage.

A real PostgreSQL authorization dependency was closed during a matching probe. The error propagated and the ride transaction left generation0, zero offers and zero retry/terminal events. This is a closed-client failure injection, not a stopped PostgreSQL server. Existing required-service regressions retain regional revocation, reservation ownership, transaction rollback, stale generations, processed-event replay, deadline enforcement and assignment uniqueness.

The saved thirteen-row authority snapshot contains twelve accepted rides and one MATCHING_FAILED ride at generation5/max5/retry10000 ms, zero pending events, no unsuccessful offer, and all thirteen demand memberships inactive. Latest clean dense assignments are additionally checked by the harness. No unauthorized offer appeared in any workload. The no-supply windows recorded no Kafka handler retry or DLQ increment.

Three later driver.offline DLQ records came from the deployment test deleting fixture rows immediately after asynchronous offline requests; none belongs to the six benchmark driver sets. Diagnostic JSON retains their types/errors. The test cleanup now waits for outbox publication and matching-service processed markers before deletion. Both deployment regressions passed afterward with no new DLQ records. Production consumer behavior/retries were not weakened. The later fresh isolated repeat had zero DLQ watermarks on both partitions and a stable two-member consumer group with zero lag. Thus zero no-supply DLQ is distinguished from the earlier harness artifact; no blanket zero-DLQ claim is made for all diagnostics.

## Verification commands and status

Commands ran from the repository root using ignored local credentials, never printed. Adapter suites used a separately migrated latency_tests database; runtime workloads used rideforge. Required PostgreSQL, Redis and Kafka flags were set to1 and their disposable addresses supplied. Shared PostgreSQL fixture suites were serialized with -p 1.

| Gate | Actual command / result |
| --- | --- |
| Before characterization | Focused H3/GEO characterization tests passed, reproducing the limitations. New API/behavior tests failed before implementation. |
| Focused discovery/config | go test -ldflags='-linkmode=internal' ./internal/application/dispatch/discovery/... ./internal/config — passed. |
| Required-service full native suite | go test -tags=integration -ldflags='-linkmode=internal' -p 1 -count=1 ./... — passed. |
| Full native coverage | Same suite with -cover — passed. Final affected-package coverage reruns passed; strategy83.8%, expansion79.6%, Redis49.0%, config94.4%. Low/zero-coverage packages remain; no repository-wide80% claim. |
| Initial density probe | Reproduced replenishment with a failing focused test, corrected initial cell allowance, then passed discovery coverage/race and real one-cell runtime probe. |
| Final complete Linux suite | go test -json -race -tags=integration -p 1 -count=1 ./... with all services required — passed: 327 test/subtest events across 29 packages, zero failures; skipped variants retained in linux_race_summary.json. |
| Additional focused Linux checks | Discovery-budget contracts, new PostgreSQL authorization rollback, Redis boundary/movement/stale/error tests passed. |
| Actual four-process cases | All workload wrappers, one-cell probe, queued cross-worker burst and deployment regressions passed as described. |
| Deployment tests | Required Stage84 flag; go test -tags=integration -count=1 -run '^(TestStage84RealAPIWorkerOfferFlow|TestStage85TwoMarkets)$' ./cmd/api with host linker flag — passed, including cleanup correction. |
| Static checks | go vet ./... and integration-tagged cmd/api vet, gofmt and diff whitespace checks passed. |
| SQL generation | Pinned sqlc v1.30.0 regeneration produced zero drift. No B2C production SQL or migration was needed. |
| Compose / workflows | Compose config --quiet passed. No B2C workflow change; older uncommitted workflow changes were preserved. |
| Remote CI | Not run. |

Final race summary lists skipped tests separately: externally configured runtime harnesses, private subprocess helper entries, and opt-in actual Redis restart variants. Runtime harnesses ran separately against real processes; skipped destructive variants are not counted as passed. Existing actual relay child-process kill/ack recovery tests ran in the full dependency suite. Windows race linking remains unavailable; Linux supplies the race evidence.

Intermediate failures were test-first missing APIs, the intentionally reproduced initial-density accounting assertion, and a temporary density-provider return-signature compile error corrected before verification. PowerShell treated Docker progress stderr as a native error in one control command, but the saved barrier showed four queued requests and both workers restarted; the workload and readbacks passed. No approval controls were bypassed.

## Deployment, rollback and limitations

Deploy the compatible worker binary with existing H3 resolution and keys. New settings are optional; defaults are finite. No database migration, spatial reindex, location-client change, extra database connection or new infrastructure is required. Existing role ownership, authenticated location/session fencing and reconciliation remain intact. Mixed compatible workers retain PostgreSQL safety but only upgraded workers provide corrected recall/metrics; use consistent settings for measurement.

Rollback to the preceding migration-000008-compatible binary restores the old discovery limitations. Do not clear rides, assignments, processed markers, spatial indexes or pending outbox work, reset generations, weaken acknowledgements or roll back persisted rider policy. Lower work budgets can reduce recall; higher budgets can increase server work and transaction duration.

Finite recall, unordered H3 sampling, moving supply, spherical rather than road/ellipsoid distance, Redis GEO supported latitude/server semantics and unmeasured exact server CPU/wire cost remain explicit limits. No production market, exhaustive geographic recall, global optimal ranking, sustained capacity or complete ride lifecycle is certified. No Stage 8.5B.2D work was included.

After saving evidence, removed only the rideforge-discovery containers/network/volumes and the generated race-cache volume/runtime environment file. Prior worktree changes, historical benchmark artifacts and unrelated Docker projects were preserved.
