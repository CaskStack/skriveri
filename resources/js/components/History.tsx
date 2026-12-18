import { router } from '@inertiajs/react';
import { useCallback, useEffect, useId, useState } from 'react';
import { ApiError } from '../lib/api';
import { formatDateTime, formatEntryDate, formatRelative } from '../lib/dates';
import { actionLabels, fetchHistory, fetchRevision, restoreRevision } from '../lib/revisions';
import { blockWording, ordinal } from '../lib/structured';
import type { DiffLine, FieldChange, Revision, RevisionPage, RevisionShow } from '../types';
import { Dialog } from './Dialog';
import { Icon } from './Icon';

const actionTones: Record<string, string> = {
    created: 'bg-accent-soft text-accent',
    published: 'bg-success-soft text-success',
    unpublished: 'bg-warning-soft text-warning',
    restored: 'bg-accent-soft text-accent',
    deleted: 'bg-danger-soft text-danger',
    updated: 'bg-sunken text-muted',
};

/** A revision's action as a small badge. */
export function ActionBadge({ action }: { action: string }) {
    return (
        <span className={`inline-flex shrink-0 items-center rounded-full px-2 py-0.5 text-xs font-medium ${actionTones[action] ?? actionTones.updated}`}>
            {actionLabels[action] ?? action}
        </span>
    );
}

/** Who made a change, worded for people; null when it isn't known. */
export function actorName(revision: Revision): string | null {
    return revision.actor?.name || revision.actor?.id || null;
}

/** "by <author>", or nothing when the author isn't known. */
export function byline(revision: Revision): string {
    const name = actorName(revision);

    return name ? `by ${name}` : '';
}

/**
 * The History panel of an entry's or a global set's edit page: its
 * revisions, newest first, a page at a time. Choosing one opens it compared
 * with the current version, where it can be restored.
 */
