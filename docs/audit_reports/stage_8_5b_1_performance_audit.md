# Stage 8.5B.1 performance audit

## Scope and deployed path

This audit uses the current Stage 8.4 two-API/two-worker Compose topology and Stage 8.5A geographic rules. PostgreSQL/PostGIS is authoritative for rides, offers, driver grants and service-area decisions. Redis stores derived driver/H3/GEO presence, reservations and session routes. Redpanda carries outbox events. No matching, retry, polling, pool, schema or market policy setting was changed for this measurement.

```mermaid
sequenceDiagram
  participant Rider
  participant API
  participant PG as PostgreSQL/PostGIS
  participant Relay as Outbox worker
  participant Kafka as Redpanda
  participant Worker as Event worker
  participant Redis
  participant Driver as Driver WebSocket
  Rider->>API: POST /rides
  API->>PG: Resolve 2 coordinates, validate route, insert ride + ride.requested
  API-->>Rider: 201
  Relay->>PG: Claim ride.requested
  Relay->>Kafka: Publish and wait for ACK
  Worker->>PG: Process ride.requested, commit matching.started
  Relay->>PG: Claim matching.started
  Relay->>Kafka: Publish and wait for ACK
  Worker->>PG: Lock ride and start matching transaction
  Worker->>Redis: H3 or GEO discovery and reservation
  Worker->>PG: Check grants, insert offers + driver.offered, commit
  Relay->>PG: Claim driver.offered
  Relay->>Kafka: Publish and wait for ACK
  Worker->>Redis: Publish offer route to owning API
  API->>PG: Recheck live offer eligibility
  API-->>Driver: WebSocket offer
  Driver->>API: ACK; separate acceptance command
  API->>PG: Persist acceptance command and outbox event
  API-->>Driver: HTTP 202
  Relay->>Kafka: Publish driver.accepted
  Worker->>PG: Authoritative assignment transaction
```

The relay runs immediately and then on a two-second ticker, claiming up to 50 events per pass. Two workers compete safely through fenced PostgreSQL claims; each Kafka consumer processes a fetched message before its offset commit. One ride traverses three outbox publication boundaries before the socket offer. The accept command introduces another asynchronous event boundary; HTTP 202 is not assignment commit. `MatchingDurationSeconds` ends before the enclosing transaction commit. A successful Redis route is not proof that the device received the offer; the benchmark measures socket arrival independently.

## Measurement inventory

Existing metrics already cover Kafka processing and retry outcomes, outbox backlog and publication, matching, candidate lookup/ranking, location updates, offer routing and recovery. Stage 8.5B.1 adds fixed-label local histograms for ride creation, endpoint resolution, transaction lifetime, event handler transaction, outbox claim/age/finalization, grant filtering, offer persistence, Kafka handler execution and WebSocket queue/write. The probe exposes `database/sql.DBStats` gauges for each role. IDs, sessions, coordinates, cells and event payloads are excluded from metric labels. The benchmark samples per-process metrics before and after each run and records monotonic client request-to-offer and request-to-accept durations. Outbox claim age starts at row insertion, so it includes pre-commit time and any host clock difference; it is not a pure commit-to-claim measure. Kafka broker fetch wait and a cross-process trace are not yet directly timed.

## Persistence and query review

