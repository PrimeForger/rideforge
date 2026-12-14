# Stage 9 authentication verification

Status: COMPLETE — LOCALLY VERIFIED for the implemented Stage 9 foundation and isolated emulator workload scope. Managed Firebase, mobile OTP, production security and public launch remain pending.
Verification dates: 2026-12-13–14. No remote CI, paid provisioning, managed Firebase or actual mobile OTP is claimed.

## Continuation checkpoint — 2026-12-14, Linux host

Current branch `staging`, HEAD `40f76b76852f5da305482be3cf5293e3e6cfb442` (`feat(auth): add Firebase identity and authorization foundation`). The repository started this continuation with no staged or unstaged tracked changes; `.serena/` was untracked. Prior Stage 9 implementation and evidence are in HEAD. The earlier Windows resource preflight and failed guarded retry remain historical artifacts, not results from this host.

| Requirement | Implementation status | Previous verification evidence | Remaining action | Final status |
| --- | --- | --- | --- | --- |
| Firebase verification, identity mapping, route and resource authorization | Implemented | SDK RSA contract, emulator, PostgreSQL, deployed security and accepted Linux race/coverage artifacts listed below | Retain evidence on unchanged Go source | Locally verified |
| Driver approval/suspension, durable worker fences, WebSocket expiry/reconnect, Redis loss | Implemented | Final deployed scenario and accepted required-service Linux race/coverage | Retain evidence on unchanged Go source | Locally verified |
| Native suite, coverage, vet, migration/sqlc, vulnerability, secret and configuration checks | Implemented | Final exit records and logs below | Python syntax, Compose and whitespace rechecked on Linux | Locally verified |
| Fully guarded 100-driver authenticated workload | Implemented harness | Earlier 17 rides/1,200 GPS functional screen, before complete resource guard | Completed fresh Linux run with full guard | Passed: 18 rides, 1,200 GPS, zero failures |
| Fully guarded 500-driver authenticated workload | Implemented harness | Earlier 18 rides/6,000 GPS functional screen, before complete resource guard | Completed separate fresh Linux run with full guard | Passed: 18 rides, 6,000 GPS, zero failures |
| Managed Firebase, mobile OTP/App Check, administrative MFA, production IAM and remote CI | External acceptance | No managed/mobile/production evidence | Configure and execute outside local synthetic test environment | Pending externally |

The interrupted command was the integration-tag `TestStage9AuthenticatedWorkload` 100-driver guarded retry. It failed at preflight with 861,622,272 available host bytes, below the approved 1 GiB reserve, before traffic. Later Windows preflight also found less than the 5 GiB disk guard. Neither is an application test failure or a passed workload. This Linux host initially had 8,005,357,568 available RAM bytes and 20,982,333,440 free disk bytes; swap was nearly fully allocated, so paging activity was checked throughout the run. The task-owned Stage 9 services were stopped at handoff; unrelated running containers were left untouched. The verification sampler was made Linux-capable without changing the production application.

## Separate acceptance verdicts

| Boundary | Verdict |
| --- | --- |
| Local authentication implementation | COMPLETE — LOCALLY VERIFIED within the isolated emulator and local distributed scope |
| Firebase Auth Emulator | PASS for exercised local phone/SDK/disabled/revoked contracts; not managed-provider acceptance |
| Managed Firebase staging | NOT RUN — configured staging project and authorized credentials unavailable |
| Actual Android/iOS OTP | NOT RUN — registered applications/device acceptance unavailable |
| Production security acceptance | NOT ACCEPTED — managed IAM, mobile/App Check, stronger administrative identity and operational acceptance remain |
| Public launch | NOT READY |

## Implemented and inspected

Official Firebase Admin Go SDK v4.23.0, Go 1.26.12; one reusable auth client per API behind a provider-independent port. The signed-token contract is tested through the official SDK with locally generated RSA signatures and a certificate fixture. This is cryptographic contract evidence, not managed Firebase evidence. SDK checks and the adapter reject wrong project/issuer, invalid signature, expiry, unsupported custom/refresh credentials, nonphone/tenant identities and invalid authentication time.

