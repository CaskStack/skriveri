#!/usr/bin/env bash
# Run from the module root. A local baseline directory is useful offline.
set -euo pipefail
export GOWORK=off LC_ALL=C
fixture="$PWD/scripts/compat-go"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
baseline=${1:-}
if [[ -z "$baseline" ]]; then
    baseline="$tmp/v0.12.0"
    mkdir "$baseline"
    git archive v0.12.0 | tar -xf - -C "$baseline"
fi
go build -o "$tmp/snapshot" "$fixture/snapshot.go"
check() {
    local label=$1 src=$2
    local host="$tmp/host-$label"
    echo "Checking $label"
    (cd "$src" && "$tmp/snapshot" "$tmp/$label.sha256" > "$tmp/$label.api")
    mkdir "$host"
    cp "$src/go.sum" "$host/"
    cp "$fixture/host_test.go.txt" "$host/host_test.go"
    (
        cd "$host"
        go mod init example.org/host
        go mod edit -require=github.com/caskstack/skriveri@v0.12.0 -replace="github.com/caskstack/skriveri=$src"
        go test -mod=mod -count=1 .
    )
}
check v0.12.0 "$(cd "$baseline" && pwd)"
check candidate "$PWD"
diff -U0 -L v0.12.0 -L candidate "$tmp/v0.12.0.api" "$tmp/candidate.api" > "$tmp/changes.diff" || [[ $? == 1 ]]
diff -u "$fixture/changes.diff" "$tmp/changes.diff"
for label in v0.12.0 candidate; do
    diff -u "$fixture/$label.sha256" "$tmp/$label.sha256"
done
