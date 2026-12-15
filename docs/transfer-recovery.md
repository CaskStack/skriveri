# Recover an interrupted import

Use a separate staging directory and a consistent backup of the destination. Stop editors, workers, scheduled jobs and other writers. Keep outgoing notifications disabled until verification finishes. Keep a pristine source snapshot. Opening hand-written flat files can fill in missing IDs and timestamps, so run the commands on a working copy and retain that exact copy for retries.

```sh
./site skriveri:export transfer --with-revisions
# On the destination, after configuring the driver and applying migrations
./site skriveri:import transfer --with-revisions --dry-run --json
./site skriveri:import transfer --with-revisions --json
./site skriveri:search:reindex
./site skriveri:doctor
```

Use your application's executable in place of `./site`. A transfer omits working copies, media, submissions, private uploads and queued work. See [operations](operations.md#restore-a-backup) for a complete restore.

## Before the first destination write

Both import modes reject unreadable files, invalid stored values and conflicting entry identities. Incoming blueprints govern validation. Opaque sets already stored in the source can still move unchanged. With `--with-revisions`, the command checks the revision files too. Fix the reported source problem and repeat the dry run. The dry run measures changes to entries. Definitions with matching handles are replaced and records absent from the source are retained.

A slug that another destination entry holds blocks the entire import, including a swap between two incoming entries. Use a temporary unique slug in a separate deliberate edit and verify the resulting mapping before retrying. An existing ID must keep its collection, site and origin.

## After a failed write

The copy is incremental. With `--json`, inspect `error.code` for `import_interrupted` and `error.phase` for the stage. Definitions and global values may already be in place. The report gives completed and remaining counts for entries, terms and revisions. Completed means the repository acknowledged the save, including unchanged records. An interrupted write can have reached storage even if it was never acknowledged. After a process kill, use the dry run to inspect the destination again.

1. Keep both stores offline for writes. Fix the reported failure, such as missing space or permissions. Verify the same source files, IDs and revision directory are available.
2. Repeat the dry run and compare it with the original plan. For unexpected drift, restore the whole destination snapshot before restarting. Restoring only the database can leave mismatched configuration files.
3. Run the identical import again. It starts at the beginning. Entries reuse IDs, terms reuse taxonomy and slug, and existing revision IDs are left in place. Replaying an unchanged source therefore adds no duplicate entries or history.
4. Run the dry run again. Expect zero entry creations and updates. Revision totals count all source revisions on every run. Compare revision IDs and snapshots, verify public URLs, drafts and search, then resume writers.
