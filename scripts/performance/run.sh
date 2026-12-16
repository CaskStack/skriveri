#!/usr/bin/env bash
# Run from the repository root. A separate process per size isolates peak RSS.
set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
# Neutralize inherited app configuration before building the test fixture.
for key in ${!SKRIVERI_@} ${!APP_@} ${!DB_@} ${!DATABASE_@} ${!CACHE_@}; do
    unset "$key"
done
export GOWORK=off TZ=UTC GOMAXPROCS=2 SKRIVERI_TEST_DATABASE_URL=""
for version in base candidate; do
    ref=v0.12.0
    if [[ $version == candidate ]]; then ref=${1:-HEAD}; fi
    sha=$(git rev-parse --verify "$ref^{commit}")
    echo "$version $sha" >&2
    mkdir "$tmp/$version"
    git archive "$sha" | tar xf - -C "$tmp/$version"
    cp scripts/performance/suite.go.txt "$tmp/$version/scale_test.go"
    (cd "$tmp/$version" && go test -c -o suite .)
done
go version >&2
uname -sm >&2
sizes=(1000 10000)
args=(-test.run '^TestScale$')
if [[ ${PROFILE_WRITES:-0} == 1 ]]; then
    export SKRIVERI_PROFILE_WRITES=1
    if [[ ${PROFILE_BOTH:-0} != 1 ]]; then sizes=(10000); fi
    args=(-test.run '^TestScale$/(save|publish)' -test.cpuprofile=cpu.out)
fi
for run in 1 2 3; do
    order=(base candidate)
    if [[ $run == 2 ]]; then order=(candidate base); fi
    if [[ ${REVERSE:-0} == 1 ]]; then order=("${order[1]}" "${order[0]}"); fi
    for rows in "${sizes[@]}"; do
        for version in "${order[@]}"; do
            (cd "$tmp/$version" && ROWS=$rows ./suite "${args[@]}") >"$tmp/result" || {
                cat "$tmp/result" >&2
                exit 1
            }
            if [[ ${PROFILE_WRITES:-0} == 1 ]]; then
                (cd "$tmp/$version" && go tool pprof -top -cum -nodecount=30 suite cpu.out) >&2
            fi
            awk -v prefix="$version,$run," '/^(RESULT|RSS),/ {print prefix $0}' "$tmp/result"
        done
    done
done
