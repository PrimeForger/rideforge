# Disposable performance profiling

Profiling is disabled by default. `PROFILING_ENABLED=true` requires a literal
loopback `PROFILING_ADDR` (default127.0.0.1:6060); wildcard, hostname and nonlocal
binds fail validation. No profiling handler is registered on the API/probe mux.
Do not publish or proxy this listener. Container-local access requires authorized
Docker access. Trusted JWT issuance and public API hardening are separate work.

`PROFILING_MAX_SECONDS` defaults15 and permits1–30 seconds. CPU requests without
a duration use this bound; longer/invalid CPU or delta-profile requests reject.
Heap, allocs, goroutine, mutex and block profiles use the private mux only; trace,
cmdline and symbol handlers are not exposed. `PROFILING_MUTEX_FRACTION` defaults0
(off, max1000000), `PROFILING_BLOCK_RATE` defaults0 (off, max1000000000 nanoseconds).
Shutdown closes the private server, drains bounded requests and resets sampling.
Use a single profiling owner per process. Sampling and forced heap collection
have overhead; profiles can contain sensitive runtime data and must stay private.

## Separate diagnostic setup

Use only the disposable `rideforge-readiness` project, after principal workloads
have stopped. Append `-f docker-compose.profiling.yml` to the existing Stage84+
Stage85B Compose files. This enables private profiling and PostgreSQL's
pg_stat_statements preload/track_io_timing **only for this diagnostic stack**.
It is not a production configuration or application schema migration. Restart
the disposable PostgreSQL service with the override, then create the extension:

```powershell
$c=@('--env-file','.tmp/stage85b.env','-p','rideforge-readiness','-f','docker-compose.stage84.yml','-f','docker-compose.stage85b.yml','-f','docker-compose.profiling.yml')
docker compose @c up -d
docker compose @c exec -T postgres psql -U postgres -d rideforge -c 'CREATE EXTENSION IF NOT EXISTS pg_stat_statements;'
```

Record profile/image/source/configuration and start/end times. Do not compare
profiled runs against unprofiled trials as if observer overhead were equal.
No public profiling port, paid resource or new monitoring service is required.

## Bounded Go capture

Use `docker compose exec` to write a binary profile **inside the container**, then
`docker cp` it to a private ignored `.tmp/profiles` directory. Windows PowerShell
text redirection can corrupt binary protobuf data; do not redirect profile bytes
with `>` or print them in chat. Example for the fixed readiness API container:

```powershell
New-Item -ItemType Directory -Force .tmp/profiles | Out-Null
docker compose @c exec -T api-1 curl -fsS 'http://127.0.0.1:6060/debug/pprof/profile?seconds=2' -o /tmp/readiness-cpu.pb
docker cp rideforge-readiness-api-1-1:/tmp/readiness-cpu.pb .tmp/profiles/api1-cpu.pb
go tool pprof -top .tmp/profiles/api1-cpu.pb
```

Replace profile with heap/allocs/goroutine/mutex/block for those diagnostics.
An idle CPU sample may contain zero samples; that verifies capture, not a hot-path
cost diagnosis. Run a small authorized diagnostic workload for meaningful profiles.
Block/mutex profiles require nonzero configured sampling. Do not enable them for
principal unprofiled benchmarks. Retain private artifacts only as long as needed.

## PostgreSQL, Kafka and Redis

`scripts/stage853-query-profile.sql` returns at most20 query IDs, bounded categories,
calls/execution times/rows/buffers/temp blocks/I/O timing. It never exports raw SQL
text or parameters. Pipe it to `psql` on the disposable profiling database and
store its JSON outside historical benchmark paths. Use pg_stat_statements_reset()
only on this isolated database/cluster between explicitly separated diagnostic
runs; never reset production query statistics. Reset affects cluster-wide query
statistics, so do not share the diagnostic PostgreSQL instance with other users.

The existing read-only resource sampler captures per-partition log/committed
offsets and lag, sample errors, relay backlog, PostgreSQL pools/locks/row growth,
Redis INFO CPU/memory/commands/network/clients/keyspace and location/discovery
metrics. Measure backlog drain between the last positive and first zero sample;
this is an interval-censored observation, not continuous visibility. Redis server
command counts are not wire RTTs. No unrestricted key scan is used in principal
measurements. Five-second sample intervals can miss short lock/lag/CPU peaks.

Remove the profiling override and recreate the disposable services to return to
normal disabled profiling. Revalidate /readyz and confirm public profiling paths
remain404. Keep production pool, partition, polling, discovery and recovery
settings unchanged.

Capacity campaign diagnostic scope: a 15-second loaded API/worker capture yielded
640 ms/440 ms CPU samples, dominated by runtime, syscall and futex work. Its parent
workload was interrupted by a guard error, so it is a valid short loaded capture
but not a completed capacity run. Separate profiled 60-second validation passed
after correcting the generator limit. Cumulative query-category totals include
setup and are not pure steady-state query CPU attribution. Preserve private
profile bytes and their hashes; report these limitations instead of optimizing
the largest sampled symbol. Principal sustained results use profiling disabled.
