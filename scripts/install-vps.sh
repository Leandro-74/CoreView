#!/usr/bin/env bash
# Automated CoreView server installer and upgrader for Linux VPS hosts (systemd).
#
# Supports two modes automatically:
#   1. Local bundle mode: when run from an extracted Linux release archive
#      (coreview, coreview-agent, coreview.service, server.env.example beside this script).
#   2. Standalone download mode: downloads the Linux release archive + SHA256SUMS
#      from GitHub Releases, verifies checksums, and installs/upgrades systemd.
#
# Safe to re-run for upgrades: backs up SQLite before swapping binaries and
# preserves an existing /etc/coreview/server.env (including COREVIEW_ADMIN_TOKEN).
set -euo pipefail

REPO="Leandro-74/CoreView"
VERSION=""
FORCE_DOWNLOAD=0
LISTEN="127.0.0.1:8080"
DATA_DIR="/var/lib/coreview"
INSTALL_DIR="/usr/local/bin"
BEHIND_TLS_PROXY=0
ALLOW_PLAINTEXT_HTTP=0
TAILSCALE_SERVE=0
NO_START=0
DRY_RUN=0

usage() {
    cat <<'EOF'
Usage: install-vps.sh [options]

Install or upgrade the CoreView server systemd service on a Linux VPS.

Options:
  --version <vX.Y.Z>      Release tag to download (default: latest GitHub release)
  --repo <owner/repo>     GitHub repository (default: Leandro-74/CoreView)
  --download              Download from GitHub Releases even if binaries exist locally
  --listen <addr>         Server listen address (default: 127.0.0.1:8080)
  --data-dir <dir>        SQLite data directory (default: /var/lib/coreview)
  --install-dir <dir>     Binary install directory (default: /usr/local/bin)
  --behind-tls-proxy      Enable COREVIEW_COOKIE_SECURE=1 and COREVIEW_TRUST_FORWARDED_PROTO=1
  --allow-plaintext-http  Enable COREVIEW_ALLOW_PLAINTEXT_HTTP=1 in server.env
  --tailscale-serve       Expose loopback server over HTTPS via `tailscale serve --bg`
                          (implies --behind-tls-proxy; requires loopback --listen)
  --no-start              Install and enable coreview.service without starting it
  --dry-run               Validate options and print planned actions without changing files
  -h, --help              Show this help message and exit
EOF
}

die() {
    echo "install-vps.sh: $*" >&2
    exit 2
}

fail() {
    echo "install-vps.sh: $*" >&2
    exit 1
}