export function HistoryPanel({ base, url, unsaved = false }: { base: string; url: string; unsaved?: boolean }) {
    const [page, setPage] = useState(1);
    const [data, setData] = useState<RevisionPage | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [pinned, setPinned] = useState<Revision | null>(null);
    const [open, setOpen] = useState<string | null>(null);
    const headingId = useId();

    useEffect(() => {
        const controller = new AbortController();
        setError(null);
        fetchHistory(url, page, controller.signal)
            .then(setData)
            .catch((err: unknown) => {
                if (err instanceof DOMException && err.name === 'AbortError') return;
                setError(err instanceof ApiError ? err.message : 'The history couldn’t be loaded.');
            });

        return () => controller.abort();
    }, [url, page]);

    const last = data ? Math.max(1, Math.ceil(data.pagination.total / Math.max(1, data.pagination.per_page))) : 1;

    return (
        <section aria-labelledby={headingId} className="sk-card p-5">
            <h2 id={headingId} className="flex items-center justify-between gap-2 text-sm font-semibold text-ink">
                History
                {data && data.pagination.total > 0 && (
                    <span className="text-xs font-normal text-muted tabular-nums">
                        {data.pagination.total} {data.pagination.total === 1 ? 'version' : 'versions'}
                    </span>
                )}
            </h2>
            {pinned && (
                <div role="status" className="mt-3 space-y-1 rounded-lg bg-sunken p-3 text-xs text-muted">
                    <p>Choose another version to compare with {formatDateTime(pinned.created_at)}{pinned.message ? ` · ${pinned.message}` : ''}.</p>
                    <button type="button" className="font-medium text-accent underline" onClick={() => setPinned(null)}>Cancel comparison</button>
                </div>
            )}
            {error ? (
                <p role="alert" className="mt-3 text-sm text-danger">
                    {error}
                </p>
            ) : data === null ? (
                <p className="mt-3 text-sm text-muted" aria-live="polite">
                    Loading…
                </p>
            ) : data.revisions.length === 0 ? (
                <p className="mt-3 text-sm text-muted">No changes recorded yet. Each save from now on is kept here.</p>
            ) : (
                <ol className="-mx-2 mt-2 space-y-0.5">
                    {data.revisions.map((revision) => (
                        <li key={revision.id} className="flex items-start gap-1">
                            {data.pagination.total > 1 && (
                                <label className="flex cursor-pointer p-2" title="Select a version for comparison">
                                    <input
                                        type="checkbox"
                                        className="size-4 accent-accent"
                                        aria-label={`Select for comparison, ${formatDateTime(revision.created_at)}${revision.message ? ': ' + revision.message : ''}`}
                                        checked={pinned?.id === revision.id}
                                        onChange={() => {
                                            if (pinned && pinned.id !== revision.id) setOpen(revision.id);
                                            else setPinned(pinned ? null : revision);
                                        }}
                                    />
                                </label>
                            )}
                            <button
                                type="button"
                                disabled={pinned?.id === revision.id}
                                onClick={() => setOpen(revision.id)}
                                className="w-full rounded-lg px-2 py-2 text-left transition-colors hover:bg-sunken focus-visible:outline-2 focus-visible:outline-accent"
                                aria-label={`${actionLabels[revision.action] ?? revision.action}${actorName(revision) ? ` by ${actorName(revision)}` : ''}, ${formatDateTime(revision.created_at)}${revision.message ? `: ${revision.message}` : ''}. Compare and restore.`}
                            >
                                <span className="flex items-center justify-between gap-2">
                                    <ActionBadge action={revision.action} />
                                    <time dateTime={revision.created_at} title={formatDateTime(revision.created_at)} className="text-xs text-subtle">
                                        {formatRelative(revision.created_at)}
                                    </time>
                                </span>
                                {revision.message && <span className="mt-1 block text-sm break-words text-ink">{revision.message}</span>}
                                {actorName(revision) && <span className="mt-0.5 block truncate text-xs text-muted">{byline(revision)}</span>}
                            </button>
                        </li>
                    ))}
                </ol>
            )}
            {data && last > 1 && (
                <nav aria-label="History pages" className="mt-3 flex items-center justify-between gap-2 border-t border-line pt-3">
                    <button type="button" className="sk-btn sk-btn-secondary px-2 py-1" disabled={page <= 1} onClick={() => setPage(page - 1)} aria-label="Newer changes">
                        <Icon name="chevronLeft" />
                    </button>
                    <span className="text-xs text-muted tabular-nums">
                        Page {page} of {last}
                    </span>
                    <button type="button" className="sk-btn sk-btn-secondary px-2 py-1" disabled={page >= last} onClick={() => setPage(page + 1)} aria-label="Older changes">
                        <Icon name="chevronRight" />
                    </button>
                </nav>
            )}
            <RevisionDialog key={open} base={base} id={open} comparison={pinned} unsaved={unsaved} onClose={() => setOpen(null)} />
        </section>
    );
}

/**
 * One revision compared with the current version, its predecessor or a selected revision,
 * with Restore and a confirm step.
 */
