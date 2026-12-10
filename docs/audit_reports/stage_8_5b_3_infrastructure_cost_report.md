# Stage 8.5B.3 infrastructure sizing and cost model

Date: 2026-12-08, Asia/Calcutta. Pricing model reconciled with the clean local
500/1,000-driver 30-minute trials; final capacity-stage gates remain separate.
No paid infrastructure is authorized. Prices below are official public list
prices checked during this campaign, not a provider quote or verified cloud
deployment. Capacity, availability and pricing verification are separate.

## Sources and billing assumptions

Candidate location: Bangalore, India; verify individual service/plan inventory
before purchase. [DigitalOcean compute pricing](https://www.digitalocean.com/pricing/droplets)
lists shared CPU4GiB/2vCPU/80GiB SSD at USD24/month,8GiB/4vCPU/160GiB at48,
16GiB/8vCPU/320GiB at96. Dedicated CPU8GiB/4vCPU/50GiB is84/month.
These are budget inputs; shared CPU and Docker vCPUs are not equivalent to
guaranteed physical cores or steady dedicated production performance.

[Regional HTTP load balancing](https://docs.digitalocean.com/products/networking/load-balancers/details/pricing/)
starts at USD12/node/month; LetsEncrypt has no additional service charge.
[Daily VM backup pricing](https://www.digitalocean.com/pricing/backups) is30% of
Droplet cost, weekly20%. A VM snapshot is not a substitute for tested PostgreSQL
WAL/PITR and cross-failure-domain restore procedures.
[Object storage](https://www.digitalocean.com/pricing/spaces-object-storage)
starts at USD5/month for250GiB and1TiB outbound transfer.
[Additional volumes](https://docs.digitalocean.com/products/volumes/details/pricing/)
are USD0.10/GiB/month. Included root disks are counted once; added volumes are
separate. Retention and write-volume sizing still require measured growth.

All modeled INR conversions use an explicit illustrative **INR90/USD** assumption,
not a verified spot rate. Taxes, card/FX fees and one-time engineering/migration
are excluded; invoice taxes and exchange rates must be checked separately.
Use C_INR=C_USD*actual_billing_FX*(1+applicable_tax_rate)+fees for an actual budget.
No annual commitment discount or free-tier credit is assumed.

## Deployment options (models, not capacity certifications)

Benchmark: two APIs/two workers with shared local PostGIS/Redis/single Redpanda;
host and Docker VM resources are shared. This is not a production HA topology.

Minimum prelaunch experimental pilot: one8GiB/4vCPU VM (USD48) plus30% daily backups and
USD5 object backup allowance gives USD67.40/month, INR6066 at the assumed FX.
It is a single failure domain, requires restore/recovery engineering, and is not
the recommended reliable launch deployment. No500-driver cloud capacity claim.

Split budget model: two4GiB app VMs (48), PostgreSQL8GiB (48), Redis2GiB (12),
one8GiB broker (48): compute156. Add LB12, daily VM backups46.80, object storage5,
100GiB added persistent storage10, and a **modeled** monitoring/log allowance10:
USD239.80/month or INR21582. Operations/retention/egress overages are additional.
This separates roles but still has single data-node failure domains and shared CPU.

Higher-availability planning model: two4GiB app VMs (48), two8GiB PG nodes (96),
two2GiB Redis nodes (24), three dedicated4vCPU/8GiB brokers (252): compute420.
Add LB12, daily VM backups126, object storage5,200GiB added volume20, and modeled
monitoring/log allowance20: **USD603/month, INR54270**. This does not implement
failover, quorum/disk layout, PITR, observability or fault-domain separation by
itself. Validate provider CPU guarantees and storage latency, not just RAM totals.
[Redpanda production requirements](https://docs.redpanda.com/streaming/current/deploy/redpanda/manual/production/requirements/)
specify at least two physical cores per node and2GB/core; the local1-core/1G
overprovisioned broker cannot establish replicated production sizing.

Managed PostgreSQL/Kafka/cache reduce operational ownership but require a regional
service quote, replica/retention/storage choices and compatibility review.
[Managed database pricing](https://www.digitalocean.com/pricing/managed-databases)
is a source for those inputs; do not replace shared Redis with Valkey or change
broker semantics without separate validation. This report does not assume that
all managed products are offered in Bangalore or priced as a single-node minimum.

## Target scenarios and unit-cost formulas

| Driver target | Topology planning basis | Capacity verified in cloud? | Monthly cost status |
| --- | --- | --- | --- |
|500|Split pilot or HA model above; local accelerated30min passed, cloud/reliability validation pending|No|USD239.80 or603 modeled, not a launch quote|
|1000|Local accelerated30min passed; validate realistic occupancy, retention, failure reserve and actual cloud CPU/storage|No|Same models are starting budgets, not certified capacity; incremental requirements unmeasured|
|5000|Re-evaluate broker partitions, serial workers, pools, retention and failure domains from evidence|No|Unpriced resource requirements; no linear capacity extrapolation|
|10000|Dedicated representative capacity program required|No|Unpriced; no fabricated CPU/RAM or purchase recommendation|

For a monthly backend budget C and mean simultaneous connected drivers D:
cost/connected-driver-month=C/D. At500, the split/HA illustrations are
USD0.4796/1.206 per driver-month. This is allocation, not a verified unit capacity.
For a30-day month at a five-second cadence: G=D*518400 GPS updates. At500 this is
259.2million updates; modeled backend cost per1000 GPS is C/259200, which allocates
the entire shared backend and does not isolate GPS marginal cost. Subtract offline
hours and include actual inbound/outbound/TLS/telemetry bytes when budgeting egress.

For illustrative business demand of1000 completed rides/day, R=30000/month:
backend cost/completed ride=C/R, USD0.00799 or0.0201 for the two models. Actual
business demand is unknown; this is not the accelerated benchmark's throughput
multiplied by every hour of the month. Maps, SMS, payments, mobile push and other
business-service charges, taxes and engineering/on-call labor are excluded.
DNS/domain renewal and log retention need actual vendor/retention inputs.

## Measured resource basis and allocation limits

The clean1,000-driver local30minute run processed about200GPS/sec and3,000 full
accelerated lifecycles. Mean sampled CPU was about22.2% of one core across APIs,
17.1% across workers,17.5% PostgreSQL,9.6% Redis and4.5% the single overprovisioned
broker. Maximum sampled Docker memory was about84/76MiB per API,27/28MiB per
worker,142MiB PostgreSQL,19MiB Redis and358MiB broker. These measurements exclude
production HA, TLS termination, log/metrics retention, backups, real network
latency and failure reserve. They must not be used as minimum pod/VM allocations.

The two-API/four-worker screen had only two assigned Kafka consumers and increased
worker mean CPU from about18.95% to27.91% of one core, and relay SQL attempts from
72.55/sec to110.78/sec at equal offered load. Start with two workers for this
two-partition topology; buy extra replicas for a demonstrated processing or
availability need, not an assumed proportional capacity gain. Four APIs did spread
the authenticated sockets/ingress but did not demonstrate a higher saturated
throughput ceiling. PostgreSQL connections must be budgeted across every process.

| Driver target | Recommended topology | CPU/RAM | Storage | Monthly cost | Capacity verified? |
| --- | --- | --- | --- | --- | --- |
|500|Prelaunch split model for representative cloud test; launch requires reviewed HA/restore design|2app nodes2vCPU/4GiB each;PG4vCPU/8GiB;Redis1vCPU/2GiB;single broker4vCPU/8GiB budget input|Included root disks plus100GiB modeled added volume; retention sizing pending|USD239.80 modeled; shared CPU broker is not verified production provisioning|Local synthetic30min only; no cloud pass|
|1000|Same measured local architecture as starting test, then HA model/managed quote|HA illustration:2app2vCPU/4GiB;2PG4vCPU/8GiB;2Redis1vCPU/2GiB;3brokers dedicated4vCPU/8GiB|200GiB modeled added volume plus included roots; per-broker disk/IOPS and PITR unresolved|USD603 modeled; additional quorum/failover operations may cost more|Local synthetic30min only; no cloud/HA pass|
|5000|Dedicated representative sizing program|Unknown; no linear certification|Unknown retention/throughput/replication requirement|Unpriced|No|
|10000|Dedicated representative sizing program|Unknown|Unknown|Unpriced|No|

The Redis pair is a cost allowance, not a complete failover/quorum design; witness
placement, automation and failover testing remain required. A physical-core
guarantee for Redpanda must be confirmed with the provider. The shared CPU pilot
figures cannot satisfy that guarantee merely by having a vCPU count.

After3,000 synthetic rides the local outbox occupied19.99MB, processed markers
6.77MB, offers2.19MB and rides1.30MB, including their indexes/TOAST accounting.
This is one short fixture's size, not a retention forecast. Published outbox and
processed-event retention must preserve replay/idempotency horizons and backup
recovery before any cleanup is designed. Redis retained versioned projection
keys also grew during30minutes. Broker segments, replication, WAL/PITR, logs and
backup copies require separate budgets; multiplying raw SQL row size is insufficient.

A separate two-readback storage diagnostic recorded52.76MB additional WAL over
1345.877seconds (about39.2kB/sec),6.58MB outbox growth and2.23MB processed-marker
growth. Its parent500-driver workload failed generator acceptance, so these are
interval storage observations, not a clean capacity baseline or monthly forecast.
Checkpoint/full-page writes, retention, event payloads and business arrival rate
must be included before pricing actual persistent storage/backup requirements.

Recommend a provider-quoted, failure-tested deployment before reliable public
launch. The modeled higher-availability option is a planning comparison, not a
validated purchase list. Dedicated cloud measurements must establish the desired
operating envelope with headroom; the local conservative envelope in the capacity
report is not portable automatically. No purchase is authorized by this report.