validate_abs_sandbox_dir() {
    local label="$1"
    local dir="$2"
    [ -n "$dir" ] || die "$label cannot be empty"
    case "$dir" in
        /) die "$label cannot be /" ;;
    esac
    # Strip trailing slashes (already handled / above).
    while [[ "$dir" == */ ]]; do
        dir="${dir%/}"
    done
    if ! printf '%s' "$dir" | grep -Eq '^/[A-Za-z0-9._/-]+$'; then
        die "$label must be a clean absolute path (got '$dir')"
    fi
    case "/$dir/" in
        */../*|*/./*)
            die "$label must not contain '.' or '..' segments (got '$dir')" ;;
    esac
    case "$dir" in
        /tmp|/tmp/*|/home|/home/*)
            die "$label cannot be under /tmp or /home (coreview.service sets PrivateTmp=true and ProtectHome=true): '$dir'" ;;
    esac
    printf '%s' "$dir"
}

is_loopback_listen() {
    local addr="$1"
    case "$addr" in
        127.0.0.1:*|localhost:*|\[::1\]:*)
            return 0 ;;
        *)
            return 1 ;;
    esac
}

while [ $# -gt 0 ]; do
    case "$1" in
        --version)
            [ $# -ge 2 ] || die "--version needs an argument"
            VERSION="$2"; shift 2 ;;
        --repo)
            [ $# -ge 2 ] || die "--repo needs an argument"
            REPO="$2"; shift 2 ;;
        --download)
            FORCE_DOWNLOAD=1; shift ;;
        --listen)
            [ $# -ge 2 ] || die "--listen needs an argument"
            LISTEN="$2"; shift 2 ;;
        --data-dir)
            [ $# -ge 2 ] || die "--data-dir needs an argument"
            DATA_DIR="$2"; shift 2 ;;
        --install-dir)
            [ $# -ge 2 ] || die "--install-dir needs an argument"
            INSTALL_DIR="$2"; shift 2 ;;
        --behind-tls-proxy)
            BEHIND_TLS_PROXY=1; shift ;;
        --allow-plaintext-http)
            ALLOW_PLAINTEXT_HTTP=1; shift ;;
        --tailscale-serve)
            TAILSCALE_SERVE=1; BEHIND_TLS_PROXY=1; shift ;;
        --no-start)
            NO_START=1; shift ;;
        --dry-run)
            DRY_RUN=1; shift ;;
        -h|--help)
            usage; exit 0 ;;
        *)
            die "unknown option '$1' (see --help)" ;;
    esac
done

if [ -n "$VERSION" ]; then
    if ! printf '%s' "$VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'; then
        die "--version must look like v0.2.0 (got '$VERSION')"
    fi
fi

if ! printf '%s' "$REPO" | grep -Eq '^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$'; then
    die "--repo must look like owner/repo (got '$REPO')"
fi

if ! printf '%s' "$LISTEN" | grep -Eq '^[]A-Za-z0-9._:[-]+$'; then
    die "--listen contains invalid characters (got '$LISTEN')"
fi

DATA_DIR="$(validate_abs_sandbox_dir "--data-dir" "$DATA_DIR")"
INSTALL_DIR="$(validate_abs_sandbox_dir "--install-dir" "$INSTALL_DIR")"

if [ "$TAILSCALE_SERVE" -eq 1 ]; then
    if ! is_loopback_listen "$LISTEN"; then
        die "--tailscale-serve requires a loopback --listen address (127.0.0.1:PORT, [::1]:PORT, or localhost:PORT)"
    fi
    if [ "$DRY_RUN" -eq 0 ] && ! command -v tailscale >/dev/null 2>&1; then
        fail "tailscale CLI not found on PATH"
    fi
fi

OS="$(uname -s)"
[ "$OS" = "Linux" ] || fail "this installer targets Linux systemd hosts (detected OS: $OS)"

RAW_ARCH="$(uname -m)"
case "$RAW_ARCH" in
    x86_64|amd64) ARCH="amd64" ;;
    aarch64|arm64) ARCH="arm64" ;;
    *) fail "unsupported Linux architecture '$RAW_ARCH' (supported: amd64, arm64)" ;;
esac

if [ "$DRY_RUN" -eq 0 ] && [ "$(id -u)" -ne 0 ]; then
    fail "root privileges are required (re-run with sudo)"
fi

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
SOURCE_MODE="download"
SOURCE_DIR=""

if [ "$FORCE_DOWNLOAD" -eq 0 ] &&
   [ -f "$SCRIPT_DIR/coreview" ] &&
   [ -f "$SCRIPT_DIR/coreview-agent" ] &&
   [ -f "$SCRIPT_DIR/coreview.service" ] &&
   [ -f "$SCRIPT_DIR/server.env.example" ]; then
    SOURCE_MODE="local"
    SOURCE_DIR="$SCRIPT_DIR"
fi

if [ "$DRY_RUN" -eq 1 ]; then
    echo "Dry run (no changes made):"
    echo "  Target OS/Arch : linux/$ARCH"
    echo "  Source mode    : $SOURCE_MODE"
    if [ "$SOURCE_MODE" = "local" ]; then
        echo "  Source dir     : $SOURCE_DIR"
    else
        VER_DISPLAY="${VERSION:-<latest>}"
        ARCHIVE_NAME="coreview-${VER_DISPLAY}-linux-${ARCH}.tar.gz"
        echo "  Release repo   : $REPO"
        echo "  Release tag    : $VER_DISPLAY"
        echo "  Archive URL    : https://github.com/$REPO/releases/download/$VER_DISPLAY/$ARCHIVE_NAME"
    fi
    echo "  Install dir    : $INSTALL_DIR (coreview, coreview-agent)"
    echo "  Data dir       : $DATA_DIR (owner coreview:coreview, mode 0750)"
    echo "  Env file       : /etc/coreview/server.env (mode 0600, preserved if present)"
    echo "  Systemd unit   : /etc/systemd/system/coreview.service (-listen $LISTEN)"
    echo "  TLS proxy flags: $BEHIND_TLS_PROXY"
    echo "  Allow HTTP flag: $ALLOW_PLAINTEXT_HTTP"
    echo "  Tailscale serve: $TAILSCALE_SERVE"
    echo "  Start service  : $((1 - NO_START))"
    exit 0
fi

for cmd in systemctl install sed grep mv mkdir chmod chown date; do
    command -v "$cmd" >/dev/null 2>&1 || fail "required command not found: $cmd"
done

WORK=""
cleanup() {
    if [ -n "$WORK" ] && [ -d "$WORK" ]; then
        rm -rf "$WORK"
    fi
}
trap cleanup EXIT

if [ "$SOURCE_MODE" = "download" ]; then
    for cmd in curl tar sha256sum; do
        command -v "$cmd" >/dev/null 2>&1 || fail "required command not found: $cmd"
    done
    WORK="$(mktemp -d)"

    if [ -z "$VERSION" ]; then
        echo "Resolving latest release from $REPO..."
        RELEASE_JSON="$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest")"
        VERSION="$(printf '%s\n' "$RELEASE_JSON" | grep -m1 '"tag_name"' | sed -E 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/')"
        if ! printf '%s' "$VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'; then
            fail "could not resolve a valid release tag from GitHub API (got '$VERSION'); pass --version explicitly"
        fi
    fi

    ARCHIVE="coreview-$VERSION-linux-$ARCH.tar.gz"
    BASE_URL="https://github.com/$REPO/releases/download/$VERSION"

    echo "Downloading $ARCHIVE and SHA256SUMS..."
    curl -fsSL -o "$WORK/$ARCHIVE" "$BASE_URL/$ARCHIVE"
    curl -fsSL -o "$WORK/SHA256SUMS" "$BASE_URL/SHA256SUMS"

    SUM_LINE="$(grep -E "[[:space:]](\./)?$ARCHIVE\$" "$WORK/SHA256SUMS" || true)"
    [ -n "$SUM_LINE" ] || fail "archive '$ARCHIVE' not listed in SHA256SUMS"
    (cd "$WORK" && printf '%s\n' "$SUM_LINE" | sha256sum -c -) || fail "SHA-256 verification failed for $ARCHIVE"

    tar -xzf "$WORK/$ARCHIVE" -C "$WORK"
    SOURCE_DIR="$WORK/coreview-$VERSION-linux-$ARCH"
    for req in coreview coreview-agent coreview.service server.env.example; do
        [ -f "$SOURCE_DIR/$req" ] || fail "expected file missing from archive: $req"
    done
fi

generate_admin_token() {
    local token=""
    if command -v openssl >/dev/null 2>&1; then
        token="$(openssl rand -hex 32 | tr -d '\r\n')"
    elif [ -r /dev/urandom ] && command -v od >/dev/null 2>&1; then
        token="$(od -An -tx1 -N32 /dev/urandom | tr -d ' \t\r\n')"
    else
        fail "cannot generate random token: need openssl or od with /dev/urandom"
    fi
    [ "${#token}" -ge 64 ] || fail "generated token too short"
    printf '%s' "$token"
}

upsert_env_flag() {
    local file="$1"
    local key="$2"
    local val="$3"
    local tmp
    tmp="$(mktemp)"
    chmod 0600 "$tmp"
    if grep -Eq "^#?[[:space:]]*${key}=" "$file"; then
        sed -E "s|^#?[[:space:]]*${key}=.*|${key}=${val}|" "$file" > "$tmp"
    else
        cat "$file" > "$tmp"
        printf '%s=%s\n' "$key" "$val" >> "$tmp"
    fi
    chown root:root "$tmp"
    chmod 0600 "$tmp"
    mv "$tmp" "$file"
}

NOLOGIN="/bin/false"
for candidate in /usr/sbin/nologin /sbin/nologin; do
    if [ -x "$candidate" ]; then
        NOLOGIN="$candidate"
        break
    fi
done

if ! id coreview >/dev/null 2>&1; then
    echo "Creating system user 'coreview'..."
    useradd --system --home-dir "$DATA_DIR" --no-create-home --shell "$NOLOGIN" coreview
fi

install -m 0750 -o coreview -g coreview -d "$DATA_DIR"
install -m 0755 -o root -g root -d "$INSTALL_DIR"
install -m 0755 -o root -g root -d /etc/coreview

ENV_FILE="/etc/coreview/server.env"
ENV_ACTION="preserved"
if [ ! -f "$ENV_FILE" ]; then
    ENV_ACTION="created"
    echo "Creating $ENV_FILE with generated COREVIEW_ADMIN_TOKEN..."
    TOKEN="$(generate_admin_token)"
    (
        umask 077
        tmp_env="$(mktemp)"
        {
            printf '# CoreView server environment (mode 0600 root:root).\n'
            printf 'COREVIEW_ADMIN_TOKEN=%s\n' "$TOKEN"
            if [ "$BEHIND_TLS_PROXY" -eq 1 ]; then
                printf 'COREVIEW_COOKIE_SECURE=1\n'
                printf 'COREVIEW_TRUST_FORWARDED_PROTO=1\n'
            else
                printf '#COREVIEW_COOKIE_SECURE=1\n'
                printf '#COREVIEW_TRUST_FORWARDED_PROTO=1\n'
            fi
            if [ "$ALLOW_PLAINTEXT_HTTP" -eq 1 ]; then
                printf 'COREVIEW_ALLOW_PLAINTEXT_HTTP=1\n'
            fi
        } > "$tmp_env"
        chown root:root "$tmp_env"
        chmod 0600 "$tmp_env"
        mv "$tmp_env" "$ENV_FILE"
    )
    unset TOKEN
else
    echo "Preserving existing $ENV_FILE..."
    chown root:root "$ENV_FILE"
    chmod 0600 "$ENV_FILE"
    if [ "$BEHIND_TLS_PROXY" -eq 1 ]; then
        upsert_env_flag "$ENV_FILE" "COREVIEW_COOKIE_SECURE" "1"
        upsert_env_flag "$ENV_FILE" "COREVIEW_TRUST_FORWARDED_PROTO" "1"
    fi
    if [ "$ALLOW_PLAINTEXT_HTTP" -eq 1 ]; then
        upsert_env_flag "$ENV_FILE" "COREVIEW_ALLOW_PLAINTEXT_HTTP" "1"
    fi
fi

if [ -f "$DATA_DIR/coreview.db" ] && [ -x "$INSTALL_DIR/coreview" ]; then
    BACKUP_DIR="$DATA_DIR/backups"
    BACKUP_FILE="$BACKUP_DIR/coreview-pre-upgrade-$(date -u +%Y%m%dT%H%M%SZ).db"
    install -m 0750 -o coreview -g coreview -d "$BACKUP_DIR"
    echo "Backing up existing database to $BACKUP_FILE..."
    "$INSTALL_DIR/coreview" backup -data-dir "$DATA_DIR" -out "$BACKUP_FILE"
    chown coreview:coreview "$BACKUP_FILE"
    chmod 0600 "$BACKUP_FILE"
fi

SERVER_WAS_ACTIVE=0
if systemctl is-active --quiet coreview.service 2>/dev/null; then
    SERVER_WAS_ACTIVE=1
    echo "Stopping coreview.service for upgrade..."
    systemctl stop coreview.service
fi

AGENT_WAS_ACTIVE=0
if systemctl is-active --quiet coreview-agent.service 2>/dev/null; then
    AGENT_WAS_ACTIVE=1
    echo "Stopping coreview-agent.service briefly before binary replacement..."
    systemctl stop coreview-agent.service
fi

install -m 0755 -o root -g root "$SOURCE_DIR/coreview" "$INSTALL_DIR/coreview"
install -m 0755 -o root -g root "$SOURCE_DIR/coreview-agent" "$INSTALL_DIR/coreview-agent"

UNIT_TMP="$(mktemp)"
sed \
    -e "s|/usr/local/bin/coreview|${INSTALL_DIR}/coreview|g" \
    -e "s|-listen 127.0.0.1:8080|-listen ${LISTEN}|g" \
    -e "s|/var/lib/coreview|${DATA_DIR}|g" \
    "$SOURCE_DIR/coreview.service" > "$UNIT_TMP"
install -m 0644 -o root -g root "$UNIT_TMP" /etc/systemd/system/coreview.service
rm -f "$UNIT_TMP"

systemctl daemon-reload

if [ "$AGENT_WAS_ACTIVE" -eq 1 ]; then
    systemctl start coreview-agent.service
fi

if [ "$NO_START" -eq 1 ]; then
    systemctl enable coreview.service
else
    systemctl enable --now coreview.service
    ACTIVE=0
    for _ in $(seq 1 20); do
        if systemctl is-active --quiet coreview.service; then
            ACTIVE=1
            break
        fi
        sleep 0.5
    done
    if [ "$ACTIVE" -ne 1 ]; then
        echo "coreview.service failed to become active:" >&2
        journalctl -u coreview.service -n 30 --no-pager >&2 || true
        exit 1
    fi
    if [ "$TAILSCALE_SERVE" -eq 1 ]; then
        echo "Configuring tailscale serve for http://${LISTEN}..."
        tailscale serve --bg "http://${LISTEN}"
    fi
fi

INSTALLED_VER="$("$INSTALL_DIR/coreview" version 2>/dev/null || echo "unknown")"

cat <<EOF

CoreView server installation complete.
  Version    : $INSTALLED_VER
  Server bin : $INSTALL_DIR/coreview
  Agent bin  : $INSTALL_DIR/coreview-agent
  Data dir   : $DATA_DIR
  Env file   : $ENV_FILE ($ENV_ACTION; token omitted from output)
  Listen     : $LISTEN
  Service    : coreview.service ($([ "$NO_START" -eq 1 ] && echo "enabled, not started" || echo "active"))
EOF

if [ "$SERVER_WAS_ACTIVE" -eq 0 ]; then
    cat <<'EOF'

Next steps:
  1. Complete first-run admin account setup in the web UI (over HTTPS,
     Tailscale Serve, or an SSH tunnel: ssh -L 8080:127.0.0.1:8080 <vps>).
  2. To monitor this VPS itself, generate an enrollment code in Web Admin
     (Settings -> Devices -> + Add device), run:
       COREVIEW_ENROLL_CODE='<code>' sudo -E coreview-agent enroll -server https://<your-url> -data-dir /var/lib/coreview-agent
       sudo coreview-agent service install -data-dir /var/lib/coreview-agent
     Then set its device_class to 'server' in Settings -> Devices.
EOF
fi