export function RevisionDialog({ base, id, comparison, unsaved = false, onClose }: { base: string; id: string | null; comparison?: Revision | null; unsaved?: boolean; onClose: () => void }) {
    const [against, setAgainst] = useState(comparison?.id ?? 'current');
    const [shown, setShown] = useState<RevisionShow | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [confirming, setConfirming] = useState(false);
    const [message, setMessage] = useState('');
    const [restoring, setRestoring] = useState(false);
    const [restoreError, setRestoreError] = useState<{ message: string; link?: { href: string; label: string } } | null>(null);
    const titleId = useId();
    const descriptionId = useId();
    const messageId = useId();

    useEffect(() => {
        if (id === null) {
            setShown(null);
            setConfirming(false);
            setMessage('');
            setRestoreError(null);
            setAgainst('current');
            return;
        }
        const controller = new AbortController();
        setError(null);
        setShown(null);
        fetchRevision(base, id, against, controller.signal)
            .then(setShown)
            .catch((err: unknown) => {
                if (err instanceof DOMException && err.name === 'AbortError') return;
                setError(err instanceof ApiError ? err.message : 'The revision couldn’t be loaded.');
            });

        return () => controller.abort();
    }, [base, id, against]);

    const restore = useCallback(() => {
        if (id === null || restoring) return;
        setRestoring(true);
        setRestoreError(null);
        restoreRevision(base, id, message, shown?.current_version ?? '')
            .then((result) => {
                onClose();
                router.visit(result.redirect, { preserveScroll: false });
            })
            .catch((err: unknown) => {
                if (err instanceof ApiError) {
                    setRestoreError({ message: err.message, link: takenBy(err) });
                } else {
                    setRestoreError({ message: 'The version couldn’t be restored. Try again.' });
                }
            })
            .finally(() => setRestoring(false));
    }, [base, id, message, onClose, restoring, shown]);

    const revision = shown?.revision;
    const diff = shown?.diff;
    const deleted = revision?.action === 'deleted';
    const canRestore = !unsaved && shown?.can_restore === true;

    return (
        <Dialog open={id !== null} onClose={onClose} labelledBy={titleId} describedBy={descriptionId} size="lg">
            <div className="flex max-h-[calc(100dvh-2rem)] flex-col">
                <header className="flex items-start justify-between gap-3 border-b border-line p-4 sm:p-5">
                    <div className="min-w-0">
                        <h2 id={titleId} className="flex flex-wrap items-center gap-2 text-base font-semibold">
                            {revision ? <ActionBadge action={revision.action} /> : null}
                            <span>{revision ? formatDateTime(revision.created_at) : 'Revision'}</span>
                        </h2>
                        <p id={descriptionId} className="mt-1 text-sm break-words text-muted">
                            {revision ? (
                                <>
                                    {[revision.message ?? '', byline(revision)].filter(Boolean).join(' · ')}
                                </>
                            ) : (
                                'Loading…'
                            )}
                        </p>
                    </div>
                    <button type="button" className="sk-btn sk-btn-ghost -mt-1 -mr-2 px-2" onClick={onClose} aria-label="Close">
                        <Icon name="close" />
                    </button>
                </header>

                <div className="min-h-0 flex-1 overflow-y-auto p-4 sm:p-5">
                    {error ? (
                        <p role="alert" className="text-sm text-danger">
                            {error}
                        </p>
                    ) : !diff ? (
                        <p className="text-sm text-muted">Loading…</p>
                    ) : (
                        <>
                            <fieldset className="mb-4">
                                <legend className="mb-1.5 text-xs font-medium text-muted">Compare</legend>
                                <div className="flex flex-wrap rounded-lg bg-sunken p-0.5 ring-1 ring-line ring-inset">
                                    {(
                                        [
                                            ['current', 'With the current version'],
                                            ['previous', 'With the version before'],
                                            ...(comparison ? [[comparison.id, `With ${formatDateTime(comparison.created_at)}${comparison.message ? ' · ' + comparison.message : ''}`]] : []),
                                        ] as const
                                    ).map(([value, label]) => (
                                        <label
                                            key={value}
                                            className={`cursor-pointer rounded-md px-2.5 py-1.5 text-center text-xs transition-colors has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-accent sm:text-sm ${
                                                against === value ? 'bg-surface font-medium text-ink shadow-xs ring-1 ring-line' : 'text-muted hover:text-ink'
                                            }`}
                                        >
                                            <input type="radio" name="against" value={value} checked={against === value} onChange={() => setAgainst(value)} className="sr-only" />
                                            {label}
                                        </label>
                                    ))}
                                </div>
                            </fieldset>
                            <DiffSummary show={shown} />
                            {diff.changes.length > 0 && (
                                <ul className="mt-3 space-y-3">
                                    {diff.changes.map((change) => (
                                        <li key={change.field}>
                                            <ChangeView change={change} />
                                        </li>
                                    ))}
                                </ul>
                            )}
                        </>
                    )}
                </div>

                {shown && (
                    <footer className="border-t border-line bg-sunken px-4 py-3 sm:px-5">
                        {restoreError && (
                            <div role="alert" className="mb-3 rounded-lg border border-danger/30 bg-danger-soft p-3 text-sm text-ink">
                                <p>{restoreError.message}</p>
                                {restoreError.link && (
                                    <a href={restoreError.link.href} className="mt-1 inline-block font-medium text-accent hover:text-accent-hover">
                                        {restoreError.link.label}
                                    </a>
                                )}
                            </div>
                        )}
                        {confirming ? (
                            <div className="space-y-3">
                                <p className="text-sm text-ink">
                                    {deleted
                                        ? 'Restore this entry as it was when it was deleted? It comes back with its slug and status.'
                                        : 'Restore this version? It replaces the current one, which stays in the history.'}
                                </p>
                                <div>
                                    <label htmlFor={messageId} className="mb-1 block text-xs font-medium text-muted">
                                        Why? <span className="font-normal">(optional)</span>
                                    </label>
                                    <input
                                        id={messageId}
                                        className="sk-input"
                                        value={message}
                                        maxLength={500}
                                        onChange={(event) => setMessage(event.target.value)}
                                        placeholder="Undo the accidental rewrite"
                                        autoFocus
                                        onKeyDown={(event) => {
                                            if (event.key === 'Enter') {
                                                event.preventDefault();
                                                restore();
                                            }
                                        }}
                                    />
                                </div>
                                <div className="flex flex-wrap justify-end gap-2">
                                    <button type="button" className="sk-btn sk-btn-secondary" onClick={() => setConfirming(false)} disabled={restoring}>
                                        Back
                                    </button>
                                    <button type="button" className="sk-btn sk-btn-primary" onClick={restore} disabled={restoring}>
                                        {restoring ? 'Restoring…' : deleted ? 'Restore entry' : 'Restore this version'}
                                    </button>
                                </div>
                            </div>
                        ) : (
                            <div className="flex flex-wrap items-center justify-end gap-2">
                                {!canRestore && (
                                    <p className="mr-auto text-xs text-muted">
                                        {shown.can_restore
                                            ? 'Save or discard your unsaved changes before restoring a version.'
                                            : 'Your roles don’t allow the change restoring this version makes.'}
                                    </p>
                                )}
                                <button type="button" className="sk-btn sk-btn-secondary" onClick={onClose}>
                                    Close
                                </button>
                                {canRestore && (
                                    <button type="button" className="sk-btn sk-btn-primary" onClick={() => setConfirming(true)}>
                                        <Icon name="refresh" />
                                        Restore…
                                    </button>
                                )}
                            </div>
                        )}
                    </footer>
                )}
            </div>
        </Dialog>
    );
}

