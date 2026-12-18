# Working copies and scheduled publishing

Skriveri v0.7.0 lets editors prepare a change to a published page while visitors keep seeing the current version. Each published entry has room for one shared working copy. Editors with access to that site and collection can collaborate on it. You can use working copies even when revision history is off.

## Try it

Use Git and Go 1.27.1 or newer. The workspace selects the package from the same tag as the starter.

```bash
git clone --depth 1 --branch v0.7.0 https://github.com/CaskStack/skriveri.git
cd skriveri/starter
go work init . ..
cp .env.example .env
go run . key:generate
go run . migrate
go run . user:create editor@example.test
go run . serve
```

1. Open [About](http://127.0.0.1:8000/about) in one tab. Sign in to the [control panel](http://127.0.0.1:8000/cp) in another and choose **Pages**, then **About**.
2. Select **Work on a copy**, change the title and choose **Save working copy**. Reload the public tab. The original title should still be there. **Save live** changes the page immediately.
3. Reopen the editor. The saved copy opens automatically. Choose a future **Publish at** time in the browser's local time zone and select **Save and schedule**. Run the scheduler as described below.
4. To cancel publication and keep the draft, choose **Clear time** and **Save working copy**. **Publish now** promotes the saved version immediately. **Discard working copy** removes the draft and its schedule. Discard the copy before deleting the entry.

A copy can change the slug and field values. Keep the entry date at or before now. The publication time controls when the update replaces the live version. A first publication using a future entry date still works through the site's ordinary date filter.

## Scheduling

Run the application's Laravel Go scheduler every minute. For local testing in a second terminal in the starter directory, use `go run . schedule:run` once the chosen time arrives. You can also process just the due copies with `go run . skriveri:publish-due --json`. A successful run reports the number published. No queue worker is required for this task.

The scheduler stores times in UTC and processes due copies on the next tick, including overdue work after downtime. Monitor scheduler errors. A conflicting slug, changed live entry or invalid blueprint leaves the copy in place. Other due entries can still publish. If the live version changed, keep a separate record of your draft, discard the outdated copy and reapply your changes to the new version. Renaming or deleting a term, and moving an asset, are the exception: they apply the same change to a copy that was current and keep it current. If another editor changed the draft, reload and review their changes before retrying.

If a working copy is unreadable, the scheduler skips it, reports the affected entry IDs and continues with readable copies. The database scans due rows. Flat files require reading each copy to learn its schedule, so even an unscheduled damaged file may appear in the report. If the scan itself fails, the scheduler stops.

Run `skriveri:doctor --json` to repeat the scan without publishing. Check storage access and compare the affected snapshots with a private backup before restoring them. On a run that skips unreadable copies, `skriveri:publish-due --json` exits with status 1 and reports the successful count in `error.published`. Successful updates stay published.

With access controls installed, viewing a copy requires view and edit access to its entry and site. Publishing, scheduling and changing or discarding an already scheduled copy also require publish access. The scheduler runs as the application and records the scheduling actor when available. It does not look up that person's current roles. Cancel outstanding schedules when withdrawing approval.

## Go API

Call these on the `*skriveri.CMS` with the request context. Each one checks the same permissions as the control panel.

- `cms.WorkingCopy(ctx, id)` returns the shared draft for an entry, or `nil` when there is none. It needs view and edit access to the entry and its site.
- `cms.WorkingCopyBase(live)` fingerprints the published entry. Pass it as the version when you create the first draft, so a draft made from a stale page is rejected.
- `cms.SaveWorkingCopy(ctx, entry, version, publishAt)` saves the draft. Pass the `Version` of the draft you read on each later edit. A zero `publishAt` leaves the draft unscheduled. Setting or changing a time needs publish access. The entry must be published and its date not in the future.
- `cms.PublishWorkingCopy(ctx, id, version)` promotes the draft now and returns the saved entry. It rechecks the base, so a changed live entry leaves the draft in place.
- `cms.DiscardWorkingCopy(ctx, id, version)` removes the draft and its schedule. Discarding a scheduled draft needs publish access.

A version that no longer matches returns `storage.ErrWorkingCopyConflict`. Reload the draft and retry with its current version. Save calls on the same entry are serialised within one process. Flat-file content still needs one writer, as described above.

## Compare revisions

Enable `revisions: true` on the collection and publish two changes. In **History**, select the checkboxes for two saved revisions to compare their values. Saving a working copy creates no revision. Publishing follows the collection's usual history settings.

## Upgrade from v0.6.0

Back up the database, content directory and uploads. In staging, update the standalone application and run the new migration before starting the updated database driver.

```bash
go get github.com/caskstack/skriveri@v0.7.0
go mod tidy
go run . migrate
go test ./...
go run . skriveri:doctor
go run . schedule:list
```

Check for `skriveri.publish-due`. The database driver stores copies in `skriveri_working_copies`. For a flat-file content root named `content`, keep its sibling `.content-working-copies/` private, writable, persistent, backed up and excluded from Git. Copies can contain unpublished data and author details. Normal content transfers omit them. Use one writer for flat-file content. Each copy is written to a temporary file, synced, and renamed into place, and the directory is synced after the rename. The holder of a per-entry lock keeps an exclusive `flock` on a `held` file in it; on Linux, macOS and the BSDs, the next writer takes over a lock whose holder has died, because the system dropped that `flock`, and never on a timer. A writer that died during publication may have published the entry without removing its copy, so after a crash compare the copy with the live entry before publishing it again. On Windows and other systems, and for a lock left by an older version without the `held` file, a crash still leaves a stale lock directory: stop writers and verify the live entry and copy before removing the lock. A flat-file publication and cleanup are separate filesystem operations.

Custom entry repositories can implement `storage.WorkingCopyRepository`. See the [agent guide](agents.md) for console and MCP workflows.

To roll back, stop the scheduler and pause edits. Preserve copies separately and cancel pending schedules before restoring v0.6.0. Older versions ignore the new table and directory. They cannot publish these copies. Check live entries and outstanding schedules before restarting an upgraded scheduler.

[Report an issue](https://github.com/CaskStack/skriveri/issues) with the storage driver, Go version, time zone and a small example without private data.
