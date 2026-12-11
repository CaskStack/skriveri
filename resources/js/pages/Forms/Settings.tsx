import { router, useForm, usePage } from '@inertiajs/react';
import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { ConfigFields } from '../../components/forms/ConfigFields';
import { FormTabs } from '../../components/forms/FormTabs';
import { Dialog } from '../../components/Dialog';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { FieldError } from '../../fields/FieldShell';
import { fromLocalInput, timeZoneLabel, toLocalInput } from '../../lib/dates';
import type { SettingsProps } from '../../lib/formBuilder';
import { cpUrl } from '../../lib/paths';
import type { Field } from '../../types';

/** A form's settings: its wording, where submissions go, the spam trap, who may submit, and the settings extensions add. */
export default function FormsSettings() {
    const { settings, config } = usePage<SettingsProps>().props;

    return <Settings key={JSON.stringify([settings, config])} />;
}

function field(handle: string, type: string, display: string, instructions: string, config: Record<string, unknown> = {}): Field {
    return { handle, type, display, instructions, required: false, config };
}

const periodOptions = [
    { value: 'total', label: 'In total' },
    { value: 'day', label: 'Per day' },
    { value: 'week', label: 'Per week' },
    { value: 'month', label: 'Per month' },
];

/** The page's values as one flat object, so one list of fields draws them. */
function flatten(settings: SettingsProps['settings']): Record<string, unknown> {
    const { access, ...rest } = settings;

    return { ...rest, ...Object.fromEntries(Object.entries(access).map(([k, v]) => [`access.${k}`, v])) };
}