/** For a restore refused with slug_taken, a link to the entry that has the slug now. */
export function takenBy(err: ApiError): { href: string; label: string } | undefined {
    const entry = err.body.entry as { edit_url?: string; title?: string; id?: string } | undefined;
    if (err.code !== 'slug_taken' || !entry?.edit_url) return undefined;

    return { href: entry.edit_url, label: `Open “${entry.title || entry.id}”` };
}

/** What the comparison shows, in a sentence. */
function DiffSummary({ show }: { show: RevisionShow }) {
    const { diff, revision } = show;
    const n = diff.changes.length;
    const fields = `${n} ${n === 1 ? 'field differs' : 'fields differ'}`;
    let text: string;
    if (diff.against === 'previous') {
        text = diff.older === null ? 'This is the first version recorded, so every value is shown as added.' : n === 0 ? 'This change saved the same values as the version before.' : `What this change did: ${fields}.`;
    } else if (diff.against !== 'current') {
        text = n === 0 ? 'The selected versions have the same values.' : `From the earlier version to the later one, ${fields}.`;
    } else if (diff.newer === null) {
        text = 'The entry has been deleted, so its values are compared with nothing.';
    } else {
        text = n === 0 ? 'This version is the same as the current one.' : `Going from this version to the current one, ${fields}.`;
    }

    return (
        <p className="text-sm text-muted">
            {text}
            {revision.action === 'deleted' && diff.against === 'current' ? ' Restoring brings it back.' : null}
        </p>
    );
}

