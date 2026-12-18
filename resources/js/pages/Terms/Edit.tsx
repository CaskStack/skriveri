import { Link, router, useForm, usePage } from '@inertiajs/react';
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { Dialog } from '../../components/Dialog';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { Spinner } from '../../components/Spinner';
import { VersionReview } from '../../components/VersionReview';
import { emptyValue } from '../../fields';
import { FieldErrorsProvider } from '../../fields/FieldErrors';
import { FieldError, FieldShell } from '../../fields/FieldShell';
import { SlugInput } from '../../fields/SlugInput';
import { termPermission, useCan } from '../../lib/can';
import { formatDateTime, formatRelative } from '../../lib/dates';
import { compareOrder, errorLabel as errorSummaryLabel, errorOrder, errorTargetId, summaryKeys, topLevelError, valuePathOf } from '../../lib/fieldErrors';
import { focusValuePath } from '../../lib/structured';
import { cpUrl } from '../../lib/paths';
import { termSlug } from '../../lib/terms';
import type { Blueprint, Term, TermsEditProps } from '../../types';
import { useUnsavedChanges } from '../../lib/useUnsavedChanges';

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type FormShape = { slug: string; title: string; data: Record<string, any> };

function initialValues(blueprint: Blueprint, term: Term | null): FormShape {
    const data: Record<string, unknown> = {};
    for (const field of blueprint.fields) {
        data[field.handle] = term ? (term.data[field.handle] ?? emptyValue(field)) : emptyValue(field);
    }
    for (const [key, value] of Object.entries(term?.data ?? {})) {
        if (!(key in data)) data[key] = value;
    }

    return { slug: term?.slug ?? '', title: term?.title ?? '', data };
}

/** A term's page: its title and fields, the entries that use it, and renaming and deleting it. */
export default function TermsEdit() {
    const { taxonomy, term } = usePage<TermsEditProps>().props;

    return <TermForm key={term?.slug ?? `new-${taxonomy.handle}`} />;
}

function errorLabel(key: string, errors: Record<string, string>, blueprint: Blueprint): string {
    return errorSummaryLabel(key, errors, blueprint.fields, (k) => (k === 'slug' ? 'Slug' : k === 'title' ? 'Title' : k));
}

function errorTarget(key: string): string {
    return errorTargetId(key, (k) => (k === 'slug' ? 'term-slug' : k === 'title' ? 'term-title' : k));
}

