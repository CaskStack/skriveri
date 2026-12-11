import { memo, useCallback, useId, useMemo, useRef, useState } from 'react';
import { Icon } from '../components/Icon';
import { copyToClipboard, droppedNotice, rowFor, useClipboardItem } from '../lib/clipboard';
import { asList, cloneValue, MAX_ITEMS, newRow, pathId, type Obj } from '../lib/structured';
import type { EntriesFieldOptions, Field, FormFieldOptions, TermsFieldOptions } from '../types';
import { ChildField } from './ChildField';
import { hasErrorsUnder, useFieldErrors } from './FieldErrors';
import { ConfirmRemove, DragGrip, DropMark, ErrorBadge, IconButton, Note, useElementWidth } from './structuredParts';
import type { FieldProps } from './types';
import { useStructuredList, type DropEdge, type ListOps } from './useStructuredList';
import { configNumber } from './util';

/** The types a table cell holds comfortably: one short control. */
const simpleTypes = new Set(['text', 'email', 'integer', 'date', 'slug', 'toggle', 'form', 'select']);

const isSimple = (field: Field) => simpleTypes.has(field.type) && !(field.type === 'select' && field.config.multiple === true);

type RowProps = {
    fields: Field[];
    item: Obj;
    itemKey: string;
    index: number;
    count: number;
    /** The grid's label, which names a row for screen readers: "Cast row 3". */
    label: string;
    path: string;
    definitionPath: string;
    ops: ListOps;
    edge: DropEdge;
    dragging: boolean;
    entryOptions: Record<string, EntriesFieldOptions>;
    termOptions?: Record<string, TermsFieldOptions>;
    formOptions?: Record<string, FormFieldOptions>;
    full: boolean;
    onCopy: (key: string) => void;
};

/** Writes one child's value into a row, by a function that stays the same while the row is the same. */
function useRowWriter(item: Obj, ops: ListOps, itemKey: string) {
    const latest = useRef(item);
    latest.current = item;

    return useCallback((handle: string, value: unknown) => ops.change(itemKey, { ...latest.current, [handle]: value }), [ops, itemKey]);
}

/**
 * A grid: rows of the same fields. With a few simple fields on a wide
 * enough container the rows are a table, whose column headers are the
 * fields' labels; otherwise each row is a card with its fields stacked.
 * Rows are added, duplicated, removed, and reordered by buttons and by
 * dragging; their client keys never leave the browser.
 */
