import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Icon } from '../components/Icon';
import { asList, MAX_ITEMS, newSet, pathId, previewOf, revealEvent, setByHandle, type Obj } from '../lib/structured';
import type { EntriesFieldOptions, Field, FieldSet, FormFieldOptions, TermsFieldOptions } from '../types';
import { ChildField } from './ChildField';
import { hasErrorsUnder, useFieldErrors } from './FieldErrors';
import { AddSetMenu, ConfirmRemove, DragGrip, DropMark, ErrorBadge, IconButton, Note } from './structuredParts';
import type { FieldProps } from './types';
import { useStructuredList, type DropEdge, type ListOps } from './useStructuredList';
import { configNumber } from './util';

/** With more sets than this a replicator starts with them collapsed. */
const collapseAbove = 12;

type CardProps = {
    field: Field;
    /** The set's kind; undefined when the stored `type` names no set of the field. */
    set: FieldSet | undefined;
    item: Obj;
    itemKey: string;
    index: number;
    count: number;
    collapsed: boolean;
    edge: DropEdge;
    dragging: boolean;
    path: string;
    definitionPath: string;
    ops: ListOps;
    onToggle: (key: string) => void;
    full: boolean;
    entryOptions: Record<string, EntriesFieldOptions>;
    termOptions?: Record<string, TermsFieldOptions>;
    formOptions?: Record<string, FormFieldOptions>;
};

/**
 * A replicator: a list of sets, each of one of the field's kinds of set,
 * with that kind's fields. Each set is a card that collapses to a one-line
 * preview, can be hidden from the site, duplicated, removed, and moved by
 * buttons or by dragging. A set whose `type` names no set of the field (hand
 * edited data) is kept as it is, read-only.
 */