Migration 000009 adds accounts, immutable unique trusted-issuer/opaque-subject mappings, rider profiles, driver ownership/approval and minimal audit records. Existing business UUIDs remain intact. PostgreSQL bootstrap serializes concurrent first login, creates one account/rider mapping and grants no driver or staff privilege. Existing users require explicit reviewed mappings; contact matching and client roles never establish ownership.

All twelve prior business routes plus bootstrap have explicit policies. The outer API boundary denies unknown routes, rejects URL parameters and browser Origins, bounds bearer/header/body sizes, and preserves 401/403/503/429 failure distinctions. Actors derive from trusted internal principals; inconsistent legacy body identities are denied. No public consumer, approval/admin, send-OTP or verify-OTP endpoint exists. Private metrics replace the former API metrics route. Deployment probes bind loopback. See the [complete route inventory](stage_9_authentication_audit_report.md).

Durable creation, offers, acceptance and lifecycle use current PostgreSQL status/ownership checks; delayed workers independently enforce operational eligibility without Firebase. Driver suspension denies new work but permits an existing assignment while the account remains active. Overall account suspension denies consumer access. Active-passenger operational recovery after overall suspension remains a prelaunch procedure decision.

Stage 8.5C registration Lua, predecessor fencing, local hub identity fencing, queued offer validation and connected-offer recovery are retained. Native socket credentials close at expiry and require refreshed-token reconnect. Derived account evidence lasts fifteen seconds; provider evidence lasts at most 45 seconds from check start, is scoped to verified issuer/subject/authentication time, and is capped at 10,000 entries per API. Concurrent refresh is bounded; older failures cannot erase newer denial evidence. Durable decisions do not use that account cache. No identity invalidation event or Pub/Sub delivery is required for correctness.

Provider session detection targets 53 seconds (45-second evidence + five-second poll + three-second verifier deadline) in a scheduled process. Account-session detection targets 26 seconds including both verifier and database deadlines. These are engineering bounds with scheduling assumptions, not guarantees during process/host suspension. Cache expiry/failure is fail closed. Fresh provider checks follow authenticated abuse quotas for sensitive operations. Per-device client sign-out is not global Firebase refresh-token revocation; no replacement JWT/refresh-token protocol exists.

## Executed distributed security

[Final scenario including BUSY preservation and Redis loss](stage_9_evidence/distributed-security-busy-v2.log): PASS, 34.01 seconds, real PostgreSQL/Redis/Kafka/Auth Emulator and independent two-API/two-worker OS processes. The four processes shared a bounded verification container; they were not four separately measured containers. Their [executable hashes](stage_9_evidence/runtime-busy-final-hashes.txt) match SHA-256 `d5c3e024336f6e687270b700ea95b3fd5292ad91014ff42c5c247314c8571477`.

The scenario verified cross-API bootstrap, client-role injection denial, unauthenticated/legacy credential denial, rider impersonation, pending driver denial, explicit approved/granted operation, own location/session access, foreign actor/offer rejection, old-session GPS rejection, cross-API replacement and pending-offer recovery/ACK. It completed two real trips with driver reuse, BUSY GPS and owner-only lifecycle. Driver suspension during the second trip denied new work while allowing safe completion. Active-trip offline requests returned 409 without clearing BUSY; subsequent authenticated GPS remained accepted. The concurrent completion/offline test preserves all completion results and verifies an explicit offline retry after a rejected active-trip request; twenty focused race repetitions passed. Credential expiry closed an established socket; refreshed credentials reconnected. Account suspension denied both APIs and closed its connected session. Provider disable plus fresh verification denied access and closed the socket in 4.993 seconds. PostgreSQL audit assertions cover expiry/revocation. A full isolated Redis flush after committed suspension did not restore business access. Bootstrap then recovered the same internal account; a fresh socket/location session accepted GPS while the old session was rejected. Redis never supplied the account grant.

That five-second provider observation is emulator behavior: the official SDK performs a user-status RPC even during ordinary `VerifyIDToken` in emulator mode. It does not establish production provider-cache timing, quotas or network costs. Production-mode local verification is independently tested to succeed with warm valid keys while the provider-user endpoint is unavailable; expired verification-key evidence fails closed.

