import { Link, router, useForm, usePage } from '@inertiajs/react';
import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type FormEvent } from 'react';
import { VersionReview } from '../../components/VersionReview';
import { ChangeMessage } from '../../components/ChangeMessage';
import { HistoryPanel } from '../../components/History';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { PreviewPane, type PreviewProblem } from '../../components/preview/PreviewPane';
import { usePreview } from '../../components/preview/usePreview';
import { usePreviewLayout } from '../../components/preview/usePreviewLayout';
import { StatusBadge } from '../../components/StatusBadge';
import { emptyValue } from '../../fields';
import { FieldErrorsProvider } from '../../fields/FieldErrors';
import { FieldError, FieldShell } from '../../fields/FieldShell';
import { SlugInput } from '../../fields/SlugInput';
import { fromDateInput, formatDateTime, fromLocalInput, isDateOnly, timeZoneLabel, toDateInput, toLocalInput, today } from '../../lib/dates';
import { entryPermission, useCan } from '../../lib/can';
import { compareOrder, errorLabel as errorSummaryLabel, errorOrder, errorTargetId, summaryKeys, topLevelError, valuePathOf } from '../../lib/fieldErrors';
import { cpUrl } from '../../lib/paths';
import { focusValuePath } from '../../lib/structured';
import { historyUrl } from '../../lib/revisions';
import type { Blueprint, Collection, Field, EntriesEditProps, Entry, EntryPayload, Status, SwitcherOption, Versions } from '../../types';
import { useUnsavedChanges } from '../../lib/useUnsavedChanges';

// Inertia's form types need concrete values, and a field value may be
// anything that encodes to JSON.
// eslint-disable-next-line @typescript-eslint/no-explicit-any
type FormShape = Omit<EntryPayload, 'data'> & { data: Record<string, any> };

/** The form's starting values: the entry's, or each field's empty value. */
function initialValues(collection: Collection, blueprint: Blueprint, entry: Entry | null): FormShape {
    const data: Record<string, unknown> = {};
    for (const field of blueprint.fields) {
        data[field.handle] = entry ? (entry.data[field.handle] ?? emptyValue(field)) : emptyValue(field);
    }
    if (entry) {
        // Keep values the blueprint doesn't list, so saving doesn't drop them.
        for (const [key, value] of Object.entries(entry.data)) {
            if (!(key in data)) data[key] = value;
        }
    }

    return {
        slug: entry?.slug ?? '',
        status: entry?.status ?? 'draft',
        // A new entry of a dated collection is dated today, without a time.
        date: entry ? entry.date : collection.dated ? today() : null,
        data,
        message: '',
    };
}

/**
 * The values a save sends. A field the entry has no value for is sent empty
 * unless it was changed, so a form's starting value, such as a toggle's
 * false, isn't saved as if someone had chosen it. The preview sends the same.
 */
function saveData(values: Record<string, unknown>, stored: Record<string, unknown>, fields: Field[]): Record<string, unknown> {
    const sent = { ...values };
    for (const field of fields) {
        if (!field.required && !(field.handle in stored) && sameValue(sent[field.handle], emptyValue(field))) {
            sent[field.handle] = null;
        }
    }

    return sent;
}

export default function EntriesEdit() {
    const { collection, blueprint, entry } = usePage<EntriesEditProps>().props;

    // A new key per entry gives the form fresh state when a create
    // redirects to the new entry's edit page.
    return <EntryForm key={entry?.id ?? `new-${collection.handle}`} />;
}

/** The attributes beside the blueprint's fields, in the order the page lists their errors. */
const attributeKeys = ['status', 'slug', 'date'];

function errorLabel(key: string, errors: Record<string, string>, blueprint: Blueprint): string {
    if (key === 'working_copy') return 'Working copy';
    if (key === 'publish_at') return 'Publication time';
    return errorSummaryLabel(key, errors, blueprint.fields, (k) => (k === 'slug' ? 'Slug' : k === 'status' ? 'Status' : k === 'date' ? 'Date' : k));
}

function errorTarget(key: string): string {
    return errorTargetId(key, (k) => (k === 'slug' ? 'entry-slug' : k === 'status' ? 'entry-status-draft' : k === 'date' ? 'entry-date' : k));
}

