import { router } from '@inertiajs/react';
import { useCallback, useEffect, useId, useState } from 'react';
import { ApiError } from '../lib/api';
import { formatDateTime, formatEntryDate, formatRelative } from '../lib/dates';
import { actionLabels, fetchHistory, fetchRevision, restoreRevision } from '../lib/revisions';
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
                        <li key={revision.id}>
                            <button
                                type="button"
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
            <RevisionDialog base={base} id={open} unsaved={unsaved} onClose={() => setOpen(null)} />
        </section>
    );
}

/**
 * One revision compared with the current version or the one before it,
 * with Restore and a confirm step.
 */
export function RevisionDialog({ base, id, unsaved = false, onClose }: { base: string; id: string | null; unsaved?: boolean; onClose: () => void }) {
    const [against, setAgainst] = useState<'current' | 'previous'>('current');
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
        restoreRevision(base, id, message)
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
    }, [base, id, message, onClose, restoring]);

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
                                    {[byline(revision), revision.message ? `“${revision.message}”` : ''].filter(Boolean).join(' · ')}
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
                                <div className="inline-grid grid-cols-2 rounded-lg bg-sunken p-0.5 ring-1 ring-line ring-inset">
                                    {(
                                        [
                                            ['current', 'With the current version'],
                                            ['previous', 'With the version before'],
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

const changeLabels: Record<FieldChange['change'], string> = { added: 'Added', removed: 'Removed', changed: 'Changed' };

/** One field's change: its old and new values, or a line diff for long text. */
function ChangeView({ change }: { change: FieldChange }) {
    return (
        <div className="rounded-lg border border-line">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line bg-sunken/60 px-3 py-1.5">
                <span className="text-sm font-medium text-ink">
                    {change.label}
                    {change.type === null && <span className="ml-1.5 text-xs font-normal text-muted">(no longer in the blueprint)</span>}
                </span>
                <span className="text-xs text-muted">{changeLabels[change.change]}</span>
            </div>
            {change.lines ? (
                <LineDiff lines={change.lines} />
            ) : change.items ? (
                <ItemDiff change={change} items={change.items} />
            ) : (
                <dl className="grid gap-px text-sm sm:grid-cols-2">
                    <div className="min-w-0 px-3 py-2">
                        <dt className="text-xs text-muted">Before</dt>
                        <dd className={`mt-0.5 break-words ${change.change === 'added' ? 'text-subtle italic' : 'text-ink line-through decoration-danger/50'}`}>
                            {showValue(change.old, change)}
                        </dd>
                    </div>
                    <div className="min-w-0 border-t border-line px-3 py-2 sm:border-t-0 sm:border-l">
                        <dt className="text-xs text-muted">After</dt>
                        <dd className={`mt-0.5 break-words ${change.change === 'removed' ? 'text-subtle italic' : 'font-medium text-ink'}`}>{showValue(change.new, change)}</dd>
                    </div>
                </dl>
            )}
        </div>
    );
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
    if (typeof value === 'object') {
        return JSON.stringify(value);
    }

    return String(value);
}