## Guarded performance regression

Preliminary executable before the final active-trip offline safety correction, two API/two worker processes, disposable real PostgreSQL/Redis/Kafka, five-second driver HTTP GPS cadence, official SDK Auth Emulator credentials, sixty-second measured screens. Setup and a separate twenty-client concurrent expiry/reconnect cohort are outside the measured period. The 500-driver fixture maintains GPS throughout its longer ramp-up. These short screens supplement historical Stage 8 endurance; they do not repeat its 30/60-minute workload or provide an equivalent signed-token before/after benchmark.

| Measurement | 100 drivers | 500 drivers |
| --- | ---: | ---: |
| Measured seconds | 60.995 | 63.242 |
| Completed rides | 17 | 18 |
| GPS attempts / failures | 1,200 / 0 | 6,000 / 0 |
| GPS p95 | 85.725 ms | 50.703 ms |
| Ride creation p95 | 58.177 ms | 73.518 ms |
| Ride-to-offer p95 | 382.144 ms | 330.665 ms |
| Accept-through-complete p95 | 2,338.844 ms | 2,398.965 ms |
| Active assignment conflicts | 0 | 0 |
| Concurrent expiry/reconnect successes | 20 | 20 |
| Connect-short-token through renewed reconnect p95 | 3,160.464 ms | 3,822.845 ms |
| Lowest sampled host available memory | 2.477 GiB | 1.993 GiB |

Lifecycle timing includes the harness's deliberate two-second BUSY interval. Reconnect timing includes waiting for the deliberately short credential's expiry; it is not a pure reconnect-handshake measurement. Both offer and creation provisional targets pass. GPS misses the strict 50 ms objective in both screens. Do not call this a production signed-token regression or claim the GPS objective was met. The emulator's extra RPC and burst scheduling are material differences; managed/signed-token end-to-end performance remains a staging gate.

[100-driver result](stage_9_evidence/load100-final-result.json), [500-driver result](stage_9_evidence/load500-retry-result.json), [resource summary](stage_9_evidence/performance-resources-summary.json), [100-driver state](stage_9_evidence/load100-authoritative-state.txt), [500-driver state](stage_9_evidence/load500-authoritative-state.txt). Raw per-role/resource series and metrics remain in the evidence directory. The original guard checked memory during setup/workload and required fresh evidence above 1 GiB; these functional screens stayed above that reserve. Final review found it had omitted the older disk/OOM/swap safeguards. The corrected guard checks all of them and is covered by failure tests. These earlier screens are retained functional/performance observations, not fully guarded acceptance.

Setup-inclusive sampled counters at 500 drivers: 22,999 local SDK verifications, 1,556 explicit provider-status checks, 4,851 PostgreSQL account resolutions and 18,130 account-cache hits across APIs. These are instrumented method calls, not a managed-provider RPC measurement; emulator local verification itself also performs a status lookup. Mean emulator local-verification time was 12.580/12.772 ms, explicit status 7.542/8.183 ms, and account resolution 2.121/2.142 ms per API. Peak sampled API RSS was 77.1/78.2 MiB; worker RSS 44.9/46.9 MiB. Cumulative sampled CPU was 18.45/18.18 API seconds and 4.89/5.12 worker seconds. No PostgreSQL pool wait was recorded at 500; at 100, one API recorded four waits totaling 4.94 ms. Sampled Redis command deltas were 53,917 / 368,624, including setup and the resource observer. These counters are not normalized per GPS packet.

The [cached-orchestration microbenchmark](stage_9_evidence/cache-orchestration-benchmark.json) measured 3,060 ns/op, eight allocations and 504 bytes/op using a synthetic verifier and warm derived evidence. It excludes SDK/signature, provider/network and Redis limiting. The [official-SDK RSA fixture benchmark](stage_9_evidence/sdk-rsa-benchmark.log) recorded 59,212 / 98,000 / 173,822 ns/op, 103 allocations and 8,632 bytes/op in three warm-key samples. These diagnostic samples were co-scheduled with other verification work, so their variation is retained and no isolated baseline claim is made. Neither benchmark is managed-Firebase performance evidence.

## Security matrix and test boundaries

