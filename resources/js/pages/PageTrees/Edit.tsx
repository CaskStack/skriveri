import { Link, useForm, usePage } from '@inertiajs/react';
import { useRef, useState, type DragEvent } from 'react';
import { EmptyState } from '../../components/EmptyState';
import { Icon } from '../../components/Icon';
import { VersionReview } from '../../components/VersionReview';
import { Layout } from '../../components/Layout';
import { StatusBadge } from '../../components/StatusBadge';
import { cpUrl } from '../../lib/paths';
import { canMove, controls, move, type Move } from '../../lib/tree';
import { useUnsavedChanges } from '../../lib/useUnsavedChanges';
import type { SharedProps, Status } from '../../types';

const maxDepth = 16;
type Page = { entry: string; title: string; slug: string; status: Status; scheduled?: boolean };
type Item = Page & { children?: Item[] };
type Row = Page & { depth: number };
type Branch = { entry: string; children: Branch[] };
type Props = SharedProps & {
    collection: { handle: string; title: string };
    items: Item[];
    /** The tree's version, sent back with a save. */
    live_version: string;
    can_edit: boolean;
};
type TreeSnapshot = { data: { items: Branch[] } };

const reviewLabels = { 'data.items': 'Page order' };

function flatten(items: Item[]): Row[] {
    const rows: Row[] = [];
    function visit(nodes: Item[], depth: number) {
        for (const { children, ...page } of nodes) {
            rows.push({ ...page, depth });
            if (children) visit(children, depth + 1);
        }
    }
    visit(items, 1);
    return rows;
}

// Submit only stable IDs and their order. Entries are edited separately.
function branches(rows: Row[]) {
    const items: Branch[] = [];
    const levels = [items];
    for (const { depth, entry } of rows) {
        const children: Branch[] = [];
        levels[depth - 1].push({ entry, children });
        levels[depth] = children;
    }
    return items;
}

// The draft's order on the pages there are now: a page that is gone
// leaves its children in its place, and a new page goes last at the top.
function reconcile(tree: Branch[], current: Row[]): Row[] {
    const pages = new Map(current.map(({ depth: _, ...page }) => [page.entry, page]));
    const rows: Row[] = [];
    const seen = new Set<string>();
    function visit(nodes: Branch[], depth: number) {
        for (const node of nodes) {
            const page = pages.get(node.entry);
            if (!page || seen.has(node.entry)) {
                visit(node.children, depth);
                continue;
            }
            seen.add(node.entry);
            rows.push({ ...page, depth: Math.min(depth, maxDepth) });
            visit(node.children, depth + 1);
        }
    }
    visit(tree, 1);
    for (const [entry, page] of pages) {
        if (!seen.has(entry)) rows.push({ ...page, depth: 1 });
    }
    return rows;
}

function paths(rows: Row[]) {
    const segments: string[] = [];
    return rows.map(({ depth, slug }) => {
        segments.length = depth - 1;
        segments.push(slug);
        return segments.join('/');
    });
}

function dropPoint(event: DragEvent<HTMLLIElement>, at: number) {
    const box = event.currentTarget.getBoundingClientRect();
    return { at, after: event.clientY > box.top + box.height / 2 };
}

export default function PageTreeEdit() {
    const props = usePage<Props>().props;
    // Keyed by collection only: after a version conflict the page keeps the
    // editor's order while its props bring the newer tree to compare.
    return <Editor key={props.collection.handle} {...props} />;
}

