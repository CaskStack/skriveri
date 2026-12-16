---
title: Evaluate Skriveri 1.0.0-rc.2
description: Upgrade an RC.1 installation and verify the four integrity and recovery fixes.
type: how-to
audience: developer
since: "1.0.0-rc.2"
---

# Evaluate Skriveri 1.0.0-rc.2

Use an isolated site for evaluation. The [GitHub prerelease](https://github.com/CaskStack/skriveri/releases/tag/v1.0.0-rc.2) records the commit and test runs. The feature freeze continues. See the [compatibility matrix](compatibility.md) for supported versions and the [RC.1 guide](rc1.md) for earlier upgrades.

## Upgrade from RC.1

1. Pause writes, scheduled jobs and workers. Back up the [complete site](operations.md#back-up-the-site), including private drafts, uploads, the current stylesheet and the previous theme. Rehearse a restore on a separate copy.
2. From the application module, select the candidate using Go 1.27.5 or a later patched 1.27 release. Verify the resolved module has no local replacement. The host remains on Laravel Go v0.2.0.

```sh
export GOWORK=off
go get github.com/caskstack/skriveri@v1.0.0-rc.2
go mod tidy
go mod verify
go list -m github.com/caskstack/skriveri go.laravel.com
go test -race ./...
go build -o site .
```

3. For database storage, run `./site migrate --force` on the staged copy before accepting submissions. The new `skriveri_form_locks` table holds one handle per limited form that receives a submission. It stores no responses. Existing submissions count toward the limit. Upgrade all writers together so older processes cannot bypass the check.
4. For an existing starter, separately review and port [the theme command](../starter/cmd/theme). Updating the Go module alone leaves copied starter code unchanged.
5. Run `./site skriveri:doctor --json` and resolve reported problems. Restart with the new binary and repeat the checks below. To roll back, stop all writers, restore the matching binary, files and database backup, and reconcile later edits before resuming.

## Verify the fixes

| Check | Expected result |
| --- | --- |
| Edit a referenced entry while another session renames a tag or moves an asset | The edit survives. A stale write reports a conflict. Inspect [partially rewritten records](content-integrity.md#review-interrupted-reference-changes) before retrying. |
| Send two simultaneous responses for one remaining place | Exactly one is stored and dispatched. The other returns `form_limit_reached`. See [form limits](forms.md). |
| Run `./site skriveri:publish-due --json` with a damaged fixture and a valid due draft | The valid draft publishes once. The command reports skipped IDs and the successful count. Follow [recovery instructions](working-copies.md) for the damaged draft. |
| Run `go test -race ./cmd/theme` from the starter and switch then restore a preset | A failed activation preserves the previous rollback file. See [interrupted activation recovery](../starter/cmd/theme/README.md). |

Third-party stores should review the [additive Go changes](../scripts/compat-go/README.md). Protected rewrites require version support. Custom submission repositories need atomic admission support when multiple processes handle the same form.

## Before stable

Restart pilot observation on this build because the fixes change persistence and publication. Record the exact module, commit and driver. Collect three first-time editor observations, a manual screen-reader walkthrough and two consenting site pilots, one per storage path. Repeat the affected journeys, including recovery and handoff. The [evidence checklist](rc1.md#record-the-decision) and [roadmap](plans/roadmap.md#run-the-release-candidate) describe the remaining sign-off. Keep pilot data private and share only redacted results.
