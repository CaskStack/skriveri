#!/usr/bin/env bash
# From the repository root, run once for checkout and once for published.
# --offline skips live Chromium when loopback sockets aren't available.
set -euo pipefail
umask 077
repo=$PWD
mode=${1:?choose checkout or published}
[[ $mode == checkout || $mode == published ]]
[[ -z ${2:-} || $2 == --offline ]]
tmp=$(mktemp -d)
trap 'if [[ -n ${pid:-} ]]; then kill "$pid" 2>/dev/null || true; fi; rm -rf "$tmp"' EXIT

# Never let an inherited application setting point at an existing database.
for key in ${!SKRIVERI_@} ${!APP_@} ${!DB_@} ${!DATABASE_@} ${!MAIL_@} ${!QUEUE_@} ${!SESSION_@} ${!CACHE_@} ${!FILESYSTEM_@} ${!SERVER_@}; do
    unset "$key"
done
for kit in nord fjord vingard; do
    export GOWORK=off KIT_RESTORED=no
    cd "$repo/starter"
    start=$SECONDS
    go run ./cmd/kit --kit "$kit" --dest "$tmp/$kit" --json > "$tmp/plan"
    cd "$tmp/$kit"
    if [[ $mode == checkout ]]; then
        go work init . "$repo"
        export GOWORK="$PWD/go.work"
    fi
    go list -m github.com/caskstack/skriveri
    cp .env.example .env
    go build -o site-app .
    ./site-app key:generate >/dev/null
    ./site-app migrate --force
    ./site-app user:create editor@example.test --password="$(openssl rand -hex 18)"
    ./site-app skriveri:doctor --json
    tar -cf "$tmp/backup.tar" content public/css/theme.css
    version=$(./site-app skriveri:entry pages about --json | jq -er .version)
    ./site-app skriveri:entry:patch pages about --if-version "$version" --json \
        --op '{"op":"set","path":"description","value":"Our new introduction"}' >/dev/null
    cat > content/collections/pages/hours.md <<'PAGE'
---
status: published
title: Opening hours
show_in_nav: true
nav_order: 5
blocks:
  - type: text
    body: Use the north entrance.
---

**Open Saturday** from 10 am to 4 pm.
PAGE
    ./site-app skriveri:doctor --json
    cp "$repo/scripts/kits/render_test.go.txt" kit_test.go
    go test -count=1 -run '^TestInstalledKit$' .
    echo "$kit ($mode) automated install through first rendered publication, including builds and tests, took $((SECONDS-start)) seconds." | tee -a "${GITHUB_STEP_SUMMARY:-/dev/null}"
    if [[ ${2:-} != --offline ]]; then
        ./site-app serve >"$tmp/server.log" 2>&1 &
        pid=$!
        curl --retry 15 --retry-connrefused --retry-delay 1 -fsS http://127.0.0.1:8000/up >/dev/null
        kill -0 "$pid"
        node "$repo/scripts/kits/journey.cjs"
        kill "$pid"
        wait "$pid" || true
        unset pid
    fi
    cp public/css/theme.css "$tmp/original.css"
    go run ./cmd/theme activate classic
    if cmp -s "$tmp/original.css" public/css/theme.css; then
        echo "Switching $kit to classic did not change its theme" >&2
        exit 1
    fi
    go test -count=1 -run '^TestInstalledKit$' .
    mv content changed-content
    tar -xf "$tmp/backup.tar"
    cmp "$tmp/original.css" public/css/theme.css
    ./site-app skriveri:doctor --json
    KIT_RESTORED=yes go test -count=1 -run '^TestInstalledKit$' .
done
