import { router, usePage } from '@inertiajs/react';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { ConfigFields } from '../../components/forms/ConfigFields';
import { FieldList, OrderControls } from '../../components/structure/FieldList';
import { ApiError, requestJson } from '../../lib/api';
import { moveItem, suggestHandle } from '../../lib/formBuilder';
import { cpUrl } from '../../lib/paths';
import { kinds, problem, type Catalog, type Definition } from '../../lib/structure';
import { useUnsavedChanges } from '../../lib/useUnsavedChanges';
import type { SharedProps } from '../../types';

type Kind = Definition['kind'];
type Props = SharedProps & { structure: Catalog };

export default function StructureIndex() {
    const { skriveri, structure } = usePage<Props>().props;
    const [catalog, setCatalog] = useState(structure);
    const [kind, setKind] = useState<Kind>('blueprint');
    const [editing, setEditing] = useState<Definition | null>();
    const [message, setMessage] = useState('');
    const { tab, name, hint } = kinds[kind];
    const rows = catalog.definitions.filter((item) => item.kind === kind);
    const base = skriveri.path;
    const breadcrumbs = [{ label: 'Dashboard', href: cpUrl(base) }, { label: 'Structure' }];

    if (editing !== undefined) {
        const title = (editing ? 'Edit ' : 'New ') + name;
        return (
            <Layout title={title} breadcrumbs={[...breadcrumbs, { label: title }]}>
                <Editor original={editing} kind={kind} catalog={catalog} url={cpUrl(base, 'structure')}
                    cancel={() => setEditing(undefined)}
                    saved={(next, item) => {
                        setCatalog(next);
                        setEditing(undefined);
                        setMessage('Saved “' + (item.title || item.handle) + '”.');
                        router.replaceProp('structure', next, {
                            onFinish: () => {
                                if (kind === 'collection' || kind === 'global') router.reload({ only: ['nav'] });
                            },
                        });
                    }} />
            </Layout>
        );
    }

    return (
        <Layout title="Structure" breadcrumbs={breadcrumbs}
            actions={<button type="button" className="sk-btn sk-btn-primary" onClick={() => { setEditing(null); setMessage(''); }}>
                <Icon name="plus" /> New {name}
            </button>}>
            <div role="group" aria-label="Definition kinds" className="mb-6 flex flex-wrap gap-1 border-b border-line pb-2">
                {(Object.keys(kinds) as Kind[]).map((k) => (
                    <button type="button" key={k} aria-pressed={kind === k}
                        className={'sk-btn ' + (kind === k ? 'bg-accent-soft text-accent' : 'sk-btn-ghost')}
                        onClick={() => { setKind(k); setMessage(''); }}>
                        {kinds[k].tab}
                        <span aria-hidden="true" className="ml-1 text-xs tabular-nums">{catalog.definitions.filter((v) => v.kind === k).length}</span>
                    </button>
                ))}
            </div>
            <div role="status">{message && <p className="mb-4 rounded-lg bg-success-soft p-3 text-sm text-success">{message}</p>}</div>
            <section className="sk-card overflow-hidden">
                <div className="border-b border-line p-5">
                    <h2 className="text-base font-semibold">{tab}</h2>
                    <p className="mt-1 text-sm text-muted">{hint}</p>
                </div>
                {rows.length === 0 ? (
                    <p className="p-8 text-center text-sm text-muted">No {tab.toLowerCase()} yet.</p>
                ) : (
                    <ul className="divide-y divide-line">
                        {rows.map((d) => (
                            <li key={d.handle}>
                                <button type="button" aria-label={'Edit ' + d.handle} onClick={() => { setEditing(d); setMessage(''); }}
                                    className="flex w-full items-center gap-3 p-4 text-left text-sm hover:bg-sunken">
                                    <span className="rounded-lg bg-sunken p-2 text-muted">
                                        <Icon name={kind === 'collection' ? 'folder' : kind === 'global' ? 'globe' : kind === 'fieldset' ? 'list' : 'grid'} />
                                    </span>
                                    <span className="min-w-0 flex-1">
                                        <span className="block truncate font-medium">{d.title || d.handle}</span>
                                        <span className="block truncate font-mono text-xs text-muted">{d.handle}</span>
                                    </span>
                                    <span className="max-w-1/2 truncate text-xs text-muted">
                                        {kind === 'collection' || kind === 'global' ? d.blueprint || d.handle : (
                                            <>
                                                {d.fields?.length ?? 0} {d.fields?.length === 1 ? 'field' : 'fields'}
                                                {!!d.imports?.length && ' · ' + d.imports.length + ' imported ' + (d.imports.length === 1 ? 'fieldset' : 'fieldsets')}
                                            </>
                                        )}
                                    </span>
                                    <Icon name="chevronRight" className="size-4 shrink-0 text-muted" />
                                </button>
                            </li>
                        ))}
                    </ul>
                )}
            </section>
        </Layout>
    );
}

