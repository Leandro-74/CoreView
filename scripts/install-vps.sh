#!/usr/bin/env bash
# Automated CoreView server installer and upgrader for Linux VPS hosts (systemd).
#
# Provides a styled interactive CLI wizard when run in a terminal without
# mode-selecting flags (or when -i / --interactive is passed), plus complete
# non-interactive flags for automation.
#
# Supports two package sources automatically:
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
CADDY_MODE=""          # "", "sslip", or "domain"
CADDY_DOMAIN=""
PUBLIC_IP=""
GPG_KEY_FILE=""
FORCE_LOCAL=0
CONFIGURE_FIREWALL=0
ENROLL_SELF=""         # "", "1", or "0"
NO_START=0
DRY_RUN=0
FORCE_INTERACTIVE=0
NON_INTERACTIVE=0
MODE_FLAG_SET=0
LISTEN_EXPLICIT=0

# --- Terminal styling (ANSI when stdout is TTY and NO_COLOR is unset) ---
USE_COLOR=0
if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
    USE_COLOR=1
fi

if [ "$USE_COLOR" -eq 1 ]; then
    C_RESET=$'\033[0m'
    C_BOLD=$'\033[1m'
    C_DIM=$'\033[2m'
    C_CYAN=$'\033[36m'
    C_GREEN=$'\033[32m'
    C_YELLOW=$'\033[33m'
    C_RED=$'\033[31m'
    SYM_OK="✓"
    SYM_INFO="•"
    SYM_WARN="!"
    SYM_ERR="✗"
else
    C_RESET=""
    C_BOLD=""
    C_DIM=""
    C_CYAN=""
    C_GREEN=""
    C_YELLOW=""
    C_RED=""
    SYM_OK="[ok]"
    SYM_INFO="*"
    SYM_WARN="[!]"
    SYM_ERR="[err]"
fi

print_banner() {
    printf '\n'
    printf '%b+----------------------------------------------------------+%b\n' "${C_CYAN}${C_BOLD}" "${C_RESET}"
    printf '%b|               CoreView VPS Installer (Linux)             |%b\n' "${C_CYAN}${C_BOLD}" "${C_RESET}"
    printf '%b+----------------------------------------------------------+%b\n' "${C_CYAN}${C_BOLD}" "${C_RESET}"
}

step_header() {
    printf '\n%b==> %s%b\n' "${C_BOLD}${C_CYAN}" "$1" "${C_RESET}"
}

info() {
    printf '  %b%s%b %s\n' "${C_CYAN}" "${SYM_INFO}" "${C_RESET}" "$*"
}

ok() {
    printf '  %b%s%b %s\n' "${C_GREEN}" "${SYM_OK}" "${C_RESET}" "$*"
}

warn() {
    printf '  %b%s%b %s\n' "${C_YELLOW}" "${SYM_WARN}" "${C_RESET}" "$*" >&2
}

err() {
    printf '  %b%s%b %s\n' "${C_RED}" "${SYM_ERR}" "${C_RESET}" "$*" >&2
}

die() {
    err "$*"
    exit 2
}

fail() {
    err "$*"
    exit 1
}

REPLY_VAL=""
ask() {
    local prompt="$1"
    local default="${2:-}"
    local input=""
    if [ -n "$default" ]; then
        printf '%b?%b %s [%s]: ' "${C_CYAN}${C_BOLD}" "${C_RESET}" "$prompt" "$default"
    else
        printf '%b?%b %s: ' "${C_CYAN}${C_BOLD}" "${C_RESET}" "$prompt"
    fi
    if ! IFS= read -r input; then
        fail "unexpected end of input while reading response"
    fi
    # Trim leading/trailing whitespace and CR
    input="${input//$'\r'/}"
    input="$(printf '%s' "$input" | sed -E 's/^[[:space:]]+//; s/[[:space:]]+$//')"
    if [ -z "$input" ]; then
        REPLY_VAL="$default"
    else
        REPLY_VAL="$input"
    fi
}

ask_yes_no() {
    local prompt="$1"
    local default="${2:-y}"   # y or n
    local hint="Y/n"
    [ "$default" = "n" ] && hint="y/N"
    while true; do
        ask "$prompt ($hint)" ""
        local ans="$REPLY_VAL"
        if [ -z "$ans" ]; then
            [ "$default" = "y" ] && return 0 || return 1
        fi
        case "$ans" in
            y|Y|yes|YES|s|S|sim|SIM) return 0 ;;
            n|N|no|NO|nao|NAO) return 1 ;;
            *) warn "Please answer 'y' or 'n'." ;;
        esac
    done
}