function EntryForm() {
    const { skriveri, collection, blueprint, entry, options, versions, live_url: ownUrl, switcher, preview } = usePage<EntriesEditProps>().props;
    // A failed save may return fresh props. Keep the original version with
    // these form values so retrying never overwrites another editor's work.
    const latestCopy = usePage<EntriesEditProps>().props.working_copy;
    const [copy, setCopy] = useState(latestCopy);
    // The live entry can change under an unchanged copy: the same version
    // comes back marked stale. Take that state (never the form's values) so the
    // page stops offering a save that can only fail and offers the discard.
    const latestStale = latestCopy?.stale;
    useEffect(() => {
        if (latestCopy && copy && latestCopy.version === copy.version && latestStale !== copy.stale) setCopy(latestCopy);
    }, [latestCopy, copy, latestStale]);
    const [editingCopy, setEditingCopy] = useState(!!copy && (!!copy.entry || !copy.can_publish));
    const [publishAt, setPublishAt] = useState(copy?.publish_at ?? null);
    const source = copy?.entry ?? entry;
    const keptSets = usePage<EntriesEditProps>().props.kept_sets;
    // The context the panel works in, such as a site, beside the title.
    const context = switcher?.options.find((o) => o.value === switcher.current);
    const base = skriveri.path;
    const indexHref = cpUrl(base, 'collections', collection.handle);
    const creating = entry === null;

    // What the user's roles allow. The backend refuses the rest; this only
    // keeps the page from offering it.
    const abilities = useCan().collection(collection.handle);
    const publishPermission = entryPermission('publish', collection.handle);
    const lockedReason = !(creating ? abilities.create : abilities.edit)
        ? `You can view this entry, but changing it needs the “${entryPermission(creating ? 'create' : 'edit', collection.handle)}” permission.`
        : copy?.publish_at && !copy.can_publish
          ? `This copy is scheduled for ${formatDateTime(copy.publish_at)}. Only a publisher can change or discard it.`
        : !creating && entry.status === 'published' && !abilities.publish && !copy
          ? `This entry is published, so changing it needs the “${publishPermission}” permission. Ask someone who can publish to make changes or unpublish it.`
          : null;
    const readOnly = lockedReason !== null;

    const latest = usePage<EntriesEditProps>().props.live_version;
    const initial = initialValues(collection, blueprint, source);
    const [baseSnapshot, setBaseSnapshot] = useState({ version: latest, values: initial });
    const form = useForm<FormShape>(initial);
    // Someone else saved, published or discarded the working copy since this
    // form opened: a retry would send the same stale version, so review first.
    const [copySnapshot, setCopySnapshot] = useState({ version: copy?.version, values: initial });
    const copyChanged = !creating && editingCopy && !!copy && !!latestCopy && latestCopy.version !== copySnapshot.version;
    const latestCopyValues = copyChanged ? initialValues(collection, blueprint, latestCopy.entry ?? entry) : initial;
    const reviewing = !creating && (editingCopy ? copyChanged : baseSnapshot.version !== latest);
    const errors = form.errors as Record<string, string>;

    // Live preview: the page as visitors see it, with the form's values.
    const layout = usePreviewLayout(preview.available);
    const previewBody = useMemo(
        () => ({
            collection: collection.handle,
            entry: entry?.id ?? null,
            slug: form.data.slug,
            status: form.data.status,
            date: form.data.date,
            data: saveData(form.data.data, source?.data ?? {}, blueprint.fields),
        }),
        [collection.handle, entry, source, form.data.slug, form.data.status, form.data.date, form.data.data, blueprint.fields],
    );
    // A new entry needs a slug or a title with a letter or digit in it; until then there is nothing to ask the server.
    const previewTitle = previewBody.data.title;
    const previewHold =
        previewBody.slug.trim() === '' && !/[\p{L}\p{N}]/u.test(typeof previewTitle === 'string' ? previewTitle : '') ? 'Add a title or a slug to see a preview of this entry.' : null;
    const previewState = usePreview({ config: preview, body: previewBody, enabled: layout.open, hold: previewHold });
    const previewProblems = useMemo<PreviewProblem[]>(() => {
        const words: Record<string, string> = {};
        for (const [key, list] of Object.entries(previewState.problems)) words[key] = list[0] ?? '';

        return summaryKeys(words)
            .map((key) => ({ key, order: errorOrder(key, blueprint.fields, form.data.data, (k) => blueprint.fields.length + attributeKeys.indexOf(k) + 1) }))
            .sort((a, b) => compareOrder(a.order, b.order))
            .map(({ key }) => ({ key, label: errorLabel(key, words, blueprint), message: words[key] }));
    }, [previewState.problems, blueprint, form.data.data]);
    // List problems in the order the form shows them; a nested one sits with its field.
    const errorKeys = useMemo(
        () =>
            summaryKeys(errors).filter((key) => !reviewing || (key !== 'version_conflict' && key !== 'working_copy'))
                .map((key) => ({ key, order: errorOrder(key, blueprint.fields, form.data.data, (k) => blueprint.fields.length + attributeKeys.indexOf(k) + 1) }))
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
    const setSlug = useCallback((slug: string) => form.setData((prev) => ({ ...prev, slug })), [form.setData]);

    const dirty = form.isDirty || publishAt !== (copy?.publish_at ?? null);
    const saveLabel = editingCopy ? (publishAt ? 'Save and schedule' : 'Save working copy') : copy ? 'Save live' : 'Save';

    const submit = (event?: FormEvent, action: 'save' | 'publish' | 'discard' = 'save') => {
        event?.preventDefault();
        if (form.processing || readOnly || reviewing) return;
        const options = {
            preserveScroll: true,
            // Keep the form on errors; take fresh props after a save.
            preserveState: 'errors' as const,
            // The preview shows what was saved, as the stored entry now is.
            onSuccess: () => previewState.refresh(),
            onError: (issues: Record<string, string>) => {
                if (!issues.version_conflict) summaryRef.current?.focus();
            },
        };
        if (copy && editingCopy && entry) {
            if (action !== 'discard' && copy.stale) return;
            if (action === 'publish' && (dirty || !copy.can_publish)) return;
            if (action === 'discard' && !window.confirm('Discard this working copy and any unsaved edits? The published entry will stay unchanged.')) return;
            const url = cpUrl(base, 'collections', collection.handle, entry.id, 'working-copy');
            const version = copy.version;
            form.transform((data) => action === 'save' ? {
                ...data,
                data: saveData(data.data, source?.data ?? {}, blueprint.fields),
                status: 'published',
                version,
                publish_at: publishAt,
            } : { version });
            form.post(action === 'save' ? url : `${url}/${action}`, options);
            return;
        }
        // A field the entry has no value for is sent empty unless it was
        // changed, so a form's starting value, such as a toggle's false,
        // isn't saved as if someone had chosen it.
        form.transform((data) => {
            return { ...data, version: baseSnapshot.version, data: saveData(data.data, source?.data ?? {}, blueprint.fields) };
        });
        if (creating) {
            form.post(indexHref, options);
        } else {
            form.put(cpUrl(base, 'collections', collection.handle, entry.id), options);
        }
    };

    // Save with Ctrl+S or Cmd+S; show or hide the preview with Ctrl+Alt+P or Cmd+Option+P.
    const submitRef = useRef(submit);
    submitRef.current = submit;
    const togglePreviewRef = useRef(layout.toggle);
    togglePreviewRef.current = layout.toggle;
    const canPreview = preview.available;
    useEffect(() => {
        const onKey = (event: KeyboardEvent) => {
            if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's') {
                event.preventDefault();
                submitRef.current();
            } else if (canPreview && (event.metaKey || event.ctrlKey) && event.altKey && event.code === 'KeyP') {
                event.preventDefault();
                togglePreviewRef.current();
            }
        };
        window.addEventListener('keydown', onKey);

        return () => window.removeEventListener('keydown', onKey);
    }, [canPreview]);

    useUnsavedChanges(dirty);

    const title = typeof form.data.data.title === 'string' && form.data.data.title.trim() !== '' ? form.data.data.title : null;
    const pageTitle = creating ? `New ${collection.title} entry` : (title ?? entry.slug);
    // An extension may say where the entry's page is, such as under its
    // site's prefix; otherwise it is the collection's route.
    const liveUrl =
        !creating && entry.status === 'published'
            ? ownUrl !== undefined
                ? ownUrl
                : collection.route && collection.route.includes('{slug}')
                  ? collection.route.replace('{slug}', encodeURIComponent(entry.slug))
                  : null
            : null;

    return (
        <Layout
            fluid={layout.open}
            style={layout.open ? ({ '--sk-split-w': `calc((100vw - 16rem) * ${layout.split})` } as CSSProperties) : undefined}
            title={pageTitle}
            breadcrumbs={[
                { label: 'Dashboard', href: cpUrl(base) },
                { label: collection.title, href: indexHref },
                { label: creating ? 'New entry' : (title ?? entry.slug) },
            ]}
            meta={
                dirty ? (
                    <span className="inline-flex shrink-0 items-center gap-1.5 rounded-full bg-warning-soft px-2 py-0.5 text-xs font-medium text-warning">
                        <span aria-hidden="true" className="size-1.5 rounded-full bg-warning" />
                        Unsaved changes
                    </span>
                ) : !creating ? (
                    <>
                        <StatusBadge status={entry.status} scheduled={entry.scheduled} date={entry.date} />
                        {context && <ContextBadge option={context} label={switcher!.label} />}
                    </>
                ) : context ? (
                    <ContextBadge option={context} label={switcher!.label} />
                ) : null
            }
            actions={
                <>
                    {preview.available && (
                        <button
                            type="button"
                            className="sk-btn sk-btn-secondary"
                            aria-pressed={layout.visible}
                            aria-keyshortcuts="Control+Alt+P Meta+Alt+P"
                            title="Preview (Ctrl+Alt+P)"
                            onClick={layout.toggle}
                        >
                            <Icon name="eye" />
                            Preview
                        </button>
                    )}
                    {!creating && abilities.delete && !editingCopy && (
                        <DeleteButton href={cpUrl(base, 'collections', collection.handle, entry.id)} name={title ?? entry.slug} recoverable={collection.revisions === true} />
                    )}
                    {!readOnly && (
                        <button type="submit" form="entry-form" className="sk-btn sk-btn-primary min-w-20" disabled={form.processing || reviewing || copy?.stale}>
                            {form.processing ? (
                                <>
                                    <Spinner />
                                    Saving…
                                </>
                            ) : (
                                saveLabel
                            )}
                        </button>
                    )}
                </>
            }
        >
            <form id="entry-form" onSubmit={submit} noValidate>
                {reviewing && !readOnly && (
                    <VersionReview key={copyChanged ? latestCopy.version : latest}
                        original={copyChanged ? copySnapshot.values : baseSnapshot.values}
                        current={copyChanged ? latestCopyValues : initial} mine={form.data}
                        onApply={(merged) => {
                            form.setData({ ...merged, message: form.data.message });
                            if (copyChanged) {
                                setCopy(latestCopy);
                                setCopySnapshot({ version: latestCopy.version, values: latestCopyValues });
                            } else {
                                setBaseSnapshot({ version: latest, values: initial });
                            }
                            form.clearErrors();
                        }} />
                )}
                {lockedReason && (
                    <div role="status" className="mb-6 flex items-start gap-3 rounded-xl border border-line bg-sunken p-4 text-sm text-muted">
                        <Icon name="lock" className="mt-0.5 size-4 text-subtle" />
                        <p>{lockedReason}</p>
                    </div>
                )}
                {/* A disabled fieldset disables every control in it, so a read-only entry can't be edited. */}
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
                            {errorKeys.length === 1 ? 'There is 1 problem with this entry' : `There are ${errorKeys.length} problems with this entry`}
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

                {copy && !readOnly && (
                    <section id="working_copy" tabIndex={-1} aria-label="Publication" className="sk-card mb-5 space-y-3 p-4 text-sm">
                        {!copy.entry && copy.can_publish ? (
                            <label className="flex cursor-pointer items-center gap-2 font-medium">
                                <input
                                    type="checkbox"
                                    className="size-4 accent-accent"
                                    checked={editingCopy}
                                    disabled={form.processing || reviewing || form.data.status !== 'published'}
                                    onChange={(event) => {
                                        setEditingCopy(event.target.checked);
                                        if (!event.target.checked) setPublishAt(null);
                                    }}
                                />
                                Work on a copy
                            </label>
                        ) : <h2 className="font-semibold">Working copy</h2>}
                        {editingCopy ? (
                            <>
                                <p className="text-muted">Visitors see the published entry until this copy is published. Other editors can work on the same copy.</p>
                                {copy.stale ? (
                                    <p role="alert" className="text-danger">The published entry changed. Keep a separate record of your edits before discarding this outdated copy.</p>
                                ) : copy.can_publish && (
                                    <div className="flex flex-wrap items-center gap-3">
                                        <label htmlFor="publish_at" className="font-medium">Publish at ({timeZoneLabel(publishAt ? new Date(publishAt) : undefined)})</label>
                                        <input
                                            id="publish_at"
                                            type="datetime-local"
                                            className="sk-input min-w-0 max-w-full sm:w-auto"
                                            value={toLocalInput(publishAt)}
                                            onChange={(event) => {
                                                const local = fromLocalInput(event.target.value);
                                                setPublishAt(local ? new Date(local).toISOString() : null);
                                            }}
                                            aria-invalid={!!errors.publish_at}
                                        />
                                        {publishAt && (
                                            <button type="button" className="sk-btn sk-btn-secondary" onClick={() => setPublishAt(null)}>Clear time</button>
                                        )}
                                        <p className="w-full text-xs text-muted">
                                            {publishAt ? 'Save to schedule publication. To cancel, clear the time and save.' : 'Leave blank to publish manually.'}
                                        </p>
                                    </div>
                                )}
                                {copy.entry && (
                                    <div className="flex flex-wrap items-center gap-2 border-t border-line pt-3">
                                        {copy.can_publish && !copy.stale && (
                                            <button type="button" className="sk-btn sk-btn-secondary" disabled={dirty || form.processing} onClick={() => submit(undefined, 'publish')}>Publish now</button>
                                        )}
                                        <button type="button" className="sk-btn sk-btn-danger" disabled={form.processing} onClick={() => submit(undefined, 'discard')}>Discard working copy</button>
                                        {dirty && copy.can_publish && !copy.stale && <p className="text-xs text-muted">Save your changes before publishing.</p>}
                                    </div>
                                )}
                            </>
                        ) : <p className="text-muted">Save edits separately or schedule them for later. Otherwise, saving changes the published entry immediately.</p>}
                    </section>
                )}
                <div className={layout.open ? 'grid items-start gap-6' : 'grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]'}>
                    <section aria-label="Content" className="sk-card space-y-6 p-5 sm:p-6">
                        {blueprint.fields.length === 0 ? (
                            <p className="text-sm text-muted">
                                The <code className="font-mono text-xs">{blueprint.handle}</code> blueprint has no fields yet.
                            </p>
                        ) : (
                            <FieldErrorsProvider errors={errors} clearErrors={form.clearErrors as (...keys: string[]) => void} keptSets={keptSets} scope={entry ? `entry:${collection.handle}:${entry.id}` : null}>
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
                        )}
                    </section>

                    <aside aria-label="Entry settings" className={layout.open ? 'space-y-4' : 'space-y-4 lg:sticky lg:top-20'}>
                        <div className="sk-card space-y-5 p-5">
                            {!editingCopy && <StatusControl
                                value={form.data.status}
                                onChange={(status) => form.setData('status', status)}
                                error={errors.status}
                                lockedReason={!abilities.publish && !readOnly ? `Publishing needs the “${publishPermission}” permission, so you can save drafts only.` : undefined}
                            />}

                            <div>
                                <label htmlFor="entry-slug" className="mb-1.5 block text-sm font-medium text-ink">
                                    Slug
                                    <span aria-hidden="true" className="ml-0.5 text-danger">
                                        *
                                    </span>
                                    <span className="sr-only"> (required)</span>
                                </label>
                                <SlugInput
                                    id="entry-slug"
                                    value={form.data.slug}
                                    onChange={setSlug}
                                    source={typeof form.data.data.title === 'string' ? form.data.data.title : ''}
                                    sourceLabel="title"
                                    settled={!creating}
                                    required
                                    error={errors.slug}
                                    describedBy={errors.slug ? 'entry-slug-error' : undefined}
                                />
                                {errors.slug && <FieldError id="entry-slug-error" message={errors.slug} />}
                            </div>

                            {collection.dated && (
                                <EntryDate value={form.data.date} onChange={(date) => form.setData('date', date)} error={errors.date} />
                            )}
                            {!creating && entry.scheduled && form.data.status === 'published' && !dirty && (
                                <p className="-mt-2 text-xs text-muted">Scheduled: the site shows this entry from its date.</p>
                            )}
                        </div>

                        {!creating && versions && <VersionsPanel versions={versions} canCreate={abilities.create} unsaved={dirty} />}

                        {collection.revisions && !readOnly && !editingCopy && (
                            <ChangeMessage value={form.data.message ?? ''} onChange={(message) => form.setData('message', message)} error={errors.message} />
                        )}

                        {!creating && collection.revisions && (
                            <HistoryPanel base={base} url={historyUrl(base, { collection: collection.handle, entry: entry.id })} unsaved={dirty} />
                        )}

                        {!creating && (
                            <dl className="space-y-2 px-1 text-xs text-muted">
                                <div className="flex justify-between gap-3">
                                    <dt>ID</dt>
                                    <dd className="truncate font-mono text-subtle" title={entry.id}>
                                        {entry.id}
                                    </dd>
                                </div>
                                {liveUrl && (
                                    <div className="flex justify-between gap-3">
                                        <dt>On the site</dt>
                                        <dd className="min-w-0">
                                            <a href={liveUrl} target="_blank" rel="noopener noreferrer" className="inline-flex max-w-full items-center gap-1 text-accent hover:text-accent-hover">
                                                <span className="truncate">{liveUrl}</span>
                                                <Icon name="arrowUpRight" className="size-3" />
                                            </a>
                                        </dd>
                                    </div>
                                )}
                            </dl>
                        )}

                        <p className={`hidden px-1 text-xs text-subtle ${readOnly ? '' : 'lg:block'}`}>
                            Press <kbd className="rounded border border-line bg-surface px-1 font-sans">Ctrl</kbd> +{' '}
                            <kbd className="rounded border border-line bg-surface px-1 font-sans">S</kbd> to save.
                            {preview.available && (
                                <>
                                    {' '}
                                    <kbd className="rounded border border-line bg-surface px-1 font-sans">Ctrl</kbd> +{' '}
                                    <kbd className="rounded border border-line bg-surface px-1 font-sans">Alt</kbd> +{' '}
                                    <kbd className="rounded border border-line bg-surface px-1 font-sans">P</kbd> to preview.
                                </>
                            )}
                        </p>
                    </aside>
                </div>

                </fieldset>

                <div className="mt-6 flex flex-wrap items-center justify-between gap-3 lg:hidden">
                    <Link href={indexHref} className="sk-btn sk-btn-ghost">
                        Back to {collection.title}
                    </Link>
                    {!readOnly && (
                        <button type="submit" className="sk-btn sk-btn-primary min-w-24" disabled={form.processing || reviewing || copy?.stale}>
                            {form.processing ? 'Saving…' : saveLabel}
                        </button>
                    )}
                </div>
            </form>

            {layout.open && (
                <PreviewPane
                    state={previewState}
                    title={`Preview of ${pageTitle}`}
                    width={layout.width}
                    onWidth={layout.setWidth}
                    split={layout.split}
                    onSplit={layout.setSplit}
                    covered={layout.covered}
                    onBack={layout.back}
                    onClose={layout.close}
                    problems={previewProblems}
                    onProblem={(key) => {
                        const path = valuePathOf(key);
                        if (path === null) return;
                        // On a narrow screen the preview covers the form: uncover it first.
                        layout.back();
                        window.requestAnimationFrame(() => focusValuePath(path));
                    }}
                />
            )}
        </Layout>
    );
}

