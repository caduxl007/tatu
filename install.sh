#!/usr/bin/env bash
# tatu installer — one line:
#   curl -fsSL https://raw.githubusercontent.com/caduxl007/tatu/main/install.sh | bash
#
# Contrato de segurança (mesma filosofia do resto do projeto):
#   - checksum do binário é OBRIGATÓRIO; mismatch aborta com causa clara
#     e próxima ação. Nunca instala "assim mesmo", nunca tenta caminho
#     mais fraco (fail-closed).
#   - zero sudo: instala em ~/.local/bin por padrão (PREFIX para mudar).
#   - pin de versão: TATU_VERSION=v0.2.0 (default: latest release).
#   - espelhamento/teste: TATU_BASE_URL substitui a origem dos downloads
#     (https://, ou file:// para espelho local — http:// é recusado).
#   - todo o corpo vive em main(), chamada na ÚLTIMA linha: um `curl | bash`
#     interrompido no meio não executa passo nenhum.
set -euo pipefail

say()  { printf '%s\n' "$*"; }
fail() { printf 'erro: %s\n' "$*" >&2; exit 1; }

main() {
  REPO="caduxl007/tatu"
  VERSION="${TATU_VERSION:-}"
  BASE_URL="${TATU_BASE_URL:-https://github.com/${REPO}/releases/download}"
  PREFIX="${TATU_PREFIX:-$HOME/.local/bin}"


  # --- plataforma ------------------------------------------------------------
  OS="$(uname -s)"
  ARCH="$(uname -m)"
  [ "$OS" = "Darwin" ] || fail "tatu é para macOS (detectado: $OS). Binários Linux/Windows ainda não são publicados."
  case "$ARCH" in
    arm64) ARCH="arm64" ;;
    amd64|x86_64) ARCH="amd64" ;;
    *) fail "arquitetura não suportada: $ARCH" ;;
  esac

  command -v curl >/dev/null 2>&1 || fail "curl é necessário (não encontrado no PATH)"
  command -v shasum >/dev/null 2>&1 || fail "shasum é necessário (não encontrado no PATH)"

  # --- transporte: só HTTPS (TLS 1.2+, inclusive em redirect) ----------------
  case "$BASE_URL" in
    https://*) DL_PROTO="=https" ;;
    file://*)  DL_PROTO="=file" ;;   # espelho local explícito (testes)
    *) fail "TATU_BASE_URL precisa ser https:// (ou file:// local): $BASE_URL" ;;
  esac
  fetch() { curl -fsSL --proto "$DL_PROTO" --proto-redir "$DL_PROTO" --tlsv1.2 "$@"; }

  # --- versão ----------------------------------------------------------------
  if [ -z "$VERSION" ]; then
    say "→ resolvendo latest release…"
    VERSION="$(curl -fsSL --proto '=https' --proto-redir '=https' --tlsv1.2 \
      "https://api.github.com/repos/${REPO}/releases/latest" \
      | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -1)"
    [ -n "$VERSION" ] || fail "não consegui resolver a latest release. Pinne com TATU_VERSION=vX.Y.Z"
  fi
  # vira URL e nome de arquivo: só o formato de tag de release
  [[ "$VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] \
    || fail "versão inválida: \"$VERSION\" (esperado vX.Y.Z)"
  say "→ versão ${VERSION}"

  ASSET="tatu-${VERSION}-darwin-${ARCH}"
  URL_DIR="${BASE_URL}/${VERSION}"

  TMP="$(mktemp -d)"
  trap 'rm -rf "$TMP"' EXIT

  # --- download + verificação fail-closed ------------------------------------
  say "→ baixando ${ASSET}…"
  fetch -o "$TMP/$ASSET" "$URL_DIR/$ASSET" \
    || fail "download falhou: $URL_DIR/$ASSET"
  fetch -o "$TMP/checksums.txt" "$URL_DIR/checksums.txt" \
    || fail "download falhou: $URL_DIR/checksums.txt (release sem checksums é inválido)"

  WANT="$(awk -v f="$ASSET" '$2 == f || $2 == "*"f {print $1}' "$TMP/checksums.txt" | head -1)"
  [ -n "$WANT" ] || fail "checksums.txt não contém entrada para ${ASSET} — abortando (fail-closed). Avise em github.com/${REPO}/issues"
  GOT="$(shasum -a 256 "$TMP/$ASSET" | awk '{print $1}')"

  if [ "$GOT" != "$WANT" ]; then
    fail "checksum NÃO confere para ${ASSET}:
    esperado (release): ${WANT}
    baixado:           ${GOT}
  Abortando — o binário pode estar corrompido ou adulterado. Nada foi instalado."
  fi
  say "→ checksum ok (${GOT:0:16}…)"

  # --- instalação (sem sudo) ---------------------------------------------------
  BIN="$PREFIX/tatu"
  mkdir -p "$PREFIX"
  if [ -w "$PREFIX" ]; then
    install -m 0755 "$TMP/$ASSET" "$BIN"
  else
    fail "$PREFIX não é gravável sem sudo. Use: TATU_PREFIX=\$HOME/.local/bin bash install.sh"
  fi

  case ":$PATH:" in
    *":$PREFIX:"*) ;;
    *) say "⚠  $PREFIX não está no PATH. Adicione ao seu perfil:"
       say "      export PATH=\"$PREFIX:\$PATH\"" ;;
  esac

  # --- confirmação -------------------------------------------------------------
  say "→ instalado: $BIN"
  "$BIN" version
}

main "$@"
