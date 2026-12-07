import { router, usePage } from '@inertiajs/react';
import { useState } from 'react';
import { Dialog } from '../../components/Dialog';
import { EmptyState } from '../../components/EmptyState';
import { RevisionDialog, actorName, byline, takenBy } from '../../components/History';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { ApiError } from '../../lib/api';
import { formatDateTime, formatRelative } from '../../lib/dates';
import { cpUrl } from '../../lib/paths';
import { restoreRevision } from '../../lib/revisions';
import type { EntriesDeletedProps, Revision } from '../../types';

/**
 * A collection's deleted entries: those deleted while its revisions were
 * on, each restorable as it was when it was deleted.
 */
export default function EntriesDeleted() {
    const { skriveri, collection, entries, can_restore: canRestore, now } = usePage<EntriesDeletedProps>().props;
    const base = skriveri.path;
    const indexHref = cpUrl(base, 'collections', collection.handle);
    const [viewing, setViewing] = useState<string | null>(null);
    const [confirm, setConfirm] = useState<Revision | null>(null);
    const at = new Date(now);

    return (
        <Layout
            title={`Deleted ${collection.title} entries`}
            breadcrumbs={[{ label: 'Dashboard', href: cpUrl(base) }, { label: collection.title, href: indexHref }, { label: 'Deleted entries' }]}
        >
            <div className="sk-card overflow-hidden">
                {entries.length === 0 ? (
                    <EmptyState icon="trash" title="No deleted entries">
                        <p>Entries deleted from {collection.title} appear here, and can be restored.</p>
                    </EmptyState>
                ) : (
                    <ul className="divide-y divide-line">
                        {entries.map((entry) => (
                            <li key={entry.id} className="flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between">
                                <div className="min-w-0">
                                    <p className="truncate font-medium text-ink">{entry.title || entry.slug}</p>
                                    <p className="mt-0.5 text-sm text-muted">
                                        <span className="font-mono text-xs">{entry.slug}</span>
                                        {' · '}
                                        Deleted{' '}
                                        <time dateTime={entry.created_at} title={formatDateTime(entry.created_at)}>
                                            {formatRelative(entry.created_at, at)}
                                        </time>
                                        {actorName(entry) && ` ${byline(entry)}`}
                                    </p>
                                    {entry.message && <p className="mt-1 text-sm break-words text-ink">“{entry.message}”</p>}
                                </div>
                                <div className="flex shrink-0 gap-2">
                                    <button type="button" className="sk-btn sk-btn-secondary" onClick={() => setViewing(entry.id)}>
                                        View<span className="sr-only"> “{entry.title || entry.slug}”</span>
                                    </button>
                                    {canRestore && (
                                        <button type="button" className="sk-btn sk-btn-primary" onClick={() => setConfirm(entry)}>
                                            <Icon name="refresh" />
                                            Restore<span className="sr-only"> “{entry.title || entry.slug}”</span>
                                        </button>
                                    )}
                                </div>
                            </li>
                        ))}
                    </ul>
                )}
            </div>
            {!canRestore && entries.length > 0 && (
                <p className="mt-3 px-1 text-sm text-muted">Restoring a deleted entry needs the “create {collection.handle} entries” permission.</p>
            )}
            <RevisionDialog base={base} id={viewing} onClose={() => setViewing(null)} />
            <RestoreDialog base={base} entry={confirm} onClose={() => setConfirm(null)} />
        </Layout>
    );
}

function RestoreDialog({ base, entry, onClose }: { base: string; entry: Revision | null; onClose: () => void }) {
    const [message, setMessage] = useState('');
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<{ message: string; link?: { href: string; label: string } } | null>(null);
    const name = entry ? entry.title || entry.slug : '';

    const close = () => {
        setMessage('');
        setError(null);
        onClose();
    };
    const restore = () => {
        if (!entry || busy) return;
        setBusy(true);
        setError(null);
        restoreRevision(base, entry.id, message)
            .then((result) => {
                close();
                router.visit(result.redirect);
            })
            .catch((err: unknown) => {
                setError(err instanceof ApiError ? { message: err.message, link: takenBy(err) } : { message: 'The entry couldn’t be restored. Try again.' });
            })
            .finally(() => setBusy(false));
    };

    return (
        <Dialog open={entry !== null} onClose={close} labelledBy="restore-title" describedBy="restore-description">
            <form
                onSubmit={(event) => {
                    event.preventDefault();
                    restore();
                }}
            >
                <div className="space-y-4 p-5">
                    <div>
                        <h2 id="restore-title" className="text-base font-semibold">
                            Restore this entry?
                        </h2>
                        <p id="restore-description" className="mt-1 text-sm text-muted">
                            “{name}” comes back as it was when it was deleted, with its slug and status.
                        </p>
                    </div>
                    <div>
                        <label htmlFor="restore-message" className="mb-1 block text-xs font-medium text-muted">
                            Why? <span className="font-normal">(optional)</span>
                        </label>
                        <input
                            id="restore-message"
                            className="sk-input"
                            value={message}
                            maxLength={500}
                            onChange={(event) => setMessage(event.target.value)}
                            placeholder="Deleted by mistake"
                            autoFocus
                        />
                    </div>
                    {error && (
                        <div role="alert" className="rounded-lg border border-danger/30 bg-danger-soft p-3 text-sm text-ink">
                            <p>{error.message}</p>
                            {error.link && (
                                <a href={error.link.href} className="mt-1 inline-block font-medium text-accent hover:text-accent-hover">
                                    {error.link.label}
                                </a>
                            )}
                        </div>
                    )}
                </div>
                <div className="flex justify-end gap-2 rounded-b-xl border-t border-line bg-sunken px-5 py-3">
                    <button type="button" className="sk-btn sk-btn-secondary" onClick={close}>
                        Cancel
                    </button>
                    <button type="submit" className="sk-btn sk-btn-primary" disabled={busy}>
                        {busy ? 'Restoring…' : 'Restore entry'}
                    </button>
                </div>
            </form>
        </Dialog>
    );
}