function TermForm() {
    const { skriveri, taxonomy, blueprint, term, entries, options, live_version: latest } = usePage<TermsEditProps>().props;
    const keptSets = usePage<TermsEditProps>().props.kept_sets;
    const base = skriveri.path;
    const indexHref = cpUrl(base, 'taxonomies', taxonomy.handle);
    const creating = term === null;
    const abilities = useCan().taxonomy(taxonomy.handle);
    const readOnly = !abilities.edit;

    const initial = initialValues(blueprint, term);
    const form = useForm<FormShape>(initial);
    // The term as this form started from it, to compare with a newer save.
    const [baseSnapshot, setBaseSnapshot] = useState({ version: latest, values: initial });
    const reviewing = !creating && baseSnapshot.version !== latest;
    // The rename dialog's errors are its own; this form shows the rest.
    const formErrors = form.errors as Record<string, string>;
    const errors = useMemo(
        () => Object.fromEntries(Object.entries(formErrors).filter(([key]) => key !== 'merge' && (creating || key !== 'slug') && (!reviewing || key !== 'version_conflict'))),
        [formErrors, creating, reviewing],
    );
    // List problems in the order the form shows them; a nested one sits with its field.
    const errorKeys = useMemo(
        () =>
            summaryKeys(errors)
                .map((key) => ({ key, order: errorOrder(key, blueprint.fields, form.data.data, (k) => (k === 'title' ? -2 : k === 'slug' ? -1 : blueprint.fields.length)) }))
                .sort((a, b) => compareOrder(a.order, b.order))
                .map((e) => e.key),
        [errors, blueprint.fields, form.data.data],
    );
    const summaryRef = useRef<HTMLDivElement>(null);

    const setField = useCallback(
        (handle: string, value: unknown) => form.setData((prev) => ({ ...prev, data: { ...prev.data, [handle]: value } })),
        [form.setData],
    );
    const submit = (event?: FormEvent) => {
        event?.preventDefault();
        if (form.processing || readOnly || reviewing) return;
        const visit = {
            preserveScroll: true,
            preserveState: 'errors' as const,
            onError: (issues: Record<string, string>) => {
                if (!issues.version_conflict) window.requestAnimationFrame(() => summaryRef.current?.focus());
            },
        };
        form.transform((data) => {
            const sent: Record<string, unknown> = {};
            for (const [key, value] of Object.entries(data.data)) {
                const field = blueprint.fields.find((f) => f.handle === key);
                // An untouched empty value isn't saved as if someone had chosen it.
                sent[key] = field && !field.required && !(key in (term?.data ?? {})) && JSON.stringify(value ?? null) === JSON.stringify(emptyValue(field) ?? null) ? null : value;
            }

            return creating ? { slug: data.slug, title: data.title, data: sent } : { version: baseSnapshot.version, title: data.title, data: sent };
        });
        if (creating) {
            form.post(indexHref, visit);
        } else {
            form.put(cpUrl(base, 'taxonomies', taxonomy.handle, term.slug), visit);
        }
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

    const dirty = form.isDirty;
    useUnsavedChanges(dirty);

    const name = form.data.title.trim() || (creating ? '' : term.display);
    const pageTitle = creating ? `New ${taxonomy.title} term` : name;

    return (
        <Layout
            title={pageTitle}
            breadcrumbs={[{ label: 'Dashboard', href: cpUrl(base) }, { label: taxonomy.title, href: indexHref }, { label: creating ? 'New term' : name }]}
            meta={
                dirty ? (
                    <span className="inline-flex shrink-0 items-center gap-1.5 rounded-full bg-warning-soft px-2 py-0.5 text-xs font-medium text-warning">
                        <span aria-hidden="true" className="size-1.5 rounded-full bg-warning" />
                        Unsaved changes
                    </span>
                ) : null
            }
            actions={
                <>
                    {!creating && abilities.edit && <RenameButton term={term} taxonomyTitle={taxonomy.title} href={cpUrl(base, 'taxonomies', taxonomy.handle, term.slug, 'rename')} />}
                    {!creating && abilities.delete && <DeleteButton term={term} href={cpUrl(base, 'taxonomies', taxonomy.handle, term.slug)} />}
                    {!readOnly && (
                        <button type="submit" form="term-form" className="sk-btn sk-btn-primary min-w-20" disabled={form.processing || reviewing}>
                            {form.processing ? (
                                <>
                                    <Spinner />
                                    Saving…
                                </>
                            ) : (
                                'Save'
                            )}
                        </button>
                    )}
                </>
            }
        >
            <form id="term-form" onSubmit={submit} noValidate>
                {reviewing && !readOnly && (
                    <VersionReview key={latest} original={baseSnapshot.values} current={initial} mine={form.data} labels={{ title: 'Title' }}
                        onApply={(merged) => {
                            form.setData(merged);
                            setBaseSnapshot({ version: latest, values: initial });
                            form.clearErrors();
                        }} />
                )}
                {readOnly && (
                    <div role="status" className="mb-6 flex items-start gap-3 rounded-xl border border-line bg-sunken p-4 text-sm text-muted">
                        <Icon name="lock" className="mt-0.5 size-4 text-subtle" />
                        <p>You can view this term, but changing it needs the “{termPermission('edit', taxonomy.handle)}” permission.</p>
                    </div>
                )}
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
                                {errorKeys.length === 1 ? 'There is 1 problem with this term' : `There are ${errorKeys.length} problems with this term`}
                            </h2>
                            <ul className="mt-2 space-y-1 pl-6 text-sm">
                                {errorKeys.map((key) => (
                                    <li key={key}>
                                        <a
                                            href={`#${errorTarget(key)}`}
                                            className="text-ink underline decoration-danger/40 underline-offset-2 hover:decoration-danger"
                                            onClick={(event) => {
                                                const path = valuePathOf(key);
                                                if (path !== null) {
                                                    // A value inside a compound field may be hidden in a collapsed set.
                                                    if (focusValuePath(path)) event.preventDefault();

                                                    return;
                                                }
                                                const target = document.getElementById(errorTarget(key));
                                                if (target) {
                                                    event.preventDefault();
                                                    target.scrollIntoView({ block: 'center' });
                                                    target.focus({ preventScroll: true });
                                                }
                                            }}
                                        >
                                            <span className="font-medium">{errorLabel(key, errors, blueprint)}:</span> {errors[key]}
                                        </a>
                                    </li>
                                ))}
                            </ul>
                        </div>
                    )}

                    <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
                        <section aria-label="Term" className="sk-card space-y-6 p-5 sm:p-6">
                            <div>
                                <label htmlFor="term-title" className="mb-1.5 block text-sm font-medium text-ink">
                                    Title
                                </label>
                                <input
                                    id="term-title"
                                    type="text"
                                    className="sk-input"
                                    value={form.data.title}
                                    maxLength={200}
                                    placeholder={creating ? 'Laravel Go' : term.display}
                                    onChange={(event) => form.setData('title', event.target.value)}
                                    aria-invalid={errors.title ? true : undefined}
                                    aria-describedby={['term-title-help', errors.title ? 'term-title-error' : ''].filter(Boolean).join(' ')}
                                />
                                <p id="term-title-help" className="mt-1 text-xs text-muted">
                                    How the term is shown. Without one, it is shown as its slug made readable.
                                </p>
                                {errors.title && <FieldError id="term-title-error" message={errors.title} />}
                            </div>
                            {creating && (
                                <div>
                                    <label htmlFor="term-slug" className="mb-1.5 block text-sm font-medium text-ink">
                                        Slug
                                        <span aria-hidden="true" className="ml-0.5 text-danger">
                                            *
                                        </span>
                                        <span className="sr-only"> (required)</span>
                                    </label>
                                    <SlugInput
                                        id="term-slug"
                                        value={form.data.slug}
                                        onChange={(slug) => form.setData((prev) => ({ ...prev, slug }))}
                                        source={form.data.title}
                                        sourceLabel="title"
                                        required
                                        error={errors.slug}
                                        describedBy={['term-slug-help', errors.slug ? 'term-slug-error' : ''].filter(Boolean).join(' ')}
                                    />
                                    <p id="term-slug-help" className="mt-1 text-xs text-muted">
                                        What entries store, and the term’s address on the site.
                                    </p>
                                    {errors.slug && <FieldError id="term-slug-error" message={errors.slug} />}
                                </div>
                            )}
                            <FieldErrorsProvider errors={errors} clearErrors={form.clearErrors as (...keys: string[]) => void} keptSets={keptSets} scope={term ? `term:${taxonomy.handle}:${term.slug}` : null}>
                                {blueprint.fields.map((field) => (
                                    <FieldShell
                                        key={field.handle}
                                        field={field}
                                        value={form.data.data[field.handle]}
                                        onChange={(value) => setField(field.handle, value)}
                                        error={topLevelError(field, errors)}
                                        values={form.data.data}
                                        entryOptions={options?.entries ?? {}}
                                        termOptions={options?.terms ?? {}}
                                        formOptions={options?.forms ?? {}}
                                    />
                                ))}
                            </FieldErrorsProvider>
                        </section>

                        <aside aria-label="Term details" className="space-y-4 lg:sticky lg:top-20">
                            {!creating && <Usage term={term} entries={entries} base={base} />}
                            {creating && (
                                <p className="px-1 text-sm text-muted">
                                    Terms also appear when an entry uses one: type it into the entry’s {taxonomy.title.toLowerCase()} field. Create a term here to give it a title or fields first.
                                </p>
                            )}
                            <p className={`hidden px-1 text-xs text-subtle ${readOnly ? '' : 'lg:block'}`}>
                                Press <kbd className="rounded border border-line bg-surface px-1 font-sans">Ctrl</kbd> +{' '}
                                <kbd className="rounded border border-line bg-surface px-1 font-sans">S</kbd> to save.
                            </p>
                        </aside>
                    </div>
                </fieldset>
            </form>
        </Layout>
    );
}

