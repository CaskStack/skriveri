import { useForm, usePage } from '@inertiajs/react';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { entriesApi } from '../../lib/entries';
import { Dialog } from '../../components/Dialog';
import { VersionReview } from '../../components/VersionReview';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { useAutoSlug } from '../../fields/useAutoSlug';
import { afterBranch, canMove, controls, move } from '../../lib/tree';
import { useUnsavedChanges } from '../../lib/useUnsavedChanges';
import { itemsFrom, maxItems, problem, rowsFrom, type MenuItem, type MenuRow } from '../../lib/navigation';
import { cpUrl } from '../../lib/paths';
import type { SharedProps } from '../../types';

type EditProps = SharedProps & {
    menu: { handle: string; title: string; items: MenuItem[] };
    /** The saved menu's version, sent back with a save; empty while creating. */
    live_version: string;
    creating: boolean;
    can_edit: boolean;
    can_delete: boolean;
    entries: { id: string; title: string; collection: string; slug: string }[];
};

export default function NavigationEdit() {
    const props = usePage<EditProps>().props;
    // Keyed by menu only: after a version conflict the page keeps the
    // editor's state while its props bring the newer menu to compare.
    return <Editor key={(props.creating ? 'new:' : 'menu:') + props.menu.handle} {...props} />;
}

type MenuSnapshot = { data: { title: string; items: MenuItem[] } };

const reviewLabels = { 'data.title': 'Title', 'data.items': 'Links' };