export function ReplicatorField({ field, id, path, definitionPath, value, onChange, entryOptions, termOptions, formOptions }: FieldProps) {
    const sets = useMemo(() => field.sets ?? [], [field.sets]);
    const label = field.display || field.handle;
    const items = useMemo(() => asList(value), [value]);
    const max = Math.min(configNumber(field.config, 'max_sets') ?? MAX_ITEMS, MAX_ITEMS);
    const nameOf = useCallback(
        (item: Obj, index: number) => {
            const set = setByHandle(field, item.type);

            return `${set ? set.display || set.handle : typeof item.type === 'string' && item.type !== '' ? item.type : 'Unknown'} set ${index + 1}`;
        },
        [field],
    );
    const list = useStructuredList({ items, onChange, max, path, name: nameOf });
    const errors = useFieldErrors();
    const root = useRef<HTMLDivElement>(null);
    const noteId = `${id}-note`;
    const full = items.length >= max;

    // Which sets are collapsed, by client key. A long list starts collapsed,
    // a short one open; a new set is always open.
    const [collapsed, setCollapsed] = useState<Set<string>>(() => (items.length > collapseAbove ? new Set(list.keys) : new Set()));
    const keysRef = useRef(list.keys);
    keysRef.current = list.keys;
    const toggle = useCallback(
        (key: string) =>
            setCollapsed((prev) => {
                const next = new Set(prev);
                if (!next.delete(key)) next.add(key);

                return next;
            }),
        [],
    );
    const open = useCallback((index: number) => {
        const key = keysRef.current[index];
        if (key === undefined) return;
        setCollapsed((prev) => {
            if (!prev.has(key)) return prev;
            const next = new Set(prev);
            next.delete(key);

            return next;
        });
    }, []);

    // On a page that can't be edited (a disabled fieldset) a collapsed set
    // couldn't be opened again, so everything starts open.
    useLayoutEffect(() => {
        if (root.current?.closest('fieldset:disabled')) setCollapsed(new Set());
    }, []);

    // A set with a failing value opens, when the errors arrive and when the
    // set is first rendered inside one that has just opened.
    useEffect(() => {
        const prefix = `data.${path}.`;
        const failing = new Set<number>();
        for (const key of Object.keys(errors)) {
            if (!key.startsWith(prefix)) continue;
            const position = Number.parseInt(key.slice(prefix.length).split('.')[0], 10);
            if (!Number.isNaN(position)) failing.add(position);
        }
        failing.forEach(open);
    }, [errors, path, open, items.length]);

    // The error summary asks for a value path to be shown.
    useEffect(() => {
        const prefix = `${path}.`;
        const onReveal = (event: Event) => {
            const target = (event as CustomEvent<string>).detail;
            if (!target.startsWith(prefix)) return;
            const position = Number.parseInt(target.slice(prefix.length).split('.')[0], 10);
            if (!Number.isNaN(position)) open(position);
        };
        document.addEventListener(revealEvent, onReveal);

        return () => document.removeEventListener(revealEvent, onReveal);
    }, [path, open]);

    const collapseAll = () => {
        setCollapsed(new Set(list.keys));
        list.announce('Collapsed all sets.');
    };
    const expandAll = () => {
        setCollapsed(new Set());
        list.announce('Expanded all sets.');
    };

    const add = (set: FieldSet, after?: number) => list.ops.add(newSet(set), after);

    const cardProps = (index: number): CardProps => ({
        field,
        set: setByHandle(field, items[index].type),
        item: items[index],
        itemKey: list.keys[index],
        index,
        count: items.length,
        collapsed: collapsed.has(list.keys[index]),
        edge: list.edgeOf(list.keys[index]),
        dragging: list.dragKey === list.keys[index],
        path,
        definitionPath,
        ops: list.ops,
        onToggle: toggle,
        full,
        entryOptions,
        termOptions,
        formOptions,
    });

    const allCollapsed = items.length > 0 && items.every((_, i) => collapsed.has(list.keys[i]));

    return (
        <div id={id} tabIndex={-1} ref={root} className="space-y-3 focus:outline-none focus-visible:ring-2 focus-visible:ring-accent/40">
            {list.live}
            <div ref={list.container} className="space-y-3">
                {items.length > 1 && (
                    <div className="flex items-center justify-between gap-3 text-xs text-muted">
                        <span>{items.length} sets</span>
                        <button
                            type="button"
                            className="rounded font-medium text-accent hover:text-accent-hover"
                            onClick={allCollapsed ? expandAll : collapseAll}
                        >
                            {allCollapsed ? 'Expand all' : 'Collapse all'}
                        </button>
                    </div>
                )}
                {items.length === 0 ? (
                    <p className="rounded-lg border border-dashed border-line-strong px-3 py-4 text-center text-sm text-subtle">No sets yet.</p>
                ) : (
                    <ol className="space-y-1">
                        {items.map((item, i) => (
                            <li key={list.keys[i]} className="space-y-1">
                                <SetCard {...cardProps(i)} />
                                {i < items.length - 1 && (
                                    <div className="flex h-5 items-center justify-center opacity-40 transition-opacity focus-within:opacity-100 hover:opacity-100">
                                        <AddSetMenu
                                            sets={sets}
                                            variant="between"
                                            disabled={full}
                                            label={`Add a set after ${nameOf(item, i)}`}
                                            onPick={(set) => add(set, i)}
                                        />
                                    </div>
                                )}
                            </li>
                        ))}
                    </ol>
                )}
                <div className="flex flex-wrap items-center gap-3">
                    {sets.length > 0 ? (
                        <AddSetMenu sets={sets} disabled={full} label={`Add a set to ${label}`} describedBy={noteId} onPick={(set) => add(set)} />
                    ) : (
                        <Note>This field has no kinds of set.</Note>
                    )}
                    <Note id={noteId}>
                        {full
                            ? `The maximum of ${max} ${max === 1 ? 'set is' : 'sets are'} reached. Remove one to add another.`
                            : max < MAX_ITEMS
                              ? `Up to ${max} ${max === 1 ? 'set' : 'sets'}.`
                              : ''}
                    </Note>
                </div>
            </div>
            <ConfirmRemove name={list.confirming?.name ?? null} onConfirm={list.confirmRemove} onCancel={list.cancelRemove} />
        </div>
    );
}

