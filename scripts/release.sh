#!/usr/bin/env bash
# Build release archives for the CoreView server and agent.
#
# Usage:
#   scripts/release.sh <version> [--sign KEYID] [--out DIR]
#
# <version> is a tag such as v0.1.0. Artifacts land in
# dist/<version>/ as one tar.gz per platform (linux/amd64,
# linux/arm64, windows/amd64) containing both binaries, LICENSE,
# and (on Linux) the systemd unit + env example, plus a
# SHA256SUMS file. With --sign KEYID, SHA256SUMS is additionally
# detached-signed with GPG (armored) as SHA256SUMS.asc.
set -euo pipefail
umask 022

VERSION=""
SIGN_KEY=""
OUT=""

while [ $# -gt 0 ]; do
    case "$1" in
        --sign)
            [ $# -ge 2 ] || { echo "release.sh: --sign needs a key ID" >&2; exit 2; }
            SIGN_KEY="$2"; shift 2 ;;
        --out)
            [ $# -ge 2 ] || { echo "release.sh: --out needs a directory" >&2; exit 2; }
            OUT="$2"; shift 2 ;;
        -*)
            echo "release.sh: unknown option $1" >&2; exit 2 ;;
        *)
            [ -z "$VERSION" ] || { echo "release.sh: multiple versions given" >&2; exit 2; }
            VERSION="$1"; shift ;;
    esac
done

if ! printf '%s' "$VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'; then
    echo "release.sh: version must look like v0.1.0 (got '${VERSION}')" >&2
    exit 2
fi
[ -n "$OUT" ] || OUT="dist/$VERSION"

for cmd in go tar sha256sum; do
    command -v "$cmd" >/dev/null 2>&1 || { echo "release.sh: required command not found: $cmd" >&2; exit 2; }
done
if [ -n "$SIGN_KEY" ]; then
    command -v gpg >/dev/null 2>&1 || { echo "release.sh: required command not found: gpg" >&2; exit 2; }
fi

if ! git diff --quiet 2>/dev/null || ! git diff --cached --quiet 2>/dev/null; then
    echo "release.sh: warning: working tree has uncommitted changes" >&2
fi

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
mkdir -p "$OUT"
OUT_ABS="$(cd "$OUT" && pwd)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

LDFLAGS="-s -w -X main.version=$VERSION"

for target in linux/amd64 linux/arm64 windows/amd64; do
    os="${target%%/*}"
    arch="${target##*/}"
    ext=""
    [ "$os" = "windows" ] && ext=".exe"

    stage="$WORK/coreview-$VERSION-$os-$arch"
    mkdir -p "$stage"

    echo "building coreview-$VERSION-$os-$arch"
    CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags "$LDFLAGS" \
        -o "$stage/coreview$ext" ./cmd/coreview
    CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags "$LDFLAGS" \
        -o "$stage/coreview-agent$ext" ./cmd/coreview-agent
    cp LICENSE "$stage/LICENSE"
    if [ "$os" = "linux" ]; then
        cp packaging/systemd/coreview.service "$stage/coreview.service"
        cp packaging/systemd/server.env.example "$stage/server.env.example"
        install -m 0755 scripts/install-vps.sh "$stage/install-vps.sh"
    fi

    tar -czf "$OUT_ABS/coreview-$VERSION-$os-$arch.tar.gz" -C "$WORK" "coreview-$VERSION-$os-$arch"
done

install -m 0755 scripts/install-vps.sh "$OUT_ABS/install-vps.sh"

cd "$OUT_ABS"
: > SHA256SUMS
for f in $(LC_ALL=C printf '%s\n' "coreview-$VERSION-"*.tar.gz install-vps.sh | sort); do
    sha256sum "$f" >> SHA256SUMS
done

if [ -n "$SIGN_KEY" ]; then
    gpg --batch --yes --armor --detach-sign -u "$SIGN_KEY" -o SHA256SUMS.asc SHA256SUMS
    echo "signed SHA256SUMS.asc with key $SIGN_KEY"
fi

echo "artifacts in $OUT_ABS:"
ls -la