export function GridField({ field, id, path, definitionPath, value, onChange, entryOptions, termOptions, formOptions }: FieldProps) {
    const fields = field.fields ?? [];
    const label = field.display || field.handle;
    const items = useMemo(() => asList(value), [value]);
    const min = configNumber(field.config, 'min_rows');
    const max = Math.min(configNumber(field.config, 'max_rows') ?? MAX_ITEMS, MAX_ITEMS);
    const list = useStructuredList({ items, onChange, max, path, name: (_, i) => `${label} row ${i + 1}` });
    const wrapper = useRef<HTMLDivElement>(null);
    const width = useElementWidth(wrapper);
    const noteId = useId();
    const full = items.length >= max;
    const table = fields.length > 0 && fields.length <= 4 && fields.every(isSimple) && width >= fields.length * 110 + 230;

    const [notice, setNotice] = useState('');
    const clip = useClipboardItem();
    const pasting = useMemo(() => rowFor(clip, fields), [clip, fields]);
    const paste = () => {
        if (!pasting || items.length >= max) return;
        const said = `Pasted a row. ${droppedNotice(pasting.dropped, 'row')}`.trim();
        setNotice(said);
        list.ops.add(cloneValue(pasting.value));
        list.announce(said);
    };
    const itemsRef = useRef(items);
    itemsRef.current = items;
    const keysRef = useRef(list.keys);
    keysRef.current = list.keys;
    const copy = useCallback(
        (key: string) => {
            const at = keysRef.current.indexOf(key);
            const row = itemsRef.current[at];
            if (row === undefined) return;
            copyToClipboard({ kind: 'row', handles: fields.map((f) => f.handle), value: cloneValue(row) });
            const said = `Copied ${label} row ${at + 1}. Paste it with the Paste row button of a grid with the same fields.`;
            setNotice(said);
            list.announce(said);
        },
        [fields, label, list.announce],
    );

    const rowProps = (index: number): RowProps => ({
        onCopy: copy,
        fields,
        item: items[index],
        itemKey: list.keys[index],
        index,
        count: items.length,
        label,
        path,
        definitionPath,
        ops: list.ops,
        edge: list.edgeOf(list.keys[index]),
        dragging: list.dragKey === list.keys[index],
        entryOptions,
        termOptions,
        formOptions,
        full,
    });

    return (
        <div id={id} tabIndex={-1} ref={wrapper} className="space-y-3 focus:outline-none focus-visible:ring-2 focus-visible:ring-accent/40">
            {list.live}
            <div ref={list.container} className="space-y-3">
                {items.length === 0 ? (
                    <p className="rounded-lg border border-dashed border-line-strong px-3 py-4 text-center text-sm text-subtle">No rows yet.</p>
                ) : table ? (
                    <div className="overflow-x-auto rounded-lg border border-line">
                        <table className="w-full border-collapse text-sm">
                            <caption className="sr-only">{label}</caption>
                            <thead className="bg-sunken text-left text-xs font-medium text-muted">
                                <tr>
                                    <th scope="col" className="w-16 px-2 py-2">
                                        <span className="sr-only">Row</span>
                                    </th>
                                    {fields.map((child) => (
                                        <th key={child.handle} scope="col" className="px-2 py-2 align-bottom">
                                            {child.display || child.handle}
                                            {child.required && (
                                                <>
                                                    <span aria-hidden="true" className="ml-0.5 text-danger">
                                                        *
                                                    </span>
                                                    <span className="sr-only"> (required)</span>
                                                </>
                                            )}
                                            {child.instructions && <span className="mt-0.5 block text-xs font-normal text-subtle">{child.instructions}</span>}
                                        </th>
                                    ))}
                                    <th scope="col" className="w-44 px-2 py-2">
                                        <span className="sr-only">Row actions</span>
                                    </th>
                                </tr>
                            </thead>
                            <tbody>
                                {items.map((_, i) => (
                                    <GridTableRow key={list.keys[i]} {...rowProps(i)} />
                                ))}
                            </tbody>
                        </table>
                    </div>
                ) : (
                    <ul className="space-y-3">
                        {items.map((_, i) => (
                            <GridCardRow key={list.keys[i]} {...rowProps(i)} />
                        ))}
                    </ul>
                )}
                <div className="flex flex-wrap items-center gap-3">
                    <button
                        type="button"
                        data-add-button=""
                        className="sk-btn sk-btn-secondary"
                        disabled={full}
                        aria-describedby={noteId}
                        onClick={() => {
                            setNotice('');
                            list.ops.add(newRow(fields));
                        }}
                    >
                        Add row
                    </button>
                    {pasting && (
                        <button type="button" data-action="paste" className="sk-btn sk-btn-secondary" disabled={full} aria-describedby={noteId} onClick={paste}>
                            <Icon name="clipboard" />
                            Paste row
                        </button>
                    )}
                    <Note id={noteId}>
                        {full
                            ? `The maximum of ${max} ${max === 1 ? 'row is' : 'rows are'} reached. Remove one to add another${pasting ? ', or to paste the copied row' : ''}.`
                            : min !== undefined && min > 1
                              ? `Needs at least ${min} rows once it has any.`
                              : max < MAX_ITEMS
                                ? `Up to ${max} ${max === 1 ? 'row' : 'rows'}.`
                                : ''}
                    </Note>
                </div>
                {notice !== '' && (
                    <p data-notice="" className="text-xs text-muted">
                        {notice}
                    </p>
                )}
            </div>
            <ConfirmRemove name={list.confirming?.name ?? null} onConfirm={list.confirmRemove} onCancel={list.cancelRemove} />
        </div>
    );
}

const edgeShadow: Record<'before' | 'after', string> = {
    before: 'shadow-[inset_0_2px_0_0_var(--sk-accent)]',
    after: 'shadow-[inset_0_-2px_0_0_var(--sk-accent)]',
};

/** The buttons of a row. */
function RowActions({ itemKey, name, index, count, ops, full, onCopy }: { itemKey: string; name: string; index: number; count: number; ops: ListOps; full: boolean; onCopy: (key: string) => void }) {
    return (
        <div className="flex items-center justify-end gap-0.5">
            <IconButton action="up" label={`Move ${name} up`} icon="arrowUp" disabled={index === 0} onClick={() => ops.move(itemKey, -1)} />
            <IconButton action="down" label={`Move ${name} down`} icon="arrowDown" disabled={index === count - 1} onClick={() => ops.move(itemKey, 1)} />
            <IconButton action="duplicate" label={`Duplicate ${name}`} icon="copy" disabled={full} onClick={() => ops.duplicate(itemKey)} />
            <IconButton action="copy" label={`Copy ${name} to the clipboard`} icon="clipboard" onClick={() => onCopy(itemKey)} />
            <IconButton action="remove" label={`Remove ${name}`} icon="trash" danger onClick={() => ops.remove(itemKey)} />
        </div>
    );
}