usage() {
    cat <<'EOF'
Usage: install-vps.sh [options]

Install or upgrade the CoreView server systemd service on a Linux VPS.
Runs an interactive CLI wizard when invoked on a terminal without mode flags.

Options:
  -i, --interactive       Run the interactive CLI wizard
  -y, --non-interactive   Disable interactive prompts (use flags/defaults)
  --version <vX.Y.Z>      Release tag to download (default: latest GitHub release)
  --repo <owner/repo>     GitHub repository (default: Leandro-74/CoreView)
  --download              Download from GitHub Releases even if binaries exist locally
  --local                 Allow local bundle beside script without root-ownership check
  --gpg-key <path>        Verify SHA256SUMS.asc against this GPG public key file
  --listen <addr>         Server listen address (default: 127.0.0.1:8080)
  --data-dir <dir>        SQLite data directory (default: /var/lib/coreview)
  --install-dir <dir>     Binary install directory (default: /usr/local/bin)
  --caddy-sslip           Install/configure Caddy HTTPS via <public-ip>.sslip.io
                          (implies --behind-tls-proxy; requires loopback --listen)
  --public-ip <IPv4>      Public IPv4 for --caddy-sslip (skips auto-detection)
  --caddy-domain <domain> Install/configure Caddy HTTPS for a custom domain
                          (implies --behind-tls-proxy; requires loopback --listen)
  --tailscale-serve       Expose loopback server over HTTPS via `tailscale serve --bg`
                          (implies --behind-tls-proxy; requires loopback --listen)
  --behind-tls-proxy      Enable COREVIEW_COOKIE_SECURE=1 and COREVIEW_TRUST_FORWARDED_PROTO=1
  --allow-plaintext-http  Enable COREVIEW_ALLOW_PLAINTEXT_HTTP=1 in server.env
  --configure-firewall    Allow required ports in UFW (only when UFW is already active)
  --enroll-self           Automatically enroll this VPS as an agent (device_class=server)
  --skip-enroll-self      Skip automatic VPS agent enrollment
  --no-start              Install and enable coreview.service without starting it
  --dry-run               Validate options and print planned actions without changing files
  -h, --help              Show this help message and exit
EOF
}

is_single_line() {
    case "$1" in
        *$'\n'*|*$'\r'*) return 1 ;;
        *) return 0 ;;
    esac
}

is_trusted_local_dir() {
    local dir="$1"
    local info uid mode perm_tail
    info="$(stat -Lc '%u %a' "$dir" 2>/dev/null || true)"
    [ -n "$info" ] || return 1
    uid="${info%% *}"
    mode="${info##* }"
    [ "$uid" -eq 0 ] || return 1
    perm_tail="${mode#?}"
    [ -z "$perm_tail" ] && perm_tail="$mode"
    [ $(( 8#$mode & 8#022 )) -eq 0 ]
}

validate_abs_sandbox_dir() {
    local label="$1"
    local dir="$2"
    [ -n "$dir" ] || die "$label cannot be empty"
    is_single_line "$dir" || die "$label must not contain newlines"
    case "$dir" in
        /) die "$label cannot be /" ;;
    esac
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

is_valid_ipv4() {
    local ip="$1"
    is_single_line "$ip" || return 1
    if ! printf '%s' "$ip" | grep -Eq '^([0-9]{1,3}\.){3}[0-9]{1,3}$'; then
        return 1
    fi
    local o1 o2 o3 o4
    IFS='.' read -r o1 o2 o3 o4 <<< "$ip"
    for octet in "$o1" "$o2" "$o3" "$o4"; do
        # Reject leading zeros like 010 except single 0
        case "$octet" in
            0) continue ;;
            0*) return 1 ;;
        esac
        if [ "$octet" -gt 255 ] 2>/dev/null; then
            return 1
        fi
    done
    return 0
}

is_valid_domain() {
    local dom="$1"
    is_single_line "$dom" || return 1
    printf '%s' "$dom" | grep -Eq '^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+$'
}

detect_public_ipv4() {
    local detected=""
    if command -v curl >/dev/null 2>&1; then
        detected="$(curl -fsS --max-time 3 https://api.ipify.org 2>/dev/null | tr -d '[:space:]' || true)"
        if is_valid_ipv4 "$detected"; then
            printf '%s' "$detected"
            return 0
        fi
        detected="$(curl -fsS --max-time 3 https://ifconfig.me/ip 2>/dev/null | tr -d '[:space:]' || true)"
        if is_valid_ipv4 "$detected"; then
            printf '%s' "$detected"
            return 0
        fi
    fi
    return 1
}

ufw_is_active() {
    command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -qi 'status: active'
}

while [ $# -gt 0 ]; do
    case "$1" in
        -i|--interactive)
            FORCE_INTERACTIVE=1; shift ;;
        -y|--non-interactive)
            NON_INTERACTIVE=1; shift ;;
        --version)
            [ $# -ge 2 ] || die "--version needs an argument"
            VERSION="$2"; shift 2 ;;
        --repo)
            [ $# -ge 2 ] || die "--repo needs an argument"
            REPO="$2"; shift 2 ;;
        --download)
            FORCE_DOWNLOAD=1; shift ;;
        --local)
            FORCE_LOCAL=1; shift ;;
        --gpg-key)
            [ $# -ge 2 ] || die "--gpg-key needs a file path"
            GPG_KEY_FILE="$2"; shift 2 ;;
        --listen)
            [ $# -ge 2 ] || die "--listen needs an argument"
            LISTEN="$2"; LISTEN_EXPLICIT=1; MODE_FLAG_SET=1; shift 2 ;;
        --data-dir)
            [ $# -ge 2 ] || die "--data-dir needs an argument"
            DATA_DIR="$2"; shift 2 ;;
        --install-dir)
            [ $# -ge 2 ] || die "--install-dir needs an argument"
            INSTALL_DIR="$2"; shift 2 ;;
        --caddy-sslip)
            [ -z "$CADDY_MODE" ] || die "cannot combine --caddy-sslip and --caddy-domain"
            CADDY_MODE="sslip"; BEHIND_TLS_PROXY=1; MODE_FLAG_SET=1; shift ;;
        --public-ip)
            [ $# -ge 2 ] || die "--public-ip needs an argument"
            PUBLIC_IP="$2"; shift 2 ;;
        --caddy-domain)
            [ $# -ge 2 ] || die "--caddy-domain needs an argument"
            [ -z "$CADDY_MODE" ] || die "cannot combine --caddy-domain and --caddy-sslip"
            CADDY_MODE="domain"; CADDY_DOMAIN="$2"; BEHIND_TLS_PROXY=1; MODE_FLAG_SET=1; shift 2 ;;
        --tailscale-serve)
            TAILSCALE_SERVE=1; BEHIND_TLS_PROXY=1; MODE_FLAG_SET=1; shift ;;
        --behind-tls-proxy)
            BEHIND_TLS_PROXY=1; MODE_FLAG_SET=1; shift ;;
        --allow-plaintext-http)
            ALLOW_PLAINTEXT_HTTP=1; MODE_FLAG_SET=1; shift ;;
        --configure-firewall)
            CONFIGURE_FIREWALL=1; shift ;;
        --enroll-self)
            ENROLL_SELF="1"; shift ;;
        --skip-enroll-self)
            ENROLL_SELF="0"; shift ;;
        --no-start)
            NO_START=1; MODE_FLAG_SET=1; shift ;;
        --dry-run)
            DRY_RUN=1; shift ;;
        -h|--help)
            usage; exit 0 ;;
        *)
            die "unknown option '$1' (see --help)" ;;
    esac
