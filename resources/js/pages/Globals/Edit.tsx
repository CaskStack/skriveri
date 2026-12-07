import { router, useForm, usePage } from '@inertiajs/react';
import { Fragment, useCallback, useEffect, useRef, type FormEvent } from 'react';
import { ChangeMessage } from '../../components/ChangeMessage';
import { HistoryPanel } from '../../components/History';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { emptyValue } from '../../fields';
import { FieldShell, fieldId } from '../../fields/FieldShell';
import { globalPermission, useCan } from '../../lib/can';
import { cpUrl } from '../../lib/paths';
import { historyUrl } from '../../lib/revisions';
import type { Blueprint, GlobalsEditProps } from '../../types';

// Inertia's form types need concrete values, and a field value may be
// anything that encodes to JSON.
// eslint-disable-next-line @typescript-eslint/no-explicit-any
type FormShape = { data: Record<string, any>; message: string; overrides: string[] };

/**
 * The form's starting values: the stored ones, or each field's empty value.
 * overrides lists, outside the default site, the fields with a value of
 * the site's own; the others show the default site's.
 */
function initialValues(blueprint: Blueprint, values: Record<string, unknown>, inherited: string[]): FormShape {
    const data: Record<string, unknown> = {};
    for (const field of blueprint.fields) {
        data[field.handle] = values[field.handle] ?? emptyValue(field);
    }
    // Keep values the blueprint doesn't list, so saving doesn't drop them.
    for (const [key, value] of Object.entries(values)) {
        if (!(key in data)) data[key] = value;
    }
    const overrides = Object.keys(data).filter((key) => key in values && !inherited.includes(key));

    return { data, message: '', overrides };
}

export default function GlobalsEdit() {
    const { global } = usePage<GlobalsEditProps>().props;

    // A new key per set gives the form fresh state when moving between sets.
    return <GlobalForm key={`${global.handle}:${global.site ?? ''}`} />;
}

function fieldHandle(key: string): string {
    return key.startsWith('data.') ? key.slice(5).split('.')[0] : key;
}

