"""Read one complete run from stdin and print the comparison as Markdown."""

import csv
import sys
from statistics import median


def load(rows, writes=False):
    data = {}
    for version, run, kind, size, *fields in rows:
        if kind == 'RSS':
            op, state = 'rss', ''
            rss, = fields
            values = (int(rss),)
        elif kind == 'RESULT':
            op, state, latency, low, high, heap = fields
            values = tuple(map(int, (latency, low, high, heap)))
        else:
            raise ValueError(f'unexpected record {kind}')
        key = version, int(size), op, state, int(run)
        if key in data:
            raise ValueError(f'duplicate {key}')
        data[key] = values
    if writes:
        if len(data) not in (24, 30, 60):
            raise ValueError('expected three write profiles for both versions')
        return data
    if len(data) != 132:
        raise ValueError('expected three runs, two versions, two sizes and eleven records each')
    return data


def show(data, size, op, state):
    def series(version):
        return [data[version, size, op, state, run] for run in range(1, 4)]

    base, candidate = series('base'), series('candidate')
    before, after = (median(r[0] for r in seq) for seq in (base, candidate))
    delta = (after / before - 1) * 100
    flag = ' **review**' if delta > 20 else ''
    if op == 'rss':
        return (f'| {size:,} | {before / 2**20:.1f} | {after / 2**20:.1f} '
                f'| {delta:+.1f}%{flag} |')

    def queries(series):
        low, high = min(r[1] for r in series), max(r[2] for r in series)
        return str(low) if low == high else f'{low}–{high}'

    return (f'| {size:,} | {op} | {state} | {before / 1000:.3f} | {after / 1000:.3f} '
            f'| {delta:+.1f}%{flag} | {queries(base)} / {queries(candidate)} |')


if __name__ == '__main__':
    writes = sys.argv[1:] == ['--writes']
    data = load(csv.reader(sys.stdin), writes)
    print('| Entries | Operation | CMS | v0.12 ms | v0.19 ms | Change | SQL before / after |')
    print('| ---: | --- | --- | ---: | ---: | ---: | ---: |')
    sizes = (10000,) if writes and len(data) < 60 else (1000, 10000)
    operations = ('save', 'publish') if writes else ('render', 'list', 'search', 'save', 'publish')
    for size in sizes:
        for op in operations:
            for state in ('cold', 'warm'):
                print(show(data, size, op, state))
    if writes:
        sys.exit(0)
    print()
    print('| Entries | v0.12 peak RSS (MiB) | v0.19 peak RSS (MiB) | Change |')
    print('| ---: | ---: | ---: | ---: |')
    for size in (1000, 10000):
        print(show(data, size, 'rss', ''))
