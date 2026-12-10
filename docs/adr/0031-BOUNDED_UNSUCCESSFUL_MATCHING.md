# ADR-0031: Bounded unsuccessful matching

**Date:** 2026-12-05
**Status:** Accepted for prelaunch implementation; production rider policy remains provisional
**Deciders:** RideForge user and implementation agent

## Context

Redis reservation misses were propagated as infrastructure errors. Empty attempts had no offer deadline to drive recovery, so Kafka retries ended in DLQ while the ride stayed MATCHING. The domain supported acceptance or cancellation only. The user explicitly approved adding MATCHING_FAILED with a provisional bounded retry policy.

## Decision

Normalize only Redis NX nil replies to ordinary contention. Use a fresh UUID for each successful acquisition and persist it on the offer; compare that UUID for cleanup. PostgreSQL remains authoritative. Transaction rollback cleanup uses those exact owners, and abandoned reservations expire through TTL. Offline events do not unconditionally delete reservations.

Policy correction (2026-12-06): every ride snapshots a five-attempt maximum (initial attempt included), a ten-second retry interval, and a database-clock deadline 120 seconds after insertion. These values are persisted on rides by migration 000008 and never refreshed by claim, replay, restart or process configuration. All committed business matching generations count, whether or not they create offers. The previous five-second/empty-only implementation did not satisfy this policy.

Offer insertion caps expiration at the overall deadline; acceptance and delivery independently check that deadline. The existing offer-expiration worker also scans due REQUESTED/MATCHING rides independently of offers or Kafka and atomically fails them, expires pending offers and inserts the terminal event. Terminal demand uses the existing version-fenced projection. Delayed original requests cannot restart terminal rides.

Delayed retry rows retain aggregate order and may defer later notifications. Authoritative cancellation commits immediately through the versioned ride transaction; a public rider cancellation endpoint is not implemented by this stage. Publication eligibility is distinct from authoritative state. Migration 000008 requires drained/recreated active prelaunch rides on both up and down; it never grants existing active rides a fresh deadline.

## Alternatives considered

- Return nil without durable work: strands rides without offers.
- Cancel unsuccessful rides: conflates matching failure with cancellation and invents side effects.
- Retry immediately through Kafka: unbounded hot loop and poison-event semantics.
- Add a scheduler table/worker: the existing delayed outbox already supplies durable bounded scheduling.

## Consequences

Delayed retry rows preserve aggregate publication order and can temporarily delay later events for the same ride. Cancelled, accepted, terminal and stale-generation retry handlers are safe no-ops; valid pending offers prevent a new claim. Infrastructure failures still roll back the processed marker and follow Kafka retries/DLQ. This does not solve H3/GEO recall or broker latency. Deploy only with drained prelaunch processes, migrated schema, and cleared old advisory reservation keys; rollback needs a clean prelaunch database because old binaries lack the terminal state and token protocol.