function GlobalForm() {
    const { skriveri, global, blueprint, values, options, inherited = [], defaults = null, site, sites } = usePage<GlobalsEditProps>().props;
    const base = skriveri.path;
    const href = cpUrl(base, 'globals', global.handle);
    // With several sites, outside the default site, a field without a value
    // of its own shows the default site's, until it is overridden.
    const fallback = defaults !== null && site !== undefined && !site.default;
    const defaultSite = sites?.find((s) => s.default)?.title ?? 'the default site';
    const notInSite = site !== undefined && global.site !== undefined && global.site !== site.handle;

    // What the user's roles allow. The backend refuses the rest; this only
    // keeps the page from offering it.
    const abilities = useCan().global(global.handle);
    const readOnly = !abilities.edit || notInSite;
    const lockedReason = notInSite
        ? `This global set isn’t in ${site?.title}, so these are the values of ${defaultSite}. Switch to ${defaultSite} to change them, or add ${site?.handle} to the set’s sites.`
        : readOnly
          ? `You can view these values, but changing them needs the “${globalPermission('edit', global.handle)}” permission.`
          : null;

    const form = useForm<FormShape>(initialValues(blueprint, values, inherited));
    const overridden = (handle: string) => !fallback || form.data.overrides.includes(handle);
    const setOverride = (handle: string, on: boolean) =>
        form.setData((prev) => ({
            ...prev,
            overrides: on ? [...prev.overrides.filter((h) => h !== handle), handle] : prev.overrides.filter((h) => h !== handle),
            // Clearing an override shows the default site's value again.
            data: on ? prev.data : { ...prev.data, [handle]: defaults?.[handle] ?? emptyValue(blueprint.fields.find((f) => f.handle === handle)!) },
        }));
    const errors = form.errors as Record<string, string>;
    const order = (key: string) => {
        const index = blueprint.fields.findIndex((f) => f.handle === fieldHandle(key));

        return index === -1 ? blueprint.fields.length : index;
    };
    const errorKeys = Object.keys(errors).sort((a, b) => order(a) - order(b));
    const summaryRef = useRef<HTMLDivElement>(null);

    const setField = useCallback(
        (handle: string, value: unknown) => form.setData((prev) => ({ ...prev, data: { ...prev.data, [handle]: value } })),
        [form.setData],
    );

    const fieldError = (handle: string): string | undefined => {
        const key = `data.${handle}`;
        if (errors[key]) return errors[key];
        const nested = errorKeys.find((k) => k.startsWith(`${key}.`));

        return nested ? errors[nested] : undefined;
    };

    const submit = (event?: FormEvent) => {
        event?.preventDefault();
        if (form.processing || readOnly) return;
        // A field with no stored value is sent empty unless it was changed,
        // so a form's starting value, such as a toggle's false, isn't saved
        // as if someone had chosen it.
        form.transform((data) => {
            if (fallback) {
                // Only the site's own values: the rest stay inherited.
                const own: Record<string, unknown> = {};
                for (const handle of data.overrides) {
                    own[handle] = data.data[handle];
                }

                return { data: own, message: data.message };
            }
            const sent = { ...data.data };
            for (const field of blueprint.fields) {
                if (!field.required && !(field.handle in values) && sameValue(sent[field.handle], emptyValue(field))) {
                    sent[field.handle] = null;
                }
            }

            return { data: sent, message: data.message };
        });
        form.put(href, {
            preserveScroll: true,
            preserveState: 'errors' as const,
            onError: () => window.requestAnimationFrame(() => summaryRef.current?.focus()),
        });
    };

    // Save with Ctrl+S or Cmd+S.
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

    // Warn before leaving with unsaved changes, by link or by closing the tab.
    const dirty = form.isDirty;
    useEffect(() => {
        if (!dirty) return;
        const onBeforeUnload = (event: BeforeUnloadEvent) => {
            event.preventDefault();
        };
        window.addEventListener('beforeunload', onBeforeUnload);
        const off = router.on('before', (event) => {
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

    return (
        <Layout
            title={global.title}
            breadcrumbs={[{ label: 'Dashboard', href: cpUrl(base) }, { label: 'Globals' }, { label: global.title }]}
            meta={
                dirty ? (
                    <span className="inline-flex shrink-0 items-center gap-1.5 rounded-full bg-warning-soft px-2 py-0.5 text-xs font-medium text-warning">
                        <span aria-hidden="true" className="size-1.5 rounded-full bg-warning" />
                        Unsaved changes
                    </span>
                ) : null
            }
            actions={
                !readOnly && (
                    <button type="submit" form="global-form" className="sk-btn sk-btn-primary min-w-20" disabled={form.processing}>
                        {form.processing ? 'Saving…' : 'Save'}
                    </button>
                )
            }
        >
            <form id="global-form" onSubmit={submit} noValidate>
                {lockedReason && (
                    <div role="status" className="mb-6 flex items-start gap-3 rounded-xl border border-line bg-sunken p-4 text-sm text-muted">
                        <Icon name="lock" className="mt-0.5 size-4 text-subtle" />
                        <p>{lockedReason}</p>
                    </div>
                )}
                {/* A disabled fieldset disables every control in it, so read-only values can't be edited. */}
                <fieldset disabled={readOnly} className="contents">
                    {errorKeys.length > 0 && (
                        <div
                            ref={summaryRef}
                            tabIndex={-1}
                            role="alert"
                            aria-labelledby="error-summary-title"
                            className="mb-6 rounded-xl border border-danger/30 bg-danger-soft p-4 focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40"
                        >
                            <h2 id="error-summary-title" className="flex items-center gap-2 font-semibold text-danger">
                                <Icon name="alert" />
                                {errorKeys.length === 1 ? 'There is 1 problem with these values' : `There are ${errorKeys.length} problems with these values`}
                            </h2>
                            <ul className="mt-2 space-y-1 pl-6 text-sm">
                                {errorKeys.map((key) => {
                                    const handle = fieldHandle(key);
                                    const field = blueprint.fields.find((f) => f.handle === handle);

                                    return (
                                        <li key={key}>
                                            <a
                                                href={`#${fieldId(handle)}`}
                                                className="text-ink underline decoration-danger/40 underline-offset-2 hover:decoration-danger"
                                                onClick={(event) => {
                                                    const target = document.getElementById(fieldId(handle));
                                                    if (target) {
                                                        event.preventDefault();
                                                        target.scrollIntoView({ block: 'center' });
                                                        target.focus({ preventScroll: true });
                                                    }
                                                }}
                                            >
                                                <span className="font-medium">{field ? field.display || field.handle : handle}:</span> {errors[key]}
                                            </a>
                                        </li>
                                    );
                                })}
                            </ul>
                        </div>
                    )}

                    <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
                        <section aria-label="Values" className="sk-card space-y-6 p-5 sm:p-6">
                            {blueprint.fields.length === 0 ? (
                                <p className="text-sm text-muted">
                                    The <code className="font-mono text-xs">{blueprint.handle}</code> blueprint has no fields yet.
                                </p>
                            ) : (
                                blueprint.fields.map((field) => {
                                    const shell = (
                                        <FieldShell
                                            field={field}
                                            value={form.data.data[field.handle]}
                                            onChange={(value) => setField(field.handle, value)}
                                            error={fieldError(field.handle)}
                                            values={form.data.data}
                                            entryOptions={options?.entries ?? {}}
                                            termOptions={options?.terms ?? {}}
                                        />
                                    );
                                    if (!fallback) {
                                        return <Fragment key={field.handle}>{shell}</Fragment>;
                                    }
                                    const own = overridden(field.handle);

                                    return (
                                        <div key={field.handle} className={own ? '' : 'rounded-lg border border-dashed border-line p-3'}>
                                            <fieldset disabled={!own} className={own ? 'contents' : 'opacity-75'}>
                                                {shell}
                                            </fieldset>
                                            <div className="mt-2 flex flex-wrap items-center justify-between gap-2 text-xs">
                                                {own ? (
                                                    <span className="text-muted">Overridden for {site?.title}</span>
                                                ) : (
                                                    <span className="inline-flex items-center gap-1 text-muted">
                                                        <Icon name="link" className="size-3" />
                                                        Inherited from {defaultSite}
                                                    </span>
                                                )}
                                                {!readOnly && (
                                                    <button
                                                        type="button"
                                                        className="rounded font-medium text-accent hover:text-accent-hover"
                                                        onClick={() => setOverride(field.handle, !own)}
                                                    >
                                                        {own ? `Use ${defaultSite}’s value` : 'Override'}
                                                    </button>
                                                )}
                                            </div>
                                        </div>
                                    );
                                })
                            )}
                        </section>

                        <aside aria-label="About these values" className="space-y-4 lg:sticky lg:top-20">
                            {global.revisions && !readOnly && (
                                <ChangeMessage value={form.data.message} onChange={(message) => form.setData('message', message)} error={errors.message} />
                            )}
                            {global.revisions && <HistoryPanel base={base} url={historyUrl(base, { global: global.handle })} unsaved={dirty} />}
                            <dl className="sk-card space-y-2 p-5 text-xs text-muted">
                                {site && (
                                    <div className="flex justify-between gap-3">
                                        <dt>Site</dt>
                                        <dd className="truncate text-subtle">
                                            {site.title} ({site.locale})
                                        </dd>
                                    </div>
                                )}
                                <div className="flex justify-between gap-3">
                                    <dt>Handle</dt>
                                    <dd className="truncate font-mono text-subtle">{global.handle}</dd>
                                </div>
                                <div className="flex justify-between gap-3">
                                    <dt>Blueprint</dt>
                                    <dd className="truncate font-mono text-subtle">{global.blueprint}</dd>
                                </div>
                                <div className="flex justify-between gap-3">
                                    <dt>Last saved</dt>
                                    <dd className="text-subtle">{global.updated_at ? new Date(global.updated_at).toLocaleString() : 'Never'}</dd>
                                </div>
                            </dl>
                            <p className="px-1 text-xs text-muted">
                                These values are used across the whole site. In a template, read them with{' '}
                                <code className="font-mono">{`skriveriGlobal "${global.handle}"`}</code>.
                            </p>
                            {!readOnly && (
                                <p className="hidden px-1 text-xs text-subtle lg:block">
                                    Press <kbd className="rounded border border-line bg-surface px-1 font-sans">Ctrl</kbd> +{' '}
                                    <kbd className="rounded border border-line bg-surface px-1 font-sans">S</kbd> to save.
                                </p>
                            )}
                        </aside>
                    </div>
                </fieldset>
            </form>
        </Layout>
    );
}

/** Whether two field values are the same, as JSON. */
function sameValue(a: unknown, b: unknown): boolean {
    return JSON.stringify(a ?? null) === JSON.stringify(b ?? null);
}
