# ADR-0006: Optional device_class hint during enrollment

- Status: Accepted
- Date: 2026-12-26
- Issue: #35

## Context

`POST /api/v1/enroll` created every newly enrolled device with the
default `device_class` (`notebook_desktop`), requiring an administrator
to manually switch phones to `android_economical` / `android_fgs` after
pairing (`PUT /api/v1/admin/devices/{id}/class`, #31). When an Android
device was enrolled via QR code or pairing code and left at the default
class, the server applied 1-second desktop offline thresholds instead of
mobile thresholds (`docs/CONTRACT.md`).

Existing Go agents (v0.1.0–v0.2.1) sign `CanonicalEnrollMessage`:

```text
coreview-enroll-v1
<code>
<device_name>
<public_key_b64>
```

Breaking that signed wire string would reject already-published agents.

## Decision

1. **Extend `EnrollRequest` and `EnrollResponse` with an optional
   `device_class` field (`json:"device_class,omitempty"`)**:
   - When `device_class` is omitted or empty, the server preserves the
     default (`notebook_desktop`), maintaining full backward
     compatibility with existing agents.
   - When non-empty, the server validates `device_class` against the
     contracted allow-list (`server`, `notebook_desktop`,
     `android_economical`, `android_fgs`) before redeeming the
     one-time pairing code. Invalid values return `400 Bad Request`
     without consuming the code.
   - `EnrollResponse` includes the assigned `device_class` (`omitempty`).

2. **Keep `CanonicalEnrollMessage` (`coreview-enroll-v1`) unchanged**:
   - Proof of possession remains bound to the one-time code, device
     name, and Ed25519 public key.
   - Because `device_class` only selects contact/offline timer
     thresholds (and does not grant privileges), and administrators retain
     authoritative override control via
     `PUT /api/v1/admin/devices/{id}/class`, keeping the canonical v1
     signature string preserves compatibility across v0.1/v0.2 agents.

3. **Android enrollment behavior**:
   - The Android app sends `"android_fgs"` when its opt-in Foreground
     Service mode is enabled, or `"android_economical"` otherwise.

## Consequences

- Android phones immediately receive mobile offline thresholds upon
  enrollment without manual Web Admin intervention.
- Already-released Linux/Windows agents continue enrolling cleanly with
  no protocol breakage.
- An admin can still reclassify any device at any time in Settings →
  Devices or via `PUT /api/v1/admin/devices/{id}/class`.

## References

- `docs/CONTRACT.md` — contracted `device_class` values and thresholds.
- `docs/adr/0003-enrollment-and-device-credentials.md` — enrollment security model.
- `docs/adr/0005-client-apps-and-service-architecture.md` — desktop/Android boundaries.
- Issue #35.