/** One set of a replicator. Memoised: editing one set leaves the others alone. */
const SetCard = memo(function SetCard({
    field,
    set,
    item,
    itemKey,
    index,
    count,
    collapsed,
    edge,
    dragging,
    path,
    definitionPath,
    ops,
    onToggle,
    full,
    entryOptions,
    termOptions,
    formOptions,
}: CardProps) {
    const errors = useFieldErrors();
    const setPath = `${path}.${index}`;
    const failing = hasErrorsUnder(errors, setPath);
    const disabled = item.enabled === false;
    const type = typeof item.type === 'string' ? item.type : '';
    const display = set ? set.display || set.handle : type !== '' ? type : 'Unknown';
    const name = `${display} set ${index + 1}`;
    const bodyId = `body-${pathId(setPath)}`;

    const latest = useRef(item);
    latest.current = item;
    const write = useCallback((handle: string, value: unknown) => ops.change(itemKey, { ...latest.current, [handle]: value }), [ops, itemKey]);
    const setEnabled = (enabled: boolean) => {
        const { type: kind, enabled: _enabled, ...rest } = latest.current;
        ops.change(itemKey, enabled ? { type: kind, ...rest } : { type: kind, enabled: false, ...rest });
    };

    // Content renders once a set has been opened, and stays rendered, so
    // reopening it keeps what the fields held (a typed-ahead selection, say).
    const rendered = useRef(!collapsed);
    if (!collapsed) rendered.current = true;

    const preview = collapsed && set ? previewOf(set.fields, item) : '';

    return (
        <section
            id={pathId(setPath)}
            tabIndex={-1}
            data-item-key={itemKey}
            aria-label={name}
            onDragOver={(event) => ops.dragOver(itemKey, event)}
            onDrop={ops.drop}
            className={`relative rounded-lg border bg-surface focus:outline-none focus-visible:ring-2 focus-visible:ring-accent/40 ${
                failing ? 'border-danger/60' : 'border-line'
            } ${dragging ? 'opacity-40' : ''}`}
        >
            <DropMark edge={edge} />
            <div className={`flex flex-wrap items-center gap-1 bg-sunken/60 px-2 py-1 ${collapsed ? 'rounded-lg' : 'rounded-t-lg border-b border-line'}`}>
                <DragGrip label={name} onDragStart={(event) => ops.dragStart(itemKey, event)} onDragEnd={ops.dragEnd} />
                <button
                    type="button"
                    data-action="toggle"
                    aria-expanded={!collapsed}
                    aria-controls={bodyId}
                    onClick={() => onToggle(itemKey)}
                    className={`flex min-w-0 flex-1 items-center gap-2 rounded-md px-1.5 py-1 text-left hover:bg-sunken ${disabled ? 'text-muted' : ''}`}
                >
                    <Icon name="chevronDown" className={`size-4 shrink-0 text-subtle transition-transform ${collapsed ? '-rotate-90' : ''}`} />
                    <span className="shrink-0 text-sm font-medium text-ink">
                        {display}
                        <span className="ml-1.5 text-xs font-normal text-subtle tabular-nums">
                            <span className="sr-only"> set </span>
                            {index + 1}
                        </span>
                    </span>
                    {preview && <span className="min-w-0 truncate text-sm text-muted">{preview}</span>}
                </button>
                {failing && <ErrorBadge />}
                {disabled && <span className="shrink-0 rounded-full bg-sunken px-2 py-0.5 text-xs font-medium text-muted ring-1 ring-line ring-inset">Hidden on the site</span>}
                {set && (
                    <button
                        type="button"
                        role="switch"
                        aria-checked={!disabled}
                        aria-label={`Show ${name} on the site`}
                        title={disabled ? 'Hidden on the site. Click to show it.' : 'Shown on the site. Click to hide it.'}
                        data-action="enabled"
                        onClick={() => setEnabled(disabled)}
                        className={`relative mx-1 inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full transition-colors disabled:cursor-not-allowed disabled:opacity-60 ${disabled ? 'bg-line-strong' : 'bg-accent'}`}
                    >
                        <span aria-hidden="true" className={`inline-block size-4 rounded-full bg-white shadow-sm ring-1 ring-black/5 transition-transform ${disabled ? 'translate-x-0.5' : 'translate-x-4.5'}`} />
                    </button>
                )}
                <IconButton action="up" label={`Move ${name} up`} icon="arrowUp" disabled={index === 0} onClick={() => ops.move(itemKey, -1)} />
                <IconButton action="down" label={`Move ${name} down`} icon="arrowDown" disabled={index === count - 1} onClick={() => ops.move(itemKey, 1)} />
                {set && <IconButton action="duplicate" label={`Duplicate ${name}`} icon="copy" disabled={full} onClick={() => ops.duplicate(itemKey)} />}
                <IconButton action="remove" label={`Remove ${name}`} icon="trash" danger onClick={() => ops.remove(itemKey)} />
            </div>
            <div id={bodyId} hidden={collapsed} data-item-body="" className={`space-y-4 p-4 ${disabled ? 'opacity-70' : ''}`}>
                {rendered.current &&
                    (set ? (
                        <>
                            {disabled && <p className="text-xs font-medium text-muted">This set is hidden on the site. It is kept, and shown again when you turn it back on.</p>}
                            {set.instructions && <p className="-mt-1 text-xs leading-relaxed text-muted">{set.instructions}</p>}
                            {set.fields.length === 0 && <p className="text-sm text-muted">This kind of set has no fields.</p>}
                            {set.fields.map((child) => (
                                <ChildField
                                    key={child.handle}
                                    field={child}
                                    parent={item}
                                    onFieldChange={write}
                                    path={`${setPath}.${child.handle}`}
                                    definitionPath={`${definitionPath}.${set.handle}.${child.handle}`}
                                    entryOptions={entryOptions}
                                    termOptions={termOptions}
                                    formOptions={formOptions}
                                />
                            ))}
                        </>
                    ) : (
                        <UnknownSet field={field} item={item} type={type} error={errors[`data.${setPath}.type`]} errorId={`type-error-${pathId(setPath)}`} onRemove={() => ops.remove(itemKey)} />
                    ))}
            </div>
        </section>
    );
});

