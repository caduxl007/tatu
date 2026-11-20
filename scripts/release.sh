#!/usr/bin/env bash
# Gera os binários de release + checksums.txt. Usado pelo CI (tag v*) e
# pelo teste do instalador (scripts/test-install.sh) — a mesma lógica nos
# dois lados, para o formato do checksum nunca divergir do que o
# install.sh lê.
#   uso: scripts/release.sh <versão> <dir-de-saída>
set -euo pipefail
VERSION="${1:?versão (ex.: v0.2.0)}"
OUT="${2:?diretório de saída}"
mkdir -p "$OUT"
# CGO_ENABLED=0 + -trimpath: os dois binários saem iguais em modo de build
# (o nativo não liga cgo e o cruzado não) e sem caminhos do runner.
for arch in arm64 amd64; do
  CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath -buildvcs=false \
    -ldflags "-s -w -X main.Version=$VERSION" \
    -o "$OUT/tatu-$VERSION-darwin-$arch" ./cmd/tatu
done
# Nomes SEM diretório: o install.sh procura "<hash>  tatu-vX-darwin-arch".
# (`shasum dist/*` gravava "dist/tatu-…" e nenhuma instalação passava.)
(cd "$OUT" && shasum -a 256 tatu-* > checksums.txt)
