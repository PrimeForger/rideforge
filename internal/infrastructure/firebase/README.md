# Firebase identity adapter

## Purpose

Implement the selected Firebase phone identity provider through the official Admin Go SDK.

## Public Interface

`Verifier`, `New`, `Verify`, `VerifyCurrent`, `AppCheck`, `NewAppCheck`, `VerifyApp`.

## Dependencies

`firebase.google.com/go/v4` v4.23.0, its auth and appcheck packages, `internal/ports`.

## Invariants & Gotchas

Create once per API bootstrap. UID remains opaque. SDK validates project/signature/token contract; adapter requires phone sign-in, no tenant and unexpired credential. Current-status checks use `VerifyIDTokenAndCheckRevoked`. Failures return credential versus dependency errors without leaking provider details. Production cannot use emulator settings. Signing-key caching belongs to the SDK.

## Human-Approval Required

YES: provider, credentials, production enforcement or authentication policy changes. Current integration is user-authorized.

## Related ADRs

ADR-0023; configuration runbook `docs/runbooks/firebase_authentication.md`.

## Known Issues / Tech Debt

Real managed OTP/App Check acceptance is separate. Go App Check verification has no context parameter and SDK-managed key refresh; verify outage behavior in staging. Tests use isolated emulator and local RSA certificate fixtures, never production credentials.