/** The context the panel works in, such as a site, beside the title. */
function ContextBadge({ option, label }: { option: SwitcherOption; label: string }) {
    return (
        <span
            className="inline-flex shrink-0 items-center gap-1 rounded-full bg-sunken px-2 py-0.5 text-xs font-medium text-muted ring-1 ring-line ring-inset"
            title={`${label}: ${option.title}${option.detail ? ` (${option.detail})` : ''}`}
        >
            <Icon name="globe" className="size-3" />
            {option.title}
        </span>
    );
}

/**
 * The entry's related versions, such as its translations: a link to each,
 * and, for a user who may create entries, a button for each version that
 * can be created, which posts to the extension's route and follows where
 * it goes.
 */
function VersionsPanel({ versions, canCreate, unsaved }: { versions: Versions; canCreate: boolean; unsaved: boolean }) {
    const [busy, setBusy] = useState<string | null>(null);
    const { errors } = usePage<EntriesEditProps>().props;
    const create = versions.create;
    const add = (value: string) => {
        if (!create) {
            return;
        }
        if (unsaved && !window.confirm(create.confirm ?? 'You have unsaved changes. Leave this page without saving them?')) {
            return;
        }
        setBusy(value);
        router.post(create.url, { [create.field]: value }, { preserveScroll: true, onFinish: () => setBusy(null) });
    };
    const options = canCreate && create ? create.options : [];
    const error = create ? errors[create.field] : undefined;

    return (
        <section aria-labelledby="versions-title" className="sk-card p-5">
            <h2 id="versions-title" className="mb-3 flex items-center gap-2 text-sm font-semibold text-ink">
                <Icon name="globe" className="size-4 text-subtle" />
                {versions.title}
            </h2>
            <ul className="space-y-2">
                {versions.items.map((v) => (
                    <li key={v.key} className="flex items-center justify-between gap-3 text-sm">
                        <span className="min-w-0">
                            {v.current ? (
                                <span className="font-medium text-ink" aria-current="page">
                                    {v.title}
                                </span>
                            ) : (
                                <Link href={v.url} className="font-medium text-accent hover:text-accent-hover">
                                    {v.title}
                                </Link>
                            )}
                            {v.detail && <span className="ml-1.5 text-xs text-subtle">{v.detail}</span>}
                            {v.note && <span className="ml-1.5 text-xs text-muted">· {v.note}</span>}
                        </span>
                        <StatusBadge status={v.status} />
                    </li>
                ))}
            </ul>
            {options.length > 0 && (
                <div className="mt-4 space-y-2 border-t border-line pt-4">
                    {options.map((o) => (
                        <button key={o.value} type="button" className="sk-btn sk-btn-secondary w-full justify-center" disabled={busy !== null} onClick={() => add(o.value)}>
                            <Icon name="plus" className="size-4" />
                            {busy === o.value ? 'Creating…' : o.label}
                        </button>
                    ))}
                </div>
            )}
            {error && <FieldError id="versions-error" message={error} />}
        </section>
    );
}