function Editor({ collection, items, live_version: latest, can_edit, skriveri }: Props) {
    const href = cpUrl(skriveri.path, 'collections', collection.handle);
    const [rows, setRows] = useState(() => flatten(items ?? []));
    const [baseline, setBaseline] = useState(rows);
    const dirty = rows.length !== baseline.length || rows.some((page, i) => page.entry !== baseline[i].entry || page.depth !== baseline[i].depth);
    // The tree as this editor started from it, to compare with a newer save.
    const savedRows = flatten(items ?? []);
    const saved: TreeSnapshot = { data: { items: branches(savedRows) } };
    const [base, setBase] = useState({ version: latest, tree: saved });
    const reviewing = base.version !== latest;
    const mine: TreeSnapshot = { data: { items: branches(rows) } };
    useUnsavedChanges(dirty);
    const [message, announce] = useState('');
    const drag = useRef<number | null>(null);
    const [drop, setDrop] = useState<ReturnType<typeof dropPoint> | null>(null);
    const summary = useRef<HTMLDivElement>(null);
    const form = useForm({});
    const shown = Object.entries(form.errors as Record<string, string>).filter(([key]) => !reviewing || key !== 'version_conflict');
    const slugs = paths(rows);

    function reorder(index: number, action: Move) {
        const next = move(rows, index, action, maxDepth);
        if (next === rows) {
            announce('Cannot move this page there.');
            return;
        }
        const page = rows[index];
        const position = next.findIndex((item) => item.entry === page.entry);
        setRows(next);
        announce((page.title || page.slug) + ' moved to position ' + (position + 1) + ', level ' + next[position].depth + '.');
        window.requestAnimationFrame(() => document.getElementById('page-' + page.entry)?.focus());
    }

    function save() {
        if (!can_edit || !dirty || form.processing || reviewing) return;
        form.transform(() => ({ version: base.version, items: branches(rows) }));
        form.put(cpUrl(skriveri.path, 'collections', collection.handle, 'tree'), {
            preserveState: 'errors',
            preserveScroll: true,
            onSuccess: () => setBaseline(rows),
            onError: () => window.requestAnimationFrame(() => summary.current?.focus()),
        });
    }

    return (
        <Layout
            title="Page tree"
            breadcrumbs={[{ label: collection.title, href }, { label: 'Page tree' }]}
            meta={dirty && <span className="text-xs text-muted">Unsaved changes</span>}
            actions={can_edit && (
                <button type="button" className="sk-btn sk-btn-primary" disabled={!dirty || form.processing || reviewing} onClick={save}>
                    {form.processing ? 'Saving…' : 'Save tree'}
                </button>
            )}
        >
            {reviewing && can_edit && (
                <VersionReview key={latest} original={base.tree} current={saved} mine={mine} labels={reviewLabels}
                    onApply={(merged) => {
                        setRows(merged.data.items === mine.data.items ? reconcile(mine.data.items, savedRows) : savedRows);
                        setBaseline(savedRows);
                        setBase({ version: latest, tree: saved });
                        form.clearErrors();
                    }} />
            )}
            {shown.length > 0 && (
                <div ref={summary} role="alert" tabIndex={-1} className="mb-4 text-sm text-danger">
                    {shown.map(([key, message]) => <p key={key}>{message}</p>)}
                </div>
            )}
            {rows.length === 0 ? (
                <div className="sk-card">
                    <EmptyState icon="list" title="No pages yet">
                        New entries in <Link href={href} className="underline">{collection.title}</Link> appear at the top level.
                    </EmptyState>
                </div>
            ) : (
                <>
                    <p className="mb-4 text-sm text-muted">
                        {can_edit
                            ? 'Drag pages or use the arrows. Indent places a page under its previous sibling. Moving a page also moves its children and can change their URLs.'
                            : 'You can view this tree but cannot change its order.'}
                    </p>
                    <div role="status" className="sr-only">{message}</div>
                    <ol aria-label={collection.title} className="space-y-2">
                        {rows.map((page, i) => {
                            const name = page.title || page.slug;
                            return (
                                <li key={page.entry} style={{ marginInlineStart: (page.depth - 1) * 1.5 + '%' }}
                                    className={'sk-card flex flex-wrap items-center gap-2 p-3 ' + (drop?.at === i ? drop.after ? 'border-b-2 border-b-accent' : 'border-t-2 border-t-accent' : '')}
                                    onDragOver={(event) => {
                                        if (drag.current === null) return;
                                        event.preventDefault();
                                        const point = dropPoint(event, i);
                                        if (point.at !== drop?.at || point.after !== drop.after) setDrop(point);
                                    }}
                                    onDrop={(event) => {
                                        if (drag.current === null || !can_edit || form.processing) return;
                                        event.preventDefault();
                                        reorder(drag.current, dropPoint(event, i));
                                        drag.current = null;
                                        setDrop(null);
                                    }}
                                >
                                    {can_edit && (
                                        <span draggable={!form.processing} aria-hidden="true" className="cursor-grab p-1 text-subtle"
                                            onDragStart={(event) => {
                                                drag.current = i;
                                                event.dataTransfer.effectAllowed = 'move';
                                                event.dataTransfer.setData('text/plain', name);
                                            }}
                                            onDragEnd={() => { drag.current = null; setDrop(null); }}
                                        ><Icon name="grip" /></span>
                                    )}
                                    <div className="min-w-0 flex-1 basis-36">
                                        <Link id={'page-' + page.entry} href={cpUrl(skriveri.path, 'collections', collection.handle, page.entry)}
                                            className="block truncate rounded text-sm font-medium hover:text-accent">{name}</Link>
                                        <p className="truncate text-xs text-muted" title={slugs[i]}>Level {page.depth} · {slugs[i]}</p>
                                    </div>
                                    <StatusBadge status={page.status} scheduled={page.scheduled} />
                                    {can_edit && (
                                        <div role="group" aria-label={'Move ' + name} className="ml-auto flex">
                                            {controls.map(([action, label, icon]) => (
                                                <button key={action} type="button" title={label} aria-label={label} className="sk-btn sk-btn-ghost p-2"
                                                    disabled={form.processing || !canMove(rows, i, action, maxDepth)}
                                                    onClick={() => reorder(i, action)}>
                                                    <Icon name={icon} />
                                                </button>
                                            ))}
                                        </div>
                                    )}
                                </li>
                            );
                        })}
                    </ol>
                </>
            )}
        </Layout>
    );
}