| Requirement | Local evidence |
| --- | --- |
| Missing/malformed/expired/wrong-project/signature/custom/refresh credentials | Boundary tests and official-SDK RSA contract |
| Revoked/disabled provider identities | Auth Emulator SDK contract and deployed provider-disable scenario |
| Production emulator/test-mode rejection | API/worker configuration tests |
| Concurrent first login, duplicate mapping, relinking denial | 24 concurrent real PostgreSQL bootstraps, constraints and immutable mapping trigger |
| Rider/driver impersonation, foreign offer/lifecycle | Handler principal tests and deployed rejection checks |
| Pending/suspended driver; privilege/role injection | Boundary/deployed checks; PostgreSQL final offer/assignment guards |
| Suspension after durable enqueue | Real PostgreSQL delayed-acceptance and matching eligibility tests |
| Stale authorization revisions and missed invalidation | PostgreSQL nondecreasing revision; bounded expiry/cache tests; no Pub/Sub correctness dependency |
| Concurrent stale provider results | Coalescing and newer-denial preservation tests |
| Redis loss, sequence/current-session ownership and recovery | Existing required-service Redis/realtime suite plus actual two-API full Redis flush, preserved PostgreSQL suspension, bootstrap identity recovery and fresh/old-session GPS checks |
| Origin denial, socket expiry, renewal, cross-instance replacement | Deployed security scenario and twenty-client cohorts in both screens |
| Distributed abuse quota | Two real Redis clients, forty concurrent calls with a shared ten-request quota and expiry |
| Firebase/key/database/cache failure | SDK local-user-endpoint interruption/key expiry; service fail-closed expired evidence; boundary dependency errors |
| Safe active-trip driver suspension | Deployed second-trip completion plus current PostgreSQL worker fences |

Mocked/fake boundary behavior is unit evidence only. No row in this table implies a managed Firebase connection. The full suite's retained JSON is the final pass/skip authority.

## Repository checks

- Native checkpoint before the final active-trip availability correction: 290 test/subtest passes, zero failures, 100 explicit service-dependent skips; exit zero.
- Required-service Linux integration-tag race suite: 463 test/subtest passes, zero failures, 13 explicit skips. Full required-service coverage suite: 428 passes, zero failures, two skips; total statement coverage 41.1%. New identity orchestration and Firebase adapter each have 80.0% focused statement coverage; existing mixed transport packages remain lower (HTTP 67.7%, handlers 50.3%). All PostgreSQL/Redis/Kafka/Firebase required-service flags were explicit. [Machine-readable counts and exact skips](stage_9_evidence/test-results-summary.json). The thirteen race skips are six legacy deployed Stage 8 scenarios, the two Stage 9 scenarios executed separately, three subprocess helper entries, and two explicit actual-restart/phased scenarios; they are not claimed as new passes. Resource-guard tests cover memory/disk, evidence corruption/age, OOM/swap and cancellation of blocked work; The final Linux rerun includes the subsequent active-trip availability correction and the complete resource-guard/watchdog tests.
- Ordinary and integration-tag `go vet`: PASS. `go mod verify` passed and `go mod tidy -diff` reported no drift; corrected shell wrapper syntax passed `sh -n`.
- Pinned sqlc 1.30.0 generation: no generated drift.
- Latest migration chain: up, full down/up, single-step down/up, final version 9 clean on a disposable database; passed.
- Compose stage9, stage84 and dependency YAML: valid with isolated explicit env; existing malformed root `.env` preserved. Probe bindings/Firebase production settings updated; no ADC credential is embedded.
- Exact final binary govulncheck v1.11.0: no vulnerabilities found. This is linked-binary evidence, not an OS-image or complete source call-graph scan.
- Repository credential-pattern scan: zero findings over 1,810 current tracked/nonignored text files at the final scan; values never emitted. This is a scoped pattern scan, not a claim that every possible secret format was detected.
- Changed Go files gofmt clean; `git diff --check` passed. Pre-existing unrelated formatting and `.gitignore` changes preserved.

## Failures and qualifications retained

