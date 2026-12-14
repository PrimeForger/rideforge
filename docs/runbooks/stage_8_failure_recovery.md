# Stage 8 local failure recovery and operational boundaries

This runbook covers the synthetic two-API/two-worker deployment. Consult the
Stage 8.5C verification report for executed cases and remaining gates. It does
not authorize production deployment, data deletion, offset resets, or paid work.

## Establish the incident boundary

Record UTC fault/restoration times, process/image identity, readiness, consumer
group membership/partition assignment/lag, pending and eligible outbox age,
claim expiry, matching outcomes, dependency errors and final PostgreSQL state.
Keep device receive, delivery ACK and committed assignment separate. Readiness
does not establish a stable Kafka group or prove useful dispatch has resumed.
Counters across a process restart need separate windows; missing samples are
unknown. The serial consumer uses kafka-go v0.4.50 defaults: heartbeat 3 seconds,
session timeout 30 seconds, rebalance timeout 30 seconds and join backoff 5 seconds.
Stage C isolated broker/overlap runs observed new stable member identities and
queued offers around 30 seconds after restoration; an earlier Stable response
retained stale pre-fault identities. This supports consumer-group recovery as the
dominant wait in those runs, not proof of the historical combined incident's cause. Do not change them or the outbox lease without an isolated timeline.

## Dependency recovery

* PostgreSQL owns rides, driver status, assignments, grants, offer validity,
  matching generations/deadlines, processed markers and outbox rows. Restore its
  availability first. A failed COMMIT reply is an unknown outcome: preserve
  advisory reservations, read authoritative state and replay the original event
  through the existing marker transaction. Never infer rollback from a timeout.
* Redis loss removes ephemeral routing, location/session evidence, reservations,
  availability and demand projections. PostgreSQL status/demand reconstruction
  runs at worker startup and periodically. A running worker may wait for the
  configured 300-second reconciliation interval. Historical PostgreSQL positions
  must not become fresh supply. Reconnect/re-register, then submit fresh ordered
  GPS. BUSY tracking can resume but must remain outside available GEO/H3 supply.
* Kafka/broker recovery must preserve pending outbox work and consumer offsets.
  Inspect stable membership and lag after broker health returns. Outbox claims
  have a 30-second fenced lease; a process death may require its real expiration.
  Failed publication uses existing bounded backoff. Inspect DLQ handoff failures
  before resuming consumers. Do not delete poison records or reset offsets as a
  substitute for replay analysis.
* A healthy remaining API can serve replacement authenticated driver sockets.
  Old socket/location owners cannot refresh or remove a newer registration.
  Session replacement orders successful Redis registrations, not request arrival
  or nonce creation time. Retry failed reconnects with bounded client backoff.

## Delivery and cancellation

The API's connected recovery sweeps 128 current eligible offers per second using
the existing 256-item queue and 16 workers. Each connection tracks at most 32
ride/generation pairs and permits three extra recovery attempts with at least
two seconds between attempts. Validated ACKs suppress further recovery on that
connection; reconnect starts fresh. This is bounded best effort before expiry.
A large global pending set, queue pressure or dependency failure increases sweep
time. Successful socket write is not device receipt. Never force an expired,
cancelled, accepted or stale-generation offer back into eligibility.

Future-dated matching.retry rows retain per-aggregate publication ordering and
can delay later same-ride notifications. PostgreSQL cancellation/terminal state
and eligibility checks take effect when their transaction commits, independently
of that notification delay. Do not bypass aggregate order or manually publish a
later row. Record actual cancellation authority and notification latency separately.
The current repository has no public cancellation endpoint or supported
ride.cancelled router contract. The ordering fixture uses a placeholder terminal
row only inside its isolated relay table; do not publish that placeholder into
Kafka or claim an end-to-end cancellation notification. Existing policy runtime
coverage exercises the domain/repository cancellation boundary. A public
cancellation command, event/projection integration and client notification contract
remain launch prerequisites. Measure relay claim eligibility separately from a
notification that the application does not yet implement.

The persisted policy remains five total attempts, ten-second business retries
and a 120-second overall matching deadline, with independent deadline enforcement.

## Startup, shutdown and rollout

Use the migration service before compatible app processes. PostgreSQL/Redis startup failures fail closed. Worker readiness additionally
requires broker connectivity; API readiness requires PostgreSQL, Redis and its
route subscription, and can remain ready while Kafka is down because it persists
commands in the outbox. Supervisor restart is distinct from application retry. Compose uses unless-stopped and a 20-second grace period.
During graceful shutdown stop intake, cancel work, close subscriptions/sockets
and let owned transactions exit. Forced death is recovered by PostgreSQL work,
event replay and lease/TTL fencing. Preserve pending rows and original event IDs.

Stage C introduces no migration or new reservation keys. Deploy compatible APIs
together or drain older APIs: older unconditional registration writers cannot
honor the new immutable-predecessor retry guarantee. Worker protocol and existing
PostgreSQL rows remain compatible. Application rollback removes connected recovery
and registration protection; it does not justify clearing durable work or Redis.
Keep schema 000001–000008 compatibility and existing location/demand contracts.

## Retention proposal requiring operational and product approval

No automatic cleanup is introduced. Published outbox, processed markers, rides
and offers accumulate. Redis TTLs are not a durable retention policy. Before
choosing deletion periods, establish actual Kafka and DLQ retention, maximum
consumer outage, manual replay/backfill horizon, outbox replay horizon, backup
restoration horizon and legal/audit needs.

Processed-marker retention must cover the longest supported replay/restore
horizon for the same consumer identity. Delete published outbox rows only after
required consumer checkpoints and supported replay/restore windows are proved.
Never delete pending, future-dated, claimed or uncertain-publication rows under
an age-only rule. Ride/offer retention requires privacy and legal decisions;
preserve assignment and state auditability. Bound any future cleanup in small
observable batches and validate backup restoration plus replay before rollout.
No arbitrary number of retention days is approved by this report.

## Backup and availability limits

A logical pg_dump/restore on this host, when reported as passed, establishes only
that the captured local fixture restores and its checked invariants agree. It
does not establish PITR, off-host durable backups, RPO/RTO, automated promotion,
replication, disaster recovery or production HA. A single PostgreSQL, Redis and
Redpanda instance remains a dependency failure boundary. Assess backup encryption,
access, restore drills, WAL archiving, monitoring and on-call ownership before a
production operational acceptance decision.

## Test safety and evidence

Use only explicitly owned disposable resources and synthetic markets. Preserve
failed attempts. The approved reserve is 1 GiB available host RAM, with the
existing 5 GiB disk, OOM/swap and 30-second sampler freshness guards. Stop new
schedules and drain on guard failure. Do not compile, cover or race-test during
principal timed measurements. A partial endurance run cannot close the required
60-minute gate. Historical B.1/B.2/B.3 results remain separate evidence snapshots.


## Stage 9 identity dependency recovery

Follow [Firebase authentication operations](firebase_authentication.md) for provider and account status checks. Cached evidence never extends beyond its original bound after failure. Expired evidence denies operations and closes sockets. Restore PostgreSQL/Redis before re-registering fenced sessions and fresh GPS; never clear identity/audit rows or manufacture location freshness. Worker authorization is local to PostgreSQL and does not depend on Firebase availability. Preserve active passenger assignments during driver suspension and invoke the staffed account-suspension incident policy.
