#!/usr/bin/env bash
# Recreate the historical responses in an isolated tree.
set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
git archive v0.12.0 | tar -xf - -C "$tmp"
cp compatibility_wire_test.go "$tmp/"
mkdir -p "$tmp/scripts/compat-wire"
(cd "$tmp" && GOWORK=off SKRIVERI_TEST_RECORD_WIRE=1 go test -count=1 -run '^TestWireCompatibility$' .)
diff -u scripts/compat-wire/v0.12.0.json "$tmp/scripts/compat-wire/candidate.json"
