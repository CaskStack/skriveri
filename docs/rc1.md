---
title: Evaluate Skriveri 1.0.0-rc.1
description: Rehearse a release candidate upgrade and record the operational and human checks needed before stable.
type: how-to
audience: developer
since: "1.0.0-rc.1"
---

# Evaluate Skriveri 1.0.0-rc.1

Use the candidate on an isolated copy. The [GitHub release](https://github.com/CaskStack/skriveri/releases/tag/v1.0.0-rc.1) records the exact commit and verification runs. The feature freeze begins here. Report regressions with the resolved version and a minimal example. Follow the [private reporting policy](../SECURITY.md) for security issues.

## Rehearse an upgrade

1. Pause writes to the copy. Keep its original binary, module files, templates, configuration, content, private storage, uploads and database snapshot together. Verify a restore in a separate directory using the [recovery guide](operations.md).
2. From v0.12, first review [versioned writes and explicit feed fields](content-integrity.md) and the [client differences](../scripts/compat-wire/README.md). Test every older writer before allowing edits. From v0.19.0 there is no new core schema migration. Starter templates, services, routes and public files are application code and require a separate review.
3. Use a patched Go 1.27 release at least as recent as 1.27.5 and the pinned Laravel Go v0.2.0. Run these commands in your isolated application after publication.

```sh
export GOWORK=off
go get github.com/caskstack/skriveri@v1.0.0-rc.1
go mod tidy
go mod verify
go list -m github.com/caskstack/skriveri go.laravel.com
go test -race ./...
go run . migrate
go run . skriveri:doctor --json
```

Check that the module resolves to the RC tag without a replacement. Rebuild the host and restart workers. Review the [compatibility matrix](compatibility.md), [deployment safeguards](security.md) and [starter theme changes](../starter/README.md#change-the-design). Test a denied edit, draft preview, anonymous cache hit, publish and rollback. To revert, pause writes and restore the matched snapshot and binary. Reconcile intervening edits before resuming writes.

## Record the decision

The [Go comparison](../scripts/compat-go/README.md) checks eight packages and an external host. The [recovery workflow](../scripts/recovery.sh) pairs v0.12.0 and v0.13.0 with the candidate on flat files, SQLite, PostgreSQL 16, MySQL 8 and MariaDB 10.11, in UTC and America/Los_Angeles. Retain the workflow logs for the exact candidate, including the verified phases and versions. The [editor workflow](../.github/workflows/editor.yml) uses Playwright 1.56.1, Chromium, two accounts and an anonymous visitor on flat files and SQLite. Confirm the browser version in its log. Check the [performance comparison](performance.md) alongside the dedicated runner results. Do not infer production capacity from the in-memory fixture.

[RC development run](https://github.com/CaskStack/skriveri/actions/runs/49699422434) used Chromium 141.0.7390.37 on checkout `bb75c2d` and the published v0.19.0 module. Both storage paths passed the editor and appearance journeys. Guest and unauthorized accounts were denied. Preview did not affect visitors. Applying, resetting and restoring the design preserved the sampled draft, published page and upload with a warm page cache. The [template tests](../starter/tests/feature/templates_test.go) exercise developer overrides, escaping and fallback. The [performance record](performance.md#dedicated-runner-recheck) distinguishes isolated measurements from repeated regressions.

Before stable, the CaskStack maintainer owns the following open checks.

| Evidence | Impact and interim action | Exit condition |
| --- | --- | --- |
| Three independent first-time editor sessions | Onboarding friction is unknown. Use the [pilot sheet](editor-pilot.md) on disposable copies. | Record time, help requests, recovery and fixes with retests. |
| Screen reader and visual editing | Automated keyboard checks cannot establish spoken feedback. Keep Write available. | Check the full task at normal and 200% zoom, including theme rollback, Word and Google Docs paste and fallback. Record versions and WCAG 2.2 AA findings. |
| Two consenting site pilots | Production handoff and scheduled operation remain unobserved. Keep the RC in evaluation. | Use one flat-file and one database site, including an independent team. Record a full cycle, scheduled publication, conflict, rollback, backup restoration and handoff over the proposed 14 days. |
| Final review | A change may invalidate evidence. Keep the previous stable deployment and backup available. | Attach redacted results, downstream pins, known limits, fixes and maintainer sign-off. |

Record each site's build ID, module version, driver, date range, browser and assistive technology, task result, elapsed time, assistance, impact, owner, workaround and retest. Do not attach real submissions, credentials or personal data. Block stable promotion for data loss, disclosure, unauthorized writes, failed upgrades or restores, inaccessible critical tasks or frozen-contract breaks. Add a regression test and issue a new candidate for a blocker. Restart observation after changes to persistence, authorization or publication semantics.
