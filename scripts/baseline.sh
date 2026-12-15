#!/bin/sh
# Run against an immutable commit using its own test helpers and dependencies.
set -eu
cd "$(git rev-parse --show-toplevel)"
ref=$(git rev-parse --verify "${1:-HEAD}^{commit}")
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
git archive --output="$tmp/source.tar" "$ref"
tar -xf "$tmp/source.tar" -C "$tmp"
cp scripts/baseline_test.go.txt "$tmp/baseline_test.go"
cd "$tmp"
export GOWORK=off TZ=UTC SKRIVERI_TEST_DATABASE_URL=""
echo "$ref"
go version
for pkg in . ./content ./mcp ./storage ./storage/database ./storage/flatfile ./storage/database/migrations ./storage/storagetest; do
    go doc -all "$pkg" > "$tmp/inventory"
    awk -v pkg="$pkg" '/^func / {functions++} /^type / {types++} END {print pkg, types+0, functions+0}' "$tmp/inventory"
    if [ -n "${INVENTORY_DIR:-}" ]; then
        case "$INVENTORY_DIR" in /*) ;; *) echo 'Use an absolute inventory directory' >&2; exit 1 ;; esac
        mkdir -p "$INVENTORY_DIR"
        name=$(echo "$pkg" | tr './' '__')
        cp "$tmp/inventory" "$INVENTORY_DIR/$name.txt"
    fi
done
go test -run '^TestBaseline$' -count=3 -parallel=1 -v .