/** One row of a grid in table mode: each field in a cell, named by its column header and the row's number. */
const GridTableRow = memo(function GridTableRow({ fields, item, itemKey, index, count, label, path, definitionPath, ops, edge, dragging, entryOptions, termOptions, formOptions, full, onCopy }: RowProps) {
    const errors = useFieldErrors();
    const write = useRowWriter(item, ops, itemKey);
    const rowPath = `${path}.${index}`;
    const failing = hasErrorsUnder(errors, rowPath);
    const name = `${label} row ${index + 1}`;
    const shadow = edge ? edgeShadow[edge] : '';

    return (
        <tr
            id={pathId(rowPath)}
            tabIndex={-1}
            data-item-key={itemKey}
            onDragOver={(event) => ops.dragOver(itemKey, event)}
            onDrop={ops.drop}
            className={`border-t border-line first:border-t-0 ${dragging ? 'opacity-40' : ''} ${failing ? 'bg-danger-soft/40' : ''}`}
        >
            <th scope="row" className={`px-2 py-2 text-left align-top font-normal ${shadow}`}>
                <span className="flex items-center gap-1">
                    <DragGrip label={name} onDragStart={(event) => ops.dragStart(itemKey, event)} onDragEnd={ops.dragEnd} />
                    <span className={`text-xs tabular-nums ${failing ? 'font-semibold text-danger' : 'text-muted'}`}>
                        <span className="sr-only">Row </span>
                        {index + 1}
                    </span>
                </span>
            </th>
            {fields.map((child) => (
                <td key={child.handle} className={`px-2 py-2 align-top ${shadow}`}>
                    <ChildField
                        field={child}
                        parent={item}
                        onFieldChange={write}
                        path={`${rowPath}.${child.handle}`}
                        definitionPath={`${definitionPath}.${child.handle}`}
                        entryOptions={entryOptions}
                        termOptions={termOptions}
                        formOptions={formOptions}
                        labelMode="hidden"
                        labelSuffix={`, row ${index + 1}`}
                    />
                </td>
            ))}
            <td className={`px-2 py-2 align-top ${shadow}`}>
                <RowActions itemKey={itemKey} name={name} index={index} count={count} ops={ops} full={full} onCopy={onCopy} />
            </td>
        </tr>
    );
});

/** One row of a grid in stacked mode: a card with the row's fields one under the other. */
const GridCardRow = memo(function GridCardRow({ fields, item, itemKey, index, count, label, path, definitionPath, ops, edge, dragging, entryOptions, termOptions, formOptions, full, onCopy }: RowProps) {
    const errors = useFieldErrors();
    const write = useRowWriter(item, ops, itemKey);
    const rowPath = `${path}.${index}`;
    const failing = hasErrorsUnder(errors, rowPath);
    const name = `${label} row ${index + 1}`;

    return (
        <li
            id={pathId(rowPath)}
            tabIndex={-1}
            data-item-key={itemKey}
            onDragOver={(event) => ops.dragOver(itemKey, event)}
            onDrop={ops.drop}
            className={`relative rounded-lg border bg-surface ${failing ? 'border-danger/50' : 'border-line'} ${dragging ? 'opacity-40' : ''}`}
        >
            <DropMark edge={edge} />
            <div className="flex items-center gap-1 border-b border-line bg-sunken/60 px-2 py-1 first:rounded-t-lg">
                <DragGrip label={name} onDragStart={(event) => ops.dragStart(itemKey, event)} onDragEnd={ops.dragEnd} />
                <h3 className="min-w-0 flex-1 truncate text-sm font-medium text-ink">Row {index + 1}</h3>
                {failing && <ErrorBadge />}
                <RowActions itemKey={itemKey} name={name} index={index} count={count} ops={ops} full={full} onCopy={onCopy} />
            </div>
            <div data-item-body="" className="space-y-4 p-4">
                {fields.map((child) => (
                    <ChildField
                        key={child.handle}
                        field={child}
                        parent={item}
                        onFieldChange={write}
                        path={`${rowPath}.${child.handle}`}
                        definitionPath={`${definitionPath}.${child.handle}`}
                        entryOptions={entryOptions}
                        termOptions={termOptions}
                        formOptions={formOptions}
                    />
                ))}
            </div>
        </li>
    );
});
