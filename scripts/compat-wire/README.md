# Wire fixtures

Run `go test -race -count=1 -run '^TestWireCompatibility$' .` from the repository root. The ordinary root tests include this check. It exercises CLI collection and entry reads, Content API list and detail responses, invalid input, missing records and MCP discovery. The SDK connects to the real command over stdio and to the authenticated Streamable HTTP route through Laravel’s in-process HTTP transport. Both must return the same catalog and missing-collection error in each mode.

## Console contract

Two tests pin the `--json` output of the `skriveri:*` commands: the exit status and the shape of the output (each key's path and JSON type, and an error's `code` and `argument`). Values are not pinned.

- `TestConsoleContract` (`compatibility_console_test.go`, `console.json`) runs every registered command bare on an empty site. A command that needs arguments pins its `invalid_arguments` error and one that does not pins its empty data. A command missing from the file fails the test, so a new command cannot ship unpinned.
- `TestConsoleContractWithContent` (`compatibility_console_seeded_test.go`, `console_seeded.json`) runs each command with valid arguments against a site that holds entries with revisions, a tree collection, terms, global sets, a form with submissions, a navigation, assets, a working copy and a problem for the doctor, so the pin holds each command's success output and, where it has one, its `not_found` or validation error. Reads run first and deletions last. A command with no step in `consoleSteps` fails `TestConsoleContractCoversEveryCommand`, and the list commands must print at least one element, as an empty array pins nothing below it.

Record both with `SKRIVERI_TEST_RECORD_WIRE=1 go test -count=1 -run '^TestConsoleContract' .` and review the diff.

## Changes since v0.12.0

- The CLI entry response gained an opaque `version`. Keep it with your edit.
- Writable MCP schemas for `update_entry`, `patch_entry`, `update_global` and `patch_global` now require `if_version`. Fetch the current record first and reconcile conflicts before retrying. See [content integrity](../../docs/content-integrity.md).
- `delete_entry`, `restore_revision`, `save_term`, `rename_term`, `delete_term`, `save_navigation`, `save_page_tree`, `move_page`, `save_form` and `set_asset_metadata` take an optional `if_version`, so their schema digests changed. Calls without it behave as before. The reads they pair with return a `version` (see [version preconditions](../../docs/agents.md#version-preconditions)).
- `list_assets` takes optional `limit` and `offset` and returns `total`, so its schema digest changed. Calls without them behave as before.
- The sampled HTTP responses and error envelopes are unchanged. v0.12.0 exposes 22 tools in read-only mode and 51 in writable mode; the candidate adds the read tools `get_term`, `list_asset_references` and `list_deleted_entries` to both, and the write tools `create_asset_folder` and `delete_asset_folder` to the writable mode, so 25 and 57. The three optional interfaces `mcp.DeletedEntryReader`, `mcp.AssetReferenceReader` and `mcp.AssetFolderService` carry them, so `RevisionService` and `AssetService` gain no method. `TaxonomyService` gains no method: `get_term` rides on the new optional `mcp.TermReader`. The read-only session also rejects a direct call to `create_entry`.

The test normalizes generated IDs, timestamps and version tokens after validating them. It records SHA-256 of the Go JSON encoding of each tool’s input and output schema pair. Changes to descriptions inside a schema can change the digest. Review the schema before classifying a difference. Tool descriptions outside schemas and the server’s own release number are excluded.

## Reproduce the baseline

Use the same Go toolchain and test file for both versions. From a checkout with the v0.12.0 tag, run the following in Bash.

```bash
set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
git archive v0.12.0 | tar -xf - -C "$tmp"
cp compatibility_wire_test.go "$tmp/"
mkdir -p "$tmp/scripts/compat-wire"
(cd "$tmp" && GOWORK=off SKRIVERI_TEST_RECORD_WIRE=1 go test -count=1 -run '^TestWireCompatibility$' .)
diff -u scripts/compat-wire/v0.12.0.json "$tmp/scripts/compat-wire/candidate.json"
```

For an intentional contract change only, regenerate with `SKRIVERI_TEST_RECORD_WIRE=1 go test -count=1 -run '^TestWireCompatibility$' .` in the candidate checkout. Review the diff and record migration steps here. Keep the historical fixture unchanged.