/** How many entries use the term, the first of them, and where it is on the site. */
function Usage({ term, entries, base }: { term: Term; entries: TermsEditProps['entries']; base: string }) {
    return (
        <div className="sk-card space-y-4 p-5 text-sm">
            <dl className="space-y-2">
                <div className="flex justify-between gap-3">
                    <dt className="text-muted">Slug</dt>
                    <dd className="truncate font-mono text-xs text-ink" title={term.slug}>
                        {term.slug}
                    </dd>
                </div>
                <div className="flex justify-between gap-3">
                    <dt className="text-muted">Used by</dt>
                    <dd className="text-ink tabular-nums">{term.count === 1 ? '1 entry' : `${term.count} entries`}</dd>
                </div>
                {term.updated_at && (
                    <div className="flex justify-between gap-3">
                        <dt className="text-muted">Updated</dt>
                        <dd className="text-ink">
                            <time dateTime={term.updated_at} title={formatDateTime(term.updated_at)}>
                                {formatRelative(term.updated_at)}
                            </time>
                        </dd>
                    </div>
                )}
                {term.url && term.count > 0 && (
                    <div className="flex justify-between gap-3">
                        <dt className="text-muted">On the site</dt>
                        <dd className="min-w-0">
                            <a href={term.url} target="_blank" rel="noopener noreferrer" className="inline-flex max-w-full items-center gap-1 text-accent hover:text-accent-hover">
                                <span className="truncate">{term.url}</span>
                                <Icon name="arrowUpRight" className="size-3" />
                            </a>
                        </dd>
                    </div>
                )}
            </dl>
            {!term.stored && (
                <p className="rounded-md bg-sunken px-3 py-2 text-xs text-muted">
                    Entries use this term, but it has no title or fields of its own yet. Saving gives it some.
                </p>
            )}
            {entries.length > 0 && (
                <div>
                    <h2 className="mb-1.5 text-xs font-medium tracking-wide text-subtle uppercase">Entries</h2>
                    <ul className="space-y-1">
                        {entries.map((entry) => (
                            <li key={entry.id} className="flex items-center gap-2">
                                <Icon name="file" className="size-3.5 text-subtle" />
                                <Link href={cpUrl(base, 'collections', entry.collection, entry.id)} className="truncate text-ink hover:text-accent">
                                    {entry.title}
                                </Link>
                                {entry.status === 'draft' && <span className="shrink-0 text-xs text-subtle">Draft</span>}
                            </li>
                        ))}
                    </ul>
                    {term.count > entries.length && <p className="mt-1.5 text-xs text-subtle">And {term.count - entries.length} more.</p>}
                </div>
            )}
        </div>
    );
}

