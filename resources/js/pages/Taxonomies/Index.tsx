import { Link, router, usePage } from '@inertiajs/react';
import { useEffect, useRef, useState } from 'react';
import { EmptyState } from '../../components/EmptyState';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { Pagination } from '../../components/Pagination';
import { useCan } from '../../lib/can';
import { formatDateTime, formatRelative } from '../../lib/dates';
import { cpUrl } from '../../lib/paths';
import type { TaxonomiesIndexProps, TermFilters } from '../../types';

/** A taxonomy's terms: searchable, sortable by title, slug, or entry count. */
export default function TaxonomiesIndex() {
    const { skriveri, taxonomy, terms, filters, pagination } = usePage<TaxonomiesIndexProps>().props;
    const base = skriveri.path;
    const href = cpUrl(base, 'taxonomies', taxonomy.handle);
    const createHref = cpUrl(base, 'taxonomies', taxonomy.handle, 'terms', 'create');
    const canEdit = useCan().taxonomy(taxonomy.handle).edit;

    const [search, setSearch] = useState(filters.search ?? '');
    const pending = useRef<number | undefined>(undefined);
    const latest = useRef({ search, filters });
    latest.current = { search, filters };

    // Filtering and sorting start again from the first page and replace the
    // history entry, so Back leaves the list rather than undoing each change.
    const visit = (next: Partial<TermFilters>) => {
        window.clearTimeout(pending.current);
        const merged = { ...latest.current.filters, search: latest.current.search, ...next };
        router.get(href, queryOf(merged), { preserveState: true, preserveScroll: true, replace: true });
    };

    useEffect(() => {
        if (search.trim() === (latest.current.filters.search ?? '')) {
            return;
        }
        pending.current = window.setTimeout(() => visit({ search }), 300);

        return () => window.clearTimeout(pending.current);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [search]);

    const sortBy = (sort: TermFilters['sort']) => {
        const direction = filters.sort === sort ? (filters.direction === 'asc' ? 'desc' : 'asc') : sort === 'count' ? 'desc' : 'asc';
        visit({ sort, direction });
    };

    const header = (sort: TermFilters['sort'], label: string, className = '') => {
        const current = filters.sort === sort;

        return (
            <th scope="col" aria-sort={current ? (filters.direction === 'asc' ? 'ascending' : 'descending') : undefined} className={`px-4 py-2.5 font-medium ${className}`}>
                <button type="button" onClick={() => sortBy(sort)} className={`inline-flex items-center gap-1 rounded hover:text-ink ${current ? 'text-ink' : ''}`}>
                    {label}
                    <Icon
                        name="chevronDown"
                        className={`size-3.5 transition-transform ${current ? '' : 'opacity-0'} ${current && filters.direction === 'asc' ? 'rotate-180' : ''}`}
                    />
                    <span className="sr-only">{current ? `, sorted ${filters.direction === 'asc' ? 'ascending' : 'descending'}` : ', sort'}</span>
                </button>
            </th>
        );
    };

    return (
        <Layout
            title={taxonomy.title}
            breadcrumbs={[{ label: 'Dashboard', href: cpUrl(base) }, { label: taxonomy.title }]}
            actions={
                canEdit && (
                    <Link href={createHref} className="sk-btn sk-btn-primary">
                        <Icon name="plus" />
                        New term
                    </Link>
                )
            }
        >
            <div className="sk-card overflow-hidden">
                <div className="flex flex-col gap-3 border-b border-line p-3 sm:flex-row sm:items-center sm:justify-between">
                    <form
                        role="search"
                        className="relative w-full sm:max-w-xs"
                        onSubmit={(event) => {
                            event.preventDefault();
                            visit({ search });
                        }}
                    >
                        <label htmlFor="term-search" className="sr-only">
                            Search {taxonomy.title}
                        </label>
                        <Icon name="search" className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-subtle" />
                        <input
                            id="term-search"
                            type="search"
                            value={search}
                            onChange={(event) => setSearch(event.target.value)}
                            placeholder="Search terms"
                            autoComplete="off"
                            className="sk-input pl-9"
                        />
                    </form>
                    <p className="px-1 text-xs text-muted">
                        {pagination.total === 1 ? '1 term' : `${pagination.total} terms`}
                        {taxonomy.route && (
                            <>
                                {' '}
                                · on the site at <code className="font-mono">{taxonomy.route}</code>
                            </>
                        )}
                    </p>
                </div>

                {terms.length === 0 ? (
                    filters.search ? (
                        <EmptyState icon="search" title="No terms match">
                            <p>Try a different search.</p>
                            <button
                                type="button"
                                className="sk-btn sk-btn-secondary mt-4"
                                onClick={() => {
                                    setSearch('');
                                    visit({ search: '' });
                                }}
                            >
                                Clear search
                            </button>
                        </EmptyState>
                    ) : (
                        <EmptyState icon="tag" title={`No ${taxonomy.title.toLowerCase()} yet`}>
                            <p>Terms appear here when an entry uses one{canEdit ? ', or when you create one' : ''}.</p>
                            {canEdit && (
                                <Link href={createHref} className="sk-btn sk-btn-primary mt-4">
                                    <Icon name="plus" />
                                    Create the first term
                                </Link>
                            )}
                        </EmptyState>
                    )
                ) : (
                    <div className="overflow-x-auto">
                        <table className="w-full text-left text-sm">
                            <thead className="border-b border-line bg-sunken/60 text-xs font-medium text-muted">
                                <tr>
                                    {header('title', 'Title')}
                                    {header('slug', 'Slug', 'hidden md:table-cell')}
                                    {header('count', 'Entries', 'text-right')}
                                    <th scope="col" className="hidden px-4 py-2.5 text-right font-medium sm:table-cell">
                                        Updated
                                    </th>
                                </tr>
                            </thead>
                            <tbody className="divide-y divide-line">
                                {terms.map((term) => (
                                    <tr key={term.slug} className="group relative transition-colors hover:bg-sunken/60">
                                        <td className="w-full max-w-0 px-4 py-3 md:w-1/2">
                                            <Link
                                                href={cpUrl(base, 'taxonomies', taxonomy.handle, term.slug)}
                                                className="block truncate rounded font-medium text-ink after:absolute after:inset-0 group-hover:text-accent focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:-outline-offset-2 focus-visible:after:outline-accent"
                                            >
                                                {term.title}
                                            </Link>
                                            <span className="block truncate font-mono text-xs text-subtle md:hidden">{term.slug}</span>
                                        </td>
                                        <td className="hidden px-4 py-3 font-mono text-xs whitespace-nowrap text-muted md:table-cell">{term.slug}</td>
                                        <td className="px-4 py-3 text-right whitespace-nowrap tabular-nums">
                                            {term.count === 0 ? <span className="text-subtle">0</span> : <span className="text-ink">{term.count}</span>}
                                        </td>
                                        <td className="hidden px-4 py-3 text-right whitespace-nowrap text-muted sm:table-cell">
                                            {term.updated_at ? (
                                                <time dateTime={term.updated_at} title={formatDateTime(term.updated_at)}>
                                                    {formatRelative(term.updated_at)}
                                                </time>
                                            ) : (
                                                <span className="text-subtle" title="This term has no title or fields of its own yet; entries use it.">
                                                    —
                                                </span>
                                            )}
                                        </td>
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    </div>
                )}

                {pagination.total > pagination.per_page && (
                    <div className="border-t border-line px-4 py-3">
                        <Pagination pagination={pagination} href={href} query={queryOf(filters)} />
                    </div>
                )}
            </div>
        </Layout>
    );
}

/** The query string of a set of filters, leaving out the defaults. */
function queryOf(filters: TermFilters): Record<string, string> {
    const query: Record<string, string> = {};
    if (filters.search?.trim()) query.search = filters.search.trim();
    if (filters.sort && filters.sort !== 'title') query.sort = filters.sort;
    if (filters.direction === 'desc') query.direction = 'desc';

    return query;
}
