import { Link, router, usePage } from '@inertiajs/react';
import { useEffect, useRef, useState } from 'react';
import { EmptyState } from '../../components/EmptyState';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { Pagination } from '../../components/Pagination';
import { StatusBadge } from '../../components/StatusBadge';
import { useCan } from '../../lib/can';
import { formatDateTime, formatEntryDate, formatRelative } from '../../lib/dates';
import { cpUrl } from '../../lib/paths';
import type { EntriesIndexProps, Filters } from '../../types';

const statuses: { value: Filters['status']; label: string }[] = [
    { value: '', label: 'All' },
    { value: 'published', label: 'Published' },
    { value: 'draft', label: 'Drafts' },
];

export default function EntriesIndex() {
    const { skriveri, collection, entries, filters, pagination } = usePage<EntriesIndexProps>().props;
    const base = skriveri.path;
    const href = cpUrl(base, 'collections', collection.handle);
    const createHref = cpUrl(base, 'collections', collection.handle, 'create');
    const canCreate = useCan().collection(collection.handle).create;

    const [search, setSearch] = useState(filters.search ?? '');
    const [fullText, setFullText] = useState(filters.full_text ?? false);
    const status = filters.status ?? '';
    const filtered = (filters.search ?? '') !== '' || status !== '';

    // Filtering starts again from the first page and replaces the history
    // entry, so Back leaves the list rather than undoing each keystroke.
    const pending = useRef<number | undefined>(undefined);
    const latest = useRef({ search, status, filters, fullText });
    latest.current = { search, status, filters, fullText };
    const visit = (next: Partial<Filters>) => {
        window.clearTimeout(pending.current);
        const s = next.search ?? latest.current.search;
        const st = next.status ?? latest.current.status;
        const query: Record<string, string> = {};
        if (s.trim() !== '') query.search = s.trim();
        if (st !== '') query.status = st;
        if (next.full_text ?? latest.current.fullText) query.full_text = '1';
        router.get(href, query, { preserveState: true, preserveScroll: true, replace: true });
    };

    // Search as the user types, once they pause.
    useEffect(() => {
        if (search.trim() === (latest.current.filters.search ?? '')) {
            return;
        }
        pending.current = window.setTimeout(() => visit({ search }), 300);

        return () => window.clearTimeout(pending.current);
    }, [search]);

    const query: Record<string, string> = {};
    if (filters.search) query.search = filters.search;
    if (status) query.status = status;
    if (filters.full_text) query.full_text = '1';

    return (
        <Layout
            title={collection.title}
            breadcrumbs={[{ label: 'Dashboard', href: cpUrl(base) }, { label: collection.title }]}
            actions={
                <>
                    {collection.tree && (
                        <Link href={cpUrl(base, 'collections', collection.handle, 'tree')} className="sk-btn sk-btn-secondary">
                            <Icon name="list" />
                            Page tree
                        </Link>
                    )}
                    {collection.revisions && (
                        <Link href={cpUrl(base, 'collections', collection.handle, 'entries', 'deleted')} className="sk-btn sk-btn-secondary">
                            <Icon name="trash" />
                            Deleted<span className="max-sm:sr-only"> entries</span>
                        </Link>
                    )}
                    {canCreate && (
                        <Link href={createHref} className="sk-btn sk-btn-primary">
                            <Icon name="plus" />
                            New entry
                        </Link>
                    )}
                </>
            }
        >
            <div className="sk-card overflow-hidden">
                <div className="flex flex-col gap-3 border-b border-line p-3 sm:flex-row sm:flex-wrap sm:items-center sm:justify-between">
                    <form
                        role="search"
                        className="relative w-full sm:max-w-xs"
                        onSubmit={(event) => {
                            event.preventDefault();
                            visit({ search });
                        }}
                    >
                        <label htmlFor="entry-search" className="sr-only">
                            Search {collection.title}
                        </label>
                        <Icon name="search" className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-subtle" />
                        <input
                            id="entry-search"
                            type="search"
                            value={search}
                            onChange={(event) => setSearch(event.target.value)}
                            placeholder={fullText ? 'Match all words' : 'Search entries'}
                            autoComplete="off"
                            className="sk-input pl-9"
                        />
                    </form>
                    <label className="flex cursor-pointer items-center gap-2 text-sm font-medium">
                        <input
                            className="size-4 accent-accent"
                            type="checkbox"
                            checked={fullText}
                            onChange={(event) => {
                                setFullText(event.target.checked);
                                visit({ full_text: event.target.checked });
                            }}
                        />
                        Full text
                    </label>
                    <div role="group" aria-label="Filter by status" className="inline-flex self-start rounded-lg bg-sunken p-0.5 ring-1 ring-line ring-inset sm:self-auto">
                        {statuses.map((option) => {
                            const active = status === option.value;

                            return (
                                <button
                                    key={option.value || 'all'}
                                    type="button"
                                    aria-pressed={active}
                                    onClick={() => visit({ status: option.value })}
                                    className={`rounded-md px-3 py-1 text-sm transition-colors ${
                                        active ? 'bg-surface font-medium text-ink shadow-xs ring-1 ring-line' : 'text-muted hover:text-ink'
                                    }`}
                                >
                                    {option.label}
                                </button>
                            );
                        })}
                    </div>
                </div>

                {entries.length === 0 ? (
                    filtered ? (
                        <EmptyState icon="search" title="No entries match">
                            <p>Try a different search or status.</p>
                            <button
                                type="button"
                                className="sk-btn sk-btn-secondary mt-4"
                                onClick={() => {
                                    setSearch('');
                                    setFullText(false);
                                    visit({ search: '', status: '', full_text: false });
                                }}
                            >
                                Clear filters
                            </button>
                        </EmptyState>
                    ) : (
                        <EmptyState icon="file" title={`No entries in ${collection.title} yet`}>
                            {canCreate ? (
                                <>
                                    <p>Entries you create appear here.</p>
                                    <Link href={createHref} className="sk-btn sk-btn-primary mt-4">
                                        <Icon name="plus" />
                                        Create the first entry
                                    </Link>
                                </>
                            ) : (
                                <p>Entries appear here once someone creates them.</p>
                            )}
                        </EmptyState>
                    )
                ) : (
                    <div className="overflow-x-auto">
                        <table className="w-full text-left text-sm">
                            <thead className="border-b border-line bg-sunken/60 text-xs font-medium text-muted">
                                <tr>
                                    <th scope="col" className="px-4 py-2.5 font-medium">
                                        Title
                                    </th>
                                    <th scope="col" className="px-4 py-2.5 font-medium">
                                        Status
                                    </th>
                                    {collection.dated && (
                                        <th scope="col" className="hidden px-4 py-2.5 font-medium md:table-cell">
                                            Date
                                        </th>
                                    )}
                                    <th scope="col" className="hidden px-4 py-2.5 text-right font-medium sm:table-cell">
                                        Updated
                                    </th>
                                </tr>
                            </thead>
                            <tbody className="divide-y divide-line">
                                {entries.map((entry) => (
                                    <tr key={entry.id} className="group relative transition-colors hover:bg-sunken/60">
                                        <td className="w-full max-w-0 px-4 py-3 md:w-1/2">
                                            <Link
                                                href={cpUrl(base, 'collections', collection.handle, entry.id)}
                                                className="block truncate rounded font-medium text-ink after:absolute after:inset-0 group-hover:text-accent focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:-outline-offset-2 focus-visible:after:outline-accent"
                                            >
                                                {entry.title || entry.slug}
                                            </Link>
                                            <span className="block truncate font-mono text-xs text-subtle">{entry.slug}</span>
                                        </td>
                                        <td className="w-px px-4 py-3 whitespace-nowrap">
                                            <StatusBadge status={entry.status} scheduled={entry.scheduled} date={entry.date} />
                                        </td>
                                        {collection.dated && (
                                            <td className="hidden px-4 py-3 whitespace-nowrap text-muted tabular-nums md:table-cell">
                                                {entry.date ? <time dateTime={entry.date}>{formatEntryDate(entry.date)}</time> : <span className="text-subtle">—</span>}
                                            </td>
                                        )}
                                        <td className="hidden px-4 py-3 text-right whitespace-nowrap text-muted sm:table-cell">
                                            <time dateTime={entry.updated_at} title={formatDateTime(entry.updated_at)}>
                                                {formatRelative(entry.updated_at)}
                                            </time>
                                        </td>
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    </div>
                )}

                {pagination.total > 0 && (
                    <div className="border-t border-line px-4 py-3">
                        <Pagination pagination={pagination} href={href} query={query} />
                    </div>
                )}
            </div>
        </Layout>
    );
}
