import { router, useForm, usePage } from '@inertiajs/react';
import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent, type FormEvent } from 'react';
import { choiceOptions, ConfigFields } from '../../components/forms/ConfigFields';
import { ConditionsEditor } from '../../components/forms/ConditionsEditor';
import { FormTabs } from '../../components/forms/FormTabs';
import { Dialog } from '../../components/Dialog';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { ToggleField } from '../../fields/ToggleField';
import { FieldError } from '../../fields/FieldShell';
import {
    candidatesFor,
    allNodes,
    cloneNode,
    findNode,
    fromDoc,
    handlesOf,
    insertNode,
    isNamedInConditions,
    listAt,
    locate,
    newFieldNode,
    removeNode,
    renameInConditions,
    setList,
    toDoc,
    updateNode,
    type Container,
    type Doc,
    type FieldNode,
} from '../../lib/formBuilderDoc';
import { firstError, moveItem, newKey, suggestHandle, uniqueHandle, withSetting, type BuilderFieldType, type BuilderProps, type Conditions, type FormFieldDef } from '../../lib/formBuilder';
import { cpUrl } from '../../lib/paths';
import type { Field } from '../../types';

/** The form builder: sections and fields, a palette of field types, and the settings of what is selected. */
export default function FormsBuilder() {
    const { definition } = usePage<BuilderProps>().props;

    // A new key per saved definition gives the editor fresh state when a
    // save comes back with what the server wrote.
    return <Builder key={JSON.stringify(definition)} />;
}

type Selection = { kind: 'field' | 'section'; key: string } | null;
/** Where the palette adds a field: a section, or a group in it, by key. */
type Target = { section: string; group?: string };
type PendingRemove = { kind: 'field' | 'section'; key: string; title: string; message: string };

const fieldIdOf = (key: string) => `fb-field-${key}`;
const sectionIdOf = (key: string) => `fb-section-${key}`;