/** A stored set whose kind the field no longer has: it can't be edited, and the server refuses to save the entry until it is removed. */
function UnknownSet({ field, item, type, error, errorId, onRemove }: { field: Field; item: Obj; type: string; error?: string; errorId: string; onRemove: () => void }) {
    const kinds = (field.sets ?? []).map((s) => s.display || s.handle);

    return (
        <div className="space-y-2 text-sm">
            <p className="text-muted">
                {type === '' ? 'This set has no type' : <>This set’s type, <code className="font-mono text-xs text-ink">{type}</code>, is no longer in the blueprint</>}
                {kinds.length > 0 && <> (the sets are {kinds.join(', ')})</>}, so it can’t be edited here. <strong className="font-medium text-ink">Remove it before you save</strong>: the entry can’t be saved while it is here.
            </p>
            <button
                type="button"
                data-action="remove-unknown"
                onClick={onRemove}
                className="inline-flex cursor-pointer items-center gap-1.5 rounded-md border border-danger/40 px-2.5 py-1 text-xs font-medium text-danger hover:bg-danger/10"
            >
                <Icon name="trash" className="size-3.5" />
                Remove this set
            </button>
            {error && (
                <p id={errorId} className="flex items-start gap-1.5 text-xs font-medium text-danger">
                    <Icon name="alert" className="mt-px size-3.5" />
                    {error}
                </p>
            )}
            <details>
                <summary className="cursor-pointer text-xs font-medium text-accent">Show what is stored</summary>
                <pre className="mt-1.5 max-h-60 overflow-auto rounded-md bg-sunken p-2 font-mono text-xs text-muted">{JSON.stringify(item, null, 2)}</pre>
            </details>
        </div>
    );
}
