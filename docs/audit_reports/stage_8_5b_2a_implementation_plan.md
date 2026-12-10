# Stage 8.5B.2A implementation plan

## Confirmed reproduction

The independent-client Redis contention test fails with `normal conflict returned error: redis: nil`. `RedisDriverLocker.Reserve` uses `SetArgs(NX)`; go-redis returns `redis.Nil` for the normal missing SET reply. `MatchingEngine.offerCandidate` already continues for `false, nil`, but propagates this error and rolls back the event transaction. Normalize only this response in the adapter, reject unexpected successful responses, preserve dependency and cancellation errors, and exercise real independent clients.

## Ownership and transaction review

Current reservation identity is ride UUID, TTL comes from `DriverLockerOptions.LockTTL`, and Lua release compares ride UUID before deleting. This protects different rides but cannot fence two acquisitions for the same ride after expiry. `ForceRelease` on a delayed offline event is unconditional. Offer insertion failure releases the current candidate; earlier acquired reservations on a later failure or commit failure survive until TTL. These need explicit acquisition identity before cleanup can be advertised as safe across generations. Do not add a process-local ownership map.

## No-supply policy decision

The audited domain permitted MATCHING to ACCEPTED or CANCELLED only. The user approved adding MATCHING_FAILED with provisional bounded retries. Reuse the existing outbox next_attempt_at: schedule matching.retry after five seconds, with the current generation, and cap zero-offer generations using MAX_DRIVER_ATTEMPTS (default five). Exhaustion or revoked route policy commits MATCHING_FAILED and ride.matching_failed in the same transaction as the processed marker. Demand projection reads current authoritative state and removes terminal membership with its existing version fence. This is prelaunch policy, not a production rider waiting SLA. No new scheduler is required.

## Verification and scope

Test normal conflict, one independent-client winner, losing-owner cleanup, duplicate release, cancellation and dependency errors first. Then verify ranked candidate continuation, real competing rides, and repeat the existing clean benchmark on disposable services. Preserve original raw measurements. Full closure requires acquisition-safe cleanup and durable no-supply state, demand tombstones, replay/generation tests, dependency-backed concurrency and restart tests. Migration 000007 adds a nullable acquisition owner column; new application offers always save an owner inside their transaction. Generate queries with sqlc v1.30.0. Drain processes and clear prelaunch advisory reservation keys before the token protocol switch; rollback requires clean prelaunch state. No H3/GEO, relay scheduling optimization, producer batching or pool optimization is included.

## Policy correction 2026-12-06

The approved values supersede the earlier choice: persist five total business attempts, a 120-second overall deadline and a ten-second retry interval per ride. Reuse the expiration worker for independent due-ride termination, cap offers and acceptance/delivery at the overall deadline, and preserve outbox order while distinguishing immediate authoritative cancellation from delayed notification. Add migration 000008 after the consolidated 000006/ownership 000007 chain, requiring drained prelaunch active rides. See the verification report compliance table.
