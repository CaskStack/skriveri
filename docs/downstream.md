---
title: Downstream compatibility checks
description: Results and repeat instructions for the starter, commercial extension and reference website.
type: reference
audience: developer
since: "0.19.0"
---

# Downstream compatibility checks

On 15 December 2026, the starter, Pro and the reference website passed `go vet ./...` and `go test -race -count=1 ./...` in isolated developer copies. Tests used Go 1.27.5 on macOS arm64 and Laravel Go v0.2.0. Counts are passing top-level tests per source, excluding skipped helpers and subtests.

| Consumer | Published v0.18.0 | Local v0.19.0 candidate | Behaviors exercised |
| --- | ---: | ---: | --- |
| Starter | 40 | 40 | Production sign-in gate, guest redirect, hidden drafts and scheduled entries, kit integrity |
| Pro and its example application | 102 | 102 | Allowed and denied edits, host and path-prefix isolation, site-specific preview permissions, cache separation and invalidation, MCP restrictions over HTTP and stdio |
| Reference website | 49 | 49 | Editor preview leaves public docs unchanged, production sign-in, throttling, search, navigation and release guides |

These local measurements preceded the final networking dependency updates. Repeat them with the release candidate before declaring 1.x support.

The published run used the cached module with the same checksum as the [starter](../starter/go.sum). The candidate run selected the development checkout instead. The Pro checks covered flat files and SQLite locally. Server database checks belong to private CI. No production deployment or live account was used.

## Upgrade findings

Both downstream projects started on v0.11.0. Five Pro tests sent previously valid unversioned edits. Both newer cores rejected those requests. The results above use updated test clients that read the current version in the intended site before an authorized save. No permission checks were removed. See [protected edits](content-integrity.md) before updating older clients. The website needed only a dependency change in the test copy.

## Repeat before release

1. Use disposable copies and no production settings. Run the commercial extension and website in a trusted private job. Keep sources, credentials and raw test logs out of public fork jobs.
2. For the published run, use `GOWORK=off` and the published module pin with no local replacement. Test the example application in its own module too.
3. For the candidate run, in each clean consumer directory run `go work init . /absolute/path/to/skriveri` and set `GOWORK` to the resulting absolute workspace file. Include the local extension module for its example application. Editing the starter's own module file would intentionally fail kit integrity checks.
4. Record `go version`, `go list -m github.com/caskstack/skriveri go.laravel.com` and the candidate commit. Repeat vet and the race suite. Recheck both successful operations and denied requests, including a preview followed by a signed-out public request.
