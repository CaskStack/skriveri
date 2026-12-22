#!/usr/bin/env bash
# Runs quick checks when Claude Code is about to finish, on work that is not
# on origin/main yet. Exit 2 sends Claude back with what failed; exit 0 lets
# it stop. CI still runs the full suite after a push.
#
# Run it by hand with: bash .claude/hooks/on-stop.sh </dev/null
set -u

cd "${CLAUDE_PROJECT_DIR:-$(dirname "$0")/../..}" || exit 1
git_dir=$(git rev-parse --absolute-git-dir) || exit 1

# After three failures in a row it lets Claude stop, so a check that can't
# pass here, such as one with no network, does not hold the session forever.
max_failures=3
input=""
[ -t 0 ] || input=$(cat)
session=$(printf '%s' "$input" | sed -n 's/.*"session_id"[[:space:]]*:[[:space:]]*"\([A-Za-z0-9_-]*\)".*/\1/p' | head -n 1)
state="$git_dir/skriveri-stop-${session:-manual}"

base=$(git merge-base HEAD origin/main 2>/dev/null || git rev-parse HEAD)
changed=$(git diff --name-only "$base"; git ls-files --others --exclude-standard)

touches() { printf '%s\n' "$changed" | grep -qE "$1"; }

failed=""
# check NAME COMMAND...: runs a check, and keeps the end of its output if it fails.
check() {
    name=$1
    shift
    if ! out=$("$@" 2>&1); then
        failed="$failed
== $name
$(printf '%s\n' "$out" | tail -n 40)
"
    fi
}

formatted() {
    files=$(gofmt -l .) || return 1
    [ -z "$files" ] || { printf 'Run gofmt -w on:\n%s\n' "$files"; return 1; }
}

panel() { (cd resources && "$@"); }

if touches '(\.go|(^|/)go\.(mod|sum))$'; then
    check "gofmt" formatted
    check "go vet ./..." go vet ./...
    check "Trusted HTML is reviewed" go test -run '^TestTrustedHTML' .
fi
if touches '^resources/'; then
    if [ -d resources/node_modules ]; then
        check "Panel type check" panel npm run --silent check
        check "Panel link tests" panel npx --no-install vitest run js/lib/markdown.test.tsx js/lib/visualMarkdown.test.ts
    else
        check "Panel tooling" sh -c 'echo "Run npm ci in resources/, so the panel checks can run."; exit 1'
    fi
fi

if [ -z "$failed" ]; then
    rm -f "$state"
    exit 0
fi

failures=$(($(cat "$state" 2>/dev/null || echo 0) + 1))
if [ "$failures" -ge "$max_failures" ]; then
    rm -f "$state"
    # The person sees this message; Claude does not get another turn.
    echo '{"systemMessage": "Skriveri: the quick checks still fail after three tries. Run bash .claude/hooks/on-stop.sh to see why before you push."}'
    exit 0
fi
echo "$failures" > "$state"
printf 'The quick checks failed. Fix the cause, not the check. If one cannot run here, say so in your reply.\n%s' "$failed" >&2
exit 2