done

if [ -n "$VERSION" ]; then
    is_single_line "$VERSION" || die "--version must be a single line"
    if ! printf '%s' "$VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'; then
        die "--version must look like v0.2.1 (got '$VERSION')"
    fi
fi

is_single_line "$REPO" || die "--repo must be a single line"
if ! printf '%s' "$REPO" | grep -Eq '^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$'; then
    die "--repo must look like owner/repo (got '$REPO')"
fi

is_single_line "$LISTEN" || die "--listen must be a single line"
if ! printf '%s' "$LISTEN" | grep -Eq '^[]A-Za-z0-9._:[-]+$'; then
    die "--listen contains invalid characters (got '$LISTEN')"
fi

if [ -n "$GPG_KEY_FILE" ]; then
    is_single_line "$GPG_KEY_FILE" || die "--gpg-key path must be a single line"
    [ -r "$GPG_KEY_FILE" ] || die "--gpg-key file not readable: $GPG_KEY_FILE"
fi

DATA_DIR="$(validate_abs_sandbox_dir "--data-dir" "$DATA_DIR")"
INSTALL_DIR="$(validate_abs_sandbox_dir "--install-dir" "$INSTALL_DIR")"

if [ -n "$PUBLIC_IP" ] && ! is_valid_ipv4 "$PUBLIC_IP"; then
    die "--public-ip must be a valid IPv4 address (got '$PUBLIC_IP')"
fi

if [ "$CADDY_MODE" = "domain" ] && ! is_valid_domain "$CADDY_DOMAIN"; then
    die "--caddy-domain must be a valid hostname (got '$CADDY_DOMAIN')"
fi

if [ -n "$CADDY_MODE" ] && [ "$TAILSCALE_SERVE" -eq 1 ]; then
    die "cannot combine Caddy HTTPS mode with --tailscale-serve"
fi

if [ "$FORCE_INTERACTIVE" -eq 1 ] && [ "$NON_INTERACTIVE" -eq 1 ]; then
    die "cannot combine --interactive and --non-interactive"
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
    if [ "$FORCE_LOCAL" -eq 1 ] || is_trusted_local_dir "$SCRIPT_DIR"; then
        SOURCE_MODE="local"
        SOURCE_DIR="$SCRIPT_DIR"
    else
        warn "Ignoring untrusted local bundle directory '$SCRIPT_DIR' (not owned by root or writable by group/world); falling back to verified GitHub download (pass --local to override)."
    fi
fi

RUN_WIZARD=0
if [ "$FORCE_INTERACTIVE" -eq 1 ]; then
    RUN_WIZARD=1
elif [ "$NON_INTERACTIVE" -eq 0 ] && [ "$DRY_RUN" -eq 0 ] && [ "$MODE_FLAG_SET" -eq 0 ] && [ -t 0 ] && [ -t 1 ]; then
    RUN_WIZARD=1
fi