function Editor({ skriveri, nav, menu, live_version: latest, creating, can_edit, can_delete, entries }: EditProps) {
    const base = skriveri.path;
    const indexUrl = cpUrl(base, 'navigation');
    const menuUrl = cpUrl(base, 'navigation', menu.handle);
    const [title, setTitle] = useState(menu.title || menu.handle);
    const [handle, setHandle] = useState(menu.handle);
    const auto = useAutoSlug(title, handle, (value) => setHandle(value.slice(0, 64)), !creating);
    const [rows, setRows] = useState(() => rowsFrom(menu.items ?? []));
    const nextId = useRef(rows.length);
    const [open, setOpen] = useState<number | null>(null);
    const [deleting, setDeleting] = useState(false);
    const [announcement, announce] = useState('');
    const [submitted, setSubmitted] = useState(false);
    const [drop, setDrop] = useState<{ at: number; after: boolean } | null>(null);
    const drag = useRef<number | null>(null);
    const form = useForm({});
    const errors = form.errors as Record<string, string>;
    const summary = useRef<HTMLDivElement>(null);
    const snapshot = JSON.stringify([title, handle, rows]);
    const [baseline, setBaseline] = useState(snapshot);
    const dirty = snapshot !== baseline;
    const editable = creating || can_edit;
    // The menu as this editor started from it, to compare with a newer save.
    // Both sides go through the rows, so the same link compares equal.
    const saved: MenuSnapshot = { data: { title: menu.title, items: itemsFrom(rowsFrom(menu.items ?? []), true) } };
    const [started, setStarted] = useState({ version: latest, menu: saved });
    const reviewing = !creating && started.version !== latest;
    const mine: MenuSnapshot = { data: { title: title.trim(), items: itemsFrom(rows, true) } };
    const shown = Object.entries(errors).filter(([key]) => !reviewing || key !== 'version_conflict');
    const [picked, setPicked] = useState<Record<string, string>>({});
    const targets = new Map([...entries.map((entry) => [entry.id, entry.title || entry.slug] as const), ...Object.entries(picked)]);
    const name = (row: MenuRow) => row.label || (row.target === 'entry' ? targets.get(row.entry) : row.url) || 'New link';

    useUnsavedChanges(dirty);

    function focus(id: number, field = 'toggle') {
        window.requestAnimationFrame(() => document.getElementById('menu-' + field + '-' + id)?.focus());
    }

    function submit(event: FormEvent) {
        event.preventDefault();
        if (!editable || form.processing || reviewing) return;
        setSubmitted(true);
        const invalid = rows.find(problem);
        if (invalid) {
            setOpen(invalid.id);
            focus(invalid.id, 'error');
            return;
        }
        form.transform(() => ({ ...(creating ? {} : { version: started.version }), handle, title: title.trim(), items: itemsFrom(rows) }));
        const options = {
            preserveState: 'errors' as const,
            onSuccess: () => setBaseline(snapshot),
            onError: () => window.requestAnimationFrame(() => summary.current?.focus()),
        };
        if (creating) form.post(indexUrl, options);
        else form.put(menuUrl, options);
    }

    function add() {
        const id = nextId.current++;
        setRows([...rows, { id, depth: 1, label: '', target: 'url', entry: '', url: '', extra: '' }]);
        setOpen(id);
        focus(id, 'label');
    }

    function remove(index: number) {
        const end = afterBranch(rows, index);
        const count = end - index;
        if (count > 1 && !window.confirm('Remove this link and all its children?')) return;
        const next = [...rows.slice(0, index), ...rows.slice(end)];
        setRows(next);
        const neighbor = next[index] ?? next[index - 1];
        if (neighbor) focus(neighbor.id);
        else window.requestAnimationFrame(() => document.getElementById('menu-add')?.focus());
        announce(count === 1 ? 'Link removed.' : count + ' links removed.');
    }

    function reorder(index: number, next: MenuRow[]) {
        const row = rows[index];
        const position = next.findIndex((item) => item.id === row.id);
        setRows(next);
        announce(next === rows ? 'Cannot move the link there.' :
            name(row) + ' moved to position ' + (position + 1) + ', level ' + next[position].depth + '.');
        focus(row.id);
    }

    const heading = creating ? 'New menu' : menu.title || menu.handle;
    return (
        <Layout
            title={heading}
            breadcrumbs={[{ label: 'Navigation', href: indexUrl }, { label: heading }]}
            meta={dirty && <span className="text-xs text-muted">Unsaved changes</span>}
            actions={editable && (
                <button form="menu-editor" type="submit" className="sk-btn sk-btn-primary" disabled={form.processing || reviewing}>
                    {form.processing ? 'Saving…' : creating ? 'Create menu' : 'Save menu'}
                </button>
            )}
        >
            <form id="menu-editor" onSubmit={submit}>
                {reviewing && editable && (
                    <VersionReview key={latest} original={started.menu} current={saved} mine={mine} labels={reviewLabels}
                        onApply={(merged) => {
                            setTitle(merged.data.title || menu.handle);
                            // Keep the rows themselves where they are the editor's, so
                            // nothing typed is reformatted.
                            if (merged.data.items !== mine.data.items) {
                                const next = rowsFrom(merged.data.items);
                                nextId.current = next.length;
                                setRows(next);
                                setOpen(null);
                            }
                            setStarted({ version: latest, menu: saved });
                            setBaseline(JSON.stringify([menu.title || menu.handle, handle, rowsFrom(saved.data.items)]));
                            form.clearErrors();
                        }} />
                )}
                {shown.length > 0 && (
                    <div ref={summary} role="alert" tabIndex={-1} className="mb-4 text-sm text-danger">
                        {shown.map(([key, message]) => <p key={key}>{message}</p>)}
                    </div>
                )}
                <fieldset disabled={form.processing} className="min-w-0 space-y-6">
                    <div className="sk-card grid gap-4 p-4 text-sm font-medium sm:grid-cols-2">
                        <label>Title
                            <input required className="sk-input mt-1.5" value={title} readOnly={!editable} aria-invalid={!!errors.title} onChange={(e) => setTitle(e.target.value)} />
                        </label>
                        <label>Handle
                            <input required className="sk-input mt-1.5 font-mono" value={handle} readOnly={!creating} aria-invalid={!!errors.handle}
                                pattern="[a-z0-9][a-z0-9_\-]{0,63}" maxLength={64} title="Start with a lowercase letter or digit. Use lowercase letters, digits, hyphens and underscores."
                                onChange={(e) => auto.edit(e.target.value)} />
                        </label>
                    </div>
                    <section aria-label="Menu links">
                        <h2 className="font-semibold">Links <span className="ml-1 text-sm font-normal text-muted">{rows.length} / {maxItems}</span></h2>
                        {editable && <p className="mt-1 text-sm text-muted">Drag links or use the arrows to change their order and nesting. Indent places a link inside the one above it.</p>}
                        <p role="status" className="sr-only">{announcement}</p>
                        {rows.length === 0 && <p className="sk-card mt-4 p-6 text-center text-sm text-muted">This menu has no links yet.</p>}
                        <ol className="mt-4 space-y-2">
                            {rows.map((row, i) => {
                                const expanded = open === row.id;
                                const error = submitted && problem(row);
                                const update = (patch: Partial<MenuRow>) => setRows(rows.map((item) => item === row ? { ...item, ...patch } : item));
                                return (
                                    <li key={row.id} style={{ marginInlineStart: (row.depth - 1) * 1.5 + '%' }}
                                        className={'sk-card ' + (drop?.at === i ? drop.after ? 'border-b-2 border-b-accent' : 'border-t-2 border-t-accent' : '')}
                                        onDragOver={(event) => {
                                            if (drag.current === null || form.processing) return;
                                            event.preventDefault();
                                            const box = event.currentTarget.getBoundingClientRect();
                                            setDrop({ at: i, after: event.clientY > box.top + box.height / 2 });
                                        }}
                                        onDrop={(event) => {
                                            if (drag.current === null || form.processing) return;
                                            event.preventDefault();
                                            const box = event.currentTarget.getBoundingClientRect();
                                            const after = event.clientY > box.top + box.height / 2;
                                            reorder(drag.current, move(rows, drag.current, { at: i, after }));
                                            drag.current = null;
                                            setDrop(null);
                                        }}
                                    >
                                        <div className="flex flex-wrap items-center gap-1 p-2">
                                            {editable && (
                                                <span draggable aria-hidden="true" className="cursor-grab p-1 text-subtle"
                                                    onDragStart={(event) => {
                                                        drag.current = i;
                                                        event.dataTransfer.effectAllowed = 'move';
                                                        event.dataTransfer.setData('text/plain', name(row));
                                                    }}
                                                    onDragEnd={() => { drag.current = null; setDrop(null); }}
                                                ><Icon name="grip" /></span>
                                            )}
                                            <button id={'menu-toggle-' + row.id} type="button" aria-expanded={expanded}
                                                className="flex min-w-0 flex-1 basis-36 items-center gap-2 rounded p-1 text-left text-sm"
                                                onClick={() => setOpen(expanded ? null : row.id)}>
                                                <Icon name={expanded ? 'chevronDown' : 'chevronRight'} className="size-4 shrink-0 text-muted" />
                                                <span className="min-w-0">
                                                    <span className="block truncate font-medium">{name(row)}</span>
                                                    <span className="block truncate text-xs text-muted">
                                                        Level {row.depth} · {row.target === 'entry' ? targets.get(row.entry) || 'No available entry' : row.url || 'URL'}
                                                    </span>
                                                </span>
                                                {error && <span className="text-xs text-danger">Check link</span>}
                                            </button>
                                            {editable && (
                                                <div role="group" aria-label={'Move or remove ' + name(row)} className="ml-auto flex">
                                                    {controls.map(([action, label, icon]) => {
                                                        return (
                                                            <button key={action} type="button" title={label} aria-label={label}
                                                                className="sk-btn sk-btn-ghost p-2" disabled={!canMove(rows, i, action)} onClick={() => reorder(i, move(rows, i, action))}>
                                                                <Icon name={icon} />
                                                            </button>
                                                        );
                                                    })}
                                                    <button type="button" title="Remove link" aria-label="Remove link" className="sk-btn sk-btn-ghost p-2 text-danger" onClick={() => remove(i)}>
                                                        <Icon name="trash" />
                                                    </button>
                                                </div>
                                            )}
                                        </div>
                                        {expanded && (
                                            <fieldset disabled={!editable} className="grid min-w-0 gap-4 border-t border-line p-4 text-sm font-medium sm:grid-cols-2">
                                                {error && <p role="alert" id={'menu-error-' + row.id} tabIndex={-1} className="text-danger sm:col-span-2">{error}</p>}
                                                <label className="sm:col-span-2">Label
                                                    <input id={'menu-label-' + row.id} className="sk-input mt-1.5" value={row.label}
                                                        placeholder={row.target === 'entry' ? 'Use the entry title' : 'Link text'} onChange={(e) => update({ label: e.target.value })} />
                                                </label>
                                                <label>Link to
                                                    <select className="sk-input mt-1.5" value={row.target} onChange={(e) => update({ target: e.target.value as MenuRow['target'] })}>
                                                        <option value="url">URL</option>
                                                        <option value="entry">Entry</option>
                                                    </select>
                                                </label>
                                                {row.target === 'entry' ? (
                                                    <EntryPicker base={base} collections={nav.collections} value={row.entry} current={row.entry ? targets.get(row.entry) : undefined}
                                                        onPick={(id, title) => { setPicked((p) => ({ ...p, [id]: title })); update({ entry: id }); }} />
                                                ) : (
                                                    <label>URL
                                                        <input className="sk-input mt-1.5" value={row.url} placeholder="/about or https://…" onChange={(e) => update({ url: e.target.value })} />
                                                    </label>
                                                )}
                                                <label className="sm:col-span-2">Extra fields (JSON)
                                                    <textarea className="sk-input mt-1.5 font-mono text-xs" rows={3} value={row.extra}
                                                        placeholder='{"badge":"New"}' onChange={(e) => update({ extra: e.target.value })} />
                                                </label>
                                            </fieldset>
                                        )}
                                    </li>
                                );
                            })}
                        </ol>
                        {editable && (
                            <button id="menu-add" type="button" className="sk-btn sk-btn-secondary mt-3" disabled={rows.length >= maxItems} onClick={add}>
                                <Icon name="plus" /> Add link
                            </button>
                        )}
                    </section>
                </fieldset>
            </form>
            {!creating && can_delete && (
                <div className="mt-8 border-t border-line pt-4">
                    <button type="button" className="sk-btn sk-btn-ghost text-danger" disabled={form.processing} onClick={() => setDeleting(true)}>Delete menu</button>
                    <Dialog open={deleting} onClose={() => setDeleting(false)} labelledBy="menu-delete-title">
                        <div className="space-y-4 p-5">
                            <h2 className="font-semibold" id="menu-delete-title">Delete {heading}?</h2>
                            <p className="text-sm text-muted">This removes the entire menu. Linked entries are kept.</p>
                            <div className="flex justify-end gap-2">
                                <button type="button" className="sk-btn sk-btn-secondary" onClick={() => setDeleting(false)}>Cancel</button>
                                <button type="button" className="sk-btn sk-btn-danger" disabled={form.processing}
                                    onClick={() => form.delete(menuUrl, { onError: () => setDeleting(false) })}>Delete menu</button>
                            </div>
                        </div>
                    </Dialog>
                </div>
            )}
        </Layout>
    );
}