/** Renames the term in every entry that uses it, or merges it into another. */
function RenameButton({ term, href, taxonomyTitle }: { term: Term; href: string; taxonomyTitle: string }) {
    const [open, setOpen] = useState(false);
    const form = useForm({ slug: term.slug, merge: false });
    const errors = form.errors as Record<string, string>;
    const conflict = errors.merge !== undefined || form.data.merge;
    const suggested = termSlug(form.data.slug);

    const submit = (event: FormEvent) => {
        event.preventDefault();
        form.post(href, { preserveScroll: true, onSuccess: () => setOpen(false) });
    };

    return (
        <>
            <button
                type="button"
                className="sk-btn sk-btn-secondary"
                onClick={() => {
                    form.reset();
                    form.clearErrors();
                    setOpen(true);
                }}
            >
                <Icon name="pencil" />
                Rename
            </button>
            <Dialog open={open} onClose={() => setOpen(false)} labelledBy="rename-title" describedBy="rename-description">
                <form onSubmit={submit} noValidate>
                    <div className="space-y-4 p-5">
                        <div>
                            <h2 id="rename-title" className="text-base font-semibold">
                                Rename “{term.display}”
                            </h2>
                            <p id="rename-description" className="mt-1 text-sm text-muted">
                                The new slug replaces “{term.slug}” in{' '}
                                <strong className="font-medium text-ink">{term.count === 1 ? '1 entry' : `${term.count} entries`}</strong>, and the term’s page moves with it.
                            </p>
                        </div>
                        <div>
                            <label htmlFor="rename-slug" className="mb-1.5 block text-sm font-medium text-ink">
                                New slug
                            </label>
                            <input
                                id="rename-slug"
                                type="text"
                                autoFocus
                                className="sk-input font-mono text-[0.8125rem]"
                                value={form.data.slug}
                                onChange={(event) => form.setData('slug', event.target.value)}
                                aria-invalid={errors.slug ? true : undefined}
                                aria-describedby={errors.slug ? 'rename-slug-error' : undefined}
                            />
                            {errors.slug && <FieldError id="rename-slug-error" message={errors.slug} />}
                            {!errors.slug && suggested !== form.data.slug && suggested !== '' && (
                                <button type="button" className="mt-1 text-xs text-accent hover:text-accent-hover" onClick={() => form.setData('slug', suggested)}>
                                    Use “{suggested}”
                                </button>
                            )}
                        </div>
                        {conflict && (
                            <label className="flex items-start gap-2.5 rounded-md border border-warning/40 bg-warning-soft p-3 text-sm">
                                <input type="checkbox" className="mt-0.5" checked={form.data.merge} onChange={(event) => form.setData('merge', event.target.checked)} />
                                <span>
                                    <span className="font-medium text-ink">Merge into the existing term</span>
                                    <span className="block text-xs text-muted">
                                        The two {taxonomyTitle.toLowerCase()} terms become one, which keeps the existing term’s title and fields.
                                    </span>
                                </span>
                            </label>
                        )}
                    </div>
                    <div className="flex justify-end gap-2 rounded-b-xl border-t border-line bg-sunken px-5 py-3">
                        <button type="button" className="sk-btn sk-btn-secondary" onClick={() => setOpen(false)}>
                            Cancel
                        </button>
                        <button type="submit" className="sk-btn sk-btn-primary" disabled={form.processing || form.data.slug.trim() === ''}>
                            {form.processing ? 'Renaming…' : form.data.merge ? 'Merge terms' : 'Rename term'}
                        </button>
                    </div>
                </form>
            </Dialog>
        </>
    );
}