run_interactive_wizard() {
    print_banner
    step_header "Detected Environment"
    info "System         : linux/$ARCH"
    if [ "$SOURCE_MODE" = "local" ]; then
        info "Package source : Local bundle ($SOURCE_DIR)"
    else
        info "Package source : GitHub Releases ($REPO, tag ${VERSION:-latest})"
    fi

    local existing_ver=""
    if [ -f /etc/coreview/server.env ] && [ -x "$INSTALL_DIR/coreview" ]; then
        existing_ver="$("$INSTALL_DIR/coreview" version 2>/dev/null || echo "installed")"
        info "Existing server: $existing_ver (config /etc/coreview/server.env preserved)"
    else
        info "Existing server: none (fresh install)"
    fi

    local caddy_state="not installed"
    command -v caddy >/dev/null 2>&1 && caddy_state="installed"
    local ts_state="not installed"
    command -v tailscale >/dev/null 2>&1 && ts_state="installed"
    local ufw_state="inactive / absent"
    ufw_is_active && ufw_state="active"
    info "Tools          : caddy ($caddy_state), tailscale ($ts_state), ufw ($ufw_state)"

    local guessed_ip="$PUBLIC_IP"
    if [ -z "$guessed_ip" ]; then
        guessed_ip="$(detect_public_ipv4 || true)"
    fi
    if [ -n "$guessed_ip" ]; then
        info "Public IPv4    : $guessed_ip"
    fi

    local skip_access_menu=0
    if [ -n "$existing_ver" ]; then
        step_header "Existing Installation Found"
        printf '    1) Quick upgrade (preserve current config, backup DB, update binaries) [default]\n'
        printf '    2) Upgrade and reconfigure external access\n'
        ask "Choose action" "1"
        if [ "$REPLY_VAL" = "1" ]; then
            skip_access_menu=1
        fi
    fi

    if [ "$skip_access_menu" -eq 0 ]; then
        MODE_FLAG_SET=1
        while true; do
            step_header "Choose Access Mode"
            printf '    1) Public IP with automatic HTTPS (Caddy + sslip.io — no domain needed) %b[Recommended]%b\n' "${C_GREEN}" "${C_RESET}"
            printf '    2) Custom domain with automatic HTTPS (Caddy + Let'\''s Encrypt)\n'
            printf '    3) Private Tailscale HTTPS (tailscale serve)\n'
            printf '    4) Behind an existing reverse proxy (Nginx / Caddy already configured)\n'
            printf '    5) Local loopback only (127.0.0.1:8080, access via SSH tunnel)\n'
            printf '    6) Direct public HTTP (not recommended — plaintext on the internet)\n'
            ask "Select option [1-6]" "1"
            local choice="$REPLY_VAL"

            CADDY_MODE=""
            CADDY_DOMAIN=""
            TAILSCALE_SERVE=0
            BEHIND_TLS_PROXY=0
            ALLOW_PLAINTEXT_HTTP=0
            [ "$LISTEN_EXPLICIT" -eq 0 ] && LISTEN="127.0.0.1:8080"

            case "$choice" in
                1)
                    while true; do
                        ask "Public IPv4 of this VPS" "$guessed_ip"
                        if is_valid_ipv4 "$REPLY_VAL"; then
                            PUBLIC_IP="$REPLY_VAL"
                            CADDY_MODE="sslip"
                            CADDY_DOMAIN="${PUBLIC_IP//./-}.sslip.io"
                            BEHIND_TLS_PROXY=1
                            ok "Derived HTTPS address: https://${CADDY_DOMAIN}"
                            break
                        fi
                        warn "Invalid IPv4 address '$REPLY_VAL'. Expected e.g. 203.0.113.10."
                    done
                    break ;;
                2)
                    while true; do
                        ask "Domain name pointing to this VPS (e.g. coreview.example.com)" "$CADDY_DOMAIN"
                        if is_valid_domain "$REPLY_VAL"; then
                            CADDY_MODE="domain"
                            CADDY_DOMAIN="$REPLY_VAL"
                            BEHIND_TLS_PROXY=1
                            ok "Configured HTTPS address: https://${CADDY_DOMAIN}"
                            break
                        fi
                        warn "Invalid domain '$REPLY_VAL'."
                    done
                    break ;;
                3)
                    if [ "$DRY_RUN" -eq 0 ] && ! command -v tailscale >/dev/null 2>&1; then
                        warn "Tailscale CLI was not found on PATH. Install Tailscale first or choose another option."
                        continue
                    fi
                    TAILSCALE_SERVE=1
                    BEHIND_TLS_PROXY=1
                    ok "Configured Tailscale Serve over HTTPS."
                    break ;;
                4)
                    BEHIND_TLS_PROXY=1
                    ok "Configured loopback server behind an existing TLS reverse proxy."
                    break ;;
                5)
                    ok "Configured local loopback only ($LISTEN)."
                    break ;;
                6)
                    warn "Direct public HTTP sends login credentials and session cookies unencrypted!"
                    warn "Agents and client apps also refuse non-loopback HTTP unless explicitly overridden."
                    if ask_yes_no "Continue with direct unencrypted public HTTP anyway?" "n"; then
                        [ "$LISTEN_EXPLICIT" -eq 0 ] && LISTEN="0.0.0.0:8080"
                        ALLOW_PLAINTEXT_HTTP=1
                        break
                    fi
                    ;;
                *)
                    warn "Invalid selection '$choice'. Enter a number from 1 to 6."
                    ;;
            esac
        done

        if ufw_is_active && { [ -n "$CADDY_MODE" ] || [ "$ALLOW_PLAINTEXT_HTTP" -eq 1 ]; }; then
            if ask_yes_no "Open required firewall ports in UFW?" "y"; then
                CONFIGURE_FIREWALL=1
            fi
        fi
    fi

    if [ -z "$ENROLL_SELF" ] && [ "$NO_START" -eq 0 ] && [ ! -f /var/lib/coreview-agent/device.json ]; then
        if ask_yes_no "Enroll and monitor this VPS automatically (device_class=server)?" "y"; then
            ENROLL_SELF="1"
        else
            ENROLL_SELF="0"
        fi
    fi

    step_header "Installation Plan"
    info "OS / Arch      : linux/$ARCH"
    info "Install dir    : $INSTALL_DIR"
    info "Data dir       : $DATA_DIR"
    info "Listen address : $LISTEN"
    if [ "$CADDY_MODE" = "sslip" ]; then
        info "HTTPS proxy    : Caddy + sslip.io (https://$CADDY_DOMAIN)"
    elif [ "$CADDY_MODE" = "domain" ]; then
        info "HTTPS proxy    : Caddy + Let's Encrypt (https://$CADDY_DOMAIN)"
    elif [ "$TAILSCALE_SERVE" -eq 1 ]; then
        info "HTTPS proxy    : Tailscale Serve (tailscale serve --bg)"
    elif [ "$BEHIND_TLS_PROXY" -eq 1 ]; then
        info "HTTPS proxy    : Existing reverse proxy (cookie secure + forwarded proto enabled)"
    elif [ "$ALLOW_PLAINTEXT_HTTP" -eq 1 ]; then
        info "Access mode    : Direct public HTTP (COREVIEW_ALLOW_PLAINTEXT_HTTP=1)"
    else
        info "Access mode    : Loopback only ($LISTEN)"
    fi
    info "Firewall (UFW) : $([ "$CONFIGURE_FIREWALL" -eq 1 ] && echo "allow required ports if active" || echo "unchanged")"
    info "Self-enroll    : $([ "${ENROLL_SELF:-0}" = "1" ] && echo "yes (device_class=server)" || echo "no")"

    if ! ask_yes_no "Proceed with installation?" "y"; then
        info "Installation cancelled."
        exit 0
    fi
}

