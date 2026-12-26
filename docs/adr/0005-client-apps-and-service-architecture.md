# ADR-0005: Client apps and background service architecture

- Status: Accepted
- Date: 2026-12-26
- Decides: D5 and D7 in `docs/ARCHITECTURE.md`
- Issue: #29

## Context

CoreView already ships the server binary (`cmd/coreview` with embedded
web dashboard), the static Go agent binary (`cmd/coreview-agent`), and
boot-time service installation (`systemd` on Linux and SCM Service on
Windows, #9). End users also need dedicated companion applications on
Linux, Windows, and Android that:

1. Run telemetry collection continuously in the background from boot.
2. Provide a native GUI with a read-only monitoring dashboard of fleet
   devices, live/historical metrics, timeline, and incidents.
3. Keep all administrative controls (enrollment code generation, device
   revocation, alert rules, incident ack/snooze/silence, report schedules,
   server intervals, and password management) strictly exclusive to the
   web dashboard.

macOS and iOS remain explicitly out of scope per maintainer decision.

## Decision

1. **Desktop apps for Linux and Windows (`apps/desktop/`, Tauri v2 +
   `coreview-agent` service)**:
   - **Background telemetry stays in `coreview-agent`**: the static Go
     agent binary continues to run as a `systemd` service on Linux
     (system unit by default or `--user` per-user unit) and as an
     automatic delayed-start Windows Service managed by the SCM. Keeping
     collection in the OS service guarantees boot-time startup prior to
     user login, isolates Session 0 execution on Windows, preserves
     the outbound-only zero-listening-port invariant, and allows the GUI
     to close or stay in the system tray without interrupting telemetry.
   - **Graphical application shell uses Tauri v2**: a Rust host shell
     rendering in the native OS WebView (WebKitGTK on Linux, WebView2 on
     Windows) with system tray integration, local device enrollment and
     agent service lifecycle controls (querying status without
     elevation, and invoking OS elevation only when installing,
     starting, stopping, or uninstalling system-wide services), and a
     read-only fleet/device monitoring dashboard reusing CoreView's
     visual design tokens and SVG charts.
   - **Desktop packaging (D7)**: Linux distributes `.AppImage`, `.deb`,
     and release tarballs; Windows distributes `.msi` / NSIS installers
     alongside the standalone release archive. No silent auto-update
     is permitted (ADR-0003 / `docs/DEPLOYMENT.md` invariant).

2. **Android app (`android/`, Kotlin + Jetpack Compose, #15)**:
   - **Background telemetry (`android_economical` default)**: uses
     `WorkManager` periodic jobs (15–30 min interval) plus a
     `BOOT_COMPLETED` receiver to schedule collection across reboots.
     An opt-in persistent Foreground Service mode (`android_fgs`) may be
     offered for dedicated/plugged devices, never enabled by default
     and constrained by Android 15 `dataSync` limits.
   - **Collectable metrics without root**: battery level/charging state,
     internal storage usage, network byte totals, app memory, device
     model/OS metadata, and uptime. No cross-app process lists or
     location data.
   - **Identity and enrollment**: Ed25519 keypair protected via Android
     Keystore (hardware-backed Ed25519 on API 33+, or Keystore-wrapped
     AES-256-GCM key storage on API 26–32), enrolled via QR code
     scanning the WebUI payload (`{"server": "...", "code": "..."}`).
   - **In-app dashboard**: Jetpack Compose UI offering local agent
     status/controls and the same read-only fleet/device monitoring
     dashboard.

3. **Server-enforced read-only boundary (`viewer` scope)**:
   - All client apps (Linux, Windows, and Android) authenticate their
     dashboard views exclusively via `viewer`-scoped sessions
     (`POST /api/v1/auth/login` with `"scope": "viewer"`, #28),
     storing the opaque bearer session token in OS-native credential
     storage (Linux Secret Service, Windows Credential Manager, Android
     `EncryptedSharedPreferences` / Keystore-backed storage).
   - Administrative endpoints and mutations return `403 Forbidden`
     for `viewer` sessions; apps provide a link/button to open the web
     dashboard in a browser for administrative actions.

4. **Explicit non-goals and compatibility invariants**:
   - **No macOS or iOS support**: do not add Apple platform targets,
     build scripts, or conditional code paths.
   - **Protocol v1 unchanged**: desktop and Android apps speak the
     existing `/api/v1/enroll` and `/api/v1/ingest` wire format; any
     future self-declared `device_class` or dual-clock diagnostics
     requires a versioned protocol revision and ADR.

## Consequences

- Decoupling the Tauri v2 desktop UI from the `coreview-agent` OS
  service lets telemetry survive window closes, user logouts, and
  headless boots while keeping desktop binary sizes small.
- Enforcing `viewer` scope server-side guarantees that a compromised
  or shared desktop/mobile viewer token cannot alter server settings,
  alert rules, enrollments, or device revocations.
- Desktop builds require WebKitGTK on Linux and WebView2 on Windows;
  Android builds require the Android SDK and Kotlin/Gradle toolchain
  (handled via CI matrix workflows and local SDKs where installed).

## References

- `docs/ARCHITECTURE.md` — D5 and D7; `docs/CONTRACT.md` — `android_economical` and `android_fgs` timer profiles.
- `docs/GUI_API.md` — `viewer` session scope and `GET /api/v1/viewer/config` (#28).
- `docs/adr/0002-go-single-binary-stack.md`, `docs/adr/0003-enrollment-and-device-credentials.md`.
- Issue #15 (Android agent + viewer app) and Issue #29.