const changeLabels: Record<FieldChange['change'], string> = { added: 'Added', removed: 'Removed', changed: 'Changed', moved: 'Moved' };

/** Whether a change is one of a grid's rows or a replicator's blocks. */
const isItem = (change: FieldChange) => change.type === 'row' || change.type === 'set';

/** A position from 0 as people count it: 0 is the 1st. */
const nth = (position: number | null | undefined) => (typeof position === 'number' ? ordinal(position + 1) : null);

/**
 * What happened to a list item, by where it was and where it is:
 * "Moved from 5th to 2nd", "Removed (was 3rd)", "Added as 4th", "Changed".
 */
function itemStatus(change: FieldChange): string {
    const from = nth(change.old_position);
    const to = nth(change.new_position);
    switch (change.change) {
        case 'moved':
            return `Moved from ${from} to ${to}`;
        case 'removed':
            return from ? `Removed (was ${from})` : 'Removed';
        case 'added':
            return to ? `Added as ${to}` : 'Added';
        default:
            return from && to && from !== to ? `Changed (was ${from})` : 'Changed';
    }
}

/** What identifies a change among its siblings: a list's items by what happened and both positions, since a removed and an added item can share a field. */
const changeKey = (change: FieldChange) => `${change.change}:${change.old_position ?? ''}:${change.new_position ?? ''}:${change.field}`;

/** A set's `enabled` key changing: the blueprint has no field for it, but it is not a stale field. */
const isVisibility = (change: FieldChange) => change.type === null && /\.enabled$/.test(change.field);

/** Whether a value holds other values: a group's or row's object, or a list of them. */
const isCompoundValue = (value: unknown): boolean => (typeof value === 'object' && value !== null && !Array.isArray(value)) || (Array.isArray(value) && value.some((v) => typeof v === 'object' && v !== null));

/** The labels above a nested change, which its own label continues: "Blocks › 2nd block (Image)". */
const trailOf = (change: FieldChange): string | null => {
    const trail = change.path_label === undefined ? undefined : blockWording(change.path_label);
    const own = blockWording(change.label);
    if (!trail || !trail.endsWith(own)) return null;

    return trail.slice(0, trail.length - own.length).replace(/\s*›\s*$/, '') || null;
};

/** One field's change: its old and new values, a line diff for long text, or the changes inside a compound field. */
function ChangeView({ change, nested = false }: { change: FieldChange; nested?: boolean }) {
    const compound = change.children !== undefined && change.children.length > 0;
    const label = isVisibility(change) ? 'Visibility' : blockWording(change.label);
    const trail = nested ? trailOf(change) : null;
    const item = isItem(change);

    return (
        <div className="rounded-lg border border-line">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line bg-sunken/60 px-3 py-1.5">
                <span className="text-sm font-medium text-ink">
                    {label}
                    {trail && <span className="sr-only"> in {trail}</span>}
                    {change.type === null && !isVisibility(change) && <span className="ml-1.5 text-xs font-normal text-muted">(no longer in the blueprint)</span>}
                </span>
                <span className="flex flex-wrap items-center gap-x-2 text-xs text-muted">
                    {change.summary && change.summary.old !== change.summary.new && (
                        <span>
                            {blockWording(change.summary.old ?? 'none')} <span aria-hidden="true">→</span>
                            <span className="sr-only"> became </span> {blockWording(change.summary.new ?? 'none')}
                        </span>
                    )}
                    {item ? itemStatus(change) : changeLabels[change.change]}
                </span>
            </div>
            {change.change === 'moved' ? (
                <details className="px-3 py-2 text-sm">
                    <summary className="cursor-pointer text-xs font-medium text-accent">Show its content (it did not change)</summary>
                    <div className="mt-1.5 text-ink">
                        <ValueView value={change.new} change={change} />
                    </div>
                </details>
            ) : compound ? (
                <CompoundChanges change={change} />
            ) : change.lines ? (
                <LineDiff lines={change.lines} />
            ) : change.items ? (
                <ItemDiff change={change} items={change.items} />
            ) : (
                <dl className="grid gap-px text-sm sm:grid-cols-2">
                    <div className="min-w-0 px-3 py-2">
                        <dt className="text-xs text-muted">Before</dt>
                        <dd className={`mt-0.5 break-words ${change.change === 'added' ? 'text-subtle italic' : 'text-ink'} ${change.change !== 'added' && !isCompoundValue(change.old) ? 'line-through decoration-danger/50' : ''}`}>
                            <ValueView value={change.old} change={change} />
                        </dd>
                    </div>
                    <div className="min-w-0 border-t border-line px-3 py-2 sm:border-t-0 sm:border-l">
                        <dt className="text-xs text-muted">After</dt>
                        <dd className={`mt-0.5 break-words ${change.change === 'removed' ? 'text-subtle italic' : 'text-ink'} ${change.change !== 'removed' && !isCompoundValue(change.new) ? 'font-medium' : ''}`}>
                            <ValueView value={change.new} change={change} />
                        </dd>
                    </div>
                </dl>
            )}
        </div>
    );
}

