# Go compatibility check

From the repository root, run `bash scripts/compat-go/check.sh` with the v0.12.0 tag available. An optional first argument points at an unpacked v0.12.0 module for offline runs. Both builds require Go 1.27.1 or later in the 1.27 line and the dependencies in each module’s go.sum.

The check compiles both modules and loads their compiler export data with the standard Go type checker. Each package has a SHA-256 digest of its ordered export records. The [reviewed difference](changes.diff) shows every changed record. The root `Version` value varies with the release and only its type is pinned. Separate temporary Go modules compile and run [the same consumer](host_test.go.txt) against each tree. The consumer registers Skriveri in a Laravel Go application and checks both a permitted read and a denied edit through its own authorizer.

## v0.12.0 to v0.19.0

Across eight importable packages, 2,078 records became 2,116. All 38 additional records are additive. A record can represent a field or method, so these counts are larger than the number of new declarations.

- The root package adds content exposure reporting, version tokens, expected-version context and conflict handling.
- Storage adds optional `VersionedWrites`, supporting helpers and errors, plus copy progress reporting. Existing repository interfaces retain their method sets. A driver should only advertise versioned writes when it can compare the token and commit atomically.
- The database driver exposes schema checks and reports versioned write support on entries and globals.
- The content, MCP, flat-file, migrations and storage test packages have identical recorded surfaces.

The check covers public package declarations, exported struct fields and tags, comparability, interface methods and exported pointer method sets. It excludes internal packages and separate modules. It can flag harmless parameter renames and does not establish behavioral compatibility, generic constraint equivalence or every promoted-method and embedding edge case. Use the storage and protocol suites alongside it.

## RC.2 integrity fixes

The RC.1 snapshot matched v0.19.0. RC.2 adds six records for a total of 2,122. Existing repository interfaces keep their method sets.

- Use `storage.TermVersion` for conditional term saves and deletes, including the create-only token for a missing term. The built-in database term repository now advertises `SupportsVersionedWrites`. See [reference changes](../../docs/content-integrity.md#review-interrupted-reference-changes).
- Both built-in submission repositories implement the optional `storage.LimitedSubmissionRepository` interface. Its `SaveWithinLimit` method checks and stores a real response under the same lock. Custom stores without this capability coordinate admissions only within a single CMS instance. See the [migration instructions](../../docs/rc2.md).

## Form redelivery and unreadable files

Six more records, all additive, for a total of 2,128. Existing repository interfaces keep their method sets.

- The root package adds `CMS.RedeliverSubmission`, and `content.Submission` adds `Dispatched`, the connections already sent. See [forms](../../docs/forms.md).
- `storage.SubmissionQuery` adds `Unfinalized`. A custom submission store that ignores it lists every submission where only those not finalized were asked for.
- `storage.SlugTakenError` adds `File`, set when an unreadable flat-file entry holds the slug; `ID` is then empty.
- The MCP package adds `ToolRedeliverSubmission` and the `FormService.RedeliverSubmissionJSON` method. A custom `FormService` must add it. See the [migration instructions](../../docs/rc3.md).

## Reading a single term over MCP

Three more records, all additive. Existing repository interfaces and `TaxonomyService` keep their method sets.

- The MCP package adds `ToolGetTerm` and the optional `TermReader` interface with its `GetTermJSON` method. The server offers `get_term` only when the taxonomy service also implements `TermReader`, so a custom `TaxonomyService` needs no change; add the method to expose the tool.

## Version preconditions on the remaining write tools

Six more records, all additive, for a total of 2,137. Existing repository interfaces keep their method sets.

- The root package adds `AssetVersion`, the version of an asset's metadata for `WithExpectedVersion`, and `TermSummary.Version`.
- Storage adds `NavigationVersion`, `PageTreeVersion`, `FormVersion` and `AssetMetadataVersion`, the fingerprints the service layer checks under its lock. See [agents](../../docs/agents.md).

## Deleted entries, asset references and asset folders over MCP

Eleven more records, all additive, for a total of 2,148. Existing service interfaces keep their method sets.

- The MCP package adds `ToolListDeletedEntries`, `ToolListAssetReferences`, `ToolCreateAssetFolder` and `ToolDeleteAssetFolder`, and the optional interfaces `DeletedEntryReader`, `AssetReferenceReader` and `AssetFolderService`. The server offers each tool only when the service implements its interface, so a custom `RevisionService` or `AssetService` needs no change; add the methods to expose the tools.

## Read-only flat-file stores and stable IDs

Two more records, all additive, for a total of 2,150. Existing repository interfaces keep their method sets.

- The flat-file package adds `flatfile.WithoutBackfill`, an option for a host that opens a store read-only and must not have identifiers written back into content files. The content package adds `content.StableID`, which derives an ID from a seed without the file's modification time. Nothing needs to change in an existing host. See the [migration instructions](../../docs/rc3.md).

## Asset deletion reporting and entry query checks

Three more records, all additive, for a total of 2,153. Existing repository and service interfaces keep their method sets.

- The root package adds `CMS.DeleteAssetReporting`, which deletes an asset and returns the references it found, and `RestoreConflictError.ErrorDetails`, the structured details of a restore conflict.
- The content package adds `EntryQuery.CheckBlueprint`, which reports a filter on an unknown field or with a value of the wrong type. See [agents](../../docs/agents.md).

## Form export, email and webhook settings

Seven more records, all additive, for a total of 2,160. Existing repository interfaces keep their method sets.

- `Config` adds `FormsWebhookSecret`, which signs webhook deliveries, and `FormEmailViews`, `FormEmailMailers`, `FormEmailSenders` and `FormEmailFixedRecipients`, which limit what the email connector may use. All are empty or false by default. See [forms](../../docs/forms.md).
- `ExportOptions` adds `IncludeRemoved`, off by default, which adds columns for values under handles the form no longer has.
- `storage.SubmissionQuery` adds `BeforeID`, which pages a listing by the ID of the last submission read. A custom submission store must honour it, or an export reads the first page again.

One changed line is not an API change. `CMS.ExportSubmissions` is now recorded as returning `(#rv1 error)` instead of `error`. Its range-over-func loop returns from the function, and the compiler then names the result in its export data, as it already does for `CMS.Assets` and `CMS.DeleteAssetFolder`. The signature a caller sees is the same.

## Reading page trees once

Two more records, all additive, for a total of 2,162. Existing repository interfaces keep their method sets.

- The root package adds `CMS.EntryURLs` and `CMS.BreadcrumbTrails`. Each reads the page tree once for a whole slice of entries, in place of one `EntryURL` or breadcrumb call per entry.

## Reviewing a change

Run `go run scripts/compat-go/snapshot.go /tmp/candidate.sha256 > /tmp/candidate.api` to inspect the candidate. For a new comparison, build the same executable with `go build -o /tmp/snapshot scripts/compat-go/snapshot.go`, run it in the baseline module with a separate digest path and capture stdout. Review `diff -U0 -L v0.12.0 -L candidate /tmp/baseline.api /tmp/candidate.api` before changing the candidate digest and difference together. Preserve the v0.12.0 digest. Document changes and migration steps during review.
