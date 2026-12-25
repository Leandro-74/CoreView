# ADR-0003: One-time-code enrollment with Ed25519 proof of possession

- Status: Accepted
- Date: 2026-12-24
- Decides: D3 in `docs/ARCHITECTURE.md`
- Issue: #1

## Context

Enrollment must be bootstrap-secure on hostile LANs (rogue
DHCP/DNS fake servers) and on public VPS deployments (enrollment
abuse, ingest floods), simple enough for a headless device, and
revocable in one action. Telemetry is untrusted input: a stolen or
forged report stream must never become admin access, stored XSS, or
a server-to-agent pivot. The research synthesis in
`docs/RESEARCH.md` converged on an authenticated-admin pairing
flow with an agent-generated keypair and proof of possession;
exact code lengths, TTLs, and certificate lifetimes from external
reports were kept as hypotheses to validate, with the implemented
base values below accepted as the starting point.

## Decision

1. **One-time pairing code, issued by an authenticated admin**:
   256-bit random code (64 hex chars), 10-minute TTL, stored only
   as its SHA-256 hash, shown once, single-use and redeemed
   atomically (code redemption and device creation in one
   transaction), rate-limited per IP together with strict body-size
   caps. Codes and credentials are never logged. Passing secrets
   via CLI arguments is discouraged (shell history, process lists);
   environment or file input is the documented path.
2. **Agent-generated Ed25519 keypair with proof of possession**:
   the agent generates its key locally, never transmits the private
   key, and signs the enrollment request over a canonical message
   binding code, device name, and public key. The server verifies
   against the submitted public key, then stores the public key and
   its SHA-256 fingerprint. At acceptance the private key rests in
   a `0600` file; OS keystores (Android Keystore, DPAPI/Keychain,
   TPM where available) are the hardening direction, not yet
   implemented.
3. **Durable device credential is the key signature itself**: each
   report is Ed25519-signed over device ID, a fresh timestamp, and
   the body hash (ADR-0001), verified against the stored public
   key. No bearer token is issued at acceptance. A per-device token
   and mTLS with short-lived client certificates remain the
   documented hardening path on the same pairing UX; adopting
   either changes the wire and requires a protocol version bump
   (roadmap rule 1), not a silent swap.
4. **Revocation is distinct for codes and devices**: an unused
   code currently dies only by expiry or consumption — there is no
   cancel-code endpoint yet (GUI enrollment, G4 in #4, may add
   one). Device revocation is immediate: `revoked_at` makes every
   later ingest fail 401 before signature checks. There is no
   un-revoke or key-rotation flow at acceptance.
5. **Dashboard/admin authentication is separate from agent
   credentials** (roadmap #13): at acceptance a single bearer admin
   token from the environment (minimum 16 chars), kept only as a
   hash in memory and compared in constant time, guards the admin
   API for scripts and operators. Browser accounts, Argon2id
   passwords, passkeys, and server-side sessions are deferred to
   #13; agent keys never travel in URLs and never gain admin routes.
6. **QR plus server-key pinning is direction, not implementation**:
   the GUI enrollment flow (#4/G4) should carry server URL and the
   server public-key fingerprint in the QR so the agent can pin it
   after pairing, with proximity/confirmation UX against
   cross-device consent phishing. Until then the agent trusts the
   operator-supplied URL and its TLS configuration. No short
   typable code exists yet; any headless fallback needs short TTL
   plus strict rate limiting designed in #6/#4.

## Invariants

- Ingest accepts only that device's already-validated telemetry:
  strict schema, unknown-field rejection, 64 KiB body cap, and
  per-device rate limiting. Unescaped rendering of telemetry
  anywhere is stored XSS by construction.
- No updates and no commands over the telemetry channel in the MVP;
  a compromised update path would be fleet-wide RCE.
- Revocation takes effect on the next ingest attempt, with no
  grace window for the revoked key.

## Consequences

- Pairing proves possession without ever moving a private key, and
  replay is bounded by the signed freshness window plus idempotent
  ingest (ADR-0001); there is no nonce cache at acceptance.
- The `0600`-file private key is weaker than a platform keystore on
  a stolen device; per-device revocation is the compensating
  control until keystore support lands.
- Headless enrollment today means pasting the 64-char code over a
  trusted channel; the QR/short-code ergonomics are explicitly
  later work with their own abuse analysis.

## References

- `docs/RESEARCH.md` — security/enrollment synthesis and external
  cross-checks.
- `docs/ARCHITECTURE.md` — D3; `internal/protocol` — canonical
  signing messages; `internal/store` — enrollment/device schema.
