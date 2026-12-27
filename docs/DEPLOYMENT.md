# Deployment

Ways to run the CoreView server and agent from release artifacts
(archives for linux/amd64, linux/arm64, and windows/amd64, built by
`scripts/release.sh`). The agent always runs on the monitored host
itself — never in a container.

## Verify downloads

Every release ships a unified `SHA256SUMS` covering the server/agent
archives, `install-vps.sh`, desktop installers, and Android APK (plus
per-platform `desktop-linux.sha256`, `desktop-windows.sha256`, and
`android.sha256`), along with SLSA/Sigstore build provenance attestations
for all release files and the container image:

```bash
sha256sum -c --ignore-missing SHA256SUMS  # Linux/macOS
Get-FileHash coreview-*.tar.gz            # Windows (compare manually)
gh attestation verify coreview-vX.Y.Z-linux-amd64.tar.gz --repo Leandro-74/CoreView
gh attestation verify oci://ghcr.io/leandro-74/coreview-server:vX.Y.Z --repo Leandro-74/CoreView
```

Releases signed by the maintainer also include an armored detached
GPG signature, `SHA256SUMS.asc`. Import the maintainer's public GPG
key (or verify against the pinned fingerprint below once published)
before trusting `SHA256SUMS`:

```bash
gpg --verify SHA256SUMS.asc SHA256SUMS
```

When running the Linux VPS installer standalone, pass `--gpg-key` so
it verifies `SHA256SUMS.asc` with GPG before verifying the archive
checksum:

```bash
sudo ./install-vps.sh --gpg-key /path/to/coreview-release-key.asc
```

### Maintainer release signing configuration

Tag builds (`.github/workflows/release.yml`) attest provenance
automatically via GitHub OIDC. To enable unified GPG signing and
release-signed Android APKs, configure these repository secrets and
variables:

| Name | Kind | Purpose |
| --- | --- | --- |
| `COREVIEW_GPG_PRIVATE_KEY` | Secret | Armored private GPG key (`gpg --export-secret-keys --armor`) used to sign unified `SHA256SUMS.asc` |
| `COREVIEW_GPG_PASSPHRASE` | Secret | Optional passphrase for `COREVIEW_GPG_PRIVATE_KEY` (required when the signing key is passphrase-protected) |
| `COREVIEW_GPG_KEY_ID` | Variable | Key ID or fingerprint to select with `gpg -u` |
| `COREVIEW_ANDROID_KEYSTORE_B64` | Secret | Base64-encoded `.jks` keystore for Android release builds |
| `COREVIEW_ANDROID_KEYSTORE_PASSWORD` | Secret | Keystore password |
| `COREVIEW_ANDROID_KEY_ALIAS` | Secret | Signing key alias inside the keystore |
| `COREVIEW_ANDROID_KEY_PASSWORD` | Secret | Signing key password |

Windows binaries are not Authenticode-signed: SmartScreen may warn
on first run. Download only from the official GitHub release and
verify `SHA256SUMS`, `SHA256SUMS.asc`, or `gh attestation verify`
above; that trade-off stands until OS-specific signing is worth its
cost.

There is **no auto-update** by design: take a backup (below), swap
the binaries, and restart the service manually. A compromised
update channel must never become a fleet-wide code-execution path.

## Server on Linux (systemd, recommended)

The server listens on loopback by default. Put a TLS reverse proxy
(Caddy, nginx, …) in front for LAN/WAN access, or bind explicitly
with `-listen` (plaintext off-loopback requires TLS certificates or
`COREVIEW_ALLOW_PLAINTEXT_HTTP=1`).

**Automated installer (`install-vps.sh`, recommended):**

Run `install-vps.sh` directly in a terminal for the interactive CLI
wizard, or pass non-interactive flags for automation. It creates the
`coreview` system user, installs `coreview` and `coreview-agent` under
`/usr/local/bin`, generates a random `COREVIEW_ADMIN_TOKEN` into
`/etc/coreview/server.env` (`0600`) on first install (never printed),
optionally configures Caddy HTTPS (public IP via `<ip>.sslip.io` or
custom domain) or `tailscale serve`, opens active UFW ports if
requested, optionally enrolls the VPS agent (`device_class=server`),
enables `coreview.service`, and backs up SQLite safely on upgrades:

```bash
# 1. Download and verify the installer from the latest release
curl -fsSLO https://github.com/Leandro-74/CoreView/releases/latest/download/install-vps.sh
curl -fsSLO https://github.com/Leandro-74/CoreView/releases/latest/download/SHA256SUMS
grep 'install-vps.sh' SHA256SUMS | sha256sum -c -
chmod +x install-vps.sh

# 2. Launch the interactive CLI wizard
sudo ./install-vps.sh

# Or run non-interactively, e.g. public IP HTTPS (Caddy + sslip.io) + UFW + self-enroll:
sudo ./install-vps.sh --non-interactive --caddy-sslip --configure-firewall --enroll-self
```

Non-interactive access options include `--caddy-sslip`,
`--caddy-domain <host>`, `--tailscale-serve`, `--behind-tls-proxy`, and
`--allow-plaintext-http`. Re-running `sudo ./install-vps.sh` offers a
quick upgrade that preserves `/etc/coreview/server.env` and takes a
pre-upgrade database backup. Run `./install-vps.sh --help` for the full
option list.

**Manual systemd setup (reference):**

```bash
tar xzf coreview-vX.Y.Z-linux-amd64.tar.gz
cd coreview-vX.Y.Z-linux-amd64
sha256sum -c ../SHA256SUMS   # verify BEFORE extracting in real use

id coreview >/dev/null 2>&1 || sudo useradd --system \
  --home /var/lib/coreview coreview
sudo install -m 0750 -o coreview -g coreview -d /var/lib/coreview
sudo install -m 0755 -d /etc/coreview
sudo install -m 0755 coreview coreview-agent /usr/local/bin/
sudo install -m 0644 coreview.service /etc/systemd/system/
sudo install -m 0600 server.env.example /etc/coreview/server.env
sudoedit /etc/coreview/server.env   # set COREVIEW_ADMIN_TOKEN (openssl rand -hex 32)
sudo systemctl daemon-reload
sudo systemctl enable --now coreview
sudo journalctl -u coreview -f
```

Then open `http://127.0.0.1:8080` locally or through an SSH tunnel
for first-run account setup. Creating the first administrator account in
the web UI requires pasting `COREVIEW_ADMIN_TOKEN` from
`/etc/coreview/server.env`. Behind a TLS proxy set
`COREVIEW_COOKIE_SECURE=1` (or trusted forwarded-proto handling) in
`server.env` so dashboard session cookies carry the `Secure` flag.

## Server via Docker Compose (convenience)

Server-only; agents still run on the monitored hosts.

```bash
cd packaging/docker
cp server.env.example server.env   # set a real COREVIEW_ADMIN_TOKEN
docker compose up -d
```

The compose file binds the host port to loopback
(`127.0.0.1:8080`), keeps the SQLite database in the
`coreview-data` volume (`/data` in the container), and sets
`COREVIEW_ALLOW_PLAINTEXT_HTTP=1` only for the container-internal
hop. Published images: `ghcr.io/leandro-74/coreview-server`.

## Server on Windows

Run `coreview.exe serve` directly (foreground, or wrap it with the
Task Scheduler). There is no packaged Windows service for the
server yet; the loopback/TLS rules above apply unchanged.

## Agent install (Linux and Windows)

Enroll once with a one-time code from the dashboard, pointing at
the data directory the service will use, then install the service
(see the agent options in `README.md`):

```bash
# Linux (system service; add --user for a per-user unit)
COREVIEW_ENROLL_CODE='<code>' ./coreview-agent enroll \
  -server http://<server>:8080 -data-dir /var/lib/coreview-agent
sudo ./coreview-agent service install -data-dir /var/lib/coreview-agent
```