/** Whether two field values are the same, as JSON. */
function sameValue(a: unknown, b: unknown): boolean {
    return JSON.stringify(a ?? null) === JSON.stringify(b ?? null);
}

/**
 * The entry's date. A date without a time of day (midnight UTC) is edited as
 * that calendar date, whatever the browser's time zone; "Add time" edits a
 * date and time in the browser's time zone instead, sent with its offset.
 */
function EntryDate({ value, onChange, error }: { value: string | null; onChange: (value: string | null) => void; error?: string }) {
    const [withTime, setWithTime] = useState(() => value !== null && !isDateOnly(value));
    const describedBy = [withTime ? 'entry-date-zone' : '', error ? 'entry-date-error' : ''].filter(Boolean).join(' ') || undefined;

    return (
        <div>
            <div className="mb-1.5 flex items-baseline justify-between gap-2">
                <label htmlFor="entry-date" className="block text-sm font-medium text-ink">
                    Date
                </label>
                <button
                    type="button"
                    className="rounded text-xs font-medium text-accent hover:text-accent-hover disabled:hidden"
                    onClick={() => {
                        if (withTime) {
                            // Keep the calendar date shown, without its time.
                            const local = toLocalInput(value);
                            onChange(local ? fromDateInput(local.slice(0, 10)) : value);
                        } else if (value) {
                            onChange(fromLocalInput(`${toDateInput(value)}T00:00`));
                        }
                        setWithTime(!withTime);
                    }}
                >
                    {withTime ? 'Remove time' : 'Add time'}
                </button>
            </div>
            {withTime ? (
                <input
                    id="entry-date"
                    type="datetime-local"
                    className="sk-input"
                    value={toLocalInput(value)}
                    onChange={(event) => onChange(fromLocalInput(event.target.value))}
                    aria-invalid={error ? true : undefined}
                    aria-describedby={describedBy}
                />
            ) : (
                <input
                    id="entry-date"
                    type="date"
                    className="sk-input"
                    value={toDateInput(value)}
                    onChange={(event) => onChange(fromDateInput(event.target.value))}
                    aria-invalid={error ? true : undefined}
                    aria-describedby={describedBy}
                />
            )}
            {withTime && (
                <p id="entry-date-zone" className="mt-1 text-xs text-muted">
                    Time zone: {timeZoneLabel()}
                </p>
            )}
            {error && <FieldError id="entry-date-error" message={error} />}
        </div>
    );
}

