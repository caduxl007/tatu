#!/usr/bin/env bash
# Teste de ponta a ponta do instalador contra uma release LOCAL (file://),
# gerada pelo mesmo scripts/release.sh do CI. Nada sai da máquina; instala
# num prefixo temporário.
#   1. release íntegra   → instala e o binário roda
#   2. binário adulterado → recusa, nada instalado
#   3. checksum ausente   → recusa, nada instalado
set -euo pipefail
cd "$(dirname "$0")/.."
V="v0.0.0-test"
WORK="$(mktemp -d)"; trap 'rm -rf "$WORK"' EXIT
scripts/release.sh "$V" "$WORK/rel/$V" >/dev/null

run_install() { # $1 = prefixo
  TATU_VERSION="$V" TATU_BASE_URL="file://$WORK/rel" TATU_PREFIX="$1" \
    bash install.sh >"$WORK/out.txt" 2>&1
}
ok=0
step() { printf '%-40s' "$1"; }

step "1. release íntegra instala"
if run_install "$WORK/p1" && "$WORK/p1/tatu" version | grep -q "$V"; then echo ok
else echo FALHOU; cat "$WORK/out.txt"; ok=1; fi

step "2. binário adulterado é recusado"
cp -R "$WORK/rel" "$WORK/rel.bak"
ARCH=$([ "$(uname -m)" = arm64 ] && echo arm64 || echo amd64)
printf 'x' >> "$WORK/rel/$V/tatu-$V-darwin-$ARCH"
if run_install "$WORK/p2"; then echo "FALHOU (instalou)"; ok=1
elif [ -e "$WORK/p2/tatu" ]; then echo "FALHOU (deixou binário)"; ok=1
else echo ok; fi
rm -rf "$WORK/rel"; mv "$WORK/rel.bak" "$WORK/rel"

step "3. checksum ausente é recusado"
: > "$WORK/rel/$V/checksums.txt"
if run_install "$WORK/p3"; then echo "FALHOU (instalou)"; ok=1
elif [ -e "$WORK/p3/tatu" ]; then echo "FALHOU (deixou binário)"; ok=1
else echo ok; fi
step "4. origem http:// é recusada"
if TATU_VERSION="$V" TATU_BASE_URL="http://127.0.0.1:9/x" TATU_PREFIX="$WORK/p4" \
   bash install.sh >"$WORK/out.txt" 2>&1; then echo "FALHOU (instalou)"; ok=1
elif grep -q "https" "$WORK/out.txt"; then echo ok
else echo "FALHOU (motivo errado)"; cat "$WORK/out.txt"; ok=1; fi

step "5. versão malformada é recusada"
if TATU_VERSION='v1/../../x' TATU_BASE_URL="file://$WORK/rel" TATU_PREFIX="$WORK/p5" \
   bash install.sh >"$WORK/out.txt" 2>&1; then echo "FALHOU (aceitou)"; ok=1
elif grep -q "versão inválida" "$WORK/out.txt"; then echo ok
else echo "FALHOU (motivo errado)"; cat "$WORK/out.txt"; ok=1; fi

step "6. script truncado não executa nada"
# `curl | bash` com conexão caída entrega meio script: nenhum corte pode
# executar um passo sequer (todo o corpo fica dentro de main()).
size=$(wc -c < install.sh); bad=""
for cut in $(seq 300 250 $((size - 20))); do
  head -c "$cut" install.sh > "$WORK/trunc.sh"
  TATU_VERSION="$V" TATU_BASE_URL="file://$WORK/rel" TATU_PREFIX="$WORK/p6" \
    bash "$WORK/trunc.sh" >"$WORK/out.txt" 2>&1 || true
  if grep -q '→' "$WORK/out.txt" || [ -e "$WORK/p6" ]; then bad="$bad $cut"; fi
done
if [ -z "$bad" ]; then echo ok; else echo "FALHOU (executou em cortes:$bad)"; ok=1; fi

exit $ok