Initial Go 1.25.3/SDK v4.22.0 binary scanning found 51 linked vulnerabilities. This caused the Go 1.26.12/SDK v4.23.0 and affected dependency upgrade. The initial source call-graph scan was stopped under sustained memory pressure; it is not counted as a clean scan. Old dependency and pre-upgrade test evidence is retained separately.

Earlier attempts include PostgreSQL initialization timing, explicitly unauthorized old fixtures, native compiler/linker incompatibility, source/import changes during compilation, Windows zero-age key-cache clock resolution and four-process fixture projection/ACK/reservation timing. Those failures are not passes. Native final tests used Strawberry GCC with the existing documented linker setting.

The first 100-driver attempt stopped on a host/emulator versus container timestamp boundary; the fixture now waits for issued time to be current without relaxing production checks. The first completed 500-driver screen recorded 4,092 ineligible GPS responses because the harness waited until sequential setup finished before maintaining GPS; production freshness checks correctly rejected aged supply. A subsequent ramp attempt had one unauthorized socket handshake and stopped after 51 drivers; it was not reproduced in the instrumented retry, and no speculative root cause is claimed. The final ramp-maintaining retry passed 500 drivers/6,000 GPS. Failed databases, logs and metrics are retained. The large interrupted observer series is archived losslessly as gzip; its redundant scratch original was removed only after SHA-256 equality with the decompressed archive was verified.

The first final-source Linux race pass used `REDIS_TEST_ADDR=redis:6379`; an existing location test's safety allowlist requires loopback/Docker-host addressing and failed before exercising behavior. Its complete results are retained, and the final full rerun uses the permitted Docker-host test endpoint. No implementation assertion was weakened. The next full rerun had a two-second discovery-budget timeout in grant revocation. Ten isolated repeats all passed with zero unauthorized offers; a subsequent isolated full race and coverage run passed. No production timeout or assertion was relaxed, and the transient failure is retained. The final wrapper reached both captured Go exit-zero results before a trailing Windows newline made its final shell `fi` invalid; the wrapper was normalized and syntax-checked separately. The recorded test exit codes/JSON, rather than that wrapper exit, establish the Go results.

## Deployment, rollback and remaining acceptance

Follow the [Firebase configuration/runbook](../runbooks/firebase_authentication.md) for separate projects, exact manual console/mobile/ADC/billing steps, India SMS destination approval, OTP takeover/recycled-number recovery, App Check enforcement, TLS/proxy/private-probe handling and test reproduction. The API requires only the reviewed Firebase user-read authority needed for revocation; credential-management permissions belong to separately controlled operators. Administrative HTTP remains unavailable pending stronger MFA policy.

Apply schema first, map existing identities only through verified ownership, then cut over all APIs together; mixed legacy/Firebase ingress is unsupported. Roll back only to a compatible secure binary/configuration; keep mappings/audits and use forward corrections/backups. Down migration destroys identity data and is disposable-test-only. Redis loss cannot recreate authorization grants. No authentication microservice, custom OTP/JWT/refresh database, Firestore, functions, matching redesign or unrelated infrastructure was added.

## Historical resource acceptance checkpoint (superseded by the Linux continuation)

The complete guard requires fresh complete evidence, at least 1 GiB available host RAM and 5 GiB host disk, no owned-container/new VM OOM and no sustained VM swap pressure (over 10,240 pages for three consecutive samples). Memory/disk/evidence/OOM/swap failure cases pass in [guard tests](stage_9_evidence/resource-guard-final.log). A fully guarded 100-driver retry stopped before traffic because available host RAM was 861,622,272 bytes; later samples also had disk below 5 GiB. See [stopped attempt](stage_9_evidence/load100-guarded.log). At that checkpoint C: remained approximately 2.9 GiB free, below the 5 GiB minimum, so no further load was scheduled there. The two-second watchdog also cancels blocked fixture/offer/lifecycle I/O when evidence fails, so safety checks are not limited to between-request loops. The prior memory-only screens remain preliminary evidence; the later Linux runs below are the accepted fully guarded screens.

Only task-created reproducible native build/module caches were removed to recover space. Older caches, unrelated projects/containers, business data and historical artifacts were preserved. Native Go tooling can download those modules/toolchain again when next needed. Cleanup manifests record relative cache paths only.