function StatusControl({
    value,
    onChange,
    error,
    lockedReason,
}: {
    value: Status;
    onChange: (status: Status) => void;
    error?: string;
    /** Why the user can't change the status, which disables the control. */
    lockedReason?: string;
}) {
    const describedBy = [error ? 'entry-status-error' : '', lockedReason ? 'entry-status-locked' : ''].filter(Boolean).join(' ') || undefined;

    const options: { value: Status; label: string }[] = [
        { value: 'draft', label: 'Draft' },
        { value: 'published', label: 'Published' },
    ];

    return (
        <fieldset aria-describedby={describedBy} disabled={lockedReason !== undefined} className="disabled:opacity-100">
            <legend className="mb-1.5 flex items-center gap-1.5 text-sm font-medium text-ink">
                Status
                {lockedReason && <Icon name="lock" className="size-3.5 text-subtle" />}
            </legend>
            <div className="grid grid-cols-2 rounded-lg bg-sunken p-0.5 ring-1 ring-line ring-inset">
                {options.map((option) => (
                    <label
                        key={option.value}
                        className={`flex items-center justify-center gap-1.5 rounded-md px-2 py-1.5 text-sm transition-colors has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-accent ${
                            value === option.value ? 'bg-surface font-medium text-ink shadow-xs ring-1 ring-line' : 'text-muted'
                        } ${lockedReason ? 'cursor-not-allowed opacity-70' : 'cursor-pointer hover:text-ink'}`}
                    >
                        <input
                            id={`entry-status-${option.value}`}
                            type="radio"
                            name="status"
                            value={option.value}
                            checked={value === option.value}
                            onChange={() => onChange(option.value)}
                            className="sr-only"
                        />
                        <span
                            aria-hidden="true"
                            className={`size-1.5 rounded-full ${option.value === 'published' ? 'bg-success' : 'bg-subtle'}`}
                        />
                        {option.label}
                    </label>
                ))}
            </div>
            {lockedReason && (
                <p id="entry-status-locked" className="mt-1.5 text-xs text-muted">
                    {lockedReason}
                </p>
            )}
            {error && <FieldError id="entry-status-error" message={error} />}
        </fieldset>
    );
}