if [ "$RUN_WIZARD" -eq 1 ]; then
    run_interactive_wizard
fi

# Resolve sslip domain & public IP in non-interactive mode if requested
if [ "$CADDY_MODE" = "sslip" ] && [ -z "$CADDY_DOMAIN" ]; then
    if [ -z "$PUBLIC_IP" ] && [ "$DRY_RUN" -eq 0 ]; then
        PUBLIC_IP="$(detect_public_ipv4 || true)"
    fi
    if [ -n "$PUBLIC_IP" ]; then
        CADDY_DOMAIN="${PUBLIC_IP//./-}.sslip.io"
    elif [ "$DRY_RUN" -eq 0 ]; then
        fail "could not auto-detect public IPv4; pass --public-ip <IPv4> explicitly"
    else
        CADDY_DOMAIN="<detected-public-ip>.sslip.io"
    fi
fi

# Post-wizard / post-flag invariant checks
if [ -n "$CADDY_MODE" ] || [ "$TAILSCALE_SERVE" -eq 1 ]; then
    if ! is_loopback_listen "$LISTEN"; then
        die "Caddy HTTPS and --tailscale-serve require a loopback --listen address (127.0.0.1:PORT, [::1]:PORT, or localhost:PORT)"
    fi
fi

if [ "$TAILSCALE_SERVE" -eq 1 ] && [ "$DRY_RUN" -eq 0 ] && ! command -v tailscale >/dev/null 2>&1; then
    fail "tailscale CLI not found on PATH"
fi

if [ "$DRY_RUN" -eq 1 ]; then
    step_header "Dry run (no changes made)"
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
    echo "  Caddy mode     : ${CADDY_MODE:-none} (${CADDY_DOMAIN:-n/a})"
    echo "  Tailscale serve: $TAILSCALE_SERVE"
    echo "  Configure UFW  : $CONFIGURE_FIREWALL"
    echo "  Enroll VPS     : ${ENROLL_SELF:-0}"
    echo "  Start service  : $((1 - NO_START))"
    exit 0
fi

for cmd in systemctl install sed grep awk mv mkdir chmod chown date; do
    command -v "$cmd" >/dev/null 2>&1 || fail "required command not found: $cmd"
done

WORK="$(mktemp -d)"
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

    step_header "Downloading CoreView release"
    if [ -z "$VERSION" ]; then
        info "Resolving latest release from $REPO..."
        RELEASE_JSON="$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest")"
        VERSION="$(printf '%s\n' "$RELEASE_JSON" | grep -m1 '"tag_name"' | sed -E 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/')"
        if ! printf '%s' "$VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'; then
            fail "could not resolve a valid release tag from GitHub API (got '$VERSION'); pass --version explicitly"
        fi
    fi

    ARCHIVE="coreview-$VERSION-linux-$ARCH.tar.gz"
    BASE_URL="https://github.com/$REPO/releases/download/$VERSION"

    info "Downloading $ARCHIVE and SHA256SUMS ($VERSION)..."
    curl -fsSL -o "$WORK/$ARCHIVE" "$BASE_URL/$ARCHIVE"
    curl -fsSL -o "$WORK/SHA256SUMS" "$BASE_URL/SHA256SUMS"

    if [ -n "$GPG_KEY_FILE" ]; then
        command -v gpg >/dev/null 2>&1 || fail "gpg is required when --gpg-key is specified"
        curl -fsSL -o "$WORK/SHA256SUMS.asc" "$BASE_URL/SHA256SUMS.asc"
        GNUPGHOME="$WORK/gnupg"
        mkdir -p "$GNUPGHOME"
        chmod 700 "$GNUPGHOME"
        gpg --homedir "$GNUPGHOME" --batch --quiet --import "$GPG_KEY_FILE" || fail "failed to import GPG public key from $GPG_KEY_FILE"
        gpg --homedir "$GNUPGHOME" --batch --verify "$WORK/SHA256SUMS.asc" "$WORK/SHA256SUMS" || fail "GPG signature verification failed for SHA256SUMS"
        ok "Verified GPG signature for SHA256SUMS"
    fi

    SUM_LINE="$(grep -E "[[:space:]](\./)?$ARCHIVE\$" "$WORK/SHA256SUMS" || true)"
    [ -n "$SUM_LINE" ] || fail "archive '$ARCHIVE' not listed in SHA256SUMS"
    (cd "$WORK" && printf '%s\n' "$SUM_LINE" | sha256sum -c -) || fail "SHA-256 verification failed for $ARCHIVE"
    ok "Verified SHA-256 checksum for $ARCHIVE"

    tar --no-same-owner --no-same-permissions -xzf "$WORK/$ARCHIVE" -C "$WORK"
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
    local dir tmp
    dir="$(dirname "$file")"
    (
        umask 077
        tmp="$(mktemp "$dir/.server.env.XXXXXX")"
        if grep -Eq "^#?[[:space:]]*${key}=" "$file"; then
            sed -E "s|^#?[[:space:]]*${key}=.*|${key}=${val}|" "$file" > "$tmp"
        else
            cat "$file" > "$tmp"
            printf '%s=%s\n' "$key" "$val" >> "$tmp"
        fi
        chown root:root "$tmp"
        chmod 0600 "$tmp"
        mv "$tmp" "$file"
    )
}

