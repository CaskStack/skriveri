#!/usr/bin/env bash
# Build a private practice site from tracked starter files only.
set -euo pipefail
umask 077
cd "$(git rev-parse --show-toplevel)"
# A developer may have an unrelated application's database or disk in the
# shell. Never pass those settings to a migration or an import.
for key in ${!SKRIVERI_@} ${!APP_@} ${!DB_@} ${!DATABASE_@} ${!MAIL_@} ${!QUEUE_@} ${!SESSION_@} ${!CACHE_@} ${!FILESYSTEM_@} ${!SERVER_@}; do
    unset "$key"
done
dest=${1:?give a new absolute directory outside the checkout}
driver=${2:-flatfile}
mode=${3:-published}
[[ $dest = /* && $dest != "$PWD"/* ]]
[[ $driver == flatfile || $driver == database ]]
[[ $mode == published || $mode == checkout ]]
mkdir "$dest"
git archive HEAD:starter | tar -x -C "$dest"
cp -R docs/examples/seo-redirects/. "$dest/content/"
repo=$PWD
cd "$dest"
cp .env.example .env
cat >> .env <<ENV

SKRIVERI_STATIC_CACHE_SECONDS=120
SKRIVERI_APPEARANCE_EDITOR=${TRAINING_APPEARANCE_EDITOR:-}
SKRIVERI_DRIVER=$driver
SKRIVERI_REDIRECTS_ENABLED=true
ENV
printf '\nrevisions: true\n' >> content/collections/pages.yaml
mkdir content/navigation
cat > content/navigation/training.yaml <<'MENU'
title: Practice links
items:
  - {label: About, url: /about}
  - {label: Blog, url: /blog}
MENU
python3 - <<'PY'
from pathlib import Path
p = Path('content/blueprints/pages.yaml')
p.write_text('imports: [seo]\n' + p.read_text().replace('    display: Content\n',
    '    display: Content\n    config: {visual: true}\n', 1))
p = Path('site/site.go')
s = p.read_text().replace('func EntryHead(_ ', 'func EntryHead(r ')
a = s.index('h := head.Head{Title: e.Title}')
b = s.index('if e.Collection == "blog"', a)
p.write_text(s[:a]+'h := skriveri.SEOHead(r, e)\n\t'+s[b:])
p = Path('resources/views/layout.html')
s = p.read_text()
a = s.index('<ul>', s.index('aria-label="Main"'))
b = s.index('</ul>', a)
p.write_text(s[:a]+'''<ul>
                    {{range skriveriNavigation "training"}}<li><a href="{{.URL}}">{{.Label}}</a></li>{{end}}
                '''+s[b:])
PY
export GOWORK=off
if [[ $mode == checkout ]]; then
    go work init . "$repo"
    export GOWORK="$dest/go.work"
fi
go list -m github.com/caskstack/skriveri
go build -o site-app .
./site-app key:generate >/dev/null
./site-app migrate --force
if [[ $driver == database ]]; then
    ./site-app skriveri:import content --json
    ./site-app skriveri:search:reindex --json
fi
./site-app skriveri:doctor --json
