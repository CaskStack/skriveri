---
title: SQLite performance at 1,000 and 10,000 entries
description: Reproduce the v0.12.0 and v0.19.0 comparison and interpret its latency, query and memory limits.
type: reference
audience: contributor
since: "0.19.0"
---

# SQLite performance at 1,000 and 10,000 entries

From a trusted checkout containing the v0.12.0 tag and the candidate commit, run this on macOS or Linux with Go 1.27.1 or later, Git, Bash, Python 3 and a populated module cache or access to Go modules.

```bash
bash scripts/performance/run.sh HEAD > scale.csv
python3 scripts/performance/report.py < scale.csv
```

The runner builds two temporary binaries from Git archives. It requires no production credentials. It forces the shared database fixture to use SQLite in memory. Each process seeds fresh data through the entry repository and rolls back its transaction on exit. A missing tag requires fetching the release history. An incomplete run fails the report check. Remove the local CSV when finished.

## Measurement method

These local measurements preceded the final networking dependency updates. Repeat them with the release candidate before declaring 1.x support.

The December 15, 2026 run used an Apple M5 with 10 cores and 24 GB RAM, macOS arm64, Go 1.27.5, Laravel Go v0.2.0, two Go execution threads (`GOMAXPROCS=2`) and one sequential client. Each size has a separate process per version per repetition. The baseline ran first in rounds one and three. The candidate ran first in round two. The machine was shared with other development work.

Each entry has a dated post, short Markdown body and a nested SEO description. The site has 100 permanent redirects from old blog URLs to published posts. Rendering requests one post through the in-process HTTP client. Listing requests the first 20 entries. Search counts all matches for a word in the nested field and fetches 20. Saving changes a live title. Publishing saves a working copy and publishes it with the returned version.

Cold requests use a fresh application and unopened CMS store with a populated SQLite transaction. Application construction, operating-system startup and disk I/O for a persistent database are outside the measurement. Warm requests reuse the same CMS after one untimed operation. Each cell is the median of three nearest-rank p95 estimates, each from 20 timed calls. The SQL listener counts successful statements including transaction control. The last column shows the range across all calls for each version.

The [raw records](../scripts/performance/results.csv) give version, round, record type and entry count. RESULT rows then give operation, state, p95 microseconds, minimum and maximum SQL calls and the highest sampled Go heap allocation in bytes immediately after a call. RSS rows give peak resident bytes for the process, including seed and setup. The memory comparison uses median peak RSS across the three rounds. Heap samples can miss transient allocations.

## Results

| Entries | Operation | CMS | v0.12 ms | v0.19 ms | Change | SQL before / after |
| ---: | --- | --- | ---: | ---: | ---: | ---: |
| 1,000 | render | cold | 10.210 | 10.627 | +4.1% | 3 / 3 |
| 1,000 | render | warm | 0.419 | 0.468 | +11.7% | 3 / 3 |
| 1,000 | list | cold | 10.145 | 9.383 | -7.5% | 3 / 3 |
| 1,000 | list | warm | 2.712 | 1.674 | -38.3% | 3 / 3 |
| 1,000 | search | cold | 10.928 | 20.649 | +89.0% **review** | 4 / 4 |
| 1,000 | search | warm | 4.640 | 5.634 | +21.4% **review** | 4 / 4 |
| 1,000 | save | cold | 8.827 | 17.430 | +97.5% **review** | 5 / 5 |
| 1,000 | save | warm | 0.310 | 0.455 | +46.8% **review** | 5 / 5 |
| 1,000 | publish | cold | 6.259 | 20.847 | +233.1% **review** | 17 / 17 |
| 1,000 | publish | warm | 0.467 | 1.007 | +115.6% **review** | 17 / 17 |
| 10,000 | render | cold | 22.085 | 8.718 | -60.5% | 3 / 3 |
| 10,000 | render | warm | 0.464 | 0.271 | -41.6% | 3 / 3 |
| 10,000 | list | cold | 28.974 | 29.504 | +1.8% | 3 / 3 |
| 10,000 | list | warm | 13.294 | 13.828 | +4.0% | 3 / 3 |
| 10,000 | search | cold | 47.896 | 50.936 | +6.3% | 4 / 4 |
| 10,000 | search | warm | 52.908 | 47.842 | -9.6% | 4 / 4 |
| 10,000 | save | cold | 11.652 | 16.711 | +43.4% **review** | 5 / 5 |
| 10,000 | save | warm | 0.269 | 0.404 | +50.2% **review** | 5 / 5 |
| 10,000 | publish | cold | 9.838 | 15.203 | +54.5% **review** | 17 / 17 |
| 10,000 | publish | warm | 0.541 | 0.792 | +46.4% **review** | 17 / 17 |

