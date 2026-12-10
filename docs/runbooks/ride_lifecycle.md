# Assigned ride lifecycle

The implemented successful states are REQUESTED→MATCHING→ACCEPTED→ARRIVED→STARTED→
COMPLETED. No additional proximity, OTP, fare, payment, refund or rider-confirmation
rule is introduced. Those product requirements remain separate. The persisted
matching120s deadline applies only to unsuccessful REQUESTED/MATCHING work.

## Driver commands

POST `/driver/rides/arrive`, `/driver/rides/start`, `/driver/rides/complete` accept
`{"ride_id":"<uuid>"}` and a Bearer HS256 JWT with authenticated driver `sub`,
audience `rideforge-driver-lifecycle` and unexpired `exp`. Optional body driver_id
must match sub and never establishes identity. The same scope is now required for
existing accept/reject commands. WebSocket/location credentials retain their
`rideforge-driver-ws` audience and cannot authorize lifecycle commands. Test-only
signing helpers are not a production issuer; trusted issuance remains a launch
prerequisite. Existing availability/push routes need separate general auth work.

Arrival requires ACCEPTED, start requires ARRIVED and completion requires STARTED.
Each command verifies the current assigned driver. Responses:

| Result | HTTP / body |
| --- | --- |
| Committed transition or exact-state duplicate |200, ride_id/status/version |
| Missing, invalid, expired or wrong-scope token |401 |
| Foreign assignment or body identity mismatch |403 |
| Missing ride |404 |
| Invalid order or older arrival/start after later state |409 |
| Invalid UUID/input or lifecycle body above4KiB |400 |
| Dependency failure or uncertain commit acknowledgement |503; retry the same command safely |

Only exact-state duplicates succeed without changes. Completion of an already
COMPLETED ride returns200 and never touches its driver, even when that driver now
owns another assignment. Older arrival/start after completion reject. No general
idempotency-key database or client-selected state transition is exposed.

## Authority, locks and availability

RideService locks ride then driver, applies pure domain transitions, version-saves
the ride and persists lifecycle outbox events in the same PostgreSQL transaction.
Completion converts BUSY→ONLINE intent and persists the driver status revision
plus driver.online event; explicit OFFLINE remains OFFLINE. Driver events do not
carry fabricated GPS. Arrival/start leave active-assignment uniqueness and BUSY
state intact. GoOnline rejects any active accepted/arrived/started assignment
under the driver lock. Availability-only commands never lock a ride afterward,
avoiding the reverse of lifecycle/acceptance's ride→driver order.

New ride.arrived/ride.started/ride.completed events are supported by EventRouter.
Completion invokes the existing current-state/version-fenced demand projection;
terminal rides cannot regain demand from old requested events. Driver event
handlers read current PostgreSQL status and apply monotonic revisions. Redis or
Kafka loss does not roll back an already committed completion: outbox, consumer
replay and startup/periodic reconciliation recover derived state. Unknown commit
is handled by retry/readback, never destructive compensation.

## Tracking and spatial membership

ONLINE with a valid current location session can provide tracking and eligible
supply. BUSY uses the same authenticated sequence-fenced atomic location pipeline
to retain accepted coordinates, session, sequence and heartbeat **without** GEO,
H3-cell or online supply membership. OFFLINE retains the existing rejection policy.
There is no second spatial index or PostgreSQL read on every GPS packet.

ONLINE is durable availability intent, not proof of presence. Completion's status
projection clears heartbeat and matching membership. A subsequent valid packet
under the current session must establish fresh location evidence before discovery;
no historical PostgreSQL coordinate or completion event creates freshness. Session
replacement still rejects the previous writer; recovery retains exact snapshot
checks. Matching/offer/acceptance PostgreSQL checks remain authoritative while
projections catch up. Driver account authorization and geographical grants remain
separate from location and availability.

## Deployment and rollback

No migration is added: current000001–000008 schema/versioned saves/partial unique
index suffice. Regenerate query constants with sqlc1.30 for the driver row-lock
and active-assignment queries. Use a coordinated prelaunch rollout of APIs and
workers: old workers reject new lifecycle events, old location code rejects BUSY
tracking, and old availability code lacks the active-assignment guard. Do not mix
versions and claim the new semantics.

Before rollback, stop new lifecycle traffic and drain accepted trips/new events
with a compatible binary, then stop all roles before changing versions. If those
records cannot be safely drained, keep a compatible binary and roll forward a fix.
Do not delete authoritative rides/offers/assignments, outbox work or processed
markers to make rollback appear clean. No legacy completion bypass is retained.
Profile options stay disabled on ordinary rollout; diagnostic Compose overrides
are for isolated environments only.