/** Deletes the term's data and removes it from every entry that uses it. */
function DeleteButton({ term, href }: { term: Term; href: string }) {
    const [open, setOpen] = useState(false);
    const [deleting, setDeleting] = useState(false);

    return (
        <>
            <button type="button" className="sk-btn sk-btn-danger" onClick={() => setOpen(true)}>
                <Icon name="trash" />
                Delete
            </button>
            <Dialog open={open} onClose={() => setOpen(false)} labelledBy="delete-title" describedBy="delete-description">
                <div className="p-5">
                    <div className="flex items-start gap-3">
                        <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-danger-soft text-danger">
                            <Icon name="trash" />
                        </span>
                        <div>
                            <h2 id="delete-title" className="text-base font-semibold">
                                Delete this term?
                            </h2>
                            <p id="delete-description" className="mt-1 text-sm text-muted">
                                {term.count === 0 ? (
                                    <>“{term.display}” will be deleted permanently. No entry uses it.</>
                                ) : (
                                    <>
                                        “{term.display}” will be removed from{' '}
                                        <strong className="font-medium text-ink">{term.count === 1 ? '1 entry' : `${term.count} entries`}</strong>
                                        {term.stored ? ', and its title and fields deleted' : ''}. This can’t be undone.
                                    </>
                                )}
                            </p>
                        </div>
                    </div>
                </div>
                <div className="flex justify-end gap-2 rounded-b-xl border-t border-line bg-sunken px-5 py-3">
                    <button type="button" className="sk-btn sk-btn-secondary" onClick={() => setOpen(false)} autoFocus>
                        Cancel
                    </button>
                    <button
                        type="button"
                        className="sk-btn bg-danger text-white shadow-xs hover:opacity-90"
                        disabled={deleting}
                        onClick={() => {
                            setDeleting(true);
                            router.delete(href, { onFinish: () => setDeleting(false) });
                        }}
                    >
                        {deleting ? 'Deleting…' : term.count > 0 ? `Delete and remove from ${term.count === 1 ? '1 entry' : `${term.count} entries`}` : 'Delete term'}
                    </button>
                </div>
            </Dialog>
        </>
    );
}
