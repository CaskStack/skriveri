import { router, usePage } from '@inertiajs/react';
import { useId, useState, type ReactNode } from 'react';
import { Dialog } from '../../components/Dialog';
import { FormTabs } from '../../components/forms/FormTabs';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { formatBytes } from '../../lib/assets';
import { formatDateTime } from '../../lib/dates';
import { formUrls, mailtoHref, safeHref, type FormSubmissionProps, type SubmissionField, type SubmissionStatus } from '../../lib/forms';
import { cpUrl } from '../../lib/paths';
import type { SharedProps } from '../../types';

/** One submission: every answer with its field's label, uploads as links, its status and dates. */
export default function FormSubmission() {
    const { skriveri, form, permissions, submission } = usePage<FormSubmissionProps & SharedProps>().props;
    const base = skriveri.path;
    const urls = formUrls(base, form.handle);
    const back = `${urls.submissions}${submission.status === 'spam' ? '?status=spam' : ''}`;
    const [busy, setBusy] = useState(false);
    const [confirming, setConfirming] = useState(false);

    const fields = submission.sections.flatMap((section) => section.fields);
    const replyTo = fields.map((f) => (f.type === 'email' ? mailtoHref(f.display) : null)).find((href) => href !== null) ?? null;
    const received = formatDateTime(submission.created_at);

    const mark = (spam: boolean) => {
        setBusy(true);
        router.put(urls.submission(submission.id), { spam }, { preserveScroll: true, onFinish: () => setBusy(false) });
    };

    return (
        <Layout
            title={form.title}
            breadcrumbs={[
                { label: 'Dashboard', href: cpUrl(base) },
                { label: 'Forms', href: urls.index },
                { label: form.title, href: back },
                { label: received },
            ]}
            meta={<StatusPill status={submission.status} />}
            actions={
                <>
                    {replyTo && (
                        <a href={replyTo} className="sk-btn sk-btn-secondary">
                            <Icon name="mail" />
                            Reply by email
                        </a>
                    )}
                    {permissions.edit && (
                        <button type="button" className="sk-btn sk-btn-secondary" disabled={busy} onClick={() => mark(submission.status !== 'spam')}>
                            {submission.status === 'spam' ? 'Not spam' : 'Mark as spam'}
                        </button>
                    )}
                    {permissions.delete && (
                        <button type="button" className="sk-btn sk-btn-danger" onClick={() => setConfirming(true)}>
                            <Icon name="trash" />
                            Delete
                        </button>
                    )}
                </>
            }
        >
            <FormTabs form={form} permissions={permissions} current="submissions" />

            <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_16rem]">
                <div className="space-y-6">
                    {submission.sections.length === 0 && submission.unknown.length === 0 && (
                        <div className="sk-card p-5 text-sm text-muted">This submission has no answers to show.</div>
                    )}
                    {submission.sections.map((section, i) => (
                        <section key={i} className="sk-card p-5" aria-labelledby={section.display ? `section-${i}` : undefined}>
                            {section.display && (
                                <h2 id={`section-${i}`} className="text-base font-semibold text-ink">
                                    {section.display}
                                </h2>
                            )}
                            {section.instructions && <p className="mt-0.5 text-sm text-muted">{section.instructions}</p>}
                            <dl className={`divide-y divide-line ${section.display || section.instructions ? 'mt-3' : ''}`}>
                                {section.fields.map((field) => (
                                    <div key={field.handle} className="grid gap-1 py-3 first:pt-0 last:pb-0 sm:grid-cols-[12rem_minmax(0,1fr)] sm:gap-4">
                                        <dt className="text-sm font-medium text-muted">{field.label}</dt>
                                        <dd className="min-w-0 text-sm break-words text-ink">
                                            <Answer field={field} />
                                        </dd>
                                    </div>
                                ))}
                            </dl>
                        </section>
                    ))}
                    {submission.unknown.length > 0 && (
                        <section className="sk-card p-5" aria-labelledby="unknown-title">
                            <h2 id="unknown-title" className="text-base font-semibold text-ink">
                                Answers to fields no longer in the form
                            </h2>
                            <dl className="mt-3 divide-y divide-line">
                                {submission.unknown.map((answer) => (
                                    <div key={answer.handle} className="grid gap-1 py-3 first:pt-0 last:pb-0 sm:grid-cols-[12rem_minmax(0,1fr)] sm:gap-4">
                                        <dt className="font-mono text-xs break-all text-muted">{answer.handle}</dt>
                                        <dd className="min-w-0 text-sm break-words whitespace-pre-wrap text-ink">
                                            {answer.display || <span className="text-subtle">—</span>}
                                        </dd>
                                    </div>
                                ))}
                            </dl>
                        </section>
                    )}
                </div>

                <aside aria-label="Details" className="sk-card h-fit p-5">
                    <dl className="space-y-3 text-sm">
                        <Detail label="Status">
                            <StatusPill status={submission.status} />
                            {submission.status === 'spam' && <span className="mt-1 block text-xs text-muted">It doesn’t count as a submission and is deleted after a while.</span>}
                        </Detail>
                        {submission.fake && (
                            <Detail label="Made by">
                                <span className="inline-flex items-center rounded-full bg-sunken px-2 py-0.5 text-xs font-medium text-muted ring-1 ring-line ring-inset">Fake</span>
                                <span className="mt-1 block text-xs text-muted">Made with “Make a fake submission”, not by a visitor.</span>
                            </Detail>
                        )}
                        <Detail label="Received">
                            <time dateTime={submission.created_at}>{received}</time>
                        </Detail>
                        <Detail label="Finalized">
                            {submission.finalized_at ? (
                                <time dateTime={submission.finalized_at}>{formatDateTime(submission.finalized_at)}</time>
                            ) : (
                                <span className="text-muted">Not yet. Its uploads haven’t been moved and its connections haven’t started.</span>
                            )}
                        </Detail>
                        {submission.site && <Detail label="Site">{submission.site}</Detail>}
                        <Detail label="ID">
                            <code className="font-mono text-xs break-all">{submission.id}</code>
                        </Detail>
                    </dl>
                </aside>
            </div>

            <DeleteDialog
                open={confirming}
                onClose={() => setConfirming(false)}
                busy={busy}
                onConfirm={() => {
                    setBusy(true);
                    router.delete(urls.submission(submission.id), { onFinish: () => setBusy(false) });
                }}
            />
        </Layout>
    );
}

