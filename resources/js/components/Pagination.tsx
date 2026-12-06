import { Link } from '@inertiajs/react';
import { withQuery } from '../lib/paths';
import type { Pagination as PaginationData } from '../types';
import { Icon } from './Icon';

/** Page numbers to show: the first, the last, and two either side of the current one. */
function pages(current: number, last: number): (number | null)[] {
    const out: (number | null)[] = [];
    for (let p = 1; p <= last; p++) {
        // Show every page when there are few, and never hide a single page behind "…".
        const near = Math.abs(p - current) <= 1 || (p === 2 && current <= 4) || (p === last - 1 && current >= last - 3);
        if (last <= 7 || p === 1 || p === last || near) {
            out.push(p);
        } else if (out[out.length - 1] !== null) {
            out.push(null);
        }
    }

    return out;
}

export function Pagination({
    pagination,
    href,
    query,
}: {
    pagination: PaginationData;
    href: string;
    query: Record<string, string>;
}) {
    const { page, per_page: perPage, total } = pagination;
    const last = Math.max(1, Math.ceil(total / Math.max(1, perPage)));
    const from = total === 0 ? 0 : (page - 1) * perPage + 1;
    const to = Math.min(total, page * perPage);
    const link = (p: number) => withQuery(href, { ...query, page: p === 1 ? undefined : p });
    const step = 'sk-btn sk-btn-secondary px-2 py-1.5';

    return (
        <nav aria-label="Pagination" className="flex flex-col items-center justify-between gap-3 sm:flex-row">
            <p className="text-sm text-muted">
                Showing <span className="font-medium text-ink tabular-nums">{from}</span>–
                <span className="font-medium text-ink tabular-nums">{to}</span> of{' '}
                <span className="font-medium text-ink tabular-nums">{total}</span>
            </p>
            {last > 1 && (
                <ul className="flex items-center gap-1">
                    <li>
                        {page > 1 ? (
                            <Link href={link(page - 1)} preserveScroll className={step} aria-label="Previous page" rel="prev">
                                <Icon name="chevronLeft" />
                            </Link>
                        ) : (
                            <span className={`${step} opacity-50`} aria-hidden="true">
                                <Icon name="chevronLeft" />
                            </span>
                        )}
                    </li>
                    {pages(page, last).map((p, i) =>
                        p === null ? (
                            <li key={`gap-${i}`} className="px-1 text-subtle" aria-hidden="true">
                                …
                            </li>
                        ) : (
                            <li key={p}>
                                <Link
                                    href={link(p)}
                                    preserveScroll
                                    aria-current={p === page ? 'page' : undefined}
                                    aria-label={`Page ${p}`}
                                    className={`inline-flex h-8 min-w-8 items-center justify-center rounded-md px-2 text-sm tabular-nums transition-colors ${
                                        p === page ? 'bg-accent font-medium text-accent-ink' : 'text-muted hover:bg-sunken hover:text-ink'
                                    }`}
                                >
                                    {p}
                                </Link>
                            </li>
                        ),
                    )}
                    <li>
                        {page < last ? (
                            <Link href={link(page + 1)} preserveScroll className={step} aria-label="Next page" rel="next">
                                <Icon name="chevronRight" />
                            </Link>
                        ) : (
                            <span className={`${step} opacity-50`} aria-hidden="true">
                                <Icon name="chevronRight" />
                            </span>
                        )}
                    </li>
                </ul>
            )}
        </nav>
    );
}