```powershell
# Windows (elevated prompt)
$env:COREVIEW_ENROLL_CODE = '<code>'
.\coreview-agent.exe enroll -server http://<server>:8080 `
  -data-dir C:\ProgramData\CoreView\Agent
.\coreview-agent.exe service install -data-dir C:\ProgramData\CoreView\Agent
```

The agent initiates outbound connections only; no inbound ports are
needed on monitored hosts. On Linux, the system agent unit runs with
`ProtectSystem=strict`, `ProtectHome=true`, and `PrivateTmp=true` —
keep both the binary and `-data-dir` outside `/tmp` and `/home` (for
example under `/usr/local/bin` and `/var/lib/coreview-agent`), or pass
`-user` for a per-user service under `$HOME`.

## Desktop companion app (Linux and Windows)

The Tauri v2 desktop app (`apps/desktop/`) pairs with the local
`coreview-agent` service for boot-time background collection, adds
system tray integration, and provides a read-only fleet/device
monitoring dashboard (`viewer` session scope). Administrative settings
remain exclusive to the web dashboard.

To build from source (requires Rust and, on Linux, `webkit2gtk-4.1`,
`gtk3`, and `libayatana-appindicator`):

```bash
cargo build --release --manifest-path apps/desktop/src-tauri/Cargo.toml
```

Ensure `coreview-agent` (`coreview-agent.exe` on Windows) is placed next
to the desktop executable, on `PATH`, or referenced via `COREVIEW_AGENT_BIN`.
Tagged releases built by `.github/workflows/release.yml` automatically
bundle `coreview-agent` as a sidecar inside the `.deb`, `.AppImage`,
`.msi`, and NSIS `.exe` installers using `tauri.release.conf.json`.

## Android companion app (`android/`, #15)

The native Kotlin/Compose Android app runs `WorkManager` periodic
background collection (15 min default, restarting at boot via
`BOOT_COMPLETED`) with an explicit opt-in Foreground Service mode, stores
the Ed25519 key seed encrypted under `AndroidKeyStore`, supports CameraX
QR code enrollment from Web Admin, includes `en` and `pt-BR` UI
localization, and provides a read-only `viewer` monitoring dashboard.
After enrolling an Android device, assign its profile (`android_economical`
or `android_fgs`) in Web Admin **Settings → Devices** (`PUT
/api/v1/admin/devices/{id}/class`) so server offline timers match mobile
cadence.

Build a debug APK locally with JDK 17 and Gradle 8.11+ (with the Android
SDK installed, or download the APK attached to each tagged GitHub release):

```bash
gradle -p android testDebugUnitTest assembleDebug
```

When `COREVIEW_ANDROID_KEYSTORE_B64`, `COREVIEW_ANDROID_KEYSTORE_PASSWORD`,
`COREVIEW_ANDROID_KEY_ALIAS`, and `COREVIEW_ANDROID_KEY_PASSWORD` are set
in GitHub release secrets, tagged releases produce a release-signed APK;
otherwise the workflow publishes the debug-signed APK for sideloading.

## Backup before upgrading

```bash
./coreview backup -data-dir /var/lib/coreview -out backup-$(date +%F).db
# stop the server, swap binaries from the new release, restart
# restore into a fresh data dir with: ./coreview restore -in <file> -data-dir <dir>
```

## Data locations

| Component | Default location |
| --- | --- |
| Server database | server `-data-dir` (systemd: `/var/lib/coreview`; Docker: the `coreview-data` volume at `/data`) |
| Server env/secrets | `/etc/coreview/server.env` (systemd), Docker `server.env` |
| Agent state (key, spool) | Linux service: `/var/lib/coreview-agent`; Windows service: `C:\ProgramData\CoreView\Agent`; interactive (`run` without service): the OS user-config directory (`os.UserConfigDir()`, e.g. `~/.config/coreview-agent` on Linux), overridable with `-data-dir`/`COREVIEW_AGENT_DATA_DIR` |
