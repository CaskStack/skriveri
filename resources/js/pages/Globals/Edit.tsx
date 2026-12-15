import { router, useForm, usePage } from '@inertiajs/react';
import { Fragment, useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { VersionReview } from '../../components/VersionReview';
import { ChangeMessage } from '../../components/ChangeMessage';
import { HistoryPanel } from '../../components/History';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { emptyValue } from '../../fields';
import { FieldErrorsProvider } from '../../fields/FieldErrors';
import { FieldShell } from '../../fields/FieldShell';
import { globalPermission, useCan } from '../../lib/can';
import { compareOrder, errorLabel, errorOrder, errorTargetId, summaryKeys, topLevelError, valuePathOf } from '../../lib/fieldErrors';
import { cpUrl } from '../../lib/paths';
import { focusValuePath } from '../../lib/structured';
import { historyUrl } from '../../lib/revisions';
import type { Blueprint, GlobalsEditProps } from '../../types';

// Inertia's form types need concrete values, and a field value may be
// anything that encodes to JSON.
// eslint-disable-next-line @typescript-eslint/no-explicit-any
type FormShape = { data: Record<string, any>; message: string; overrides: string[] };

/**
 * The form's starting values: the stored ones, or each field's empty value.
 * overrides lists, with a fallback, the fields with a value of the page's
 * own; the others show the inherited values.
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
    const { global, switcher } = usePage<GlobalsEditProps>().props;

    // A new key per set, and per context the panel works in, gives the form
    // fresh state when moving between them.
    return <GlobalForm key={`${global.handle}:${switcher?.current ?? ''}`} />;
}

function GlobalForm() {
    const { skriveri, global, blueprint, values, options, fallback, readonly_reason: readonlyReason, details = [] } = usePage<GlobalsEditProps>().props;
    const keptSets = usePage<GlobalsEditProps>().props.kept_sets;
    const base = skriveri.path;
    const href = cpUrl(base, 'globals', global.handle);
    // With a fallback, such as to another site's values, a field without a
    // value of its own shows the inherited one, until it is overridden.
    const inherited = fallback?.inherited ?? [];

    // What the user's roles allow. The backend refuses the rest; this only
    // keeps the page from offering it.
    const abilities = useCan().global(global.handle);
    const readOnly = !abilities.edit || readonlyReason !== undefined;
    const lockedReason = readonlyReason
        ? readonlyReason
        : readOnly
          ? `You can view these values, but changing them needs the “${globalPermission('edit', global.handle)}” permission.`
          : null;

    const latest = usePage<GlobalsEditProps>().props.live_version;
    const initial = initialValues(blueprint, values, inherited);
    const [baseSnapshot, setBaseSnapshot] = useState({ version: latest, values: initial });
    const form = useForm<FormShape>(initial);
    const reviewing = baseSnapshot.version !== latest;
    const overridden = (handle: string) => !fallback || form.data.overrides.includes(handle);
    const setOverride = (handle: string, on: boolean) =>
        form.setData((prev) => ({
            ...prev,
            overrides: on ? [...prev.overrides.filter((h) => h !== handle), handle] : prev.overrides.filter((h) => h !== handle),
            // Clearing an override shows the inherited value again.
            data: on ? prev.data : { ...prev.data, [handle]: fallback?.defaults[handle] ?? emptyValue(blueprint.fields.find((f) => f.handle === handle)!) },
        }));
    const errors = form.errors as Record<string, string>;
    // List problems in the order the form shows them; a nested one sits with its field.
    const errorKeys = useMemo(
        () =>
            summaryKeys(errors).filter((key) => !reviewing || key !== 'version_conflict')
                .map((key) => ({ key, order: errorOrder(key, blueprint.fields, form.data.data, () => blueprint.fields.length) }))
                .sort((a, b) => compareOrder(a.order, b.order))
                .map((e) => e.key),
        [errors, blueprint.fields, form.data.data, reviewing],
    );
    const summaryRef = useRef<HTMLDivElement>(null);
    // Inertia can report errors before React mounts the summary. Only move
    // focus on appearance, never when a correction clears one of many errors.
    const showSummary = errorKeys.length > 0;
    useEffect(() => {
        if (showSummary && !reviewing) summaryRef.current?.focus();
    }, [showSummary, reviewing]);

    const setField = useCallback(
        (handle: string, value: unknown) => form.setData((prev) => ({ ...prev, data: { ...prev.data, [handle]: value } })),
        [form.setData],
    );

    const submit = (event?: FormEvent) => {
        event?.preventDefault();
        if (form.processing || readOnly || reviewing) return;
        // A field with no stored value is sent empty unless it was changed,
        // so a form's starting value, such as a toggle's false, isn't saved
        // as if someone had chosen it.
        form.transform((data) => {
            if (fallback) {
                // Only the page's own values: the rest stay inherited.
                const own: Record<string, unknown> = {};
                for (const handle of data.overrides) {
                    own[handle] = data.data[handle];
                }

                return { data: own, message: data.message, version: baseSnapshot.version };
            }
            const sent = { ...data.data };
            for (const field of blueprint.fields) {
                if (!field.required && !(field.handle in values) && sameValue(sent[field.handle], emptyValue(field))) {
                    sent[field.handle] = null;
                }
            }

            return { data: sent, message: data.message, version: baseSnapshot.version };
        });
        form.put(href, {
            preserveScroll: true,
            preserveState: 'errors' as const,
            onError: (issues: Record<string, string>) => {
                if (!issues.version_conflict) summaryRef.current?.focus();
            },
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
                    <button type="submit" form="global-form" className="sk-btn sk-btn-primary min-w-20" disabled={form.processing || reviewing}>
                        {form.processing ? 'Saving…' : 'Save'}
                    </button>
                )
            }
        >
            <form id="global-form" onSubmit={submit} noValidate>
                {reviewing && !readOnly && (
                    <VersionReview key={latest} original={baseSnapshot.values} current={initial} mine={form.data}
                        onApply={(merged) => {
                            form.setData({ ...merged, message: form.data.message });
                            setBaseSnapshot({ version: latest, values: initial });
                            form.clearErrors();
                        }} />
                )}
                {lockedReason && (
                    <div role="status" className="mb-6 flex items-start gap-3 rounded-xl border border-line bg-sunken p-4 text-sm text-muted">
                        <Icon name="lock" className="mt-0.5 size-4 text-subtle" />
                        <p>{lockedReason}</p>
                    </div>
                )}
                {/* A disabled fieldset disables every control in it, so read-only values can't be edited. */}
                <fieldset disabled={readOnly} className="contents">
                    {showSummary && (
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
                                    const target = errorTargetId(key, (k) => k);

                                    return (
                                        <li key={key}>
                                            <a
                                                href={`#${target}`}
                                                className="text-ink underline decoration-danger/40 underline-offset-2 hover:decoration-danger"
                                                onClick={(event) => {
                                                    const path = valuePathOf(key);
                                                    if (path !== null) {
                                                        // A value inside a compound field may be hidden in a collapsed set.
                                                        if (focusValuePath(path)) event.preventDefault();

                                                        return;
                                                    }
                                                    const element = document.getElementById(target);
                                                    if (element) {
                                                        event.preventDefault();
                                                        element.scrollIntoView({ block: 'center' });
                                                        element.focus({ preventScroll: true });
                                                    }
                                                }}
                                            >
                                                <span className="font-medium">{errorLabel(key, errors, blueprint.fields, (k) => k)}:</span> {errors[key]}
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
                                <FieldErrorsProvider errors={errors} clearErrors={form.clearErrors as (...keys: string[]) => void} keptSets={keptSets} scope={`global:${global.handle}`}>
                                {blueprint.fields.map((field) => {
                                    const shell = (
                                        <FieldShell
                                            field={field}
                                            value={form.data.data[field.handle]}
                                            onChange={(value) => setField(field.handle, value)}
                                            error={topLevelError(field, errors)}
                                            values={form.data.data}
                                            entryOptions={options?.entries ?? {}}
                                            termOptions={options?.terms ?? {}}
                                            formOptions={options?.forms ?? {}}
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
                                                    <span className="text-muted">Overridden for {fallback.here}</span>
                                                ) : (
                                                    <span className="inline-flex items-center gap-1 text-muted">
                                                        <Icon name="link" className="size-3" />
                                                        Inherited from {fallback.from}
                                                    </span>
                                                )}
                                                {!readOnly && (
                                                    <button
                                                        type="button"
                                                        className="rounded font-medium text-accent hover:text-accent-hover"
                                                        onClick={() => setOverride(field.handle, !own)}
                                                    >
                                                        {own ? `Use ${fallback.from}’s value` : 'Override'}
                                                    </button>
                                                )}
                                            </div>
                                        </div>
                                    );
                                })}
                                </FieldErrorsProvider>
                            )}
                        </section>

                        <aside aria-label="About these values" className="space-y-4 lg:sticky lg:top-20">
                            {global.revisions && !readOnly && (
                                <ChangeMessage value={form.data.message} onChange={(message) => form.setData('message', message)} error={errors.message} />
                            )}
                            {global.revisions && <HistoryPanel base={base} url={historyUrl(base, { global: global.handle })} unsaved={dirty} />}
                            <dl className="sk-card space-y-2 p-5 text-xs text-muted">
                                {details.map((d) => (
                                    <div key={d.label} className="flex justify-between gap-3">
                                        <dt>{d.label}</dt>
                                        <dd className="truncate text-subtle">{d.value}</dd>
                                    </div>
                                ))}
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
