# Stage 9 authentication implementation plan

Date: 2026-12-13. Selected design implements the user-approved Firebase architecture within the Go API. See the [confirmed audit and route inventory](stage_9_authentication_audit_report.md).

## Identity and persistence

Use official Firebase Admin Go SDK behind `ports.IdentityVerifier`; initialize once per API. Return opaque trusted issuer/subject, authentication time and credential expiry, without Firebase types in application/domain packages. The initial compatibility pass used SDK v4.22.0 with Go 1.25.3. The mandatory binary vulnerability check found 51 linked findings, requiring a patched maintained toolchain and dependency graph. The selected final versions are Go 1.26.12 and SDK v4.23.0, with the affected networking, compression, gRPC/Jose and telemetry dependencies upgraded through Go module management. This security-driven revision supersedes the initial pin; prior evidence remains pre-upgrade evidence.

Add accounts, external_identities (unique issuer/subject), rider profiles and security audit records. Add nullable unique account ownership and pending/approved/rejected/suspended approval to existing drivers. No historical driver/rider ID changes or phone/email auto-linking. Bootstrap serializes concurrent first login transactionally, creates one account and rider profile, and never grants driver/staff privileges. Existing ownership requires separately reviewed explicit mapping. Client roles/contact data cannot establish identity.

## Authentication and authorization

Strict bounded Authorization bearer parsing; official SDK validates production token signature, issuer, audience, subject and lifetime. Reject legacy JWTs at production route boundary. Context principal contains internal IDs/status/revision and credential expiry. Public business allowlist is empty. Bootstrap needs verified identity but no prior internal mapping. Other routes resolve authoritative account and profile ownership; operations derive actor from principal and reject inconsistent legacy body IDs. Errors: 401 credentials, 403 authorization, 404 concealed resources where applicable, 503 unavailable evidence.

Business writes use PostgreSQL current account/approval checks at authoritative decision boundaries, including delayed worker execution, matching selection and offer assignment. Redis never grants approval. Suspended drivers receive no new work; existing assigned-trip GPS and lifecycle remain available with an active overall account. Availability changes cannot clear BUSY during an active assignment: GoOffline checks current assignments under the driver lock and returns 409, preserving tracking. Overall account suspension denies consumer access; operational recovery of a passenger trip requires staff procedures before launch. No administrative HTTP API or phone-only privileged authentication.

## Revocation, caches and realtime

Local SDK token verification every HTTP request; bounded process cache of provider revocation evidence keyed by verified issuer/subject/authentication-time digest, never raw credentials. Maximum 45-second provider evidence, capped entries and refresh concurrency, fresh checks for bootstrap/sensitive actions. Do not extend failed/expired evidence. Account evidence may cache for GPS only with maximum fifteen-second lifetime; all durable authorization rechecks PostgreSQL. No invalidation-event dependency, so missed events/Redis loss cannot resurrect a revision. Evidence refresh and connection checks have bounded timeouts.

Native WebSocket bearer headers only; reject any browser Origin until a browser contract is approved. Bind principal driver and close at credential expiry; bounded periodic revalidation detects revocation/account changes. Controlled reconnect uses client token refresh plus jitter; preserve all Stage 8.5C session/offer fences and BUSY GPS. No Firebase requests from workers or per GPS frame. Redis rate limits bootstrap, rider creation, upgrades, GPS and responses using authenticated identity plus direct peer IP; forwarded headers are untrusted.

## Abuse/configuration/observability

Use ADC/workload identity, explicit project/environment, startup rejection of emulator configuration outside isolated development/test and rejection of legacy signing config in production. Firebase App Check uses official Go SDK with off/observe/enforce integration modes; mobile enforcement is a launch acceptance gate. India-only SMS destinations require console operational approval. Bound headers/body/verification time/concurrency, use bounded-label metrics, redact all credentials/contact values. Security records contain internal IDs and event names only.

## Verification and delivery

Test first for strict parsing, default deny, principal ownership, errors, cache expiry/failure/concurrency and production configuration. Add concurrent mapping PostgreSQL tests, emulator opt-in tests with required flag, production SDK cryptographic contract tests, Redis distributed rate tests and socket expiry/reconnect checks. Execute native full tests/vet/coverage, required-service PostgreSQL/Redis/Kafka, pinned sqlc drift, migration up/down/reapply, Linux races, vulnerability/secret/Compose/whitespace checks. Preserve raw results and explicit skips/failures.

Use actual two-API/two-worker 100/500-driver authenticated runs subject to 1 GiB host reserve. Distinguish emulator transport cost from signed-token verification and managed-provider network costs. Retain historical targets (offer p95 <1s, GPS <50ms, creation <300ms) as local objectives only.

Deploy schema first, explicitly map reviewed existing identities, configure staging provider/mobile apps and test before production rollout. Stop ingress for incompatible credential cutover; no mixed legacy/Firebase APIs. Roll back to a compatible secure binary; never re-enable insecure routes or destroy identity/audit rows. Down migration is disposable-test-only. Runbook must cover console, ADC, mobile registration, phone risks, billing safeguards, App Check, revocation and staged acceptance. Completion remains gated on executed evidence; managed OTP and production acceptance are separate verdicts.