function Editor({ catalog, kind, original, url, saved, cancel }: {
    catalog: Catalog;
    kind: Kind;
    original: Definition | null;
    url: string;
    saved: (next: Catalog, item: Definition) => void;
    cancel: () => void;
}) {
    const initial = original ?? { kind, handle: '', title: '' };
    const [draft, setDraft] = useState<Definition>(initial);
    const [manual, setManual] = useState(!!original);
    const [busy, setBusy] = useState(false);
    const [stale, setStale] = useState(false);
    const [error, setError] = useState('');
    const [announcement, announce] = useState('');
    const summary = useRef<HTMLDivElement>(null);
    const dirty = JSON.stringify(initial) !== JSON.stringify(draft);
    useUnsavedChanges(dirty);
    useEffect(() => { if (error) summary.current?.focus(); }, [error, busy]);
    const patch = (changes: Partial<Definition>) => setDraft({ ...draft, ...changes });
    const fieldsets = catalog.definitions.filter((d) => d.kind === 'fieldset');
    const reserved = (draft.imports ?? []).flatMap((h) => fieldsets.find((f) => f.handle === h)?.fields?.map((f) => f.handle) ?? []);
    const usedBy = catalog.definitions.filter((d) => original && (
        kind === 'fieldset' ? d.imports?.includes(original.handle) :
            kind === 'blueprint' && (d.kind === 'global' || d.kind === 'collection') && (d.blueprint || d.handle) === original.handle
    ));

    const submit = async (event: FormEvent) => {
        event.preventDefault();
        if (busy || stale) return;
        const invalid = problem(draft, catalog, original);
        if (invalid) {
            setError(invalid);
            summary.current?.focus();
            return;
        }
        setError('');
        setBusy(true);
        try {
            const next = await requestJson<Catalog>(url, {
                method: 'POST',
                json: { version: catalog.version, ...(!original && { create: true }), definition: draft },
            });
            saved(next, draft);
        } catch (e) {
            setStale(e instanceof ApiError && e.status === 409);
            setError(e instanceof Error ? e.message : 'The definition could not be saved.');
            setBusy(false);
        }
    };

    return (
        <form onSubmit={submit} noValidate className="[&_:focus]:scroll-mt-20 [&_:focus]:scroll-mb-24">
            <div className="sr-only" role="status">{announcement}</div>
            <fieldset disabled={busy} className="min-w-0 space-y-5">
                <div className="sk-card space-y-4 p-4 sm:p-5">
                    <div className="grid gap-4 sm:grid-cols-2">
                        <label className="block text-sm font-medium">
                            Title
                            <input className="sk-input mt-1.5" autoFocus value={draft.title ?? ''} onChange={(e) => {
                                const title = e.target.value;
                                patch({ title, ...(!manual && { handle: suggestHandle(title) }) });
                            }} />
                        </label>
                        <label className="block text-sm font-medium">
                            Handle
                            <input className="sk-input mt-1.5 font-mono read-only:bg-sunken" maxLength={64} value={draft.handle} readOnly={!!original}
                                autoComplete="off" spellCheck={false} onChange={(e) => { setManual(true); patch({ handle: e.target.value }); }} />
                        </label>
                    </div>
                    {usedBy.length > 0 && <p className="text-sm wrap-anywhere text-muted">Used by {usedBy.map((d) => d.title || d.handle).join(', ')}. Changes apply to all of them.</p>}
                </div>
                {kind === 'blueprint' && (
                    <Imports fieldsets={fieldsets} imports={draft.imports ?? []} change={(imports) => patch({ imports })} announce={announce} />
                )}
                {kind === 'blueprint' || kind === 'fieldset' ? (
                    <section className="sk-card space-y-4 p-3 sm:p-5">
                        <h2 className="font-semibold">{kind === 'blueprint' ? 'Local fields' : 'Shared fields'}</h2>
                        <FieldList items={draft.fields ?? []} types={catalog.field_types} onChange={(fields) => patch({ fields })}
                            reserved={reserved} announce={announce} />
                    </section>
                ) : (
                    <OwnerSettings draft={draft} patch={patch} catalog={catalog} announce={announce} />
                )}
                {error && (
                    <div tabIndex={-1} role="alert" ref={summary} className="rounded-lg bg-danger-soft p-4 text-sm wrap-anywhere text-danger">
                        {error}
                        {stale && (
                            <p className="mt-2">
                                Your edits are still here. Copy any changes you want to keep before you{' '}
                                <button type="button" className="font-semibold underline" onClick={() => window.location.reload()}>reload the latest version</button>.
                            </p>
                        )}
                    </div>
                )}
                <div className="sticky bottom-0 z-10 flex flex-wrap items-center justify-end gap-2 border-t border-line bg-canvas/95 py-3 backdrop-blur">
                    {dirty && <span className="mr-auto text-xs text-muted">Unsaved changes</span>}
                    <button type="button" className="sk-btn sk-btn-ghost" onClick={() => {
                        if (!dirty || window.confirm('Discard your unsaved changes?')) cancel();
                    }}>Cancel</button>
                    <button type="submit" disabled={busy || stale || !dirty} className="sk-btn sk-btn-primary">
                        {busy ? 'Saving…' : (original ? 'Save ' : 'Create ') + kinds[kind].name}
                    </button>
                </div>
            </fieldset>
        </form>
    );
}