/** The changes inside a group, grid, or replicator, each shown as a change of its own. */
function CompoundChanges({ change }: { change: FieldChange }) {
    const children = change.children ?? [];

    return (
        <div className="p-2">
            <ul className="space-y-2" aria-label={`${blockWording(change.label)}: what changed inside`}>
                {children.map((child) => (
                    <li key={changeKey(child)}>
                        <ChangeView change={child} nested />
                    </li>
                ))}
            </ul>
        </div>
    );
}

const titleize = (key: string) => {
    const words = key.replace(/[_-]+/g, ' ').trim();

    return words.charAt(0).toUpperCase() + words.slice(1);
};

/** A value as people read it: text for a plain one, a readable tree for a group, row, set, or list of them. */
function ValueView({ value, change }: { value: unknown; change: FieldChange }) {
    if (isVisibility(change)) {
        return <>{value === false ? 'Hidden on the site' : 'Shown on the site'}</>;
    }
    if (isCompoundValue(value)) {
        return <ValueTree value={value} />;
    }

    return <>{showValue(value, change)}</>;
}

/** The values inside a compound value, labelled by their handles, without JSON. */
function ValueTree({ value }: { value: unknown }) {
    if (Array.isArray(value)) {
        if (!value.some((v) => typeof v === 'object' && v !== null)) {
            return <>{value.map((v) => String(v)).join(', ')}</>;
        }

        return (
            <ol className="list-decimal space-y-1 pl-5">
                {value.map((item, i) => (
                    <li key={i}>
                        <ValueTree value={item} />
                    </li>
                ))}
            </ol>
        );
    }
    if (typeof value === 'object' && value !== null) {
        const entries = Object.entries(value).filter(([, v]) => v !== null && v !== '' && !(Array.isArray(v) && v.length === 0));
        if (entries.length === 0) return <span className="text-subtle italic">(empty)</span>;

        return (
            <dl className="space-y-0.5">
                {entries.map(([key, v]) => (
                    <div key={key} className="flex flex-wrap gap-x-1.5">
                        <dt className="text-muted">{key === 'enabled' ? 'Visibility' : titleize(key)}:</dt>
                        <dd className="min-w-0">{key === 'enabled' && v === false ? 'Hidden on the site' : <ValueTree value={v} />}</dd>
                    </div>
                ))}
            </dl>
        );
    }
    if (typeof value === 'boolean') return <>{value ? 'On' : 'Off'}</>;

    return <>{String(value)}</>;
}