function Settings() {
    const { skriveri, form: formInfo, permissions, settings, defaults, sections, config, submission_count: submissions, delete_url: deleteUrl } = usePage<SettingsProps>().props;
    const base = skriveri.path;

    const [values, setValues] = useState<Record<string, unknown>>(() => flatten(settings));
    const [extra, setExtra] = useState<Record<string, unknown>>(() => ({ ...config }));
    const [baseline, setBaseline] = useState(() => JSON.stringify([flatten(settings), config]));
    const [confirmDelete, setConfirmDelete] = useState(false);
    const [deleting, setDeleting] = useState(false);
    const [deleteError, setDeleteError] = useState<string | null>(null);
    const summaryRef = useRef<HTMLDivElement>(null);
    const form = useForm({});
    const errors = form.errors as Record<string, string>;

    const dirty = JSON.stringify([values, extra]) !== baseline;
    const set = (handle: string, value: unknown) => setValues((v) => ({ ...v, [handle]: value }));
    const stores = values.store === true;
    const hasExtensions = sections.some((s) => s.fields.length > 0);

    const payload = () => {
        const num = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : 0);
        const str = (v: unknown) => (typeof v === 'string' ? v : '');
        const body: Record<string, unknown> = {
            title: str(values.title),
            submit_label: str(values.submit_label),
            success: str(values.success),
            redirect: str(values.redirect),
            store: values.store === true,
            retention_days: num(values.retention_days),
            honeypot: str(values.honeypot),
            honeypot_behavior: values.honeypot_behavior === 'spam' ? 'spam' : 'ignore',
            // access replaces the whole of access, so it is sent with every key.
            access: {
                close_at: typeof values['access.close_at'] === 'string' && values['access.close_at'] !== '' ? values['access.close_at'] : null,
                limit: num(values['access.limit']),
                limit_period: str(values['access.limit_period']) || 'total',
                require_login: values['access.require_login'] === true,
                closed_message: str(values['access.closed_message']),
                login_message: str(values['access.login_message']),
            },
        };
        if (hasExtensions) body.config = extra;

        return body;
    };

    const submit = (event?: FormEvent) => {
        event?.preventDefault();
        if (form.processing) return;
        const body = payload();
        form.transform(() => body);
        form.put(cpUrl(base, 'forms', formInfo.handle, 'settings'), {
            preserveScroll: true,
            preserveState: 'errors',
            onSuccess: () => setBaseline(JSON.stringify([values, extra])),
            onError: () => window.requestAnimationFrame(() => summaryRef.current?.focus()),
        });
    };
    const submitRef = useRef(submit);
    submitRef.current = submit;
    useEffect(() => {
        const onKey = (event: KeyboardEvent) => {
            if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's') {
                event.preventDefault();
                submitRef.current();
            }
        };
        window.addEventListener('keydown', onKey);

        return () => window.removeEventListener('keydown', onKey);
    }, []);
    useEffect(() => {
        if (!dirty) return;
        const onBeforeUnload = (event: BeforeUnloadEvent) => {
            event.preventDefault();
        };
        window.addEventListener('beforeunload', onBeforeUnload);
        const off = router.on('before', (event) => {
            // Deleting the form leaves this page on purpose.
            if (event.detail.visit.method !== 'get') return;
            if (!window.confirm('You have unsaved changes. Leave this page and lose them?')) {
                event.preventDefault();
            }
        });

        return () => {
            window.removeEventListener('beforeunload', onBeforeUnload);
            off();
        };
    }, [dirty]);

    const groups: { id: string; title: string; description?: string; fields: Field[] }[] = [
        {
            id: 'form',
            title: 'Form',
            fields: [
                field('title', 'text', 'Title', 'What the form is called in the panel.', { max_length: 200 }),
                field('submit_label', 'text', 'Submit button label', 'Leave it empty to use the default.', { placeholder: defaults.submit_label }),
                field('success', 'textarea', 'Success message', 'Shown after a submission is received. Leave it empty to use the default.', { placeholder: defaults.success }),
                field('redirect', 'text', 'Redirect', 'A path on this site, such as /thanks, to go to after a submission. Leave it empty to stay on the page.', { placeholder: '/thanks' }),
            ],
        },
        {
            id: 'submissions',
            title: 'Submissions',
            fields: [
                field('store', 'toggle', 'Keep submissions', 'Turn it off to send submissions on through connections without storing them.'),
                field('retention_days', 'integer', 'Delete submissions after (days)', '0 keeps them until you delete them.', { min: 0 }),
            ],
        },
        {
            id: 'spam',
            title: 'Spam trap',
            description: 'A hidden input that people leave empty and many bots fill in.',
            fields: [
                field('honeypot', 'text', 'Name of the hidden input', `Leave it empty to turn the spam trap off. The default name is ${defaults.honeypot}.`),
                field('honeypot_behavior', 'select', 'When it catches a submission', stores ? 'Ignore it, or keep it as spam to review.' : 'To keep caught submissions as spam, turn on “Keep submissions” first.', {
                    options: [
                        { value: 'ignore', label: 'Ignore it' },
                        ...(stores || values.honeypot_behavior === 'spam' ? [{ value: 'spam', label: 'Keep it as spam' }] : []),
                    ],
                }),
            ],
        },
    ];
    const access: Field[] = [
        field('access.limit', 'integer', 'Submission limit', '0 for no limit.', { min: 0 }),
        field('access.limit_period', 'select', 'Limit counts', 'What period the limit is counted over.', { options: periodOptions }),
        field('access.require_login', 'toggle', 'Login required', 'Only signed-in visitors may submit.'),
        field('access.closed_message', 'text', 'Message when closed', 'Shown when the form is closed or its limit is reached. Leave it empty to use the default.'),
        field('access.login_message', 'text', 'Message when login is needed', 'Shown to visitors who are not signed in. Leave it empty to use the default.'),
    ];

    const summary = useMemo(() => Object.entries(errors).map(([key, message]) => ({ key, message })), [errors]);
    const closeAt = typeof values['access.close_at'] === 'string' ? values['access.close_at'] : '';
    const labelFor = (key: string) => {
        const all = [...groups.flatMap((g) => g.fields), ...access, ...sections.flatMap((s) => s.fields.map((f) => ({ ...f, handle: `config.${f.handle}` })))];
        if (key === 'access.close_at') return 'Closes at';
        if (key === 'form') return 'The form';
        if (key === 'with_submissions') return 'Delete the form';

        return all.find((f) => f.handle === key)?.display ?? key;
    };

    const destroy = () => {
        setDeleting(true);
        setDeleteError(null);
        router.delete(deleteUrl, {
            data: submissions > 0 ? { with_submissions: true } : {},
            onError: (errs) => {
                setDeleteError(errs.with_submissions ?? errs.form ?? Object.values(errs)[0] ?? 'The form couldn’t be deleted.');
            },
            onFinish: () => setDeleting(false),
        });
    };
    const mayDeleteSubmissions = permissions.delete;

    return (
        <Layout
            title={`${formInfo.title} settings`}
            breadcrumbs={[
                { label: 'Dashboard', href: cpUrl(base) },
                { label: 'Forms', href: cpUrl(base, 'forms') },
                { label: formInfo.title, href: cpUrl(base, 'forms', formInfo.handle) },
                { label: 'Settings' },
            ]}
            meta={
                dirty ? (
                    <span className="inline-flex shrink-0 items-center gap-1.5 rounded-full bg-warning-soft px-2 py-0.5 text-xs font-medium text-warning">
                        <span aria-hidden="true" className="size-1.5 rounded-full bg-warning" />
                        Unsaved changes
                    </span>
                ) : null
            }
            actions={
                <button type="submit" form="settings-form" className="sk-btn sk-btn-primary min-w-20" disabled={form.processing}>
                    {form.processing ? 'Saving…' : 'Save'}
                </button>
            }
        >
            <FormTabs form={formInfo} permissions={permissions} current="settings" />

            <form id="settings-form" onSubmit={submit} noValidate className="max-w-3xl space-y-6">
                {summary.length > 0 && (
                    <div
                        ref={summaryRef}
                        tabIndex={-1}
                        role="alert"
                        aria-labelledby="error-summary-title"
                        className="rounded-xl border border-danger/30 bg-danger-soft p-4 focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40"
                    >
                        <h2 id="error-summary-title" className="flex items-center gap-2 font-semibold text-danger">
                            <Icon name="alert" />
                            {summary.length === 1 ? 'There is 1 problem with these settings' : `There are ${summary.length} problems with these settings`}
                        </h2>
                        <ul className="mt-2 space-y-1 pl-6 text-sm">
                            {summary.map((item) => {
                                const target = item.key.startsWith('config.') ? `settings-config-${item.key.slice(7)}` : `settings-${item.key}`;
                                return (
                                    <li key={item.key}>
                                        <a
                                            href={`#${target}`}
                                            className="text-ink underline decoration-danger/40 underline-offset-2 hover:decoration-danger"
                                            onClick={(event) => {
                                                const el = document.getElementById(target);
                                                if (el) {
                                                    event.preventDefault();
                                                    el.scrollIntoView({ block: 'center' });
                                                    el.focus({ preventScroll: true });
                                                }
                                            }}
                                        >
                                            <span className="font-medium">{labelFor(item.key)}:</span> {item.message}
                                        </a>
                                    </li>
                                );
                            })}
                        </ul>
                    </div>
                )}

                {groups.map((group) => (
                    <section key={group.id} aria-labelledby={`settings-${group.id}-title`} className="sk-card p-5 sm:p-6">
                        <h2 id={`settings-${group.id}-title`} className="text-base font-semibold text-ink">
                            {group.title}
                        </h2>
                        {group.description && <p className="mt-0.5 mb-4 text-sm text-muted">{group.description}</p>}
                        <div className={group.description ? '' : 'mt-4'}>
                            <ConfigFields fields={group.fields} values={values} onChange={set} idPrefix="settings" errors={errors} />
                        </div>
                    </section>
                ))}

                <section aria-labelledby="settings-access-title" className="sk-card p-5 sm:p-6">
                    <h2 id="settings-access-title" className="text-base font-semibold text-ink">
                        Access
                    </h2>
                    <p className="mt-0.5 mb-4 text-sm text-muted">Who may submit, and until when.</p>
                    <div className="space-y-5">
                        <div>
                            <label htmlFor="settings-access.close_at" className="mb-1.5 block text-sm font-medium text-ink">
                                Closes at
                            </label>
                            <p className="-mt-0.5 mb-2 text-xs text-muted">After this the form stops taking submissions. Times are in your time zone: {timeZoneLabel()}.</p>
                            <div className="flex flex-wrap items-center gap-2">
                                <input
                                    id="settings-access.close_at"
                                    type="datetime-local"
                                    className="sk-input w-auto"
                                    value={toLocalInput(closeAt)}
                                    onChange={(e) => set('access.close_at', fromLocalInput(e.target.value))}
                                    aria-invalid={errors['access.close_at'] ? true : undefined}
                                    aria-describedby={errors['access.close_at'] ? 'settings-access.close_at-error' : undefined}
                                />
                                {closeAt !== '' && (
                                    <button type="button" className="sk-btn sk-btn-ghost" onClick={() => set('access.close_at', null)}>
                                        Clear
                                        <span className="sr-only"> the closing time</span>
                                    </button>
                                )}
                            </div>
                            {errors['access.close_at'] && <FieldError id="settings-access.close_at-error" message={errors['access.close_at']} />}
                        </div>
                        <ConfigFields fields={access} values={values} onChange={set} idPrefix="settings" errors={errors} />
                    </div>
                </section>

                {sections
                    .filter((s) => s.fields.length > 0)
                    .map((section, i) => (
                        <section key={`${section.display}-${i}`} aria-labelledby={`settings-ext-${i}-title`} className="sk-card p-5 sm:p-6">
                            <h2 id={`settings-ext-${i}-title`} className="mb-4 text-base font-semibold text-ink">
                                {section.display}
                            </h2>
                            <ConfigFields
                                fields={section.fields}
                                values={extra}
                                onChange={(handle, value) => setExtra((e) => ({ ...e, [handle]: value }))}
                                idPrefix="settings-config"
                                errors={Object.fromEntries(section.fields.map((f) => [f.handle, errors[`config.${f.handle}`]]))}
                            />
                        </section>
                    ))}

                <div className="flex justify-end lg:hidden">
                    <button type="submit" className="sk-btn sk-btn-primary min-w-24" disabled={form.processing}>
                        {form.processing ? 'Saving…' : 'Save'}
                    </button>
                </div>

                <section aria-labelledby="settings-delete-title" className="rounded-xl border border-danger/30 p-5 sm:p-6">
                    <h2 id="settings-delete-title" className="text-base font-semibold text-danger">
                        Delete this form
                    </h2>
                    <p className="mt-1 text-sm text-muted">
                        {submissions > 0
                            ? `The form has ${submissions} ${submissions === 1 ? 'submission' : 'submissions'}, which are deleted with it. `
                            : 'The form has no submissions. '}
                        Its connections go too; what a connector already sent stays where it went.
                    </p>
                    {errors.with_submissions && <FieldError id="settings-delete-error" message={errors.with_submissions} />}
                    <button
                        type="button"
                        className="sk-btn sk-btn-danger mt-3"
                        onClick={() => {
                            setDeleteError(null);
                            setConfirmDelete(true);
                        }}
                    >
                        <Icon name="trash" />
                        Delete form
                    </button>
                </section>
            </form>

            <Dialog open={confirmDelete} onClose={() => setConfirmDelete(false)} labelledBy="delete-form-title" describedBy="delete-form-description">
                <div className="p-5">
                    <div className="flex items-start gap-3">
                        <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-danger-soft text-danger">
                            <Icon name="trash" />
                        </span>
                        <div>
                            <h2 id="delete-form-title" className="text-base font-semibold">
                                Delete “{formInfo.title}”?
                            </h2>
                            <p id="delete-form-description" className="mt-1 text-sm text-muted">
                                {submissions > 0
                                    ? mayDeleteSubmissions
                                        ? `This deletes the form and its ${submissions} ${submissions === 1 ? 'submission' : 'submissions'}. It can’t be undone.`
                                        : `The form has ${submissions} ${submissions === 1 ? 'submission' : 'submissions'}, and deleting them needs a permission you don’t have, so the form can’t be deleted.`
                                    : 'The form and its connections are deleted. It can’t be undone.'}
                            </p>
                            {deleteError && (
                                <p role="alert" className="mt-2 text-sm font-medium text-danger">
                                    {deleteError}
                                </p>
                            )}
                        </div>
                    </div>
                </div>
                <div className="flex justify-end gap-2 rounded-b-xl border-t border-line bg-sunken px-5 py-3">
                    <button type="button" className="sk-btn sk-btn-secondary" onClick={() => setConfirmDelete(false)} autoFocus>
                        Cancel
                    </button>
                    <button type="button" className="sk-btn bg-danger text-white shadow-xs hover:opacity-90" onClick={destroy} disabled={deleting || (submissions > 0 && !mayDeleteSubmissions)}>
                        {deleting ? 'Deleting…' : submissions > 0 ? 'Delete form and submissions' : 'Delete form'}
                    </button>
                </div>
            </Dialog>
        </Layout>
    );
}