/** Picks an entry by searching a collection, so the page never holds them all. */
function EntryPicker({ base, collections, value, current, onPick }: {
    base: string;
    collections: { handle: string; title: string }[];
    value: string;
    current?: string;
    onPick: (id: string, title: string) => void;
}) {
    const api = entriesApi(base);
    const [collection, setCollection] = useState(collections[0]?.handle ?? '');
    const [q, setQ] = useState('');
    const [found, setFound] = useState<{ id: string; title: string; slug: string }[]>([]);

    useEffect(() => {
        if (!collection) return;
        const controller = new AbortController();
        const timer = window.setTimeout(() => {
            api.search(collection, { q, limit: 20 }, controller.signal).then((result) => setFound(result.entries), () => {});
        }, 200);
        return () => {
            window.clearTimeout(timer);
            controller.abort();
        };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [collection, q, base]);

    return (
        <div className="min-w-0 grid gap-1.5">
            <span>Entry{value && <span className="ml-2 text-muted">{current ?? 'Unavailable entry'}</span>}</span>
            <div className="flex gap-1.5">
                <select aria-label="Collection" className="sk-input" value={collection} onChange={(e) => setCollection(e.target.value)}>
                    {collections.map((c) => <option key={c.handle} value={c.handle}>{c.title}</option>)}
                </select>
                <input aria-label="Search entries" className="sk-input min-w-0 flex-1" value={q} placeholder="Search by title or slug" onChange={(e) => setQ(e.target.value)} />
            </div>
            <select aria-label="Choose an entry" className="sk-input" value="" onChange={(e) => {
                const hit = found.find((f) => f.id === e.target.value);
                if (hit) onPick(hit.id, hit.title || hit.slug);
            }}>
                <option value="">Choose an entry</option>
                {found.map((f) => <option key={f.id} value={f.id}>{f.title || f.slug} · {f.slug}</option>)}
            </select>
        </div>
    );
}
