import { useEffect, useId, useRef, useState } from 'react';
import { moveItem, newKey, suggestHandle, uniqueHandle, withSetting } from '../../lib/formBuilder';
import { settings, type BlockType, type StructureField } from '../../lib/structure';
import { ConfigFields } from '../forms/ConfigFields';
import { Icon } from '../Icon';

type ChangeList = { move: (to: number) => void; remove: () => void; index: number; count: number; name: string };

export function OrderControls({ move, remove, index, count, name }: ChangeList) {
    return (
        <div role="group" aria-label={'Order or remove ' + name} className="flex shrink-0 items-center">
            <button type="button" className="sk-btn sk-btn-ghost px-2" disabled={index === 0} onClick={() => move(index - 1)} aria-label="Move up">
                <Icon name="chevronDown" className="size-4 rotate-180" />
            </button>
            <button type="button" className="sk-btn sk-btn-ghost px-2" disabled={index === count - 1} onClick={() => move(index + 1)} aria-label="Move down">
                <Icon name="chevronDown" />
            </button>
            <button type="button" className="sk-btn sk-btn-ghost px-2 hover:text-danger" onClick={remove} aria-label={'Remove ' + name}>
                <Icon name="trash" />
            </button>
        </div>
    );
}

type ListProps = {
    types: string[];
    depth?: number;
    reserved?: string[];
    announce: (message: string) => void;
} & (
    | { blocks?: false; items: StructureField[]; onChange: (items: StructureField[]) => void }
    | { blocks: true; items: BlockType[]; onChange: (items: BlockType[]) => void }
);

/** A group and a grid each contain fields. A replicator contains named
 * blocks, and each block contains fields. Reordering stays within a list. */
