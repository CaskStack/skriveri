import { Link, router, usePage } from '@inertiajs/react';
import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { Dialog } from '../../components/Dialog';
import { EmptyState } from '../../components/EmptyState';
import { showFlash } from '../../components/Flash';
import { FormTabs } from '../../components/forms/FormTabs';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { Pagination } from '../../components/Pagination';
import { ApiError, requestJson } from '../../lib/api';
import { formatDateTime, formatRelative } from '../../lib/dates';
import { formUrls, type BulkAction, type BulkResult, type FormSubmissionsProps, type SubmissionStatus } from '../../lib/forms';
import { cpUrl, withQuery } from '../../lib/paths';
import type { SharedProps } from '../../types';

type Failure = { id: string; message: string };

/** A form's submissions: submitted or spam, with bulk actions, export, and fake submissions for trying the form out. */
export default function FormSubmissions() {
    const { skriveri, form, permissions, columns, submissions, filters, pagination, counts, all_sites_available, export: exporter, fake, embed } =
        usePage<FormSubmissionsProps & SharedProps>().props;
    const base = skriveri.path;
    const urls = formUrls(base, form.handle);
    const status = filters.status;
    const allSites = all_sites_available && filters.all_sites;
    const query: Record<string, string> = {};
    if (status === 'spam') query.status = 'spam';
    if (allSites) query.all_sites = '1';

    const [selected, setSelected] = useState<Set<string>>(new Set());
    const [busy, setBusy] = useState(false);
    const [failures, setFailures] = useState<Failure[]>([]);
    const [confirmDelete, setConfirmDelete] = useState(false);
    const [exporting, setExporting] = useState(false);
    const [faking, setFaking] = useState(false);
    const [deletingFake, setDeletingFake] = useState(false);

    // A new page of rows (another page, status, or a reload) starts with nothing checked.
    const rowKey = submissions.map((s) => s.id).join(',');
    useEffect(() => {
        setSelected(new Set());
    }, [rowKey]);
    useEffect(() => {
        setFailures([]);
    }, [status, pagination.page, allSites]);

    const showSite = submissions.some((s) => s.site !== '');
    const allChecked = submissions.length > 0 && selected.size === submissions.length;
    const someChecked = selected.size > 0 && !allChecked;
    const headBox = useRef<HTMLInputElement>(null);
    useEffect(() => {
        if (headBox.current) {
            headBox.current.indeterminate = someChecked;
        }
    }, [someChecked]);

    const toggle = (id: string) =>
        setSelected((current) => {
            const next = new Set(current);
            if (next.has(id)) next.delete(id);
            else next.add(id);

            return next;
        });

    const bulk = async (action: BulkAction) => {
        const ids = submissions.filter((s) => selected.has(s.id)).map((s) => s.id);
        if (ids.length === 0) {
            return;
        }
        setBusy(true);
        setFailures([]);
        try {
            const result = await requestJson<BulkResult>(urls.bulk(action), { method: 'POST', json: { ids } });
            showFlash(result.failed === 0 ? 'success' : 'error', result.message);
            setFailures(result.results.filter((r) => !r.ok).map((r) => ({ id: r.id, message: r.message ?? failureText(r.code) })));
            router.reload();
        } catch (error) {
            showFlash('error', error instanceof ApiError ? (error.first('ids') ?? error.message) : 'The change couldn’t be made.');
        } finally {
            setBusy(false);
            setConfirmDelete(false);
        }
    };

    const tab = (value: SubmissionStatus, label: string, count: number) => {
        const active = status === value;
        const params: Record<string, string> = {};
        if (value === 'spam') params.status = 'spam';
        if (allSites) params.all_sites = '1';

        return (
            <Link
                href={withQuery(urls.submissions, params)}
                aria-current={active ? 'page' : undefined}
                className={`rounded-md px-3 py-1.5 text-sm transition-colors ${active ? 'bg-surface font-medium text-ink shadow-xs ring-1 ring-line' : 'text-muted hover:text-ink'}`}
            >
                {label} <span className="tabular-nums text-subtle">{count}</span>
            </Link>
        );
    };

    return (
        <Layout
            title={form.title}
            breadcrumbs={[{ label: 'Dashboard', href: cpUrl(base) }, { label: 'Forms', href: urls.index }, { label: form.title }]}
            actions={
                <>
                    {fake.available && (
                        <button type="button" className="sk-btn sk-btn-secondary" onClick={() => setFaking(true)}>
                            <Icon name="plus" />
                            Make a fake submission
                        </button>
                    )}
                    {form.stores && permissions.view && (
                        <button type="button" className="sk-btn sk-btn-secondary" onClick={() => setExporting(true)} disabled={counts.submitted + counts.spam === 0}>
                            <Icon name="upload" className="size-4 rotate-180" />
                            Export
                        </button>
                    )}
                </>
            }
        >
            <FormTabs form={form} permissions={permissions} current="submissions" />

            {!form.stores ? (
                <div className="sk-card">
                    <EmptyState icon="mail" title="This form doesn’t keep submissions">
                        <p>Submissions are sent on through the form’s connections and not stored, so there is nothing to list here.</p>
                        <EmbedLine embed={embed} />
                    </EmptyState>
                </div>
            ) : (
                <div className="sk-card overflow-hidden">
                    <div className="flex flex-col gap-3 border-b border-line p-3 sm:flex-row sm:items-center sm:justify-between">
                        <nav aria-label="Show" className="inline-flex gap-0.5 self-start rounded-lg bg-sunken p-0.5 ring-1 ring-line ring-inset">
                            {tab('submitted', 'Submissions', counts.submitted)}
                            {tab('spam', 'Spam', counts.spam)}
                        </nav>
                        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
                            {all_sites_available && (
                                <label className="flex items-center gap-2 text-sm text-muted">
                                    <input
                                        type="checkbox"
                                        checked={allSites}
                                        onChange={(event) =>
                                            router.get(withQuery(urls.submissions, { status: status === 'spam' ? 'spam' : undefined, all_sites: event.target.checked ? 1 : undefined }), {}, { preserveScroll: true })
                                        }
                                    />
                                    All sites
                                </label>
                            )}
                            {selected.size > 0 ? (
                                <div role="group" aria-label={`${selected.size} selected`} className="flex flex-wrap items-center gap-2">
                                    <span className="text-sm text-muted tabular-nums" aria-live="polite">
                                        {selected.size} selected
                                    </span>
                                    {permissions.edit && status === 'submitted' && (
                                        <button type="button" className="sk-btn sk-btn-secondary" disabled={busy} onClick={() => bulk('spam')}>
                                            Mark as spam
                                        </button>
                                    )}
                                    {permissions.edit && status === 'spam' && (
                                        <button type="button" className="sk-btn sk-btn-secondary" disabled={busy} onClick={() => bulk('not-spam')}>
                                            Not spam
                                        </button>
                                    )}
                                    {permissions.delete && (
                                        <button type="button" className="sk-btn sk-btn-danger" disabled={busy} onClick={() => setConfirmDelete(true)}>
                                            <Icon name="trash" />
                                            Delete
                                        </button>
                                    )}
                                </div>
                            ) : (
                                <p className="text-xs text-muted">
                                    {fake.count > 0 && `${fake.count} fake · `}
                                    {pagination.total === 1 ? '1 submission' : `${pagination.total} submissions`}
                                </p>
                            )}
                        </div>
                    </div>

                    {failures.length > 0 && (
                        <div role="alert" className="border-b border-warning/30 bg-warning-soft px-4 py-3 text-sm">
                            <div className="flex items-start justify-between gap-3">
                                <p className="font-medium text-ink">
                                    {failures.length === 1 ? '1 submission couldn’t be changed:' : `${failures.length} submissions couldn’t be changed:`}
                                </p>
                                <button type="button" className="sk-btn sk-btn-ghost -my-1 p-1" aria-label="Dismiss" onClick={() => setFailures([])}>
                                    <Icon name="close" />
                                </button>
                            </div>
                            <ul className="mt-1 space-y-0.5 text-muted">
                                {failures.map((f) => (
                                    <li key={f.id}>
                                        <code className="font-mono text-xs">{f.id}</code>: {f.message}
                                    </li>
                                ))}
                            </ul>
                        </div>
                    )}

                    {submissions.length === 0 ? (
                        status === 'spam' ? (
                            <EmptyState icon="check" title="No spam">
                                <p>Submissions marked as spam, or caught by the spam trap, appear here and are deleted after a while.</p>
                            </EmptyState>
                        ) : (
                            <EmptyState icon="mail" title="No submissions yet">
                                <p>Put the form on a page with this line of a template, then submissions will appear here.</p>
                                <EmbedLine embed={embed} />
                            </EmptyState>
                        )
                    ) : (
                        <div className="overflow-x-auto">
                            <table className="w-full text-left text-sm">
                                <caption className="sr-only">
                                    {status === 'spam' ? 'Spam' : 'Submissions'} of {form.title}, newest first
                                </caption>
                                <thead className="border-b border-line bg-sunken/60 text-xs font-medium text-muted">
                                    <tr>
                                        <th scope="col" className="w-10 px-4 py-2.5">
                                            {(permissions.edit || permissions.delete) && (
                                                <>
                                                    <input
                                                        ref={headBox}
                                                        type="checkbox"
                                                        checked={allChecked}
                                                        onChange={() => setSelected(allChecked ? new Set() : new Set(submissions.map((s) => s.id)))}
                                                        aria-label="Select all submissions on this page"
                                                    />
                                                </>
                                            )}
                                        </th>
                                        <th scope="col" className="px-4 py-2.5 font-medium whitespace-nowrap">
                                            Received
                                        </th>
                                        {columns.map((column) => (
                                            <th key={column.handle} scope="col" className="px-4 py-2.5 font-medium">
                                                {column.label}
                                            </th>
                                        ))}
                                        {showSite && (
                                            <th scope="col" className="hidden px-4 py-2.5 font-medium md:table-cell">
                                                Site
                                            </th>
                                        )}
                                    </tr>
                                </thead>
                                <tbody className="divide-y divide-line">
                                    {submissions.map((submission) => (
                                        <tr key={submission.id} className="group relative transition-colors hover:bg-sunken/60">
                                            <td className="relative z-10 px-4 py-3">
                                                {(permissions.edit || permissions.delete) && (
                                                    <input
                                                        type="checkbox"
                                                        checked={selected.has(submission.id)}
                                                        onChange={() => toggle(submission.id)}
                                                        aria-label={`Select the submission received ${formatDateTime(submission.created_at)}`}
                                                    />
                                                )}
                                            </td>
                                            <td className="px-4 py-3 whitespace-nowrap">
                                                <Link
                                                    href={urls.submission(submission.id)}
                                                    className="rounded font-medium text-ink after:absolute after:inset-0 group-hover:text-accent focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:-outline-offset-2 focus-visible:after:outline-accent"
                                                >
                                                    <time dateTime={submission.created_at} title={formatDateTime(submission.created_at)}>
                                                        {formatRelative(submission.created_at)}
                                                    </time>
                                                </Link>
                                                {submission.fake && (
                                                    <span className="ml-2 inline-flex items-center rounded-full bg-sunken px-2 py-0.5 text-xs font-medium text-muted ring-1 ring-line ring-inset">Fake</span>
                                                )}
                                            </td>
                                            {columns.map((column) => (
                                                <td key={column.handle} className="max-w-xs px-4 py-3">
                                                    <span className="block truncate text-ink">
                                                        {submission.values[column.handle] || <span className="text-subtle">—</span>}
                                                    </span>
                                                </td>
                                            ))}
                                            {showSite && <td className="hidden px-4 py-3 text-muted md:table-cell">{submission.site}</td>}
                                        </tr>
                                    ))}
                                </tbody>
                            </table>
                        </div>
                    )}

                    {pagination.total > pagination.per_page && (
                        <div className="border-t border-line px-4 py-3">
                            <Pagination pagination={pagination} href={urls.submissions} query={query} />
                        </div>
                    )}
                </div>
            )}

            {fake.available && fake.count > 0 && permissions.delete && (
                <p className="mt-4 text-sm text-muted">
                    {fake.count === 1 ? '1 fake submission.' : `${fake.count} fake submissions.`}{' '}
                    <button type="button" className="rounded text-accent underline-offset-2 hover:underline" onClick={() => setDeletingFake(true)}>
                        Delete the fake {fake.count === 1 ? 'submission' : 'submissions'}
                    </button>
                </p>
            )}

            <ConfirmDialog
                open={confirmDelete}
                onClose={() => setConfirmDelete(false)}
                title={selected.size === 1 ? 'Delete this submission?' : `Delete ${selected.size} submissions?`}
                body="They will be deleted permanently. This can’t be undone."
                action="Delete"
                busy={busy}
                onConfirm={() => bulk('delete')}
            />
            <ConfirmDialog
                open={deletingFake}
                onClose={() => setDeletingFake(false)}
                title="Delete the fake submissions?"
                body={`The ${fake.count} fake ${fake.count === 1 ? 'submission' : 'submissions'} of this form will be deleted permanently. Real submissions stay.`}
                action="Delete fake submissions"
                busy={busy}
                onConfirm={() => {
                    setBusy(true);
                    router.delete(urls.fake, {
                        preserveScroll: true,
                        onFinish: () => {
                            setBusy(false);
                            setDeletingFake(false);
                        },
                    });
                }}
            />
            <FakeDialog open={faking} onClose={() => setFaking(false)} url={urls.fake} stores={form.stores} />
            <ExportDialog
                open={exporting}
                onClose={() => setExporting(false)}
                exporter={exporter}
                status={status}
                allSites={allSites}
                showStatusNote={counts.spam > 0}
            />
        </Layout>
    );
}

