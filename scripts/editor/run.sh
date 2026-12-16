#!/usr/bin/env bash
set -euo pipefail
tmp=$(mktemp -d)
trap 'if [[ -n ${pid:-} ]]; then kill "$pid" 2>/dev/null || true; fi; rm -rf "$tmp"' EXIT
TRAINING_APPEARANCE_EDITOR=alice@example.test bash scripts/editor/training.sh "$tmp/site" "$1" "$2"
export EDITOR_PASSWORD=$(openssl rand -hex 20)
for name in alice bob; do
    (cd "$tmp/site" && ./site-app user:create "$name@example.test" --password="$EDITOR_PASSWORD")
done
(cd "$tmp/site" && exec ./site-app serve) >"$tmp/server.log" 2>&1 &
pid=$!
curl --retry 15 --retry-connrefused --retry-delay 1 -fsS http://127.0.0.1:8000/up >/dev/null
expected=$(sed -n 's/^> \*\*Skriveri \([0-9a-z.-]*\) is a .*/v\1/p' README.md)
[[ $expected =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$ ]]
if [[ $2 == published ]]; then
    expected=$(cd "$tmp/site" && GOWORK=off go list -m -f '{{.Version}}' github.com/caskstack/skriveri)
    [[ -n $expected ]]
fi
node scripts/editor/journey.cjs "$2" "$expected" "$1" | tee "$tmp/result"
grep -qx 'editor journeys passed: 1' "$tmp/result"
(cd "$tmp/site" && go build -o theme-tool ./cmd/theme)
node scripts/editor/themes.cjs "$tmp/site"