## Final safety correction and broker fixture boundary

Final review found GoOffline could clear BUSY during an active assignment. The failing [service regression](stage_9_evidence/busy-offline-red.log) established the gap; [green service/HTTP checks](stage_9_evidence/busy-offline-green-final.log) and the final real API scenario verify rejection and continued GPS. HTTP mapping initially exposed 503 for the typed state error; the [mapping regression](stage_9_evidence/busy-offline-http-red.log) now returns 409. A bad test-only `reason` field was corrected to the existing empty/optional-driver-ID DTO. Offline during an active trip is explicitly rejected, not accepted as a scheduled intent; clients retry after completion. [Twenty concurrency repetitions](stage_9_evidence/offline-completion-final-repeat.log) passed. The updated concurrent test also asserts every completion succeeds, one effective completion event, no premature offline event after rejection, and final OFFLINE after retry.

Cumulative test topics reached Redpanda's unchanged 128-partition memory ceiling. Compose force-recreate retained the image's anonymous data volume; the first attempted reset therefore did not clear the fixture. [Broker warning](stage_9_evidence/broker-partition-cap.log) and topic inventory are retained. The final suites each use `--renew-anon-volumes` for only the owned disposable broker, preserving detached old test volumes and all PostgreSQL data/artifacts. No application partition count or broker limit was raised. Preliminary screens did not use this renewed-volume boundary and are not an equivalent fresh-volume baseline.

Final accepted test logs: [Linux required-service race](stage_9_evidence/linux-race-final-clean.jsonl), [required-service coverage](stage_9_evidence/coverage-final-clean.jsonl), [coverage summary](stage_9_evidence/coverage-final-clean-summary.txt), and [captured exit codes](stage_9_evidence/final-clean-exits.txt). Both full Go commands exited zero. [Final binary vulnerability check](stage_9_evidence/vulnerability-busy-final.log) reports no findings. The API runtime code is frozen at the recorded d5c3e024... hash; later edits only strengthen test/result attribution and documentation.

The [evidence manifest](stage_9_evidence/manifest.json) indexes retained files with SHA-256. [Resource history](stage_9_evidence/resource-guard-v2-history.jsonl) and the [last resource snapshot](stage_9_evidence/resource-final-state.json) retain the guard boundary. Task-owned containers/emulator were stopped after verification to reduce idle resource use; their files/volumes were retained. Restart the isolated services/emulator and fresh sampler before continuing the already authorized guarded screens.

Resume resource check: 3.12 GiB RAM available, but C: has 2.82 GiB free against the unchanged 5 GiB reserve. No workload or test service was started. The retained executable still matches the verified d5c3e024... hash. See [resume preflight](stage_9_evidence/resource-resume-preflight.json).

## Completed Linux guarded continuation — 2026-12-14

The later Linux host had sufficient resources, so the pending acceptance screens were executed sequentially against isolated `rideforge-stage9` Compose services and the pinned Firebase Auth Emulator 15.39.0. The Docker test topology had two API and two worker containers, plus PostgreSQL, Redis and Redpanda. All four application containers ran the same fresh executable SHA-256 `bf46a475fc78c7b4dfd9218116c8068f30b0a5b8a2eeb6009b11117cb5cc8910`. No Go application source changed from HEAD; this freshly built executable is distinct from the prior Windows-session binary. Each accepted screen used a newly recreated anonymous PostgreSQL/broker volume and Redis container. The application test used Go 1.26.12, `-p 1`, integration tag, `-count=1` and the explicit workload flag; test output and JSON results are retained.

The Linux verifier initially returned HTTP 503 during driver setup because `host.docker.internal` did not resolve inside the API container. [Failure log](stage_9_evidence/load100-linux-guarded.log) proves the setup failure. The isolated Stage 9 Compose app service now maps that name through `host-gateway`; container-to-emulator connectivity and zero-account fresh database state were checked before retry. The next run completed its workload and reconnect checks but failed at artifact writing because `STAGE9_RESULT_FILE` was relative to the package test directory. Its [log](stage_9_evidence/load100-linux-guarded-retry.log) and [resource series](stage_9_evidence/load100-linux-guarded-retry-resources.jsonl) are retained as failed evidence. Accepted reruns use an absolute result path. Neither failure was a memory guard trip or production authorization defect.