function failureText(code: string | undefined): string {
    switch (code) {
        case 'submission_not_found':
            return 'It no longer exists.';
        case 'forbidden':
            return 'You don’t have permission to change it.';
        default:
            return 'It couldn’t be changed.';
    }
}

/** The template line that puts the form on a page, as text only. */
function EmbedLine({ embed }: { embed: string }) {
    return (
        <pre className="mt-4 overflow-x-auto rounded-lg border border-line bg-sunken p-3 text-left font-mono text-xs leading-relaxed text-ink">
            <code>{embed}</code>
        </pre>
    );
}

function ConfirmDialog({
    open,
    onClose,
    title,
    body,
    action,
    busy,
    onConfirm,
}: {
    open: boolean;
    onClose: () => void;
    title: string;
    body: string;
    action: string;
    busy: boolean;
    onConfirm: () => void;
}) {
    const id = useId();

    return (
        <Dialog open={open} onClose={onClose} labelledBy={`${id}-title`} describedBy={`${id}-body`}>
            <div className="p-5">
                <div className="flex items-start gap-3">
                    <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-danger-soft text-danger">
                        <Icon name="trash" />
                    </span>
                    <div>
                        <h2 id={`${id}-title`} className="text-base font-semibold">
                            {title}
                        </h2>
                        <p id={`${id}-body`} className="mt-1 text-sm text-muted">
                            {body}
                        </p>
                    </div>
                </div>
            </div>
            <div className="flex justify-end gap-2 rounded-b-xl border-t border-line bg-sunken px-5 py-3">
                <button type="button" className="sk-btn sk-btn-secondary" onClick={onClose}>
                    Cancel
                </button>
                <button type="button" className="sk-btn sk-btn-danger" disabled={busy} onClick={onConfirm}>
                    {busy ? 'Deleting…' : action}
                </button>
            </div>
        </Dialog>
    );
}