function Imports({ fieldsets, imports, change, announce }: {
    fieldsets: Definition[];
    imports: string[];
    change: (handles: string[]) => void;
    announce: (message: string) => void;
}) {
    const [selected, setSelected] = useState('');
    const available = fieldsets.filter((f) => !imports.includes(f.handle));
    return (
        <section className="sk-card space-y-4 p-4 sm:p-5">
            <div>
                <h2 className="font-semibold">Fieldsets</h2>
                <p className="mt-1 text-sm text-muted">
                    {fieldsets.length === 0 ? 'Create a reusable group in Fieldsets to import it here.' : 'Imported fields appear before local fields. Edit them in Fieldsets.'}
                </p>
            </div>
            {imports.length > 0 && (
                <ol className="divide-y divide-line rounded-lg border border-line">
                    {imports.map((handle, index) => {
                        const set = fieldsets.find((f) => f.handle === handle);
                        return (
                            <li key={handle} className="flex items-center gap-2 p-2">
                                <div className="min-w-0 flex-1 px-1 text-sm font-medium">
                                    {set?.title || handle}
                                    <p className="mt-1 font-mono text-xs wrap-anywhere text-muted">{set?.fields?.map((f) => f.handle).join(', ')}</p>
                                </div>
                                <OrderControls name={handle} index={index} count={imports.length} move={(i) => {
                                    change(moveItem(imports, index, i));
                                    announce('Moved ' + handle + ' to position ' + (i + 1) + '.');
                                }} remove={() => change(imports.filter((h) => h !== handle))} />
                            </li>
                        );
                    })}
                </ol>
            )}
            {available.length > 0 && (
                <div className="flex items-center gap-2">
                    <select className="sk-input min-w-0 max-w-sm" aria-label="Import fieldset" value={selected} onChange={(e) => setSelected(e.target.value)}>
                        <option value="">Choose a fieldset</option>
                        {available.map((f) => <option key={f.handle} value={f.handle}>{f.title || f.handle}</option>)}
                    </select>
                    <button type="button" disabled={!selected} className="sk-btn sk-btn-secondary" onClick={() => {
                        change([...imports, selected]);
                        setSelected('');
                        announce('Imported ' + selected + '.');
                    }}>Import</button>
                </div>
            )}
        </section>
    );
}