unset_env_flag() {
    local file="$1"
    local key="$2"
    local dir tmp
    dir="$(dirname "$file")"
    (
        umask 077
        tmp="$(mktemp "$dir/.server.env.XXXXXX")"
        grep -Ev "^[[:space:]]*${key}=" "$file" > "$tmp" || true
        chown root:root "$tmp"
        chmod 0600 "$tmp"
        mv "$tmp" "$file"
    )
}

read_admin_token_from_env() {
    local file="$1"
    local raw=""
    raw="$(grep -E '^[[:space:]]*COREVIEW_ADMIN_TOKEN=' "$file" | tail -n1 | cut -d= -f2- || true)"
    raw="${raw//$'\r'/}"
    # Strip matching surrounding single or double quotes if present
    case "$raw" in
        \"*\") raw="${raw#\"}"; raw="${raw%\"}" ;;
        \'*\') raw="${raw#\'}"; raw="${raw%\'}" ;;
    esac
    [ -n "$raw" ] || fail "COREVIEW_ADMIN_TOKEN is missing in $file"
    printf '%s' "$raw"
}

install_caddy_if_needed() {
    if command -v caddy >/dev/null 2>&1; then
        ok "Caddy is already installed"
        return 0
    fi
    step_header "Installing Caddy reverse proxy"
    if command -v apt-get >/dev/null 2>&1; then
        DEBIAN_FRONTEND=noninteractive apt-get update
        DEBIAN_FRONTEND=noninteractive apt-get install -y caddy
    elif command -v dnf >/dev/null 2>&1; then
        dnf install -y caddy
    elif command -v pacman >/dev/null 2>&1; then
        pacman -Sy --noconfirm caddy
    else
        fail "Caddy is not installed and no supported package manager (apt-get/dnf/pacman) was found; install Caddy manually and re-run"
    fi
    ok "Installed Caddy"
}

setup_caddy() {
    install_caddy_if_needed
    step_header "Configuring Caddy HTTPS (${CADDY_DOMAIN})"
    mkdir -p /etc/caddy
    local caddyfile="/etc/caddy/Caddyfile"
    local block_file="$WORK/caddy-coreview.block"
    cat > "$block_file" <<EOF
# BEGIN CoreView
${CADDY_DOMAIN} {
    reverse_proxy ${LISTEN}
}
# END CoreView
EOF

    if [ -f "$caddyfile" ]; then
        local cf_mode cf_owner
        cf_mode="$(stat -c '%a' "$caddyfile")"
        cf_owner="$(stat -c '%u:%g' "$caddyfile")"
        if grep -q '^# BEGIN CoreView$' "$caddyfile" && grep -q '^# END CoreView$' "$caddyfile"; then
            local tmp_cf="$WORK/Caddyfile.new"
            awk -v blockfile="$block_file" '
                /^# BEGIN CoreView$/ {
                    while ((getline line < blockfile) > 0) print line
                    close(blockfile)
                    skip = 1
                    next
                }
                /^# END CoreView$/ {
                    skip = 0
                    next
                }
                !skip { print }
            ' "$caddyfile" > "$tmp_cf"
            install -m "$cf_mode" "$tmp_cf" "$caddyfile"
            chown "$cf_owner" "$caddyfile"
        elif grep -q '/usr/share/caddy' "$caddyfile" && ! grep -q '^[^#[:space:]].*{' "$caddyfile" 2>/dev/null; then
            # Replace untouched default distro welcome stub cleanly after backing up
            cp -p "$caddyfile" "/etc/caddy/Caddyfile.pre-coreview-$(date -u +%Y%m%dT%H%M%SZ).bak"
            install -m "$cf_mode" "$block_file" "$caddyfile"
            chown "$cf_owner" "$caddyfile"
        else
            cp -p "$caddyfile" "/etc/caddy/Caddyfile.pre-coreview-$(date -u +%Y%m%dT%H%M%SZ).bak"
            {
                cat "$caddyfile"
                printf '\n'
                cat "$block_file"
            } > "$WORK/Caddyfile.appended"
            install -m "$cf_mode" "$WORK/Caddyfile.appended" "$caddyfile"
            chown "$cf_owner" "$caddyfile"
        fi
    else
        install -m 0644 -o root -g root "$block_file" "$caddyfile"
    fi

    caddy validate --config "$caddyfile" >/dev/null
    systemctl enable --now caddy.service
    systemctl reload caddy.service || systemctl restart caddy.service
    ok "Caddy configured and reloaded for https://${CADDY_DOMAIN}"
}

configure_ufw() {
    if ! ufw_is_active; then
        info "UFW is inactive or not installed; leaving firewall unchanged"
        return 0
    fi
    step_header "Updating UFW firewall rules"
    if [ -n "$CADDY_MODE" ]; then
        ufw allow 80/tcp >/dev/null
        ufw allow 443/tcp >/dev/null
        ok "Allowed 80/tcp and 443/tcp in UFW"
    elif [ "$ALLOW_PLAINTEXT_HTTP" -eq 1 ]; then
        local port="${LISTEN##*:}"
        if printf '%s' "$port" | grep -Eq '^[0-9]+$'; then
            ufw allow "${port}/tcp" >/dev/null
            ok "Allowed ${port}/tcp in UFW"
        else
            warn "Could not determine numeric TCP port from '$LISTEN'; skipping UFW rule"
        fi
    fi
}