function Detail({ label, children }: { label: string; children: ReactNode }) {
    return (
        <div>
            <dt className="text-xs font-medium text-muted">{label}</dt>
            <dd className="mt-0.5 text-ink">{children}</dd>
        </div>
    );
}

function StatusPill({ status }: { status: SubmissionStatus }) {
    const spam = status === 'spam';

    return (
        <span
            className={`inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium ${
                spam ? 'bg-warning-soft text-warning' : 'bg-success-soft text-success'
            }`}
        >
            <span aria-hidden="true" className={`size-1.5 rounded-full ${spam ? 'bg-warning' : 'bg-success'}`} />
            {spam ? 'Spam' : 'Submitted'}
        </span>
    );
}

/** A field's answer as text (never as markup), with uploads and email addresses as links. */
function Answer({ field }: { field: SubmissionField }) {
    if (field.files) {
        if (field.files.length === 0) {
            return <span className="text-subtle">—</span>;
        }

        return (
            <ul className="space-y-1">
                {field.files.map((file, i) => {
                    const href = file.kept ? safeHref(file.url) : null;
                    const meta = formatBytes(file.size);

                    return (
                        <li key={i} className="flex flex-wrap items-baseline gap-x-2">
                            <Icon name="file" className="size-3.5 self-center text-subtle" />
                            {href ? (
                                <a href={href} target="_blank" rel="noopener noreferrer" className="text-accent underline-offset-2 hover:underline">
                                    {file.name}
                                    <span className="sr-only"> (opens in a new tab)</span>
                                </a>
                            ) : (
                                <span>{file.name}</span>
                            )}
                            <span className="text-xs text-muted">
                                {meta}
                                {!file.kept && ' · not kept'}
                            </span>
                        </li>
                    );
                })}
            </ul>
        );
    }
    if (field.display === '') {
        return <span className="text-subtle">—</span>;
    }
    const mailto = field.type === 'email' ? mailtoHref(field.display) : null;
    if (mailto) {
        return (
            <a href={mailto} className="text-accent underline-offset-2 hover:underline">
                {field.display}
            </a>
        );
    }

    return <span className="whitespace-pre-wrap">{field.display}</span>;
}

function DeleteDialog({ open, onClose, busy, onConfirm }: { open: boolean; onClose: () => void; busy: boolean; onConfirm: () => void }) {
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
                            Delete this submission?
                        </h2>
                        <p id={`${id}-body`} className="mt-1 text-sm text-muted">
                            It will be deleted permanently. This can’t be undone.
                        </p>
                    </div>
                </div>
            </div>
            <div className="flex justify-end gap-2 rounded-b-xl border-t border-line bg-sunken px-5 py-3">
                <button type="button" className="sk-btn sk-btn-secondary" onClick={onClose}>
                    Cancel
                </button>
                <button type="button" className="sk-btn sk-btn-danger" disabled={busy} onClick={onConfirm}>
                    {busy ? 'Deleting…' : 'Delete'}
                </button>
            </div>
        </Dialog>
    );
}