function OwnerSettings({ draft, patch, catalog, announce }: {
    draft: Definition;
    patch: (changes: Partial<Definition>) => void;
    catalog: Catalog;
    announce: (text: string) => void;
}) {
    const blueprints = catalog.definitions.filter((d) => d.kind === 'blueprint');
    const target = draft.blueprint || (blueprints.some((b) => b.handle === draft.handle) ? draft.handle : '');
    const bp = blueprints.find((b) => b.handle === target);
    const imported = (bp?.imports ?? []).flatMap((h) => catalog.definitions.find((d) => d.kind === 'fieldset' && d.handle === h)?.fields ?? []);
    const fields = [...imported, ...(bp?.fields ?? [])].map((f) => f.handle);
    return (
        <section className="sk-card space-y-5 p-4 sm:p-5">
            <label className="block text-sm font-medium">
                Blueprint
                <select className="sk-input mt-1.5" value={target} onChange={(e) => patch({ blueprint: e.target.value })}>
                    <option value="" disabled>Choose a blueprint</option>
                    {blueprints.map((b) => <option key={b.handle} value={b.handle}>{b.title || b.handle}</option>)}
                </select>
            </label>
            {blueprints.length === 0 && <p className="text-sm text-muted">Create a blueprint before saving this {kinds[draft.kind].name}.</p>}
            {!!draft.sites?.length && <p className="text-sm wrap-anywhere text-muted">Configured sites · {draft.sites.join(', ')}</p>}
            {draft.kind === 'collection' && (
                <>
                    <div>
                        <label className="block text-sm font-medium">
                            Public route
                            <input className="sk-input mt-1.5 font-mono" placeholder="/blog/{slug}" value={draft.route ?? ''} onChange={(e) => patch({ route: e.target.value })} />
                        </label>
                        <p className="mt-1.5 text-xs text-muted">Leave blank for no public route. Restart the application after adding or changing routes.</p>
                    </div>
                    <label className="flex items-center gap-2 text-sm">
                        <input type="checkbox" checked={draft.dated ?? false} onChange={(e) => patch({ dated: e.target.checked })} /> Use publication dates
                    </label>
                    <label className="flex items-center gap-2 text-sm">
                        <input type="checkbox" checked={draft.tree ?? false} onChange={(e) => patch({ tree: e.target.checked })} /> Organize pages in a tree
                    </label>
                    <Sorting sort={draft.sort ?? []} fields={fields} change={(sort) => patch({ sort })} announce={announce} />
                </>
            )}
            <label className="flex items-center gap-2 text-sm">
                <input type="checkbox" checked={draft.revisions ?? false} onChange={(e) => patch({ revisions: e.target.checked })} /> Record revisions
            </label>
            {draft.revisions && (
                <ConfigFields idPrefix="structure" fields={[{
                    handle: 'revisions_keep', type: 'integer', display: 'Revisions to keep', config: { min: 0 },
                    required: false, instructions: 'Leave blank for the default or use zero to keep every revision.',
                }]} values={{ revisions_keep: draft.revisions_keep }} onChange={(_, value) => patch({ revisions_keep: typeof value === 'number' ? value : undefined })} />
            )}
        </section>
    );
}

type Sort = NonNullable<Definition['sort']>;

function Sorting({ sort, fields, change, announce }: {
    sort: Sort;
    fields: string[];
    change: (order: Sort) => void;
    announce: (text: string) => void;
}) {
    const available = [...fields, 'date', 'created_at', 'updated_at', 'slug', 'status', 'id', 'origin'];
    const next = available.find((name) => !sort.some((s) => s.field === name));
    const update = (at: number, patch: Partial<Sort[number]>) =>
        change(sort.map((item, index) => index === at ? { ...item, ...patch } : item));
    return (
        <section className="space-y-3 border-y border-line py-4">
            <h2 className="text-sm font-medium">Default sort order</h2>
            {sort.map((entry, i) => (
                <div className="flex flex-wrap items-center gap-2" key={i}>
                    <select className="sk-input min-w-0 flex-1 basis-36" aria-label={'Sort field ' + (i + 1)}
                        value={entry.field} onChange={(e) => update(i, { field: e.target.value })}>
                        {!available.includes(entry.field) && <option value={entry.field}>{entry.field}</option>}
                        {available.map((field) => (
                            <option key={field} value={field} disabled={sort.some((s, j) => i !== j && s.field === field)}>{field}</option>
                        ))}
                    </select>
                    <select className="sk-input min-w-0 flex-1 basis-36" aria-label={'Sort direction ' + (i + 1)}
                        value={entry.dir || 'asc'} onChange={(e) => update(i, { dir: e.target.value })}>
                        <option value="asc">Ascending</option>
                        <option value="desc">Descending</option>
                    </select>
                    <OrderControls name={'sort by ' + entry.field} index={i} count={sort.length}
                        move={(to) => {
                            change(moveItem(sort, i, to));
                            announce('Moved sort by ' + entry.field + ' to position ' + (to + 1) + '.');
                        }}
                        remove={() => change(sort.filter((_, j) => j !== i))} />
                </div>
            ))}
            {next && <button type="button" className="sk-btn sk-btn-secondary" onClick={() => change([...sort, { field: next, dir: 'asc' }])}>
                <Icon name="plus" /> Add sort field
            </button>}
        </section>
    );
}
