import { Link, router, usePage } from '@inertiajs/react';
import { useId, useState, type FormEvent } from 'react';
import { useAutoSlug } from '../../fields/useAutoSlug';
import { Dialog } from '../../components/Dialog';
import { EmptyState } from '../../components/EmptyState';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { formatDateTime, formatRelative } from '../../lib/dates';
import { formUrls, suggestHandle, type FormsIndexProps } from '../../lib/forms';
import { cpUrl } from '../../lib/paths';
import { slugify } from '../../lib/slugify';
import type { SharedProps } from '../../types';

/** Every form the user may view, with its submission counts. */
export default function FormsIndex() {
    const { skriveri, forms, permissions } = usePage<FormsIndexProps & SharedProps>().props;
    const base = skriveri.path;
    const [creating, setCreating] = useState(false);

    return (
        <Layout
            title="Forms"
            breadcrumbs={[{ label: 'Dashboard', href: cpUrl(base) }, { label: 'Forms' }]}
            actions={
                permissions.create && (
                    <button type="button" className="sk-btn sk-btn-primary" onClick={() => setCreating(true)}>
                        <Icon name="plus" />
                        New form
                    </button>
                )
            }
        >
            <div className="sk-card overflow-hidden">
                {forms.length === 0 ? (
                    <EmptyState icon="mail" title={permissions.create ? 'No forms yet' : 'No forms to show'}>
                        {permissions.create ? (
                            <>
                                <p>A form collects submissions from your site and sends them on by email or to other services.</p>
                                <button type="button" className="sk-btn sk-btn-primary mt-4" onClick={() => setCreating(true)}>
                                    <Icon name="plus" />
                                    Create the first form
                                </button>
                            </>
                        ) : (
                            <p>Your roles don’t let you view any form. Ask an administrator if you need access.</p>
                        )}
                    </EmptyState>
                ) : (
                    <div className="overflow-x-auto">
                        <table className="w-full text-left text-sm">
                            <caption className="sr-only">Forms</caption>
                            <thead className="border-b border-line bg-sunken/60 text-xs font-medium text-muted">
                                <tr>
                                    <th scope="col" className="px-4 py-2.5 font-medium">
                                        Form
                                    </th>
                                    <th scope="col" className="px-4 py-2.5 text-right font-medium">
                                        Submissions
                                    </th>
                                    <th scope="col" className="px-4 py-2.5 text-right font-medium">
                                        Spam
                                    </th>
                                    <th scope="col" className="hidden px-4 py-2.5 text-right font-medium sm:table-cell">
                                        Latest
                                    </th>
                                </tr>
                            </thead>
                            <tbody className="divide-y divide-line">
                                {forms.map((form) => (
                                    <tr key={form.handle} className="group relative transition-colors hover:bg-sunken/60">
                                        <td className="w-full max-w-0 px-4 py-3">
                                            <Link
                                                href={formUrls(base, form.handle).submissions}
                                                className="block truncate rounded font-medium text-ink after:absolute after:inset-0 group-hover:text-accent focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:-outline-offset-2 focus-visible:after:outline-accent"
                                            >
                                                {form.title}
                                            </Link>
                                            <span className="block truncate font-mono text-xs text-subtle">
                                                {form.handle}
                                                {!form.stores && <span className="font-sans"> · not kept, only sent on</span>}
                                            </span>
                                        </td>
                                        <td className="px-4 py-3 text-right whitespace-nowrap tabular-nums">
                                            {form.count === 0 ? <span className="text-subtle">0</span> : <span className="text-ink">{form.count}</span>}
                                        </td>
                                        <td className="px-4 py-3 text-right whitespace-nowrap tabular-nums">
                                            {form.spam === 0 ? <span className="text-subtle">0</span> : <span className="text-warning">{form.spam}</span>}
                                        </td>
                                        <td className="hidden px-4 py-3 text-right whitespace-nowrap text-muted sm:table-cell">
                                            {form.latest ? (
                                                <time dateTime={form.latest} title={formatDateTime(form.latest)}>
                                                    {formatRelative(form.latest)}
                                                </time>
                                            ) : (
                                                <span className="text-subtle">—</span>
                                            )}
                                        </td>
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    </div>
                )}
            </div>

            <NewFormDialog open={creating} onClose={() => setCreating(false)} />
        </Layout>
    );
}

/** Asks for a title and a handle (suggested from the title), then creates the form and opens its builder. */
function NewFormDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
    const id = useId();

    // The dialog mounts its body only while open, so each opening starts blank.
    return (
        <Dialog open={open} onClose={onClose} labelledBy={`${id}-title`}>
            <NewFormBody id={id} onClose={onClose} />
        </Dialog>
    );
}

function NewFormBody({ id, onClose }: { id: string; onClose: () => void }) {
    const { skriveri } = usePage<SharedProps>().props;
    const [title, setTitle] = useState('');
    const [handle, setHandle] = useState('');
    const [errors, setErrors] = useState<Record<string, string>>({});
    const [busy, setBusy] = useState(false);

    // The handle follows the title until it is edited by hand.
    const auto = useAutoSlug(title, handle, (next) => setHandle(suggestHandle(next, slugify)));

    const submit = (event: FormEvent) => {
        event.preventDefault();
        setBusy(true);
        setErrors({});
        router.post(
            cpUrl(skriveri.path, 'forms'),
            { title: title.trim(), handle },
            {
                preserveScroll: true,
                onError: (errs) => setErrors(errs),
                onSuccess: () => onClose(),
                onFinish: () => setBusy(false),
            },
        );
    };

    return (
        <form onSubmit={submit} noValidate>
            <div className="space-y-4 p-5">
                <h2 id={`${id}-title`} className="text-base font-semibold">
                    New form
                </h2>
                <div>
                    <label htmlFor={`${id}-form-title`} className="mb-1.5 block text-sm font-medium text-ink">
                        Title
                    </label>
                    <input
                        id={`${id}-form-title`}
                        type="text"
                        className="sk-input"
                        value={title}
                        onChange={(event) => setTitle(event.target.value)}
                        autoFocus
                        autoComplete="off"
                        placeholder="Contact"
                        aria-invalid={errors.title ? true : undefined}
                        aria-describedby={errors.title ? `${id}-title-error` : undefined}
                    />
                    {errors.title && (
                        <p id={`${id}-title-error`} role="alert" className="mt-1.5 text-xs font-medium text-danger">
                            {errors.title}
                        </p>
                    )}
                </div>
                <div>
                    <label htmlFor={`${id}-handle`} className="mb-1.5 block text-sm font-medium text-ink">
                        Handle
                    </label>
                    <input
                        id={`${id}-handle`}
                        type="text"
                        className="sk-input font-mono"
                        value={handle}
                        onChange={(event) => auto.edit(event.target.value)}
                        autoComplete="off"
                        spellCheck={false}
                        maxLength={64}
                        placeholder="contact"
                        aria-invalid={errors.handle ? true : undefined}
                        aria-describedby={`${id}-handle-help${errors.handle ? ` ${id}-handle-error` : ''}`}
                    />
                    <p id={`${id}-handle-help`} className="mt-1.5 text-xs text-muted">
                        Names the form in templates and in its file. Lowercase letters, digits, hyphens, and underscores.
                    </p>
                    {errors.handle && (
                        <p id={`${id}-handle-error`} role="alert" className="mt-1.5 text-xs font-medium text-danger">
                            {errors.handle}
                        </p>
                    )}
                </div>
            </div>
            <div className="flex justify-end gap-2 rounded-b-xl border-t border-line bg-sunken px-5 py-3">
                <button type="button" className="sk-btn sk-btn-secondary" onClick={onClose}>
                    Cancel
                </button>
                <button type="submit" className="sk-btn sk-btn-primary" disabled={busy}>
                    {busy ? 'Creating…' : 'Create form'}
                </button>
            </div>
        </form>
    );
}