- Ride creation resolves both PostGIS boundaries and the active service-area route while holding its transaction, then inserts the ride and outbox row. This protects the geographic and event decision together, but increases transaction lifetime.
- `matching.started` processing holds a ride transaction during Redis H3/GEO discovery and reservation, PostgreSQL grant checks, ranking and offer insertion. This is a known lock and pool occupancy risk; Stage 8.5B.1 measures it without moving work across the authority boundary.
- The outbox claim query selects the earliest eligible unpublished event per aggregate, uses `FOR UPDATE SKIP LOCKED`, and marks a lease. It has aggregate-order and claim indexes from migration 000006. The relay publishes one claim at a time and finalizes after broker acknowledgement. Queue age and backlog must be interpreted with the sequential publisher and two-second poll cadence in mind.
- `queries/geography.sql` contains generated PostGIS resolution, route and grant SQL. A representative synthetic point in the disposable database used the `idx_service_areas_boundary` GiST scan, returning one row in 0.158 ms execution (30 shared hits), and the `idx_administrative_regions_boundary` GiST scan, returning one row in 0.218 ms (30 shared hits). These are single-query warm-cache EXPLAIN results, not end-to-end latency or evidence about a large polygon corpus.
- The bounded GEO fallback fetches at most `CandidateLimit` drivers, then applies driver authorization. A deterministic test reproduces a saturated 50-driver unauthorized prefix hiding an eligible driver at rank 51. This is a confirmed recall limit in the algorithm, not evidence that it occurred in the baseline workload. H3 filters during ring expansion, so its candidate budget has different recall semantics.
- A real two-market mixed-grant probe placed unauthorized drivers at pickup and authorized drivers about 1.3 km away. One market received three valid offers; the other had no offer. Worker metrics recorded two H3 rings visited and its logs reported zero loaded candidates for the failing ride, although its declared search radius was 5 km. This confirms a configured ring-search recall boundary in that synthetic geometry. It does not prove the 5 km radius is fully covered by the current H3 budget, and it is distinct from GEO's post-limit authorization issue.
- The Redis locker uses `SET NX` and currently returns `redis.Nil` as an error when a candidate is already locked. `MatchingEngine` aborts the matching transaction on that error rather than trying the next eligible driver. An early overlapping-ride diagnostic reproduced the same candidate retry in worker logs. The diagnostic also had delayed acceptance, so its ride success ratio is not a clean throughput estimate.
- A real no-grant fixture kept drivers geographically present but produced zero offers and assignments. The `matching.started` handler retried the expected no-supply result three times and sent the event to DLQ. This is safe for assignment authority but consumes retry and operator capacity for a normal business outcome.

## Operational and correctness boundaries

The synthetic harness uses separate market polygons, active routes and region grants, authenticated WebSockets, session-fenced GPS, open-loop ride arrivals, ACK and acceptance, and direct read-only PostgreSQL verification of created offers. Each ride consumes a driver; the current API has no authoritative complete-ride path suitable for recycling drivers during a long benchmark. Heartbeat recovery remains enabled. GPS must run throughout fixture setup because sequential online/session creation can exceed the heartbeat deadline. Setup traffic is excluded from measured GPS counts and metric deltas.

No load result from a failed or contaminated fixture is treated as baseline evidence. The first fixture overlapped market polygons and produced 422s; another let early drivers go stale and lost supply. Both were corrected in the test harness. The raw failed sample is retained separately for diagnosis. Quantitative workload and resource conclusions belong in the baseline report.

## Relevant decisions

ADR-0007 PostgreSQL authority, ADR-0008 PostGIS, ADR-0009 Redis real-time state, ADR-0012 outbox, ADR-0018 regional validation, ADR-0019 transaction boundaries, ADR-0021 degradation, ADR-0022 observability, and ADR-0025 testing.

## Final implementation boundary review

The production changes are metric observations and scrape-time pool gauges. The benchmark, synthetic market setup, direct read-only database checks and acceptance orchestration live only in an opt-in integration test. No SQL query, migration, geographic policy, matching decision, reservation rule, Kafka delivery rule, outbox schedule, pool limit or process role was changed. The diff removes no existing public function or adapter method.

H3/Redis still supplies nearby candidates; PostGIS still resolves configured boundaries; service-area and route policy still decide platform support; driver-region grants still determine individual eligibility; PostgreSQL transactions still authorize offer and assignment. The matching engine has no market-specific branch. Timing in `RideService` follows the repository's already documented application-observability dependency exception; it does not add direct SQL or a geographic adapter to the application layer. That broader exception remains recorded in `docs/STATUS.md` for a coordinated architecture cleanup.
