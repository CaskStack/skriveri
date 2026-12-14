# Upgrading Skriveri to v0.3.2

This patch keeps the v0.3.1 content format, database schema and Go API. It does not upgrade Laravel Go. Test the upgrade on a copy of the application first.

## What changes

- When switching drivers in the same content directory, import and export now leave form YAML untouched, including comments and formatting.
- When copying definitions between directories, the transfer report counts forms. JSON consumers should accept an optional `forms` count and treat an absent count as zero. Import dry runs include planned copies.
- Tests exercise recovery after a failed revision write. Content and its revision remain separate writes. The content can succeed while its snapshot fails. Check logs and `Problems` for the affected entry. Preserve the current content before editing again, correct the storage problem and verify the next changed save records a revision. Retrying an unchanged save does not recreate the missing snapshot.
- The flat-file contract suite reloads the index after writes and reuses it for successive reads. The database tests give the server contracts a separate process. Race detection remains enabled.

## Before upgrading

1. Record the application commit, Go module files, active driver and configured paths. Pause writes, including workers and agents, while making a consistent backup.
2. Back up the database, content directory, revision directory, submission storage, public assets, private form uploads and deployment configuration. Protect secrets and personal data. Check that you can restore them to an isolated application.
3. For a portable content copy, run `go run . skriveri:export /path/to/new-directory --with-revisions` from the application. Choose an empty destination outside the live tree. If the application uses the Laravel CLI, replace `go run .` with `laravel`.

A content export alone cannot restore the installation. Form definitions travel with content, but submissions, asset binaries, uploaded files, users and application runtime state need separate backups. History requires `--with-revisions`. For a driver change, inspect `skriveri:import /path/to/new-directory --with-revisions --dry-run --json` in an isolated destination before importing. Imports can overwrite matching definitions, keep destination-only records and reset the update time of changed entries. They are not atomic.

## Upgrade and verify

In the host application, run the following with Go 1.27.1 or later.

```sh
go get github.com/caskstack/skriveri@v0.3.2
go mod tidy
go list -m github.com/caskstack/skriveri
go test ./...
go run . skriveri:doctor
```

Review the module diff and verify that Go selected v0.3.2. No data import or new migration is needed for v0.3.1 installations. Build and restart the application and workers together. Check a published page, a draft, control panel login, unsaved preview, revision history and form submission using a test destination. Confirm restricted users still have only the access you expect. Resume writes when the checks pass.

## Roll back

Pause writes and retain a copy of any new changes. Redeploy the previous application and workers with their recorded module files and configuration. The patch uses the same schema, so a normal binary rollback does not require restoring data. If a separate transfer also changed content, reconcile later edits before restoring the matching backup. Recheck the public pages, permissions, history and submissions before resuming writes.
