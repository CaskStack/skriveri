#!/usr/bin/env bash
# Build the committed standalone starter and check the tutorial entry over HTTP.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
git archive HEAD | tar -xf - -C "$tmp"
# Use the same Markdown as the tutorial, omitting the visits-only phone field.
awk '/^```markdown$/ {entry=1; next} entry && /^```$/ {exit}
     entry && !/^phone:/ {print}' docs/getting-started.md > "$tmp/starter/content/collections/pages/visiting-hours.md"
cd "$tmp/starter"
unset GOWORK
go work init . ..
go build -o "$tmp/site" .
cp .env.example .env
# Ignore inherited application settings when initializing SQLite.
site() {
  env -i PATH="$PATH" HOME="$tmp" "$tmp/site" "$@"
}
site key:generate >/dev/null
site migrate --force
site user:create editor@example.test --password="$(openssl rand -hex 18)"
site skriveri:doctor --json
site skriveri:entry pages visiting-hours --json
site skriveri:make:collection visits --route '/visits/{slug}'
mkdir -p content/collections/visits resources/views/visits
example() {
  awk -v language="$1" '$0 == "```" language {entry=1; next} entry && /^```$/ {exit}
      entry {print}' "$OLDPWD/docs/getting-started.md"
}
example yaml >> content/blueprints/visits.yaml
example markdown > content/collections/visits/visiting-hours.md
example html > resources/views/visits/show.html
site skriveri:doctor --json
cat > tests/feature/tutorial_test.go <<'GO'
package feature_test

import (
    "app/tests"
    "testing"
)

func TestTutorialPage(t *testing.T) {
    client := tests.New(t)
    for _, path := range []string{"/visiting-hours", "/visits/visiting-hours"} {
        client.Get(path).AssertOK().
            AssertSee("<h1>Visiting hours</h1>").
            AssertSee("Open <strong>Saturday</strong> from 10 to 4.")
    }
    client.Get("/visits/visiting-hours").AssertSee("Call 555-0100")
}
GO
go test ./tests/feature -run '^TestTutorialPage$' -count=1
