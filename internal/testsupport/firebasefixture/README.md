# Firebase emulator phone fixtures

## Purpose

Obtain phone credentials from the isolated local Auth Emulator without real SMS.

## Public Interface

`Identity`, `PhoneIdentity(context.Context, host, project, nonce)`, `SetDisabled(context.Context, host, project, uid)`.

## Dependencies

Standard HTTP/JSON/context packages.

## Invariants & Gotchas

Requires a demo- project and explicit localhost/host.docker.internal endpoint. Uses unassigned +999 synthetic data. Raw tokens remain in test process memory and never enter evidence artifacts. Not imported by production.

## Human-Approval Required

NO: isolated emulator fixtures only.

## Related ADRs

ADR-0025, ADR-0023.

## Known Issues / Tech Debt

Does not exercise managed Firebase SMS, attestation or production cryptography.

Fixture issuance waits briefly for host/emulator timestamps to be current on the container clock. Decoded timing only delays test setup; the official verifier remains the identity authority.
