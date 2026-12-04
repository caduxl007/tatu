#!/usr/bin/env bash
# tatu installer — one line:
#   curl -fsSL https://raw.githubusercontent.com/caduxl007/tatu/main/install.sh | bash
#
# Security contract (same philosophy as the rest of the project):
#   - the binary checksum is MANDATORY; a mismatch aborts with a clear cause
#     and next action. It never installs "anyway", never falls back to a
#     weaker path (fail-closed).
#   - zero sudo: installs to ~/.local/bin by default (PREFIX to change).
#   - version pin: TATU_VERSION=v0.2.0 (default: latest release).
#   - mirroring/testing: TATU_BASE_URL replaces the download origin
#     (https://, or file:// for a local mirror — http:// is refused).
#   - the whole body lives in main(), called on the LAST line: a `curl | bash`
#     interrupted midway runs no step at all.
set -euo pipefail

say()  { printf '%s\n' "$*"; }
fail() { printf 'error: %s\n' "$*" >&2; exit 1; }

main() {
  REPO="caduxl007/tatu"
  VERSION="${TATU_VERSION:-}"
  BASE_URL="${TATU_BASE_URL:-https://github.com/${REPO}/releases/download}"
  PREFIX="${TATU_PREFIX:-$HOME/.local/bin}"


  # --- platform ---------------------------------------------------------------
  OS="$(uname -s)"
  ARCH="$(uname -m)"
  [ "$OS" = "Darwin" ] || fail "tatu is for macOS (detected: $OS). Linux/Windows binaries are not published yet."
  case "$ARCH" in
    arm64) ARCH="arm64" ;;
    amd64|x86_64) ARCH="amd64" ;;
    *) fail "unsupported architecture: $ARCH" ;;
  esac

  command -v curl >/dev/null 2>&1 || fail "curl is required (not found in PATH)"
  command -v shasum >/dev/null 2>&1 || fail "shasum is required (not found in PATH)"

  # --- transport: HTTPS only (TLS 1.2+, including on redirect) ----------------
  case "$BASE_URL" in
    https://*) DL_PROTO="=https" ;;
    file://*)  DL_PROTO="=file" ;;   # explicit local mirror (tests)
    *) fail "TATU_BASE_URL must be https:// (or a local file://): $BASE_URL" ;;
  esac
  fetch() { curl -fsSL --proto "$DL_PROTO" --proto-redir "$DL_PROTO" --tlsv1.2 "$@"; }

  # --- version ----------------------------------------------------------------
  if [ -z "$VERSION" ]; then
    say "→ resolving latest release…"
    VERSION="$(curl -fsSL --proto '=https' --proto-redir '=https' --tlsv1.2 \
      "https://api.github.com/repos/${REPO}/releases/latest" \
      | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -1)"
    [ -n "$VERSION" ] || fail "could not resolve the latest release. Pin it with TATU_VERSION=vX.Y.Z"
  fi
  # becomes a URL and a file name: only the release tag format
  [[ "$VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] \
    || fail "invalid version: \"$VERSION\" (expected vX.Y.Z)"
  say "→ version ${VERSION}"

  ASSET="tatu-${VERSION}-darwin-${ARCH}"
  URL_DIR="${BASE_URL}/${VERSION}"

  TMP="$(mktemp -d)"
  trap 'rm -rf "$TMP"' EXIT

  # --- download + fail-closed verification ------------------------------------
  say "→ downloading ${ASSET}…"
  fetch -o "$TMP/$ASSET" "$URL_DIR/$ASSET" \
    || fail "download failed: $URL_DIR/$ASSET"
  fetch -o "$TMP/checksums.txt" "$URL_DIR/checksums.txt" \
    || fail "download failed: $URL_DIR/checksums.txt (a release without checksums is invalid)"

  WANT="$(awk -v f="$ASSET" '$2 == f || $2 == "*"f {print $1}' "$TMP/checksums.txt" | head -1)"
  [ -n "$WANT" ] || fail "checksums.txt has no entry for ${ASSET} — aborting (fail-closed). Report it at github.com/${REPO}/issues"
  GOT="$(shasum -a 256 "$TMP/$ASSET" | awk '{print $1}')"

  if [ "$GOT" != "$WANT" ]; then
    fail "checksum does NOT match for ${ASSET}:
    expected (release): ${WANT}
    downloaded:         ${GOT}
  Aborting — the binary may be corrupted or tampered with. Nothing was installed."
  fi
  say "→ checksum ok (${GOT:0:16}…)"

  # --- installation (no sudo) ---------------------------------------------------
  BIN="$PREFIX/tatu"
  mkdir -p "$PREFIX"
  if [ -w "$PREFIX" ]; then
    install -m 0755 "$TMP/$ASSET" "$BIN"
  else
    fail "$PREFIX is not writable without sudo. Use: TATU_PREFIX=\$HOME/.local/bin bash install.sh"
  fi

  case ":$PATH:" in
    *":$PREFIX:"*) ;;
    *) say "⚠  $PREFIX is not in PATH. Add it to your profile:"
       say "      export PATH=\"$PREFIX:\$PATH\"" ;;
  esac

  # --- confirmation -------------------------------------------------------------
  say "→ installed: $BIN"
  "$BIN" version
}

main "$@"