function DeleteButton({ href, name, recoverable }: { href: string; name: string; recoverable: boolean }) {
    const dialog = useRef<HTMLDialogElement>(null);
    const [deleting, setDeleting] = useState(false);

    const confirm = () => {
        setDeleting(true);
        router.delete(href, {
            onFinish: () => {
                setDeleting(false);
                dialog.current?.close();
            },
        });
    };

    return (
        <>
            <button type="button" className="sk-btn sk-btn-danger" onClick={() => dialog.current?.showModal()}>
                <Icon name="trash" />
                Delete
            </button>
            <dialog
                ref={dialog}
                aria-labelledby="delete-title"
                aria-describedby="delete-description"
                className="m-auto w-[calc(100%-2rem)] max-w-md rounded-xl border border-line bg-surface p-0 text-ink shadow-2xl backdrop:bg-black/40 backdrop:backdrop-blur-[1px]"
            >
                <div className="p-5">
                    <div className="flex items-start gap-3">
                        <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-danger-soft text-danger">
                            <Icon name="trash" />
                        </span>
                        <div>
                            <h2 id="delete-title" className="text-base font-semibold">
                                Delete this entry?
                            </h2>
                            <p id="delete-description" className="mt-1 text-sm text-muted">
                                {recoverable ? <>“{name}” will be deleted. It can be restored from the collection’s deleted entries.</> : <>“{name}” will be deleted permanently. This can’t be undone.</>}
                            </p>
                        </div>
                    </div>
                </div>
                <div className="flex justify-end gap-2 rounded-b-xl border-t border-line bg-sunken px-5 py-3">
                    <button type="button" className="sk-btn sk-btn-secondary" onClick={() => dialog.current?.close()} autoFocus>
                        Cancel
                    </button>
                    <button type="button" className="sk-btn bg-danger text-white shadow-xs hover:opacity-90" onClick={confirm} disabled={deleting}>
                        {deleting ? 'Deleting…' : 'Delete entry'}
                    </button>
                </div>
            </dialog>
        </>
    );
}

function Spinner() {
    return (
        <svg aria-hidden="true" viewBox="0 0 24 24" className="size-4 animate-spin" fill="none">
            <circle cx="12" cy="12" r="9" stroke="currentColor" strokeOpacity="0.3" strokeWidth="2.5" />
            <path d="M21 12a9 9 0 0 0-9-9" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" />
        </svg>
    );
}