The Linux-only verification sampler now reads host `MemAvailable` and inspects the actual seven task-owned Compose containers. It preserves the previous 1 GiB memory, 5 GiB disk, fresh-evidence, OOM and sustained-swap guards; no threshold was reduced. The first sample after the topology correction was valid. The read-only observer's database allowlist was left intact after automatic approval review rejected broadening it to the generic `rideforge` name. The accepted workload JSON, guard histories, private API/worker metrics and Redis/container snapshots provide the measurements below; the optional detailed PostgreSQL table observer was not run in this continuation.

| Fully guarded workload | Measured duration | Completed rides | GPS attempts / failures | GPS p95 | Creation p95 | Offer p95 | Reconnect successes | Result |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| [100 drivers](stage_9_evidence/load100-linux-guarded-final-result.json) | 60.283 s | 18 | 1,200 / 0 (19.9/s) | 11.266 ms | 15.533 ms | 234.311 ms | 20/20 | PASS |
| [500 drivers](stage_9_evidence/load500-linux-guarded-final-result.json) | 60.361 s | 18 | 6,000 / 0 (99.4/s) | 8.542 ms | 18.135 ms | 232.875 ms | 20/20 | PASS |

Both runs had zero active assignment conflicts, real authenticated ride creation/offer/lifecycle flow and concurrent short-token expiry followed by refreshed-token reconnect. The 500-driver lifecycle p95 was 2,219.876 ms including the harness's deliberate two-second BUSY interval. All three provisional local latency objectives passed in these fresh screens. [100 log](stage_9_evidence/load100-linux-guarded-final.log), [500 log](stage_9_evidence/load500-linux-guarded-final.log).

| Guard evidence | 100 drivers | 500 drivers |
| --- | ---: | ---: |
| Samples / measured-period samples | 49 / 29 | 76 / 29 |
| Lowest available host RAM | 6,628,225,024 bytes | 6,997,647,360 bytes |
| Lowest host disk free | 15,912,054,784 bytes | 15,797,444,608 bytes |
| Invalid / OOM / sustained-paging samples | 0 / 0 / 0 | 0 / 0 / 0 |

[100 resource series](stage_9_evidence/load100-linux-guarded-final-resources.jsonl), [500 resource series](stage_9_evidence/load500-linux-guarded-final-resources.jsonl). These minima cover setup and measurement. The guard continued sampling after the measured window until the test process completed.

The [500-driver final private metrics](stage_9_evidence/load500-linux-api1-final-metrics.txt) and the second API's companion snapshot record 20,414 setup-inclusive official-SDK local verification calls, 1,329 explicit provider-revocation checks, 4,310 PostgreSQL account resolutions and 16,086 derived account-cache observations. Combined verification mean was approximately 2.33 ms; account resolution approximately 0.73 ms. Both APIs reported zero PostgreSQL pool waits. [Worker metrics](stage_9_evidence/load500-linux-worker1-final-metrics.txt), [Redis snapshot](stage_9_evidence/load500-linux-redis-info.txt), and [container snapshot](stage_9_evidence/load500-linux-container-stats.txt) are retained. These counters include fixture ramp and other setup, and emulator verification can itself make local provider calls; they do not measure managed Firebase network cost or production signed-token end-to-end latency. Earlier RSA fixture benchmark remains the separate signed-token contract evidence.

**Current local verdict:** the previously interrupted fully guarded verification is complete. Both authenticated workload levels and all retained local security, required-service coverage and Linux race gates pass for the unchanged Go source. Stage 9 is **COMPLETE — LOCALLY VERIFIED** within its stated local/emulator scope. Managed Firebase staging, real mobile OTP, mobile App Check enforcement, production administrative MFA/IAM and remote CI remain pending; public launch and production security acceptance are not asserted.

The task-owned Stage 9 containers and emulator were stopped after verification; their disposable volumes and evidence were preserved. The new artifacts are SHA-256 indexed in the existing [evidence manifest](stage_9_evidence/manifest.json). No unrelated services were stopped.