enroll_self_vps() {
    local agent_data="/var/lib/coreview-agent"
    if [ -f "$agent_data/device.json" ]; then
        info "VPS agent is already enrolled at $agent_data"
        if systemctl list-unit-files coreview-agent.service >/dev/null 2>&1; then
            systemctl enable --now coreview-agent.service >/dev/null 2>&1 || true
        fi
        return 0
    fi

    command -v curl >/dev/null 2>&1 || fail "curl is required for --enroll-self"
    step_header "Enrolling this VPS agent (device_class=server)"

    local port="${LISTEN##*:}"
    local local_url="http://127.0.0.1:${port}"
    case "$LISTEN" in
        localhost:*|\[::1\]:*) local_url="http://${LISTEN}" ;;
    esac

    local ready=0
    for _ in $(seq 1 20); do
        if curl -fsS "${local_url}/api/v1/auth/status" >/dev/null 2>&1; then
            ready=1
            break
        fi
        sleep 0.5
    done
    [ "$ready" -eq 1 ] || fail "CoreView server did not respond at ${local_url} in time for self-enrollment"

    local token=""
    token="$(read_admin_token_from_env "$ENV_FILE")"
    local curl_cfg="$WORK/curl-auth.cfg"
    (
        umask 077
        printf 'header = "Authorization: Bearer %s"\n' "$token" > "$curl_cfg"
    )
    unset token

    local enroll_resp=""
    enroll_resp="$(curl -fsS -K "$curl_cfg" -X POST "${local_url}/api/v1/admin/enrollments")"
    local code=""
    code="$(printf '%s\n' "$enroll_resp" | sed -nE 's/.*"code"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/p')"
    [ -n "$code" ] || fail "failed to obtain enrollment code from ${local_url}/api/v1/admin/enrollments"

    local code_file="$WORK/enroll.code"
    (
        umask 077
        printf '%s' "$code" > "$code_file"
    )
    unset code

    local enroll_out=""
    enroll_out="$("$INSTALL_DIR/coreview-agent" enroll -server "$local_url" -code-file "$code_file" -data-dir "$agent_data")"
    rm -f "$code_file"

    local device_id=""
    device_id="$(printf '%s\n' "$enroll_out" | sed -nE 's/.*device_id=([^[:space:]]+).*/\1/p')"
    [ -n "$device_id" ] || fail "failed to parse device_id from agent enroll output"

    "$INSTALL_DIR/coreview-agent" service install -data-dir "$agent_data" >/dev/null
    curl -fsS -K "$curl_cfg" -X PUT \
        -H "Content-Type: application/json" \
        -d '{"device_class":"server"}' \
        "${local_url}/api/v1/admin/devices/${device_id}/class" >/dev/null
    rm -f "$curl_cfg"

    ok "Enrolled VPS agent ($device_id), installed coreview-agent.service, and set device_class=server"
}

step_header "Installing CoreView server & agent"

NOLOGIN="/bin/false"
for candidate in /usr/sbin/nologin /sbin/nologin; do
    if [ -x "$candidate" ]; then
        NOLOGIN="$candidate"
        break
    fi
done

if ! id coreview >/dev/null 2>&1; then
    info "Creating system user 'coreview'..."
    useradd --system --home-dir "$DATA_DIR" --no-create-home --shell "$NOLOGIN" coreview
fi

install -m 0750 -o coreview -g coreview -d "$DATA_DIR"
install -m 0755 -o root -g root -d "$INSTALL_DIR"
install -m 0755 -o root -g root -d /etc/coreview