export function FieldList(props: ListProps) {
    const { types, depth = 0, reserved = [], announce, items } = props;
    const noun = props.blocks ? 'block' : 'field';
    // Keys follow rows through edits and moves. They never enter the payload.
    const [keys, setKeys] = useState(() => items.map(() => newKey('structure-')));
    const [open, setOpen] = useState<string>();
    const [automatic, setAutomatic] = useState(new Set<string>());
    const addButton = useRef<HTMLButtonElement>(null);
    const pending = useRef<string | null>(null);
    useEffect(() => {
        const target = pending.current;
        if (target) {
            document.getElementById(target)?.focus();
            pending.current = null;
        }
    }, [keys]);
    const saveRows = (next: (StructureField | BlockType)[]) => {
        if (props.blocks) props.onChange(next as BlockType[]);
        else props.onChange(next as StructureField[]);
    };
    const taken = (except: number) => [...reserved, ...items.filter((_, i) => i !== except).map((f) => f.handle)];
    const add = () => {
        const key = newKey('structure-');
        const handle = uniqueHandle(noun, taken(-1));
        if (props.blocks) props.onChange([...props.items, { handle, fields: [] }]);
        else props.onChange([...props.items, { handle, type: 'text' }]);
        pending.current = key + '-label';
        setKeys([...keys, key]);
        setOpen(key);
        setAutomatic(new Set(automatic).add(key));
        announce(props.blocks ? 'Added a block.' : 'Added a field.');
    };
    return (
        <div className="min-w-0 space-y-3">
            {items.length === 0 && <p className="rounded-lg border border-dashed border-line-strong p-4 text-sm text-muted">No {noun}s here yet.</p>}
            <ol className="space-y-2">
                {items.map((item, index) => {
                    const key = keys[index];
                    const name = item.display || item.handle || 'Untitled ' + noun;
                    const expanded = key === open;
                    const update = (next: StructureField | BlockType) => saveRows(items.map((v, i) => index === i ? next : v));
                    const move = (to: number) => {
                        setKeys(moveItem(keys, index, to));
                        saveRows(moveItem<StructureField | BlockType>(items, index, to));
                        announce('Moved “' + name + '” to position ' + (to + 1) + ' of ' + items.length + '.');
                        pending.current = key;
                    };
                    const remove = () => {
                        if (!window.confirm('Remove “' + name + '” and its settings? You can cancel the edit before saving.')) return;
                        setKeys(keys.filter((_, i) => i !== index));
                        saveRows(items.filter((_, i) => i !== index));
                        announce('Removed “' + name + '”.');
                        (document.getElementById(keys[index + 1] ?? keys[index - 1]) ?? addButton.current)?.focus();
                    };
                    return (
                        <li className={'min-w-0 rounded-lg border bg-surface ' + (expanded ? 'border-accent' : 'border-line')} key={key}>
                            <div className="flex items-center gap-1 p-1">
                                <button type="button" id={key} aria-expanded={expanded} aria-controls={key + '-settings'}
                                    className="flex min-w-0 flex-1 items-center gap-2 rounded-md p-2 text-left text-sm hover:bg-sunken"
                                    onClick={() => setOpen(expanded ? undefined : key)}>
                                    <Icon name="chevronRight" className={'size-4 shrink-0 text-muted ' + (expanded ? 'rotate-90' : '')} />
                                    <span className="min-w-0 flex-1">
                                        <span className="block truncate font-medium">{name}{'required' in item && item.required && ' *'}</span>
                                        <span className="block truncate font-mono text-xs text-muted">{item.handle}</span>
                                    </span>
                                    {'type' in item && <span className="hidden rounded bg-sunken px-2 py-1 text-xs text-muted sm:block">{item.type}</span>}
                                </button>
                                <OrderControls {...{ name, index, count: items.length, move, remove }} />
                            </div>
                            <div id={key + '-settings'} hidden={!expanded} className="space-y-4 border-t border-line px-1.5 py-4 sm:px-4">
                                <div className="grid gap-3 sm:grid-cols-2">
                                    <label className="text-sm font-medium">
                                        {props.blocks ? 'Block label' : 'Field label'}
                                        <input id={key + '-label'} className="sk-input mt-1" value={item.display ?? ''} onChange={(event) => {
                                            const display = event.target.value;
                                            const handle = automatic.has(key) ? uniqueHandle(suggestHandle(display), taken(index)) : item.handle;
                                            update({ ...item, display, handle });
                                        }} />
                                    </label>
                                    <label className="text-sm font-medium">
                                        {props.blocks ? 'Block handle' : 'Field handle'}
                                        <input className="sk-input mt-1 font-mono" value={item.handle} maxLength={64} autoComplete="off" spellCheck={false}
                                            onChange={(event) => {
                                                const manual = new Set(automatic);
                                                manual.delete(key);
                                                setAutomatic(manual);
                                                update({ ...item, handle: event.target.value });
                                            }} />
                                    </label>
                                </div>
                                <label className="block text-sm font-medium">
                                    Instructions
                                    <textarea rows={2} className="sk-input mt-1" value={item.instructions ?? ''}
                                        onChange={(event) => update({ ...item, instructions: event.target.value })} />
                                </label>
                                {'type' in item && <FieldSettings field={item} types={types} depth={depth} update={update} announce={announce} />}
                                {(!('type' in item) || item.type === 'group' || item.type === 'grid' || !!item.fields?.length) && (
                                    <section className="space-y-3">
                                        <h4 className="text-sm font-semibold">Child fields</h4>
                                        <FieldList key={'type' in item ? item.type : 'block'} types={types} depth={depth + (props.blocks ? 0 : 1)} items={item.fields ?? []}
                                            onChange={(fields) => update({ ...item, fields })} announce={announce} />
                                    </section>
                                )}
                                {'type' in item && (item.type === 'replicator' || !!item.sets?.length) && (
                                    <section className="space-y-3">
                                        <h4 className="text-sm font-semibold">Block types</h4>
                                        <FieldList blocks types={types} depth={depth + 1} items={item.sets ?? []}
                                            onChange={(sets) => update({ ...item, sets })} announce={announce} />
                                    </section>
                                )}
                            </div>
                        </li>
                    );
                })}
            </ol>
            <button ref={addButton} type="button" className="sk-btn sk-btn-secondary" onClick={add}>
                <Icon name="plus" /> Add {noun}
            </button>
        </div>
    );
}

function FieldSettings({ field, types, depth, update, announce }: {
    field: StructureField;
    types: string[];
    depth: number;
    update: (field: StructureField) => void;
    announce: (message: string) => void;
}) {
    const prefix = useId();
    const changeType = (type: string) => {
        if ((field.fields?.length || field.sets?.length || Object.keys(field.config ?? {}).length) &&
            !window.confirm('Changing type removes the current type settings and any child fields. Continue?')) return;
        const { config, fields, sets, ...base } = field;
        update({ ...base, type });
    };
    return (
        <>
            <div className="flex flex-wrap items-end gap-4">
                <label className="min-w-0 flex-1 text-sm font-medium">
                    Field type
                    <select className="sk-input mt-1" value={field.type} onChange={(event) => changeType(event.target.value)}>
                        {!types.includes(field.type) && <option value={field.type}>{field.type}</option>}
                        {types.map((t) => (
                            <option key={t} value={t} disabled={depth >= 4 && ['group', 'grid', 'replicator'].includes(t)}>{t}</option>
                        ))}
                    </select>
                </label>
                <label className="flex items-center gap-2 py-2 text-sm">
                    <input type="checkbox" className="size-4 accent-accent" checked={field.required ?? false} onChange={(event) => update({ ...field, required: event.target.checked })} />
                    Required
                </label>
            </div>
            {settings(field.type).length > 0 && (
                <ConfigFields key={field.type} idPrefix={prefix} fields={settings(field.type)} values={field.config ?? {}}
                    onChange={(key, value) => update({ ...field, config: withSetting(field.config, key, value) })} announce={announce} />
            )}
        </>
    );
}
