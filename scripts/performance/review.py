"""Distinguish repeatable median p95 or RSS increases from single-run flags."""

import csv
import sys
from pathlib import Path
from statistics import median

from report import load


def comparisons(path):
    with path.open() as stream:
        records = load(csv.reader(stream), writes=path.stem == 'writes')
    changes = {}
    for _, size, op, state, _ in records:
        key = (size, op, state)
        if key in changes or (path.stem == 'writes' and op == 'rss'):
            continue
        before, after = (
            median(records[version, size, op, state, i][0] for i in range(1, 4))
            for version in ('base', 'candidate')
        )
        changes[key] = (after / before - 1) * 100
    return changes


def review(directory):
    series = [comparisons(directory / (mode + '.csv')) for mode in ('normal', 'reversed', 'writes')]
    print('### Increases above 20%')
    flagged = 0
    for key in sorted(series[0]):
        values = [s[key] for s in series if key in s]
        if max(values) <= 20:
            continue
        flagged += 1
        repeat = sum(v > 20 for v in values) >= 2
        label = 'Repeated' if repeat else 'Single series'
        deltas = ', '.join(f'{v:+.1f}%' for v in values)
        print(f'- {label} · {key[0]:,} {key[1]} {key[2]} ({deltas})')
    if flagged:
        print('\nCompare normal, reversed and, where applicable, profiled writes in that order. '
              'Investigate repeated increases before RC. This job measures, it does not certify capacity.')
    else:
        print('No median increase crossed the review threshold.')


if __name__ == '__main__':
    review(Path(sys.argv[1]))