ENV_FILE="/etc/coreview/server.env"
ENV_ACTION="preserved"
if [ ! -f "$ENV_FILE" ]; then
    ENV_ACTION="created"
    info "Creating $ENV_FILE with generated COREVIEW_ADMIN_TOKEN..."
    TOKEN="$(generate_admin_token)"
    (
        umask 077
        tmp_env="$(mktemp /etc/coreview/.server.env.XXXXXX)"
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
    info "Preserving existing $ENV_FILE..."
    chown root:root "$ENV_FILE"
    chmod 0600 "$ENV_FILE"
    if [ "$MODE_FLAG_SET" -eq 1 ]; then
        if [ "$BEHIND_TLS_PROXY" -eq 1 ]; then
            upsert_env_flag "$ENV_FILE" "COREVIEW_COOKIE_SECURE" "1"
            upsert_env_flag "$ENV_FILE" "COREVIEW_TRUST_FORWARDED_PROTO" "1"
        else
            unset_env_flag "$ENV_FILE" "COREVIEW_COOKIE_SECURE"
            unset_env_flag "$ENV_FILE" "COREVIEW_TRUST_FORWARDED_PROTO"
        fi
        if [ "$ALLOW_PLAINTEXT_HTTP" -eq 1 ]; then
            upsert_env_flag "$ENV_FILE" "COREVIEW_ALLOW_PLAINTEXT_HTTP" "1"
        else
            unset_env_flag "$ENV_FILE" "COREVIEW_ALLOW_PLAINTEXT_HTTP"
        fi
    fi
fi

SERVER_WAS_ACTIVE=0
if systemctl is-active --quiet coreview.service 2>/dev/null; then
    SERVER_WAS_ACTIVE=1
    info "Stopping coreview.service for upgrade..."
    systemctl stop coreview.service
fi

if [ -f "$DATA_DIR/coreview.db" ] && [ -x "$INSTALL_DIR/coreview" ]; then
    BACKUP_DIR="$DATA_DIR/backups"
    BACKUP_FILE="$BACKUP_DIR/coreview-pre-upgrade-$(date -u +%Y%m%dT%H%M%SZ).db"
    install -m 0750 -o coreview -g coreview -d "$BACKUP_DIR"
    info "Backing up existing database to $BACKUP_FILE..."
    "$INSTALL_DIR/coreview" backup -data-dir "$DATA_DIR" -out "$BACKUP_FILE"
    chown coreview:coreview "$BACKUP_FILE"
    chmod 0600 "$BACKUP_FILE"
fi

AGENT_WAS_ACTIVE=0
if systemctl is-active --quiet coreview-agent.service 2>/dev/null; then
    AGENT_WAS_ACTIVE=1
    info "Stopping coreview-agent.service briefly before binary replacement..."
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
    ok "Enabled coreview.service (not started due to --no-start)"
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
        err "coreview.service failed to become active:"
        journalctl -u coreview.service -n 30 --no-pager >&2 || true
        exit 1
    fi
    ok "coreview.service is active"

    if [ -n "$CADDY_MODE" ]; then
        setup_caddy
    elif [ "$TAILSCALE_SERVE" -eq 1 ]; then
        step_header "Configuring Tailscale Serve"
        tailscale serve --bg "http://${LISTEN}"
        ok "Tailscale Serve active for http://${LISTEN}"
    fi
fi

if [ "$CONFIGURE_FIREWALL" -eq 1 ]; then
    configure_ufw
fi

if [ "$ENROLL_SELF" = "1" ] && [ "$NO_START" -eq 0 ]; then
    enroll_self_vps
fi

INSTALLED_VER="$("$INSTALL_DIR/coreview" version 2>/dev/null || echo "unknown")"

ACCESS_INFO=""
if [ -n "$CADDY_DOMAIN" ]; then
    ACCESS_INFO="https://${CADDY_DOMAIN}"
elif [ "$TAILSCALE_SERVE" -eq 1 ]; then
    TS_DNS="$(tailscale status --self --json 2>/dev/null | sed -nE 's/.*"DNSName"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/p' | head -n1 | sed 's/\.$//')"
    if [ -n "$TS_DNS" ]; then
        ACCESS_INFO="https://${TS_DNS}"
    else
        ACCESS_INFO="HTTPS via tailscale serve (run 'tailscale serve status' to check URL)"
    fi
elif [ "$BEHIND_TLS_PROXY" -eq 1 ]; then
    ACCESS_INFO="https://<your-reverse-proxy-domain> -> http://${LISTEN}"
elif [ "$ALLOW_PLAINTEXT_HTTP" -eq 1 ]; then
    local_ip="${PUBLIC_IP:-$(detect_public_ipv4 || echo "<vps-ip>")}"
    ACCESS_INFO="http://${local_ip}:${LISTEN##*:}"
else
    ACCESS_INFO="http://${LISTEN} (use SSH tunnel: ssh -L 8080:${LISTEN} <vps>)"
fi

AGENT_STATUS="not enrolled"
if systemctl is-active --quiet coreview-agent.service 2>/dev/null; then
    AGENT_STATUS="active (coreview-agent.service)"
elif [ -f /var/lib/coreview-agent/device.json ]; then
    AGENT_STATUS="enrolled"
fi

printf '\n'
printf '%b+----------------------------------------------------------+%b\n' "${C_GREEN}${C_BOLD}" "${C_RESET}"
printf '%b|             CoreView VPS Setup Complete                  |%b\n' "${C_GREEN}${C_BOLD}" "${C_RESET}"
printf '%b+----------------------------------------------------------+%b\n' "${C_GREEN}${C_BOLD}" "${C_RESET}"
printf '  Version     : %s\n' "$INSTALLED_VER"
printf '  Access URL  : %b%s%b\n' "${C_BOLD}" "$ACCESS_INFO" "${C_RESET}"
printf '  Server bin  : %s/coreview\n' "$INSTALL_DIR"
printf '  Agent bin   : %s/coreview-agent\n' "$INSTALL_DIR"
printf '  Data dir    : %s\n' "$DATA_DIR"
printf '  Env file    : %s (%s; token omitted)\n' "$ENV_FILE" "$ENV_ACTION"
printf '  Server unit : coreview.service (%s)\n' "$([ "$NO_START" -eq 1 ] && echo "enabled, not started" || echo "active")"
printf '  Agent unit  : %s\n' "$AGENT_STATUS"

if [ -n "$CADDY_MODE" ]; then
    printf '\n'
    info "Ensure TCP ports 80 and 443 are open in your VPS provider firewall / security group."
fi

if [ "$SERVER_WAS_ACTIVE" -eq 0 ]; then
    printf '\n'
    info "Open $ACCESS_INFO in your browser to create the first-run administrator account."
    info "First-run setup requires COREVIEW_ADMIN_TOKEN from $ENV_FILE (e.g. 'sudo grep ^COREVIEW_ADMIN_TOKEN= $ENV_FILE')."
    if [ "$AGENT_STATUS" = "not enrolled" ]; then
        info "To monitor this VPS too, generate a pairing code in Settings -> Devices and run:"
        printf '    COREVIEW_ENROLL_CODE='\''<code>'\'' sudo -E %s/coreview-agent enroll -server https://<your-url> -data-dir /var/lib/coreview-agent\n' "$INSTALL_DIR"
        printf '    sudo %s/coreview-agent service install -data-dir /var/lib/coreview-agent\n' "$INSTALL_DIR"
    fi
fi
