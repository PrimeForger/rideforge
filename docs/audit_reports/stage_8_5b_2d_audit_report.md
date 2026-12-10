# Stage 8.5B.2D repository audit

Date: 2026-12-07. See the verification report for measured results and final scope.

## Actual execution and audit answers

References below name current source symbols, not an assumed target architecture.

| Questions | Actual implementation |
| --- | --- |
| 1, 5: begin and marker | `application/EventRouter.handleTransactional` calls the transaction port. `postgres/TxManager.WithinTx` calls `sql.DB.BeginTx`, then the router inserts `(event_id, matching-service)` via `ProcessedEventRepository.InsertIfNotExistsTx` before dispatch. A duplicate returns without business work. |
| 2–4: lock, generation, business attempt | `DriverRepository.ClaimMatchingAttemptTx` executes generated `RideLockMatchingAttemptTx` (`queries/rides.sql`, FOR UPDATE), verifies status, expected generation, pending offers and persisted budget, then increments `dispatch_attempt` and version. The increment consumes an attempt only on commit, including positive-offer and empty business outcomes. Infrastructure rollback consumes none. |
| 6–7: lock order | Processed-marker unique-key insertion; ride FOR UPDATE; current origin/destination service-area FOR SHARE and active route FOR SHARE; selected driver grant rows FOR SHARE; offer row writes; outbox aggregate transaction advisory lock and insert. The geography reads are in `geography_repository.go` and generated `queries/geography.sql`. Grant rows are checked before that candidate's Redis reservation. Area/route locks are already held throughout discovery; grant locks acquired for earlier candidates remain held while later candidates are reserved. |
| 8–9: occupancy and external work | One connection is retained from BeginTx through commit/rollback. Discovery executes Redis H3 density/member samples, GEO prefixes and accepted-location refinement; the candidate pipeline loads driver data and already-offered information; reservations execute SET NX; failure cleanup executes owner-checked Lua. Batched authorization uses `DriverAuthorizationRepository.EligibleDrivers` on the pool outside the held transaction. Pipeline read adapters can likewise need another pooled connection. Ranking CPU also extends transaction lifetime. |
| 10–13: authority versus speculation | Ride state/generation/deadline, pending offers, final area/route/grants, authoritative offer and owner persistence, processed marker and outbox must remain atomic. Discovery, candidate enrichment/filtering and ranking are speculative reads, but moving them before the lock requires a trustworthy immutable snapshot and final revalidation. A speculative result cannot authorize an offer or consume a business generation. No move is justified solely by its being read-only. |
| 14: Redis deadline | `FallbackStrategy.FindCandidates` has a two-second child context and finite work ledger. Before this stage `redis.NewClient` left go-redis v9.18.0 ContextTimeoutEnabled false. Its pinned `baseClient.context` replaced socket contexts with Background. Real CLIENT PAUSE reproduced 1.283 s successful completion under a 100 ms caller budget. Enabling the existing option corrected this to a deadline error at 100.615 ms. Reservations and pipeline work are outside the search child context; without a caller deadline they retain default socket/retry bounds. Discovery timeout is not a whole-transaction deadline. |
| 15–16: rollback and ambiguous commit | Acquisitions have unique UUID owners; offers store owners. Known failed event transactions invoke bounded independent compare/delete cleanup. Crashes use TTL and durable offer mechanisms. Before this stage every commit error invoked cleanup even if the server had committed. The correction classifies commit errors through `ports.ErrTransactionOutcomeUnknown`, preserves the original error and skips destructive cleanup. Kafka still gets an error. Retaining a reservation unnecessarily on a server-rejected commit costs at most its remaining TTL. |
| 17–20: competing operations | Cancellation and deadline/expiration/acceptance acquire the ride row, and wait behind matching. Area/route changes can wait behind FOR SHARE. A grant revoked during discovery before the final grant lock is visible and rejects that candidate; revocation after the grant lock waits for commit. Acceptance rechecks current policy and grants after an earlier offer. Deadline/offer insertion/acceptance use `clock_timestamp()`, not transaction-start NOW, so waiting does not authorize an overdue offer. The independent expiration worker remains necessary even with zero offers or lost Kafka delivery. Cancellation currently uses domain/repository orchestration, without a public rider cancellation endpoint. |
| 21: pool exhaustion | Production caps are ten open/five idle per process. Held matching transactions plus nested pooled reads can exhaust a pool if enough matching operations execute in the same process. A deterministic ten-transaction component probe demonstrates pool waits and bounded discovery failure. This is not the current Kafka concurrency: one consumer loop executes handlers serially per worker. No pool enlargement is introduced. |
| 22–24: process death and replay | Death during discovery or before offer persistence rolls back the SQL transaction on connection loss, including generation and marker; any Redis acquisition survives only until TTL unless durable state committed. Replay during an active duplicate marker insertion waits on its unique key; after rollback it can proceed, after commit it skips. Resource-level duplicate event IDs are separately fenced by expected generation and pending-offer checks. |
| 25–26: fencing and accounting | `InsertRideOfferTx` rechecks MATCHING, current generation and database-clock deadline, and caps expiration with LEAST. Acceptance separately checks pending offer, current generation, current route/grants, ONLINE driver and assignment uniqueness. Infrastructure error rolls back generation/marker/outbox together. Persisted max5, retry10000 ms and insertion+120 s deadline never reset on replay or configuration changes. |
| 27–28: demonstrated concurrency and bottlenecks | `kafka/Consumer.Consume` fetches and synchronously processes one message at a time; two partitions and two worker processes bound actual dispatch concurrency. Real Redis pauses demonstrate proportional ride-lock occupancy and blocked cancellation/deadline/route operations. Ten simultaneous held component transactions demonstrate nested-read pool saturation. These do not prove production-scale capacity, PostgreSQL CPU saturation, or a need for durable multi-step claims. |

## Migration and architectural boundaries

The actual chain is 000001–000008, with paired up/down files. The earlier
000006–000012 prelaunch series was consolidated into 000006 at the user's
request; 000007 adds reservation ownership and 000008 persists matching policy.
No Stage D migration or SQL change is needed. Existing uncommitted source,
migrations and historical artifacts are preserved.

H3/Redis still discovers proximity; PostGIS resolves boundaries; service-area
policy determines supported routes; driver grants authorize drivers; PostgreSQL
transactions authorize offers/assignments. No market-specific dispatch algorithm,
cell ownership, extra scheduler, execution table or distributed transaction is
introduced. The concrete matching transaction remains an explicit exception to
ADR-0019's general preference to avoid external calls under critical locks.

## Recovery limits

An error after COMMIT is not proof of rollback, even with ownership-safe Redis
deletion. The correction conservatively leaves TTL/durable-offer recovery in
charge. Simulated lost acknowledgement is distinguishable from a physical network
partition or server crash. PostgreSQL connection death, broker replay, leases and
TTL provide different recovery mechanisms; their tests must not be conflated.

Ten-way component saturation is outside the current serial-per-worker dispatch
model. Increasing consumer concurrency later must revisit nested pooled reads and
transaction occupancy first. A PostgreSQL outage, stopped deadline worker or
long database lock can delay terminal processing; the overall business deadline
rejects offers/acceptance but is not a hard wall-clock guarantee for final state
visibility. Cancellation is authoritative once its transaction obtains the lock
and commits, not immediately on API/request arrival.