| Entries | v0.12 peak RSS (MiB) | v0.19 peak RSS (MiB) | Change |
| ---: | ---: | ---: | ---: |
| 1,000 | 50.4 | 50.3 | -0.3% |
| 10,000 | 85.5 | 85.8 | +0.4% |

## Investigation and limits

A change above 20% in median p95 or median process peak triggers investigation. The first series flagged search at 1,000 entries and saving and publishing at both sizes. We checked the statement counts and the service and repository code, then reversed the version order for a second set of three rounds. Keep both sets when evaluating a regression.

```bash
REVERSE=1 bash scripts/performance/run.sh HEAD > recheck.csv
python3 scripts/performance/report.py < recheck.csv
```

The [entry service](../entries.go) still counts and fetches matching posts. [Protected publication](../working_copy.go) now asks the [repository](../storage/database/version.go) to decode and fingerprint the current row before a write. This reuses the existing read. The unguarded live save skips the fingerprint check. Both versions issued five SQL calls for a save and seventeen for a draft and publication. Neither the added check nor the query counts alone explain the observed variation.

The [reversed-order measurements](../scripts/performance/recheck.csv) changed the direction of both search and both save comparisons at 1,000 entries. Small-site render and cold listing crossed the threshold only in the second series. At 10,000 entries both series flagged saving and publishing. SQL counts stayed constant at both sizes and median peak RSS changed by at most 1.1%.

To investigate the writes, we ran another three rounds at 10,000 entries with 100 samples per cell and Go CPU profiling. The profile includes seeding and application setup. In round one both binaries spent about 40% of sampled CPU time in raw system calls. Opening the store, including configuration scans, accounted for 13.5% on the baseline and 8.6% on the candidate. CPU samples cannot isolate the wall-clock delay of an individual request.

```bash
PROFILE_WRITES=1 bash scripts/performance/run.sh HEAD > writes.csv 2> profiles.txt
python3 scripts/performance/report.py --writes < writes.csv
```

| Entries | Operation | CMS | v0.12 ms | v0.19 ms | Change | SQL before / after |
| ---: | --- | --- | ---: | ---: | ---: | ---: |
| 10,000 | save | cold | 10.060 | 10.256 | +1.9% | 5 / 5 |
| 10,000 | save | warm | 0.421 | 0.271 | -35.6% | 5 / 5 |
| 10,000 | publish | cold | 9.522 | 10.777 | +13.2% | 17 / 17 |
| 10,000 | publish | warm | 0.879 | 0.807 | -8.2% | 17 / 17 |

The [longer write series](../scripts/performance/writes.csv) did not reproduce a median slowdown above 20%. The two shorter runs disagree on several operations, and CPU profiling changes timing. The differences prompted a dedicated runner comparison before RC.

These measurements cover single-client, short-entry SQLite workloads only. They do not predict durable commit time, network throughput, concurrent writer behavior, flat-file scans or production capacity. At 10,000 entries the broad nested search was the slowest warm operation in both full candidate runs. Test representative search terms and page sizes on the deployment driver before sizing a site.

## Dedicated runner recheck

[GitHub Actions run 49698923209](https://github.com/CaskStack/skriveri/actions/runs/49698923209/job/153091104074) compared v0.12.0 (`4db8a21`) with the candidate (`eb66565`) on a single Ubuntu 24.04 VM with four AMD EPYC 7763 vCPUs, 15.6 GiB memory and Go 1.27.5. The [workflow](../.github/workflows/performance.yml) runs both full orders followed by 100-sample write profiles at both sizes (`PROFILE_BOTH=1 PROFILE_WRITES=1`). Each series has three rounds.

Only the initial 10,000-entry cold save exceeded the threshold. Its median p95 rose from 1.983 to 2.520 ms (+27.1%). Reversing the order reduced the difference to +1.1%, and longer profiles showed +2.1%. Both versions issued five statements. Cold publication at 1,000 entries changed by +3.5%, −1.1% and −12.1% respectively. Median peak RSS varied by at most 1.4% between versions in the full runs.

No increase above 20% repeated on this runner. This closes the earlier SQLite investigation for this commit. Check the final candidate’s job summary for repeated increases and investigate any recurrence before RC. Keep the write protections in place.
