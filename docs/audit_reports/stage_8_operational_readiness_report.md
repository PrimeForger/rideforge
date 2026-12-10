# Stage 8 operational readiness ? local engineering evidence

Date: 2026-12-09. Status: **AUDIT COMPLETE; public-launch operational acceptance is not granted.**
See the [Stage C verification](stage_8_5c_verification_report.md) for final executed gates and the [failure runbook](../runbooks/stage_8_failure_recovery.md) for recovery procedures.

## Authority and recoverability

| State | Authority and recovery | Retention implication |
| --- | --- | --- |
| Rides, lifecycle, assignments, driver revisions, grants and routes | PostgreSQL; transactions and uniqueness enforce business state | Authoritative history needs reviewed legal/privacy/audit retention and recoverable backups |
| Matching deadline, five-attempt budget and ten-second retry policy | Persisted per ride; existing deadline worker; retry outbox survives restart | Never reset policy from current configuration during replay; retain pending retry work |
| Offers and reservation owner identities | PostgreSQL; current generation/deadline/ride/route/grant checks | Preserve assignment/audit evidence and owner fencing; historical offers grow with activity |
| Outbox | PostgreSQL, ordered per aggregate, token-fenced 30-second claim | Never age-delete unpublished, future-due, claimed or uncertain-publication work |
| Processed-event markers | PostgreSQL, consumer/event identity | Deletion horizon must cover every supported broker/manual replay and backup restoration horizon |
| Driver tracking and available GEO/H3 supply | Redis derived from accepted session/sequence/freshness plus authoritative status | Historical PostgreSQL coordinates cannot manufacture freshness; sessions and fresh GPS require client activity after loss |
| Demand | Version-fenced Redis membership; PostgreSQL-backed reconciliation | Cell TTL defaults to 30 minutes, ride projection/tombstone to twice that TTL; this bounds protection, not arbitrary ancient replay |
| Sessions, heartbeat and reservations | Ephemeral Redis evidence/TTL | Lost keys require reconnection/new location session; advisory reservation loss never relaxes PostgreSQL assignment validation |
| Surge, hot-cell and occupancy state | Derived, periodically refreshed | Recovery depends on valid current inputs; no authoritative fare/payment recovery is claimed |

No cleanup service, partitioning scheme, new scheduler or new database migration is introduced by Stage C. Root migrations remain 000001?000008; the observed fixture was version 8, not dirty.

## Measured retention growth

The separate 60-minute accelerated fixture completed 3,000 rides with 500 connected drivers. Early/middle/late snapshots were approximately 111/1809/3567 seconds into measurement; these are not exact zero/end boundaries.

| Relation total including indexes | Early bytes | Middle bytes | Late bytes |
| --- | ---: | ---: | ---: |
| Outbox | 1,064,960 | 9,781,248 | 18,890,752 |
| Processed markers | 335,872 | 3,366,912 | 6,447,104 |
| Offers | 155,648 | 1,220,608 | 2,154,496 |
| Rides | 172,032 | 704,512 | 1,261,568 |
| Drivers | 204,800 | 204,800 | 204,800 |

Database size rose from 22,901,551 to 51,565,359 bytes over those snapshots. The observed WAL byte counter rose from 56,352,687 to 212,323,374: about 156 MB emitted, **not retained WAL disk usage**. Broker allocation stayed at 311,444 KiB in these snapshots; segment allocation is coarse and does not establish zero message growth. Redis used-memory first/last contained samples were 3,263,560/6,085,136 bytes, with a sampled maximum of 6,256,720. Key counts increased from 2,548 to 13,064. Expected retained projections/history account for growth; one hour does not prove indefinite boundedness or absence of leaks.

Effective main-topic and DLQ configuration was captured. Both use the disposable broker default delete policy, retention.ms=604800000 (seven days), retention.bytes=-1, local target 86400000 ms. These are disposable broker defaults, not an approved production replay or DLQ investigation policy.

## Retention proposal for approval

1. Define supported consumer outage, manual replay/backfill, DLQ investigation, database restore and legal/audit horizons before choosing deletion ages.
2. Retain processed markers beyond the longest supported event reappearance horizon for the same consumer identity, including restoring an older backup and republishing outbox history. Event age alone is insufficient.
3. Permit future published-outbox archival only after consumer checkpoints, replay/restore windows and audit requirements are established. Pending work is excluded unconditionally. Use bounded observable batches and restore-plus-replay drills before rollout.
4. Set ride/offer archival and erasure policy with product/privacy/legal owners; retain authoritative assignment and lifecycle evidence needed to interpret delayed commands.
5. Align projection tombstones with the documented stale-event/reconciliation window. Total Redis loss removes tombstones; recovery must consult authoritative state before recreating projections. Do not advertise unlimited stale-event protection from finite TTLs.
6. Define DLQ access, alerting, investigation ownership and safe replay tooling. Broker retention and processed-marker retention must be reviewed together.

No arbitrary deletion interval has been approved or implemented. Autovacuum/index maintenance and disk/WAL monitoring need operational ownership; no speculative index or pool tuning is justified by this local sample.

## Backup and availability assessment

A full logical dump of the 3,000-completed-ride fixture was restored into a separate disposable database. Original/restored readbacks agreed on 3,000 COMPLETED rides, 43,000 processed markers and zero checked conflict/authorization/deadline/owner/pending-outbox violations. Physical relation sizes may differ after logical restore.

This is a local logical restore smoke, not PITR, an off-host backup test, a measured RPO/RTO or disaster-recovery certification. The inspected PostgreSQL had archive_mode=off and zero replicas. A nonempty archive_command setting is not evidence of active archiving. Single PostgreSQL, Redis and Redpanda nodes remain independent availability boundaries; no replication/failover/promotion guarantee exists.

Before production: establish encrypted off-host backups, restore cadence, WAL/PITR design, access controls, backup monitoring, on-call procedures and tested recovery objectives. Production issuer trust, mobile/background delivery, payment/refund behavior, real-market approval, HA/cloud capacity and commercial demand modeling remain separate work.

## Rollout and rollback

Deploy/drain compatible API instances together: older unconditional Redis registration writers cannot honor the new immutable-predecessor retry guarantee. The new eligible-offer paging method extends the existing reader; SQL stays in queries/sqlc adapters. No schema upgrade or worker-protocol change is required. Rollback removes connected recovery and registration corrections, and must not delete durable work, reset offsets or clear Redis as a substitute for compatibility analysis.

The preserved reference remains two APIs/two workers, two Kafka partitions, serial processing, synchronous RequireAll publication, 100 ms outbox polling, ownerless resolution-8 H3, bounded discovery, 20-second advisory reservations, and persisted provisional matching policy. Local engineering acceptance does not authorize public launch or infrastructure purchasing.