/** A list's items (such as a terms field's slugs): those kept, removed, and added. */
function ItemDiff({ change, items }: { change: FieldChange; items: NonNullable<FieldChange['items']> }) {
    const after = Array.isArray(change.new) ? change.new.map(String) : [];
    const kept = after.filter((item) => !items.added.includes(item));
    if (items.added.length === 0 && items.removed.length === 0) {
        return <p className="px-3 py-2 text-sm text-muted">Same items in a new order: {after.join(', ')}</p>;
    }

    return (
        <ul className="flex flex-wrap gap-1.5 px-3 py-2 text-sm" aria-label={`${change.label}: what changed`}>
            {items.removed.map((item) => (
                <li key={`-${item}`} className="rounded-md bg-danger-soft px-2 py-0.5 break-all text-ink line-through decoration-danger/60">
                    <span className="sr-only">Removed: </span>
                    {item}
                </li>
            ))}
            {items.added.map((item) => (
                <li key={`+${item}`} className="rounded-md bg-success-soft px-2 py-0.5 font-medium break-all text-ink">
                    <span aria-hidden="true">+ </span>
                    <span className="sr-only">Added: </span>
                    {item}
                </li>
            ))}
            {kept.map((item) => (
                <li key={`=${item}`} className="rounded-md bg-sunken px-2 py-0.5 break-all text-muted">
                    <span className="sr-only">Kept: </span>
                    {item}
                </li>
            ))}
        </ul>
    );
}

/** A long text's lines, removed and added ones marked, with unchanged runs folded. */
function LineDiff({ lines }: { lines: DiffLine[] }) {
    // Keep two unchanged lines either side of a change; fold the rest.
    const keep = lines.map((line, i) => line.op !== 'equal' || lines.slice(Math.max(0, i - 2), i + 3).some((l) => l.op !== 'equal'));
    const rows: (DiffLine | number)[] = [];
    for (let i = 0; i < lines.length; i++) {
        if (keep[i]) {
            rows.push(lines[i]);
            continue;
        }
        let j = i;
        while (j < lines.length && !keep[j]) j++;
        rows.push(j - i);
        i = j - 1;
    }

    return (
        <div className="overflow-x-auto py-1 font-mono text-xs leading-5">
            {rows.map((row, i) =>
                typeof row === 'number' ? (
                    <div key={i} className="px-3 text-subtle italic">
                        … {row} unchanged {row === 1 ? 'line' : 'lines'}
                    </div>
                ) : (
                    <div
                        key={i}
                        className={`flex gap-2 px-3 whitespace-pre-wrap ${row.op === 'delete' ? 'bg-danger-soft text-ink' : row.op === 'insert' ? 'bg-success-soft text-ink' : 'text-muted'}`}
                    >
                        <span aria-hidden="true" className="w-3 shrink-0 select-none">
                            {row.op === 'delete' ? '−' : row.op === 'insert' ? '+' : ' '}
                        </span>
                        <span className="sr-only">{row.op === 'delete' ? 'Removed: ' : row.op === 'insert' ? 'Added: ' : ''}</span>
                        <span className="min-w-0 break-words">{row.text === '' ? ' ' : row.text}</span>
                    </div>
                ),
            )}
        </div>
    );
}

/** A plain value as people read it. */
function showValue(value: unknown, change: FieldChange): string {
    if (value === null || value === undefined || value === '' || (Array.isArray(value) && value.length === 0)) {
        return '(empty)';
    }
    if (typeof value === 'boolean') {
        return value ? 'On' : 'Off';
    }
    if (Array.isArray(value)) {
        return value.map((v) => (typeof v === 'string' ? v : JSON.stringify(v))).join(', ');
    }
    if (typeof value === 'string') {
        if (change.field === 'date' && change.type === 'attribute') {
            return formatEntryDate(value);
        }
        if (change.type === 'date' && /T/.test(value)) {
            return formatDateTime(value);
        }
        if (change.field === 'status' && change.type === 'attribute') {
            return value === 'published' ? 'Published' : 'Draft';
        }

        return value;
    }

    return String(value);
}
