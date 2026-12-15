# Skriveri v0.12 compatibility and performance baseline

The [integrity milestone](roadmap.md#protect-edits-and-public-output) changes writes and feeds. Keep a pre-change reference for comparisons. This snapshot uses [d78a116](https://github.com/CaskStack/skriveri/tree/d78a1165b4290d29f66e126a6e841a86d9b8b53e), the commit pinning the starter to the public v0.12.0 module.

## Reproduce

From a checkout containing both commits, run the [baseline script](../../scripts/baseline.sh) with Go 1.27.4. Use trusted revisions only. It extracts each commit into a temporary directory, adds the same [measurement fixture](../../scripts/baseline_test.go.txt) and runs three times. Keep the generator fixed when comparing releases.

```bash
export GOMAXPROCS=3 GOMEMLIMIT=850MiB
out=$(mktemp -d)
INVENTORY_DIR="$out/before" sh scripts/baseline.sh d78a116
INVENTORY_DIR="$out/after" sh scripts/baseline.sh HEAD
diff -ru "$out/before" "$out/after"
```

## Public interfaces

Each inventory directory holds the full `go doc -all` output including signatures, constants, fields, interface methods and comments. Review changes manually. Documentation diffs alone do not establish compatibility. The counts are declaration lines beginning with `type ` and `func `, including methods with receivers. Interface members inside type definitions are excluded from function counts.

| Package | Types | Functions and methods | Review focus |
| --- | ---: | ---: | --- |
| Root | 111 | 283 | CMS configuration, saves, patches, hooks, public routes and view helpers |
| content | 57 | 214 | Entry and field types, queries, validation errors |
| mcp | 25 | 20 | Service and extension contracts |
| storage | 25 | 12 | Repository interfaces and optional capabilities |
| storage/database | 7 | 49 | Database store and driver options |
| storage/flatfile | 8 | 48 | File-backed store and index |
| storage/database/migrations | 0 | 0 | Exported migration list `All` |
| storage/storagetest | 0 | 14 | Driver contract helpers |

Compare the following behaviors independently of the Go signatures. Links point to the earlier snapshot so that changes to the current manual do not rewrite the baseline.

| Boundary | v0.12 behavior to compare |
| --- | --- |
| [Control panel](https://github.com/CaskStack/skriveri/blob/d78a1165b4290d29f66e126a6e841a86d9b8b53e/docs/control-panel-contract.md) | Live entry and global edits lack a mandatory version token. Working copies have one. |
| [Console](https://github.com/CaskStack/skriveri/blob/d78a1165b4290d29f66e126a6e841a86d9b8b53e/README.md#console-commands) and [MCP](https://github.com/CaskStack/skriveri/blob/d78a1165b4290d29f66e126a6e841a86d9b8b53e/docs/agents.md) | Entry and global patch operations allow optional timestamp checks. Compare JSON read results, write arguments, error codes and read-only discovery. |
| [Content API](https://github.com/CaskStack/skriveri/blob/d78a1165b4290d29f66e126a6e841a86d9b8b53e/docs/content-api.md#decide-what-to-share) | Selecting a compound includes newly declared descendants. Check both list and detail output when changing projections. |
| [Data](https://github.com/CaskStack/skriveri/blob/d78a1165b4290d29f66e126a6e841a86d9b8b53e/docs/operations.md) and [extensions](https://github.com/CaskStack/skriveri/blob/d78a1165b4290d29f66e126a6e841a86d9b8b53e/docs/extensions.md) | Preserve flat-file and SQL content, site ownership, publication checks and authorization hooks. |

## Initial performance sample

Linux amd64, Intel Xeon Platinum 8573C, Go 1.27.4, shared runner, one client. Each run creates 1,000 published blog entries containing a nested description and a short Markdown body, plus 50 redirect rules. The in-memory SQLite fixture runs inside a transaction. Each operation has one warm-up and 100 timed calls. Values below are median p95 in microseconds across three runs, using the 95th ordered sample per run.

| Operation | Flat files (µs) | In-memory SQLite (µs) |
| --- | ---: | ---: |
| Render one blog post | 1,768 | 1,051 |
| Render the blog index | 5,481 | 2,442 |
| Load the 50 redirects | 140 | 538 |
| Search nested descriptions, 1,000 matches with a 20-row limit | 7,327 | 13,619 |
| Save an existing post through Go | 847 | 1,622 |
| Save a working copy and publish it | 83,517 | 2,476 |

The two HTML calls use the Laravel Go test client and explicit routes. The fixture measures redirect loading separately. The direct Go save uses the original unconditional interface for comparability. Add a separate protected-write series when evaluating the new path.

Treat these numbers as an initial reference. For example, the flat-file draft and publish p95 varied from 55,845 to 87,540 µs. Repeat on the same isolated runner before judging a regression. The [compatibility milestone](roadmap.md#freeze-the-supported-contracts) still needs cold starts, 10,000-entry fixtures, realistic concurrency, query counts, peak memory and supported server databases.
