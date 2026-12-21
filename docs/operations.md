---
title: Deploy and recover a Skriveri site
description: Build the starter, check publication and background work, back up both storage drivers and rehearse a restore.
type: how-to
audience: developer
since: "0.8.0"
---

# Deploy and recover a Skriveri site

Use this procedure for a starter site running Skriveri v0.14.0 with Go 1.27.1 or later. You need deployment access, a persistent volume and a separate environment for restore tests. Run build commands from the starter directory and server commands from the directory containing the deployed binary.

## Choose where edits live

- **Documentation reviewed in Git** — Keep stable IDs and timestamps in every entry. Run the content checks before deploying and inspect the resulting Git diff. Set `SKRIVERI_CP_ENABLED=false` on the public copy if nobody edits it there. Also restrict console and agent access. Disabling the panel leaves those interfaces available.
- **Flat files edited on the server** — Mount the live content and working-copy directories outside the replaceable release. Use one writer. Deploy schema changes separately, preserving live values and page trees.
- **Database-backed content** — Set `SKRIVERI_DRIVER=database`. Configure the application connection or select a named connection with `SKRIVERI_DB_CONNECTION`. Preserve the content directory too. Blueprints, collection definitions, navigation and page trees are still files. Switching the driver alone does not copy entries.

The starter needs its application database for users and sessions even with flat-file content. Review the [driver comparison](../README.md#storage-drivers) before changing a running installation.

## Upgrade to v0.14.0

If you are coming from v0.12.0, first [update write clients and review public feed fields](content-integrity.md#upgrade-from-v0120). Keep the old release available and rehearse the following steps on an isolated copy. Stop writers before taking the final snapshot.

1. In the application module run `go get github.com/caskstack/skriveri@v0.14.0`. Build the new binary and run the application tests. Preserve the complete [recovery point](#back-up-the-site).
2. Run `./site skriveri:doctor --json` against the staged copy. It inspects the entry, scheduling and full-text schema without saving a probe entry. If an earlier migration is missing, run `./site migrate --force`. For partially applied DDL, restore the pre-migration snapshot before retrying. Never mark a failed migration complete by hand.
3. Rebuild database search with `./site skriveri:search:reindex --json`. Repeat the doctor check. Verify a known block search result, a redirect, a nested page and a signed-out draft. Confirm a queued notification and scheduled copy are still pending before resuming jobs.
4. Test any existing import scripts. Invalid data or conflicting identities can now stop the entire import before the first destination write. Follow the [retry procedure](transfer-recovery.md) if a write fails. If an edit succeeds but Git history is missing, [recover just the commit](git-integration.md#operating-safely).

### Rehearse the upgrade from source

In a checkout with the v0.12.0, v0.13.0, v1.0.0-rc.1, v1.0.0-rc.2 and v1.0.0-rc.3 tags and Go 1.27.1 or later, run `bash scripts/recovery.sh`. It builds the fixture against each tagged release and the working tree. It seeds separate flat-file and SQLite sites, captures their files with processes stopped, upgrades the originals, then restores into empty directories with the original executable and upgrades again. The CI job adds disposable PostgreSQL, MySQL and MariaDB services and uses their native dump and restore programs. The fixture uses local test disks and keeps delivery workers stopped.

After each upgrade, the drill opens the site in a new process without running migrations, rebuilding search or starting workers. It verifies the published page, private draft edit, search result, both finalized submissions and the queued notification count. Running the scheduler again must publish nothing. A successful case has one matching manifest hash across seed, upgrade, restore verification and second upgrade, plus two `recovery phase reopen passed` lines.

The test runs in UTC and America/Los_Angeles across the repeated hour in November. Expect 20 cases locally or 50 with the three CI servers. Check each phase in the log for the recovered change and elapsed restore time. These timings cover a synthetic site. Measure your own restore with real data volumes, application secrets and infrastructure before scheduling downtime.

## Build and release

1. Record the Git commit and resolved module version. Build for the server's operating system and architecture.

   ```bash
   go list -m github.com/caskstack/skriveri
   go test ./...
   go build -o site .
   ```

2. Stage the binary and matching `public/` files. Link in persistent `content/`, `storage/` and any custom disk locations. Set `APP_BASE_PATH` when the process starts elsewhere. Serve requests through the application. Keep private directories outside the public web root.
3. Set `APP_ENV=production`, `APP_DEBUG=false` and `APP_URL` to the public HTTPS origin. For a new installation, provision a unique `APP_KEY` in the secret store using `./site key:generate --show` in a private session. Preserve it through upgrades. Configure trusted proxies in `bootstrap/app.go` if TLS terminates upstream.
4. Before upgrading, stop writes, scheduled jobs and workers, then [capture a backup](#back-up-the-site). Run the following on the staged installation. The starter uses SQLite by default.

   ```bash
   ./site migrate --force
   ./site skriveri:doctor --json
   ./site skriveri:collections --json
   ```

5. For the database driver, run `./site skriveri:search:reindex --json` after the search migration and after changes to compound field definitions. Resolve any problems before accepting traffic. See [search upgrades](full-text-search.md#upgrade-from-v070).
6. If the starter panel is enabled, provision the first editor once with `./site user:create editor@example.test`, substituting the editor's real address. The starter has its own sign-in gate. In an existing application, [configure authorization](../README.md#who-can-use-the-control-panel) first.
7. Start the release under a process manager. Proxy to the local listener, normally `127.0.0.1:8000`. Check `/up`, a known published page, an asset and the sitemap. In a signed-out session, try a draft URL and `/cp`. The draft should return 404 and guests must never see panel content. Check the sitemap address in `public/robots.txt`.
8. Resume writes and background work only after those checks pass. Check the public page from outside the proxy too.

## Keep background work running

Run `./site schedule:run` every minute from the application directory, using the same environment and storage as the server. Monitor scheduler exit status and the time of the last successful run. A scheduled working copy may remain pending if the live entry or blueprint changed. Check its [publication conflict](working-copies.md#scheduling) before retrying.

With the database queue, supervise `./site queue:work` for form deliveries. A visitor can receive a success response before the destination receives a notification. Monitor failed jobs and queue age. With the synchronous connection, deliveries happen during the request. Test a single enquiry against a controlled inbox after a mail configuration change.

## Back up the site

Capture one consistent recovery point while writes are paused. Record the time, binary version, configuration revision, database snapshot and storage snapshot identifiers together.

| Data | What to preserve |
| --- | --- |
| Application database | Users, jobs and other application records. Use a database-native consistent backup, including for SQLite. |
| Content database | If separate, back up the named database as well. Include entries, terms, globals, revisions, working copies and submissions. |
| Configuration and content | The full `SKRIVERI_CONTENT_PATH` for either driver, including definitions, menus, trees and fieldsets |
| Flat-file drafts | For the default content root, the sibling `.content-working-copies/` contains unpublished work. Keep it private and out of Git. |
| Flat-file history and responses | `SKRIVERI_REVISIONS_PATH` and `SKRIVERI_SUBMISSIONS_PATH`, normally under `storage/skriveri/` |
| Media and private uploads | The asset disk, associated metadata, private form upload disk and any remote storage prefixes |
| Starter appearance | Private `storage/appearance.json`, the theme manifests, `public/css/theme.css` and `storage/theme-rollback.css` when present |
| Deployment | Matching binary, static files, environment configuration and a separate protected copy of the keys required to recover the application |

Store encrypted copies away from the server. Restrict access to the restore team. Check that hidden directories and remote disks appear in the backup manifest. A content export alone omits working copies, submissions and uploaded files.

## Restore a backup

1. Use an isolated host with an empty destination. Disable outbound email and webhooks, and leave workers and the scheduler stopped. Point at restored databases and test disks before starting any commands.
2. Restore the matching release, keys, database snapshots, content and storage. Reapply ownership for the service account. Verify a known entry ID, photo, revision and pending draft from the recovery point.
3. Run `./site skriveri:doctor --json` and `./site skriveri:collections --json`. Compare counts with the release record. Check a nested page and search for a word from a block. Test sign-in, a private upload and a signed-out request for a draft.
4. Check pending jobs and overdue schedules before enabling delivery. Replaying a job can send a message twice. A due draft may publish on the next scheduler tick.
5. Record elapsed recovery time and the newest recovered change. If the exercise fails, leave the live environment untouched and repair the backup process.

For a **content migration** into a separate test installation, create an export in a fresh private directory outside the content root. Run the first command at the source and the second at the destination after securely transferring the directory.

```bash
./site skriveri:export ../content-snapshot --with-revisions
./site skriveri:import ../content-snapshot --dry-run --json
```

If the export reports any revisions, add `--with-revisions` to the import and repeat the dry run to check history too. When the export reports zero revisions, leave that flag off the import. An empty history can leave no revisions directory to read.

Review conflicts, skipped records and proposed changes. On a disposable target, remove `--dry-run` to test the import. Recheck counts and history. An import keeps destination-only entries, may replace matching definitions and changes update times on written entries. A slug collision between different IDs blocks the import.

## Roll back a failed release

Keep the previous release available until verification finishes. If no schema or data changed, switch back to the previous binary and public files, restart and repeat the checks. If the old application cannot read the new schema, keep writes paused and rehearse recovery from the matching snapshot. Account for any writes received since that snapshot before switching traffic. Do not overwrite newer content with a stale copy.

## Troubleshoot by symptom

| Symptom | First check | What to do |
| --- | --- | --- |
| Empty collections after deployment | `skriveri:doctor` reports a missing root | Check the process directory, `APP_BASE_PATH`, content mount and active driver |
| An entry vanished | Look for an unreadable file or a draft ancestor | Repair the YAML or restore the parent. Invalid field values can remain visible, so review those separately. |
| A moved page returns 404 | Compare `skriveri:tree` with the URL | Use the new path and add an explicit redirect from the old one |
| Local panel works but production returns 403 | Inspect the application gate | Configure session middleware and authorization. Keep production in production mode. |
| Database reports a missing search column | Compare migrations with the running package version | Back up, apply the migration and reindex |
| Partial words no longer match | Check whether full-text mode is on | Use substring search for prefixes or enter every complete word |
| Uploaded image works until redeployment | Check the configured asset disk and mount | Recover the persistent asset directory and verify its public URL |
| Scheduled change missed its time | Check last scheduler run and draft conflict | Resolve the conflict, then review due work before resuming |
| Form saved but email missing | Inspect spam status, connection conditions and queue | Verify delivery configuration and the worker before retrying |

When reporting an issue include the release, driver, failing step and a minimal fictional entry. Omit tokens, private preview links, submission data and environment files.