/** Makes a submission with made-up answers, stored only or sent through the connections too. */
function FakeDialog({ open, onClose, url, stores }: { open: boolean; onClose: () => void; url: string; stores: boolean }) {
    const id = useId();
    const [workflows, setWorkflows] = useState(false);
    const [busy, setBusy] = useState(false);

    useEffect(() => {
        if (open) {
            setWorkflows(false);
        }
    }, [open]);

    return (
        <Dialog open={open} onClose={onClose} labelledBy={`${id}-title`}>
            <div className="space-y-4 p-5">
                <h2 id={`${id}-title`} className="text-base font-semibold">
                    Make a fake submission
                </h2>
                <p className="text-sm text-muted">
                    Fills the form with made-up answers, to try it out. {stores ? 'It is marked as fake, and you can delete all the fake ones at once.' : 'This form doesn’t keep submissions, so it is only sent on.'}
                </p>
                <label className="flex items-start gap-2 text-sm text-ink">
                    <input type="checkbox" className="mt-0.5" checked={workflows} onChange={(event) => setWorkflows(event.target.checked)} />
                    <span>
                        Also send it through the form’s connections
                        <span className="block text-xs text-muted">They really run: an email connection sends an email, a webhook calls its URL.</span>
                    </span>
                </label>
            </div>
            <div className="flex justify-end gap-2 rounded-b-xl border-t border-line bg-sunken px-5 py-3">
                <button type="button" className="sk-btn sk-btn-secondary" onClick={onClose}>
                    Cancel
                </button>
                <button
                    type="button"
                    className="sk-btn sk-btn-primary"
                    disabled={busy}
                    onClick={() => {
                        setBusy(true);
                        router.post(url, { workflows }, { preserveScroll: true, onSuccess: onClose, onFinish: () => setBusy(false) });
                    }}
                >
                    {busy ? 'Making…' : 'Make a fake submission'}
                </button>
            </div>
        </Dialog>
    );
}

