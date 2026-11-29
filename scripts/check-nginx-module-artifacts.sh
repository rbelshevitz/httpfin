#!/usr/bin/env sh

set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
ARTIFACT_DIR=${1:-"$ROOT/dist/nginx-modules"}

found=0
for sums in "$ARTIFACT_DIR"/nginx-*/linux-*/SHA256SUMS; do
    [ -f "$sums" ] || continue
    found=1
    dir=$(dirname "$sums")
    (cd "$dir" && sha256sum -c SHA256SUMS)
done

if [ "$found" -eq 0 ]; then
    echo "no module artifacts found under $ARTIFACT_DIR" >&2
    exit 1
fi