function Builder() {
    const { skriveri, form: formInfo, permissions, definition, types, groups, operators, dictionaries, reserved_handles: reserved, submission_count: submissions } = usePage<BuilderProps>().props;
    const base = skriveri.path;

    const [doc, setDocState] = useState<Doc>(() => toDoc(definition));
    const [baseline, setBaseline] = useState(() => JSON.stringify(fromDoc(toDoc(definition))));
    const [selection, setSelection] = useState<Selection>(null);
    const [target, setTarget] = useState<Target | null>(null);
    const [pendingRemove, setPendingRemove] = useState<PendingRemove | null>(null);
    const [announcement, setAnnouncement] = useState({ text: '', n: 0 });
    const [dragKey, setDragKey] = useState<string | null>(null);
    const [dropMark, setDropMark] = useState<{ key: string; after: boolean } | { zone: string } | null>(null);
    const pendingFocus = useRef<string | null>(null);
    const summaryRef = useRef<HTMLDivElement>(null);

    const form = useForm({});
    const errors = form.errors as Record<string, string>;

    const announce = useCallback((text: string) => setAnnouncement((a) => ({ text, n: a.n + 1 })), []);
    const setDoc = useCallback((next: Doc | ((d: Doc) => Doc)) => setDocState(next), []);

    // Move focus to what an action names, after React has drawn it.
    useEffect(() => {
        if (pendingFocus.current) {
            const el = document.getElementById(pendingFocus.current);
            if (el) {
                pendingFocus.current = null;
                el.focus({ preventScroll: false });
            }
        }
    });

    const typeMap = useMemo(() => new Map(types.map((t) => [t.name, t])), [types]);
    // A dictionary field's list of dictionaries comes from the page when the type's own description has none.
    const typeOf = (name: string): BuilderFieldType | undefined => {
        const t = typeMap.get(name);
        if (!t) return undefined;

        return {
            ...t,
            config_fields: t.config_fields.map((f) =>
                f.handle === 'dictionary' && f.type === 'select' && !(Array.isArray(f.config.options) && f.config.options.length > 0)
                    ? { ...f, config: { ...f.config, options: dictionaries.map((d) => ({ value: d, label: d })) } }
                    : f,
            ),
        };
    };
    const isInput = (type: string) => typeMap.get(type)?.input ?? true;
    const optionsOf = (node: FieldNode) => {
        const options = choiceOptions(node.def.config?.options);

        return options.length > 0 ? options : undefined;
    };

    const current = JSON.stringify(fromDoc(doc));
    const dirty = current !== baseline;

    // --- names and places ---

    const fieldName = (node: FieldNode) => node.def.display || node.def.handle || 'Untitled field';
    const sectionTitle = (s: number) => {
        const display = doc.sections[s]?.def.display;

        return `Section ${s + 1}${display ? `: ${display}` : ''}`;
    };
    const resolve = (t: Target | null): Container => {
        const s = t ? doc.sections.findIndex((section) => section.key === t.section) : -1;
        if (s < 0) return { s: Math.max(doc.sections.length - 1, 0) };
        if (t?.group) {
            const g = doc.sections[s].fields.findIndex((f) => f.key === t.group && f.children);
            if (g >= 0) return { s, g };
        }

        return { s };
    };
    const targetOf = (c: Container): Target => ({ section: doc.sections[c.s]?.key ?? '', group: c.g === undefined ? undefined : doc.sections[c.s]?.fields[c.g]?.key });
    const containerName = (c: Container) => (c.g === undefined ? sectionTitle(c.s) : `the group “${fieldName(doc.sections[c.s].fields[c.g])}” in ${sectionTitle(c.s)}`);
    const handleTaken = (except?: string) => [...handlesOf(doc, except), ...reserved];

    // --- changes ---

    const addSection = () => {
        const key = newKey('s');
        setDoc((d) => ({ ...d, sections: [...d.sections, { key, def: { fields: [] }, fields: [] }] }));
        setSelection({ kind: 'section', key });
        setTarget({ section: key });
        announce(`Added section ${doc.sections.length + 1}.`);
        pendingFocus.current = `fb-section-display`;
    };

    const addField = (type: BuilderFieldType) => {
        let next = doc;
        let c = resolve(target);
        if (next.sections.length === 0) {
            const key = newKey('s');
            next = { ...next, sections: [{ key, def: { fields: [] }, fields: [] }] };
            c = { s: 0 };
        }
        // Groups don't nest: a group goes into the section.
        if (type.name === 'group' && c.g !== undefined) c = { s: c.s };
        const node = newFieldNode(type.name, type.defaults, handleTaken());
        next = insertNode(next, c, node);
        setDoc(next);
        setSelection({ kind: 'field', key: node.key });
        announce(`Added the field “${fieldName(node)}” to ${containerNameIn(next, c)}.`);
        pendingFocus.current = 'fb-display';
    };
    const containerNameIn = (d: Doc, c: Container) =>
        c.g === undefined ? `Section ${c.s + 1}` : `the group “${d.sections[c.s].fields[c.g].def.display || d.sections[c.s].fields[c.g].def.handle}”`;

    const setDef = (key: string, change: (def: FormFieldDef) => FormFieldDef) => setDoc((d) => updateNode(d, key, (n) => ({ ...n, def: change(n.def) })));

    const setHandle = (key: string, handle: string) =>
        setDoc((d) => {
            const node = findNode(d, key);
            if (!node) return d;
            const renamed = updateNode(d, key, (n) => ({ ...n, def: { ...n.def, handle }, auto: handle === '' ? true : false }));

            return handle === '' ? renamed : renameInConditions(renamed, node.def.handle, handle);
        });

    const setDisplay = (key: string, display: string) =>
        setDoc((d) => {
            const node = findNode(d, key);
            if (!node) return d;
            const def: FormFieldDef = { ...node.def, display };
            if (display === '') delete def.display;
            let next = updateNode(d, key, (n) => ({ ...n, def }));
            if (node.auto) {
                const suggestion = suggestHandle(display);
                if (suggestion !== '') {
                    const handle = uniqueHandle(suggestion, [...handlesOf(d, key), ...reserved]);
                    next = updateNode(renameInConditions(next, node.def.handle, handle), key, (n) => ({ ...n, def: { ...n.def, handle } }));
                }
            }

            return next;
        });

    const duplicate = (key: string) => {
        const node = findNode(doc, key);
        const loc = locate(doc, key);
        if (!node || !loc) return;
        const copy = cloneNode(node, new Set(handleTaken()));
        const next = insertNode(doc, loc, copy, loc.i + 1);
        setDoc(next);
        setSelection({ kind: 'field', key: copy.key });
        announce(`Duplicated “${fieldName(node)}” as “${fieldName(copy)}”.`);
        pendingFocus.current = fieldIdOf(copy.key);
    };

    const needsConfirm = (node: FieldNode) => (submissions > 0 && isInput(node.def.type)) || (node.children?.length ?? 0) > 0;
    const askRemoveField = (key: string) => {
        const node = findNode(doc, key);
        if (!node) return;
        if (!needsConfirm(node)) return removeField(key);
        const parts: string[] = [];
        if ((node.children?.length ?? 0) > 0) parts.push(`This also removes the ${node.children!.length} ${node.children!.length === 1 ? 'field' : 'fields'} in the group.`);
        if (submissions > 0 && isInput(node.def.type)) {
            parts.push(`The form has ${submissions} ${submissions === 1 ? 'submission' : 'submissions'}. Their answers to this field stay stored, but the submissions table no longer shows them.`);
        }
        setPendingRemove({ kind: 'field', key, title: `Remove “${fieldName(node)}”?`, message: parts.join(' ') });
    };
    const removeField = (key: string) => {
        const node = findNode(doc, key);
        const loc = locate(doc, key);
        if (!node || !loc) return;
        const next = removeNode(doc, key);
        const list = listAt(next, loc);
        const neighbour = list[Math.min(loc.i, list.length - 1)];
        setDoc(next);
        if (selection?.key === key || (node.children ?? []).some((c) => c.key === selection?.key)) setSelection(null);
        announce(`Removed “${fieldName(node)}” from ${containerName(loc)}. ${list.length} ${list.length === 1 ? 'field' : 'fields'} left there.`);
        pendingFocus.current = neighbour ? fieldIdOf(neighbour.key) : `fb-add-${loc.g === undefined ? doc.sections[loc.s].key : doc.sections[loc.s].fields[loc.g].key}`;
    };

    const askRemoveSection = (key: string) => {
        const s = doc.sections.findIndex((x) => x.key === key);
        if (s < 0) return;
        const count = countFields(doc.sections[s].fields);
        if (count === 0) return removeSection(key);
        setPendingRemove({
            kind: 'section',
            key,
            title: `Remove ${sectionTitle(s)}?`,
            message: `This also removes its ${count} ${count === 1 ? 'field' : 'fields'}.${submissions > 0 ? ` The form has ${submissions} ${submissions === 1 ? 'submission' : 'submissions'}; their answers to removed fields stay stored, but the submissions table no longer shows them.` : ''}`,
        });
    };
    const removeSection = (key: string) => {
        const s = doc.sections.findIndex((x) => x.key === key);
        if (s < 0) return;
        const removed = doc.sections[s];
        const sections = doc.sections.filter((x) => x.key !== key);
        setDoc({ ...doc, sections });
        if (selection && (selection.key === key || containsKey(removed.fields, selection.key))) setSelection(null);
        setTarget(null);
        announce(`Removed section ${s + 1}. ${sections.length} ${sections.length === 1 ? 'section' : 'sections'} left.`);
        pendingFocus.current = sections.length > 0 ? sectionIdOf(sections[Math.min(s, sections.length - 1)].key) : 'fb-add-section';
    };

    const moveSection = (key: string, dir: -1 | 1) => {
        const s = doc.sections.findIndex((x) => x.key === key);
        const to = s + dir;
        if (s < 0 || to < 0 || to >= doc.sections.length) return;
        setDoc({ ...doc, sections: moveItem(doc.sections, s, to) });
        announce(`Moved section ${s + 1} to position ${to + 1} of ${doc.sections.length}.`);
        const atEdge = dir === -1 ? to === 0 : to === doc.sections.length - 1;
        pendingFocus.current = `${sectionIdOf(key)}-${atEdge ? (dir === -1 ? 'down' : 'up') : dir === -1 ? 'up' : 'down'}`;
    };

    /** Whether the field can move up (-1) or down (1): within its list, or into the neighbouring section. */
    const canMove = (d: Doc, key: string, dir: -1 | 1) => {
        const loc = locate(d, key);
        if (!loc) return false;
        const to = loc.i + dir;
        if (to >= 0 && to < listAt(d, loc).length) return true;

        return loc.g === undefined && loc.s + dir >= 0 && loc.s + dir < d.sections.length;
    };
    const moveField = (key: string, dir: -1 | 1) => {
        const loc = locate(doc, key);
        const node = findNode(doc, key);
        if (!loc || !node || !canMove(doc, key, dir)) return;
        const list = listAt(doc, loc);
        const to = loc.i + dir;
        let next: Doc;
        let message: string;
        if (to >= 0 && to < list.length) {
            next = setList(doc, loc, moveItem(list, loc.i, to));
            message = `Moved “${fieldName(node)}” ${dir === -1 ? 'up' : 'down'}. Position ${to + 1} of ${list.length} in ${containerName(loc)}.`;
        } else {
            const dest = { s: loc.s + dir };
            const without = removeNode(doc, key);
            next = insertNode(without, dest, node, dir === -1 ? undefined : 0);
            message = `Moved “${fieldName(node)}” to ${sectionTitle(dest.s)}, position ${dir === -1 ? doc.sections[dest.s].fields.length + 1 : 1}.`;
        }
        setDoc(next);
        announce(message);
        const stillCan = canMove(next, key, dir);
        pendingFocus.current = `${fieldIdOf(key)}-${stillCan ? (dir === -1 ? 'up' : 'down') : dir === -1 ? 'down' : 'up'}`;
    };

    const moveFieldTo = (key: string, destination: Container) => {
        const node = findNode(doc, key);
        if (!node) return;
        const without = removeNode(doc, key);
        // A group is found again by key, since removing a field shifts indexes.
        const groupKey = destination.g === undefined ? undefined : doc.sections[destination.s].fields[destination.g].key;
        const s = destination.s;
        const g = groupKey === undefined ? undefined : without.sections[s].fields.findIndex((f) => f.key === groupKey);
        const c: Container = g === undefined ? { s } : { s, g };
        setDoc(insertNode(without, c, node));
        announce(`Moved “${fieldName(node)}” to ${containerNameIn(without, c)}.`);
    };

    // --- dragging ---

    const dropOn = (targetKey: string, after: boolean) => {
        const sourceKey = dragKey;
        setDragKey(null);
        setDropMark(null);
        if (!sourceKey || sourceKey === targetKey) return;
        const node = findNode(doc, sourceKey);
        const targetLoc = locate(doc, targetKey);
        if (!node || !targetLoc) return;
        // A group can't go into a group, or into itself.
        if (targetLoc.g !== undefined && (node.children || doc.sections[targetLoc.s].fields[targetLoc.g].key === sourceKey)) return;
        const without = removeNode(doc, sourceKey);
        const loc = locate(without, targetKey);
        if (!loc) return;
        setDoc(insertNode(without, loc, node, loc.i + (after ? 1 : 0)));
        announce(`Moved “${fieldName(node)}” to ${containerNameIn(without, loc)}, position ${loc.i + (after ? 2 : 1)}.`);
    };
    const dropInto = (c: Container) => {
        const sourceKey = dragKey;
        setDragKey(null);
        setDropMark(null);
        const node = sourceKey ? findNode(doc, sourceKey) : null;
        if (!sourceKey || !node) return;
        if (c.g !== undefined && (node.children || doc.sections[c.s].fields[c.g].key === sourceKey)) return;
        const groupKey = c.g === undefined ? undefined : doc.sections[c.s].fields[c.g].key;
        const without = removeNode(doc, sourceKey);
        const g = groupKey === undefined ? undefined : without.sections[c.s].fields.findIndex((f) => f.key === groupKey);
        const dest: Container = g === undefined ? { s: c.s } : { s: c.s, g };
        setDoc(insertNode(without, dest, node));
        announce(`Moved “${fieldName(node)}” to the end of ${containerNameIn(without, dest)}.`);
    };

    // --- saving ---

    const submit = (event?: FormEvent) => {
        event?.preventDefault();
        if (form.processing) return;
        const payload = fromDoc(doc);
        form.transform(() => payload);
        form.put(cpUrl(base, 'forms', formInfo.handle, 'build'), {
            preserveScroll: true,
            preserveState: 'errors',
            onSuccess: () => setBaseline(JSON.stringify(payload)),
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

    // Warn before leaving with unsaved changes, by link or by closing the tab.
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

    // --- errors, by where they belong ---

    const errorsOf = (node: FieldNode) => ({
        field: errors[`fields.${node.def.handle}`],
        config: errors[`fields.${node.def.handle}.config`],
        cond: errors[`fields.${node.def.handle}.if`],
    });
    const summary = useMemo(() => {
        const items: { key: string; label: string; message: string; select: Selection }[] = [];
        const used = new Set<string>();
        for (const node of allNodes(doc)) {
            const h = node.def.handle;
            for (const [suffix, what] of [['', ''], ['.config', ' settings'], ['.if', ' condition']] as const) {
                const key = `fields.${h}${suffix}`;
                if (errors[key]) {
                    used.add(key);
                    items.push({ key, label: `${node.def.display || h || 'A field'}${what}`, message: errors[key], select: { kind: 'field', key: node.key } });
                }
            }
        }
        doc.sections.forEach((section, s) => {
            for (const [suffix, what] of [['', ''], ['.if', ' condition']] as const) {
                const key = `sections.${s}${suffix}`;
                if (errors[key]) {
                    used.add(key);
                    items.push({ key, label: `Section ${s + 1}${what}`, message: errors[key], select: { kind: 'section', key: section.key } });
                }
            }
        });
        for (const key of Object.keys(errors)) {
            if (!used.has(key)) items.push({ key, label: key === 'form' ? 'The form' : key, message: errors[key], select: null });
        }

        return items;
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [errors, doc]);

    const selectedNode = selection?.kind === 'field' ? findNode(doc, selection.key) : null;
    const selectedSectionIndex = selection?.kind === 'section' ? doc.sections.findIndex((s) => s.key === selection.key) : -1;
    const resolvedTarget = resolve(target);

    const focusSelection = (sel: Selection) => {
        if (!sel) return;
        setSelection(sel);
        pendingFocus.current = sel.kind === 'field' ? 'fb-display' : 'fb-section-display';
    };

    const totalFields = allNodes(doc).length;

    const ctx: ListContext = {
        selectedKey: selection?.kind === 'field' ? selection.key : null,
        dragKey,
        dropMark,
        fieldName,
        typeLabel: (type) => typeMap.get(type)?.label ?? type,
        isInput,
        errorsOf,
        canMove: (key, dir) => canMove(doc, key, dir),
        onSelect: (key) => {
            setSelection({ kind: 'field', key });
            pendingFocus.current = 'fb-display';
        },
        onMove: moveField,
        onDuplicate: duplicate,
        onRemove: askRemoveField,
        onAddInGroup: (c) => {
            setTarget(targetOf(c));
            setSelection(null);
            pendingFocus.current = 'fb-palette';
        },
        setDragKey,
        setDropMark,
        dropOn,
        dropInto,
    };

    return (
        <Layout
            title={`Build ${formInfo.title}`}
            breadcrumbs={[
                { label: 'Dashboard', href: cpUrl(base) },
                { label: 'Forms', href: cpUrl(base, 'forms') },
                { label: formInfo.title, href: cpUrl(base, 'forms', formInfo.handle) },
                { label: 'Build' },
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
                <button type="submit" form="builder-form" className="sk-btn sk-btn-primary min-w-20" disabled={form.processing}>
                    {form.processing ? 'Saving…' : 'Save'}
                </button>
            }
        >
            <FormTabs form={formInfo} permissions={permissions} current="build" />
            <div aria-live="polite" role="status" className="sr-only" key={announcement.n}>
                {announcement.text}
            </div>

            <form id="builder-form" onSubmit={submit} noValidate>
                {summary.length > 0 && (
                    <div
                        ref={summaryRef}
                        tabIndex={-1}
                        role="alert"
                        aria-labelledby="error-summary-title"
                        className="mb-6 rounded-xl border border-danger/30 bg-danger-soft p-4 focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40"
                    >
                        <h2 id="error-summary-title" className="flex items-center gap-2 font-semibold text-danger">
                            <Icon name="alert" />
                            {summary.length === 1 ? 'There is 1 problem with this form' : `There are ${summary.length} problems with this form`}
                        </h2>
                        <ul className="mt-2 space-y-1 pl-6 text-sm">
                            {summary.map((item) => (
                                <li key={item.key}>
                                    {item.select ? (
                                        <button type="button" className="text-left text-ink underline decoration-danger/40 underline-offset-2 hover:decoration-danger" onClick={() => focusSelection(item.select)}>
                                            <span className="font-medium">{item.label}:</span> {item.message}
                                        </button>
                                    ) : (
                                        <span>
                                            <span className="font-medium">{item.label}:</span> {item.message}
                                        </span>
                                    )}
                                </li>
                            ))}
                        </ul>
                    </div>
                )}

                {submissions > 0 && (
                    <p className="mb-4 text-sm text-muted">
                        This form has {submissions} {submissions === 1 ? 'submission' : 'submissions'}. Removing a field, or changing its handle, hides its answers from the submissions table. The answers stay stored.
                    </p>
                )}

                <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_22rem]">
                    <div className="space-y-5">
                        {doc.sections.length === 0 && (
                            <div className="sk-card p-6 text-sm text-muted">
                                <p>This form has no fields yet. Choose a field type on the right to add the first one, or start with a section.</p>
                            </div>
                        )}
                        {doc.sections.map((section, s) => {
                            const sectionErrors = [errors[`sections.${s}`], errors[`sections.${s}.if`]].filter(Boolean);
                            const sectionSelected = selection?.kind === 'section' && selection.key === section.key;
                            return (
                                <section key={section.key} aria-labelledby={`${sectionIdOf(section.key)}-title`} className={`sk-card overflow-hidden ${sectionSelected ? 'ring-2 ring-accent/40' : ''}`}>
                                    <div className="flex flex-wrap items-center gap-2 border-b border-line bg-sunken/60 px-4 py-2.5">
                                        <h2 id={`${sectionIdOf(section.key)}-title`} className="min-w-0 flex-1 truncate text-sm font-semibold text-ink">
                                            {sectionTitle(s)}
                                            {section.def.if && <span className="ml-2 rounded-full bg-accent-soft px-2 py-0.5 text-xs font-medium text-accent">Conditional</span>}
                                        </h2>
                                        <div className="flex items-center gap-0.5">
                                            <button id={sectionIdOf(section.key)} type="button" className="sk-btn sk-btn-ghost px-2 py-1.5 text-xs" onClick={() => focusSelection({ kind: 'section', key: section.key })} aria-pressed={sectionSelected}>
                                                <Icon name="pencil" className="size-3.5" />
                                                Edit section<span className="sr-only"> {s + 1}</span>
                                            </button>
                                            <button id={`${sectionIdOf(section.key)}-up`} type="button" className="sk-btn sk-btn-ghost p-1.5" disabled={s === 0} onClick={() => moveSection(section.key, -1)}>
                                                <Icon name="chevronDown" className="size-4 rotate-180" />
                                                <span className="sr-only">Move section {s + 1} up</span>
                                            </button>
                                            <button id={`${sectionIdOf(section.key)}-down`} type="button" className="sk-btn sk-btn-ghost p-1.5" disabled={s === doc.sections.length - 1} onClick={() => moveSection(section.key, 1)}>
                                                <Icon name="chevronDown" className="size-4" />
                                                <span className="sr-only">Move section {s + 1} down</span>
                                            </button>
                                            <button type="button" className="sk-btn sk-btn-ghost p-1.5 hover:text-danger" onClick={() => askRemoveSection(section.key)}>
                                                <Icon name="trash" className="size-4" />
                                                <span className="sr-only">Remove section {s + 1}</span>
                                            </button>
                                        </div>
                                    </div>
                                    {sectionErrors.length > 0 && (
                                        <div className="space-y-1 px-4 pt-3">
                                            {sectionErrors.map((m) => (
                                                <p key={m} className="text-xs font-medium text-danger">
                                                    {m}
                                                </p>
                                            ))}
                                        </div>
                                    )}
                                    <div className="p-3">
                                        <FieldList nodes={section.fields} container={{ s }} zoneKey={section.key} ctx={ctx} />
                                        <button
                                            id={`fb-add-${section.key}`}
                                            type="button"
                                            className="sk-btn sk-btn-ghost mt-2 text-accent"
                                            onClick={() => {
                                                setTarget({ section: section.key });
                                                setSelection(null);
                                                pendingFocus.current = 'fb-palette';
                                            }}
                                        >
                                            <Icon name="plus" />
                                            Add a field to section {s + 1}
                                        </button>
                                    </div>
                                </section>
                            );
                        })}
                        <button id="fb-add-section" type="button" className="sk-btn sk-btn-secondary" onClick={addSection}>
                            <Icon name="plus" />
                            Add a section
                        </button>

                        <div className="sk-card p-5">
                            <label htmlFor="fb-submit-label" className="mb-1.5 block text-sm font-medium text-ink">
                                Submit button label
                            </label>
                            <input
                                id="fb-submit-label"
                                type="text"
                                className="sk-input max-w-xs"
                                value={doc.submitLabel}
                                placeholder="Submit"
                                onChange={(e) => setDoc((d) => ({ ...d, submitLabel: e.target.value }))}
                                autoComplete="off"
                            />
                            <p className="mt-1 text-xs text-muted">Leave it empty to use the form’s default. {totalFields} {totalFields === 1 ? 'field' : 'fields'} in total.</p>
                        </div>
                    </div>

                    <aside aria-label="Field settings and field types" className="space-y-4 lg:sticky lg:top-20 lg:max-h-[calc(100dvh-6rem)] lg:overflow-y-auto">
                        {selectedNode ? (
                            <FieldSettings
                                key={selectedNode.key}
                                node={selectedNode}
                                type={typeOf(selectedNode.def.type)}
                                errors={errorsOf(selectedNode)}
                                reserved={reserved}
                                submissions={submissions}
                                operators={operators}
                                candidates={candidatesFor(doc, { field: selectedNode.key }, isInput, optionsOf)}
                                isNamed={isNamedInConditions(doc, selectedNode.def.handle)}
                                destinations={destinationsFor(doc, selectedNode, sectionTitle, fieldName)}
                                here={locate(doc, selectedNode.key)}
                                onClose={() => {
                                    const key = selectedNode.key;
                                    setSelection(null);
                                    pendingFocus.current = fieldIdOf(key);
                                }}
                                onDisplay={(v) => setDisplay(selectedNode.key, v)}
                                onHandle={(v) => setHandle(selectedNode.key, v)}
                                onDef={(change) => setDef(selectedNode.key, change)}
                                onDuplicate={() => duplicate(selectedNode.key)}
                                onRemove={() => askRemoveField(selectedNode.key)}
                                onMoveTo={(c) => moveFieldTo(selectedNode.key, c)}
                                announce={announce}
                                fieldName={fieldName}
                            />
                        ) : selectedSectionIndex >= 0 ? (
                            <SectionSettings
                                key={selection!.key}
                                index={selectedSectionIndex}
                                section={doc.sections[selectedSectionIndex]}
                                errors={{ section: errors[`sections.${selectedSectionIndex}`], cond: errors[`sections.${selectedSectionIndex}.if`] }}
                                operators={operators}
                                candidates={candidatesFor(doc, { section: selectedSectionIndex }, isInput, optionsOf)}
                                onClose={() => {
                                    const key = selection!.key;
                                    setSelection(null);
                                    pendingFocus.current = sectionIdOf(key);
                                }}
                                onChange={(change) => setDoc((d) => ({ ...d, sections: d.sections.map((x) => (x.key === selection!.key ? { ...x, def: change(x.def) } : x)) }))}
                            />
                        ) : (
                            <Palette
                                types={types}
                                groups={groups}
                                doc={doc}
                                target={resolvedTarget}
                                targetLabel={doc.sections.length === 0 ? 'a new section' : containerName(resolvedTarget)}
                                destinations={targetOptions(doc, sectionTitle, fieldName)}
                                onTarget={(t) => setTarget(t)}
                                targetValue={targetValue(targetOf(resolvedTarget))}
                                onAdd={addField}
                            />
                        )}
                    </aside>
                </div>
            </form>

            <Dialog open={pendingRemove !== null} onClose={() => setPendingRemove(null)} labelledBy="fb-remove-title" describedBy="fb-remove-description">
                {pendingRemove && (
                    <>
                        <div className="p-5">
                            <h2 id="fb-remove-title" className="text-base font-semibold">
                                {pendingRemove.title}
                            </h2>
                            <p id="fb-remove-description" className="mt-1 text-sm text-muted">
                                {pendingRemove.message} You can still leave the page without saving to undo it.
                            </p>
                        </div>
                        <div className="flex justify-end gap-2 rounded-b-xl border-t border-line bg-sunken px-5 py-3">
                            <button type="button" className="sk-btn sk-btn-secondary" onClick={() => setPendingRemove(null)} autoFocus>
                                Cancel
                            </button>
                            <button
                                type="button"
                                className="sk-btn bg-danger text-white shadow-xs hover:opacity-90"
                                onClick={() => {
                                    const p = pendingRemove;
                                    setPendingRemove(null);
                                    if (p.kind === 'field') removeField(p.key);
                                    else removeSection(p.key);
                                }}
                            >
                                Remove
                            </button>
                        </div>
                    </>
                )}
            </Dialog>
        </Layout>
    );
}

// --- helpers ---

function countFields(fields: FieldNode[]): number {
    return fields.reduce((n, f) => n + 1 + (f.children?.length ?? 0), 0);
}

function containsKey(fields: FieldNode[], key: string): boolean {
    return fields.some((f) => f.key === key || (f.children ?? []).some((c) => c.key === key));
}

type Destination = { value: string; label: string; container: Container };

/** Where a field may be moved to: each section, and (for a field that is not itself a group) each group. */
function destinationsFor(doc: Doc, node: FieldNode, sectionTitle: (s: number) => string, fieldName: (n: FieldNode) => string): Destination[] {
    const out: Destination[] = [];
    doc.sections.forEach((section, s) => {
        out.push({ value: `${s}`, label: sectionTitle(s), container: { s } });
        if (!node.children) {
            section.fields.forEach((f, g) => {
                if (f.children && f.key !== node.key) out.push({ value: `${s}.${g}`, label: `  Group “${fieldName(f)}” in section ${s + 1}`, container: { s, g } });
            });
        }
    });

    return out;
}

function targetOptions(doc: Doc, sectionTitle: (s: number) => string, fieldName: (n: FieldNode) => string): { value: string; label: string }[] {
    const out: { value: string; label: string }[] = [];
    doc.sections.forEach((section, s) => {
        out.push({ value: section.key, label: sectionTitle(s) });
        for (const f of section.fields) {
            if (f.children) out.push({ value: `${section.key}/${f.key}`, label: `  Group “${fieldName(f)}”` });
        }
    });

    return out;
}

const targetValue = (t: Target) => (t.group ? `${t.section}/${t.group}` : t.section);

function setConfigValue(def: FormFieldDef, handle: string, value: unknown): FormFieldDef {
    const config = withSetting(def.config, handle, value);
    const next = { ...def };
    if (Object.keys(config).length === 0) delete next.config;
    else next.config = config;

    return next;
}

// --- the list of fields ---

type ListContext = {
    selectedKey: string | null;
    dragKey: string | null;
    dropMark: { key: string; after: boolean } | { zone: string } | null;
    fieldName: (node: FieldNode) => string;
    typeLabel: (type: string) => string;
    isInput: (type: string) => boolean;
    errorsOf: (node: FieldNode) => { field?: string; config?: string; cond?: string };
    canMove: (key: string, dir: -1 | 1) => boolean;
    onSelect: (key: string) => void;
    onMove: (key: string, dir: -1 | 1) => void;
    onDuplicate: (key: string) => void;
    onRemove: (key: string) => void;
    onAddInGroup: (c: Container) => void;
    setDragKey: (key: string | null) => void;
    setDropMark: (mark: { key: string; after: boolean } | { zone: string } | null) => void;
    dropOn: (targetKey: string, after: boolean) => void;
    dropInto: (c: Container) => void;
};

function FieldList({ nodes, container, zoneKey, ctx }: { nodes: FieldNode[]; container: Container; zoneKey: string; ctx: ListContext }) {
    const dragging = ctx.dragKey !== null;
    const zoneActive = ctx.dropMark !== null && 'zone' in ctx.dropMark && ctx.dropMark.zone === zoneKey;

    return (
        <div>
            {nodes.length === 0 && !dragging && <p className="rounded-lg border border-dashed border-line-strong px-3 py-4 text-center text-sm text-subtle">No fields here yet.</p>}
            {nodes.length > 0 && (
                <ul className="space-y-2">
                    {nodes.map((node, index) => (
                        <FieldRow key={node.key} node={node} container={container} index={index} ctx={ctx} />
                    ))}
                </ul>
            )}
            {dragging && (
                <div
                    onDragOver={(e: DragEvent) => {
                        e.preventDefault();
                        ctx.setDropMark({ zone: zoneKey });
                    }}
                    onDrop={(e: DragEvent) => {
                        e.preventDefault();
                        ctx.dropInto(container);
                    }}
                    className={`mt-2 rounded-lg border border-dashed px-3 py-2 text-center text-xs ${zoneActive ? 'border-accent bg-accent-soft/50 text-accent' : 'border-line-strong text-subtle'}`}
                >
                    Drop here to add at the end
                </div>
            )}
        </div>
    );
}

function FieldRow({ node, container, index, ctx }: { node: FieldNode; container: Container; index: number; ctx: ListContext }) {
    const selected = ctx.selectedKey === node.key;
    const errs = ctx.errorsOf(node);
    const messages = [errs.field, errs.config, errs.cond].filter((m): m is string => !!m);
    const mark = ctx.dropMark && 'key' in ctx.dropMark && ctx.dropMark.key === node.key ? ctx.dropMark : null;
    const name = ctx.fieldName(node);
    const input = ctx.isInput(node.def.type);
    const id = fieldIdOf(node.key);

    return (
        <li
            draggable
            onDragStart={(e: DragEvent) => {
                e.stopPropagation();
                e.dataTransfer.effectAllowed = 'move';
                e.dataTransfer.setData('text/plain', node.key);
                ctx.setDragKey(node.key);
            }}
            onDragEnd={() => {
                ctx.setDragKey(null);
                ctx.setDropMark(null);
            }}
            onDragOver={(e: DragEvent) => {
                if (!ctx.dragKey || ctx.dragKey === node.key) return;
                e.preventDefault();
                e.stopPropagation();
                const rect = e.currentTarget.getBoundingClientRect();
                const after = e.clientY > rect.top + Math.min(rect.height / 2, 28);
                if (!(mark && mark.after === after)) ctx.setDropMark({ key: node.key, after });
            }}
            onDrop={(e: DragEvent) => {
                e.preventDefault();
                e.stopPropagation();
                const rect = e.currentTarget.getBoundingClientRect();
                ctx.dropOn(node.key, e.clientY > rect.top + Math.min(rect.height / 2, 28));
            }}
            className={ctx.dragKey === node.key ? 'opacity-50' : undefined}
        >
            <div
                className={`flex items-stretch rounded-lg border bg-surface ${selected ? 'border-accent ring-2 ring-accent/30' : messages.length > 0 ? 'border-danger/50' : 'border-line'} ${
                    mark ? (mark.after ? 'shadow-[0_3px_0_0_var(--sk-accent)]' : 'shadow-[0_-3px_0_0_var(--sk-accent)]') : ''
                }`}
            >
                <span aria-hidden="true" title="Drag to move" className="flex w-6 shrink-0 cursor-grab items-center justify-center text-subtle active:cursor-grabbing">
                    <svg viewBox="0 0 10 16" className="h-4 w-2.5" fill="currentColor">
                        <circle cx="2" cy="3" r="1.2" />
                        <circle cx="8" cy="3" r="1.2" />
                        <circle cx="2" cy="8" r="1.2" />
                        <circle cx="8" cy="8" r="1.2" />
                        <circle cx="2" cy="13" r="1.2" />
                        <circle cx="8" cy="13" r="1.2" />
                    </svg>
                </span>
                <button id={id} type="button" className="min-w-0 flex-1 rounded px-2 py-2.5 text-left" onClick={() => ctx.onSelect(node.key)} aria-pressed={selected}>
                    <span className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                        <span className="truncate text-sm font-medium text-ink">{name}</span>
                        {input && node.def.required && (
                            <span className="text-xs font-medium text-danger">
                                <span aria-hidden="true">Required</span>
                                <span className="sr-only">(required)</span>
                            </span>
                        )}
                        {node.def.if && <span className="rounded-full bg-accent-soft px-2 py-0.5 text-xs font-medium text-accent">Conditional</span>}
                        {node.def.config?.width === 'half' && <span className="rounded-full bg-sunken px-2 py-0.5 text-xs text-muted">Half width</span>}
                    </span>
                    <span className="block truncate text-xs text-muted">
                        {ctx.typeLabel(node.def.type)} · <span className="font-mono">{node.def.handle || 'no handle'}</span>
                    </span>
                </button>
                <div className="flex shrink-0 items-center gap-0.5 pr-1.5">
                    <button id={`${id}-up`} type="button" className="sk-btn sk-btn-ghost p-1.5" disabled={!ctx.canMove(node.key, -1)} onClick={() => ctx.onMove(node.key, -1)}>
                        <Icon name="chevronDown" className="size-4 rotate-180" />
                        <span className="sr-only">Move “{name}” up</span>
                    </button>
                    <button id={`${id}-down`} type="button" className="sk-btn sk-btn-ghost p-1.5" disabled={!ctx.canMove(node.key, 1)} onClick={() => ctx.onMove(node.key, 1)}>
                        <Icon name="chevronDown" className="size-4" />
                        <span className="sr-only">Move “{name}” down</span>
                    </button>
                    <button type="button" className="sk-btn sk-btn-ghost p-1.5" onClick={() => ctx.onDuplicate(node.key)}>
                        <Icon name="copy" className="size-4" />
                        <span className="sr-only">Duplicate “{name}”</span>
                    </button>
                    <button type="button" className="sk-btn sk-btn-ghost p-1.5 hover:text-danger" onClick={() => ctx.onRemove(node.key)}>
                        <Icon name="trash" className="size-4" />
                        <span className="sr-only">Remove “{name}”</span>
                    </button>
                </div>
            </div>
            {messages.length > 0 && (
                <ul className="mt-1 space-y-0.5 px-2">
                    {messages.map((m) => (
                        <li key={m} className="text-xs font-medium text-danger">
                            {m}
                        </li>
                    ))}
                </ul>
            )}
            {node.children && (
                <div className="mt-2 ml-5 border-l-2 border-line pl-3">
                    <FieldList nodes={node.children} container={{ s: container.s, g: index }} zoneKey={node.key} ctx={ctx} />
                    <button id={`fb-add-${node.key}`} type="button" className="sk-btn sk-btn-ghost mt-2 text-accent" onClick={() => ctx.onAddInGroup({ s: container.s, g: index })}>
                        <Icon name="plus" />
                        Add a field to this group
                    </button>
                </div>
            )}
        </li>
    );
}

// --- the palette ---

type PaletteProps = {
    types: BuilderFieldType[];
    groups: string[];
    doc: Doc;
    target: Container;
    targetLabel: string;
    targetValue: string;
    destinations: { value: string; label: string }[];
    onTarget: (t: Target) => void;
    onAdd: (type: BuilderFieldType) => void;
};

function Palette({ types, groups, target, targetLabel, targetValue: value, destinations, onTarget, onAdd }: PaletteProps) {
    const known = new Set(groups);
    const ordered = [...groups, ...(types.some((t) => !known.has(t.group)) ? ['Other'] : [])];
    const inGroup = (group: string) => types.filter((t) => (group === 'Other' ? !known.has(t.group) || t.group === 'Other' : t.group === group));

    return (
        <div id="fb-palette" tabIndex={-1} aria-labelledby="fb-palette-title" role="region" className="sk-card p-4 focus:outline-none focus-visible:ring-2 focus-visible:ring-accent/40">
            <h2 id="fb-palette-title" className="text-sm font-semibold text-ink">
                Add a field
            </h2>
            {destinations.length > 0 ? (
                <div className="mt-2">
                    <label htmlFor="fb-target" className="mb-1 block text-xs font-medium text-muted">
                        Add to
                    </label>
                    <select
                        id="fb-target"
                        className="sk-input"
                        value={value}
                        onChange={(e) => {
                            const [section, group] = e.target.value.split('/');
                            onTarget({ section, group });
                        }}
                    >
                        {destinations.map((d) => (
                            <option key={d.value} value={d.value}>
                                {d.label}
                            </option>
                        ))}
                    </select>
                </div>
            ) : (
                <p className="mt-2 text-xs text-muted">The first field goes into a new section.</p>
            )}
            <p className="sr-only" aria-live="polite">
                Fields are added to {targetLabel}.
            </p>
            <div className="mt-4 space-y-4">
                {ordered.map((group) => {
                    const items = inGroup(group);
                    if (items.length === 0) return null;
                    const headingId = `fb-palette-${group.replace(/\W+/g, '-').toLowerCase()}`;
                    return (
                        <div key={group}>
                            <h3 id={headingId} className="mb-1.5 text-xs font-semibold tracking-wide text-subtle uppercase">
                                {group}
                            </h3>
                            <ul aria-labelledby={headingId} className="grid gap-1.5">
                                {items.map((type) => {
                                    const blocked = type.name === 'group' && target.g !== undefined;
                                    return (
                                        <li key={type.name}>
                                            <button
                                                type="button"
                                                className="flex w-full flex-col rounded-lg border border-line bg-surface px-3 py-2 text-left hover:border-accent hover:bg-accent-soft/40 disabled:cursor-not-allowed disabled:opacity-60"
                                                onClick={() => onAdd(type)}
                                                title={blocked ? 'Groups can’t go inside a group. This one is added to the section.' : undefined}
                                            >
                                                <span className="text-sm font-medium text-ink">{type.label}</span>
                                                {type.description && <span className="text-xs text-muted">{type.description}</span>}
                                            </button>
                                        </li>
                                    );
                                })}
                            </ul>
                        </div>
                    );
                })}
            </div>
        </div>
    );
}

// --- one field's settings ---

type FieldSettingsProps = {
    node: FieldNode;
    type: BuilderFieldType | undefined;
    errors: { field?: string; config?: string; cond?: string };
    reserved: string[];
    submissions: number;
    operators: BuilderProps['operators'];
    candidates: ReturnType<typeof candidatesFor>;
    isNamed: boolean;
    destinations: Destination[];
    here: ReturnType<typeof locate>;
    onClose: () => void;
    onDisplay: (value: string) => void;
    onHandle: (value: string) => void;
    onDef: (change: (def: FormFieldDef) => FormFieldDef) => void;
    onDuplicate: () => void;
    onRemove: () => void;
    onMoveTo: (c: Container) => void;
    announce: (message: string) => void;
    fieldName: (node: FieldNode) => string;
};

const requiredField: Field = { handle: 'required', type: 'toggle', display: 'Required', instructions: '', required: false, config: {} };

function FieldSettings({ node, type, errors, reserved, submissions, operators, candidates, isNamed, destinations, here, onClose, onDisplay, onHandle, onDef, onDuplicate, onRemove, onMoveTo, announce, fieldName }: FieldSettingsProps) {
    const def = node.def;
    const input = type?.input ?? true;
    const isReserved = reserved.includes(def.handle);
    const renamed = node.origin !== '' && node.origin !== def.handle;
    const hereValue = here ? (here.g === undefined ? `${here.s}` : `${here.s}.${here.g}`) : '';

    return (
        <div id="fb-settings" role="region" aria-labelledby="fb-settings-title" className="sk-card space-y-5 p-5">
            <div className="flex items-start justify-between gap-3">
                <div className="min-w-0">
                    <h2 id="fb-settings-title" className="text-sm font-semibold text-ink">
                        {fieldName(node)}
                    </h2>
                    <p className="mt-0.5 text-xs text-muted">
                        {type ? type.label : <code className="font-mono">{def.type}</code>}
                        {type?.description ? ` · ${type.description}` : ''}
                    </p>
                </div>
                <button type="button" className="sk-btn sk-btn-secondary shrink-0 px-2.5 py-1.5 text-xs" onClick={onClose}>
                    Done
                </button>
            </div>

            <div>
                <label htmlFor="fb-display" className="mb-1.5 block text-sm font-medium text-ink">
                    Label
                </label>
                <input id="fb-display" type="text" className="sk-input" value={def.display ?? ''} onChange={(e) => onDisplay(e.target.value)} autoComplete="off" />
            </div>

            <div>
                <label htmlFor="fb-handle" className="mb-1.5 block text-sm font-medium text-ink">
                    Handle
                </label>
                <input
                    id="fb-handle"
                    type="text"
                    className="sk-input font-mono text-xs"
                    value={def.handle}
                    onChange={(e) => onHandle(e.target.value)}
                    autoComplete="off"
                    spellCheck={false}
                    aria-invalid={errors.field || isReserved ? true : undefined}
                    aria-describedby="fb-handle-help"
                />
                <p id="fb-handle-help" className="mt-1 text-xs text-muted">
                    {node.auto ? 'Follows the label until you edit it.' : 'The name the answer is stored under.'}
                    {renamed && submissions > 0 && ` Answers already stored under “${node.origin}” stay stored, but the submissions table stops showing them.`}
                    {renamed && isNamed && ' Conditions that name this field follow the new handle.'}
                </p>
                {isReserved && <FieldError id="fb-handle-reserved" message="This handle is reserved for the form itself. Choose another." />}
                {errors.field && <FieldError id="fb-handle-error" message={errors.field} />}
            </div>

            {input && (
                <div>
                    <label htmlFor="fb-instructions" className="mb-1.5 block text-sm font-medium text-ink">
                        Instructions
                    </label>
                    <textarea
                        id="fb-instructions"
                        rows={2}
                        className="sk-input"
                        value={def.instructions ?? ''}
                        onChange={(e) =>
                            onDef((d) => {
                                const next = { ...d };
                                if (e.target.value === '') delete next.instructions;
                                else next.instructions = e.target.value;

                                return next;
                            })
                        }
                    />
                    <p className="mt-1 text-xs text-muted">Shown under the label, to help the visitor answer.</p>
                </div>
            )}

            {input && (
                <div className="flex items-center justify-between gap-3">
                    <label htmlFor="fb-required" className="text-sm font-medium text-ink">
                        Required
                    </label>
                    <ToggleField
                        field={requiredField}
                        id="fb-required"
                        path="required"
                        definitionPath="required"
                        value={def.required === true}
                        onChange={(on) =>
                            onDef((d) => {
                                const next = { ...d };
                                if (on) next.required = true;
                                else delete next.required;

                                return next;
                            })
                        }
                        values={{}}
                        entryOptions={{}}
                    />
                </div>
            )}

            {type ? (
                type.config_fields.length > 0 && (
                    <fieldset className="space-y-4 border-t border-line pt-4">
                        <legend className="sr-only">Settings of this {type.label.toLowerCase()} field</legend>
                        <p className="text-sm font-semibold text-ink" aria-hidden="true">
                            Settings
                        </p>
                        {errors.config && <FieldError id="fb-config-error" message={errors.config} />}
                        <ConfigFields fields={type.config_fields} values={def.config ?? {}} onChange={(handle, value) => onDef((d) => setConfigValue(d, handle, value))} idPrefix="fb-cfg" announce={announce} />
                    </fieldset>
                )
            ) : (
                <p className="rounded-md border border-dashed border-line-strong bg-sunken px-3 py-2 text-sm text-muted">
                    The builder doesn’t know the field type <code className="font-mono text-xs text-ink">{def.type}</code>. Its settings are kept as they are when you save.
                    {errors.config && <span className="mt-1 block font-medium text-danger">{errors.config}</span>}
                </p>
            )}

            <div className="border-t border-line pt-4">
                <ConditionsEditor
                    value={def.if}
                    onChange={(next: Conditions | null) =>
                        onDef((d) => {
                            const out = { ...d };
                            if (next) out.if = next;
                            else delete out.if;

                            return out;
                        })
                    }
                    candidates={candidates}
                    operators={operators}
                    idPrefix="fb-if"
                    noun="field"
                    error={errors.cond}
                />
            </div>

            {destinations.length > 1 && (
                <div className="border-t border-line pt-4">
                    <label htmlFor="fb-move" className="mb-1.5 block text-sm font-medium text-ink">
                        Move to
                    </label>
                    <select
                        id="fb-move"
                        className="sk-input"
                        value={hereValue}
                        onChange={(e) => {
                            const d = destinations.find((x) => x.value === e.target.value);
                            if (d) onMoveTo(d.container);
                        }}
                    >
                        {destinations.map((d) => (
                            <option key={d.value} value={d.value}>
                                {d.label}
                            </option>
                        ))}
                    </select>
                    <p className="mt-1 text-xs text-muted">The field goes to the end of the section or group. To change its place in a list, use the move buttons.</p>
                </div>
            )}

            <div className="flex flex-wrap gap-2 border-t border-line pt-4">
                <button type="button" className="sk-btn sk-btn-secondary" onClick={onDuplicate}>
                    <Icon name="copy" />
                    Duplicate
                </button>
                <button type="button" className="sk-btn sk-btn-danger" onClick={onRemove}>
                    <Icon name="trash" />
                    Remove
                </button>
            </div>
        </div>
    );
}

// --- one section's settings ---

type SectionSettingsProps = {
    index: number;
    section: Doc['sections'][number];
    errors: { section?: string; cond?: string };
    operators: BuilderProps['operators'];
    candidates: ReturnType<typeof candidatesFor>;
    onClose: () => void;
    onChange: (change: (def: Doc['sections'][number]['def']) => Doc['sections'][number]['def']) => void;
};

function SectionSettings({ index, section, errors, operators, candidates, onClose, onChange }: SectionSettingsProps) {
    const set = (key: 'display' | 'instructions', value: string) =>
        onChange((d) => {
            const next = { ...d };
            if (value === '') delete next[key];
            else next[key] = value;

            return next;
        });

    return (
        <div id="fb-section-settings" role="region" aria-labelledby="fb-section-settings-title" className="sk-card space-y-5 p-5">
            <div className="flex items-start justify-between gap-3">
                <div>
                    <h2 id="fb-section-settings-title" className="text-sm font-semibold text-ink">
                        Section {index + 1}
                    </h2>
                    <p className="mt-0.5 text-xs text-muted">A section groups fields under a title. A form with one untitled section shows its fields without one.</p>
                </div>
                <button type="button" className="sk-btn sk-btn-secondary shrink-0 px-2.5 py-1.5 text-xs" onClick={onClose}>
                    Done
                </button>
            </div>
            {errors.section && <FieldError id="fb-section-error" message={errors.section} />}
            <div>
                <label htmlFor="fb-section-display" className="mb-1.5 block text-sm font-medium text-ink">
                    Title
                </label>
                <input id="fb-section-display" type="text" className="sk-input" value={section.def.display ?? ''} onChange={(e) => set('display', e.target.value)} autoComplete="off" />
            </div>
            <div>
                <label htmlFor="fb-section-instructions" className="mb-1.5 block text-sm font-medium text-ink">
                    Instructions
                </label>
                <textarea id="fb-section-instructions" rows={2} className="sk-input" value={section.def.instructions ?? ''} onChange={(e) => set('instructions', e.target.value)} />
            </div>
            <div className="border-t border-line pt-4">
                <ConditionsEditor
                    value={section.def.if}
                    onChange={(next) =>
                        onChange((d) => {
                            const out = { ...d };
                            if (next) out.if = next;
                            else delete out.if;

                            return out;
                        })
                    }
                    candidates={candidates}
                    operators={operators}
                    idPrefix="fb-section-if"
                    noun="section"
                    error={errors.cond}
                />
            </div>
        </div>
    );
}
