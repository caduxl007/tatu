#!/usr/bin/env bash
# Builds the release binaries + checksums.txt. Used by CI (v* tag) and by
# the installer test (scripts/test-install.sh) — the same logic on both
# sides, so the checksum format never diverges from what install.sh reads.
#   usage: scripts/release.sh <version> <output-dir>
set -euo pipefail
VERSION="${1:?version (e.g. v0.2.0)}"
OUT="${2:?output directory}"
mkdir -p "$OUT"
# CGO_ENABLED=0 + -trimpath: both binaries come out with the same build mode
# (the native one would not link cgo and the cross-compiled one would not)
# and without runner paths.
for arch in arm64 amd64; do
  CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath -buildvcs=false \
    -ldflags "-s -w -X main.Version=$VERSION" \
    -o "$OUT/tatu-$VERSION-darwin-$arch" ./cmd/tatu
done
# Names WITHOUT a directory: install.sh looks for "<hash>  tatu-vX-darwin-arch".
# (`shasum dist/*` wrote "dist/tatu-…" and no install ever passed.)
(cd "$OUT" && shasum -a 256 tatu-* > checksums.txt)