/** Chooses the file format and columns, then downloads by navigating to the export URL. */
function ExportDialog({
    open,
    onClose,
    exporter,
    status,
    allSites,
    showStatusNote,
}: {
    open: boolean;
    onClose: () => void;
    exporter: FormSubmissionsProps['export'];
    status: SubmissionStatus;
    allSites: boolean;
    showStatusNote: boolean;
}) {
    const id = useId();
    const [format, setFormat] = useState(exporter.formats[0]?.handle ?? 'csv');
    const [chosen, setChosen] = useState<Set<string>>(() => new Set(exporter.columns.map((c) => c.handle)));

    useEffect(() => {
        if (open) {
            setChosen(new Set(exporter.columns.map((c) => c.handle)));
            setFormat((current) => (exporter.formats.some((f) => f.handle === current) ? current : (exporter.formats[0]?.handle ?? 'csv')));
        }
    }, [open, exporter]);

    const href = useMemo(() => {
        const params = new URLSearchParams();
        params.set('format', format);
        params.set('status', status);
        for (const column of exporter.columns) {
            if (chosen.has(column.handle)) {
                params.append('columns[]', column.handle);
            }
        }
        if (allSites) {
            params.set('all_sites', '1');
        }

        return `${exporter.url}?${params.toString()}`;
    }, [exporter, format, chosen, status, allSites]);

    const toggle = (handle: string) =>
        setChosen((current) => {
            const next = new Set(current);
            if (next.has(handle)) next.delete(handle);
            else next.add(handle);

            return next;
        });

    return (
        <Dialog open={open} onClose={onClose} labelledBy={`${id}-title`}>
            <div className="space-y-4 p-5">
                <h2 id={`${id}-title`} className="text-base font-semibold">
                    Export {status === 'spam' ? 'spam' : 'submissions'}
                </h2>
                {showStatusNote && (
                    <p className="text-sm text-muted">
                        Exports the {status === 'spam' ? 'spam' : 'submitted'} list{allSites ? ' of every site' : ''}. Switch the list on the page to export the other.
                    </p>
                )}
                <div>
                    <label htmlFor={`${id}-format`} className="mb-1.5 block text-sm font-medium text-ink">
                        Format
                    </label>
                    <select id={`${id}-format`} className="sk-input" value={format} onChange={(event) => setFormat(event.target.value)}>
                        {exporter.formats.map((f) => (
                            <option key={f.handle} value={f.handle}>
                                {f.title} (.{f.extension})
                            </option>
                        ))}
                    </select>
                </div>
                <fieldset>
                    <legend className="mb-1.5 text-sm font-medium text-ink">Columns</legend>
                    <ul className="max-h-56 space-y-1.5 overflow-y-auto">
                        {exporter.columns.map((column) => (
                            <li key={column.handle}>
                                <label className="flex items-center gap-2 text-sm text-ink">
                                    <input type="checkbox" checked={chosen.has(column.handle)} onChange={() => toggle(column.handle)} />
                                    {column.label}
                                </label>
                            </li>
                        ))}
                    </ul>
                </fieldset>
            </div>
            <div className="flex justify-end gap-2 rounded-b-xl border-t border-line bg-sunken px-5 py-3">
                <button type="button" className="sk-btn sk-btn-secondary" onClick={onClose}>
                    Cancel
                </button>
                {chosen.size === 0 ? (
                    <button type="button" className="sk-btn sk-btn-primary" disabled>
                        Choose a column
                    </button>
                ) : (
                    <a href={href} className="sk-btn sk-btn-primary" onClick={() => window.setTimeout(onClose, 0)}>
                        Download
                    </a>
                )}
            </div>
        </Dialog>
    );
}
