import { useEffect, useRef, useState } from 'react';
import '../../fields';
import { fieldType } from '../../fields/registry';
import { FieldError } from '../../fields/FieldShell';
import { asString, asStrings } from '../../fields/util';
import { moveItem, newKey, suggestHandle, type ChoiceOption, type FormFieldInfo } from '../../lib/formBuilder';
import type { Field } from '../../types';
import { Icon } from '../Icon';

type ConfigFieldsProps = {
    /** The settings to edit, as the server describes them. */
    fields: Field[];
    /** Their values by handle. */
    values: Record<string, unknown>;
    onChange: (handle: string, value: unknown) => void;
    /** Makes control ids unique when several lists are on a page. */
    idPrefix: string;
    /** Each setting's validation message, by handle. */
    errors?: Record<string, string | undefined>;
    /** The form's input fields: what an address or a {{token}} may name. */
    formFields?: FormFieldInfo[];
    /** Announces what a list control did, such as a moved option. */
    announce?: (message: string) => void;
    disabled?: boolean;
};

/**
 * Renders a list of settings the server describes in the panel's field
 * shape: the types the field registry knows (text, textarea, toggle,
 * select, integer), the builder's own (options, list, number), and the
 * connectors' (form_addresses, form_template). Any other type is shown as
 * read-only text, its value kept as it is.
 */
export function ConfigFields({ fields, values, onChange, idPrefix, errors = {}, formFields = [], announce, disabled }: ConfigFieldsProps) {
    return (
        <div className="space-y-5">
            {fields.map((field) => (
                <ConfigField
                    key={field.handle}
                    field={field}
                    value={values[field.handle]}
                    values={values}
                    onChange={(value) => onChange(field.handle, value)}
                    id={`${idPrefix}-${field.handle}`}
                    error={errors[field.handle]}
                    formFields={formFields}
                    announce={announce}
                    disabled={disabled}
                />
            ))}
        </div>
    );
}

type ConfigFieldProps = {
    field: Field;
    value: unknown;
    values: Record<string, unknown>;
    onChange: (value: unknown) => void;
    id: string;
    error?: string;
    formFields: FormFieldInfo[];
    announce?: (message: string) => void;
    disabled?: boolean;
};

/** Types that are several controls, labelled as a group. */
const composite = new Set(['options', 'list', 'form_addresses']);

function ConfigField({ field, value, values, onChange, id, error, formFields, announce, disabled }: ConfigFieldProps) {
    const labelId = `${id}-label`;
    const helpId = `${id}-help`;
    const errorId = `${id}-error`;
    const describedBy = [field.instructions ? helpId : '', error ? errorId : ''].filter(Boolean).join(' ') || undefined;
    // A form_url is one line of text; the server checks it is an address.
    const registryName = field.type === 'form_url' ? 'text' : field.type;
    const registered = ['text', 'textarea', 'toggle', 'select', 'integer', 'email'].includes(registryName) ? fieldType(registryName) : undefined;
    const grouped = composite.has(field.type) || (field.type === 'select' && field.config.multiple === true);
    const readOnly = !registered && !['options', 'list', 'number', 'form_addresses', 'form_template'].includes(field.type);
    const LabelTag = grouped || readOnly || field.type === 'toggle' ? 'span' : 'label';

    let control;
    switch (field.type) {
        case 'options':
            control = (
                <OptionsEditor id={id} field={field} value={value} onChange={onChange} describedBy={describedBy} announce={announce} disabled={disabled} />
            );
            break;
        case 'list':
            control = <ListInput id={id} value={asStrings(value)} onChange={onChange} describedBy={describedBy} invalid={!!error} labelledBy={labelId} />;
            break;
        case 'number':
            control = <NumberInput id={id} value={value} onChange={onChange} describedBy={describedBy} invalid={!!error} />;
            break;
        case 'form_addresses':
            control = (
                <AddressesEditor
                    id={id}
                    field={field}
                    value={asStrings(typeof value === 'string' && value !== '' ? [value] : value)}
                    onChange={onChange}
                    formFields={formFields}
                    describedBy={describedBy}
                    announce={announce}
                />
            );
            break;
        case 'form_template':
            control = <TemplateInput id={id} field={field} value={asString(value)} onChange={onChange} formFields={formFields} describedBy={describedBy} invalid={!!error} />;
            break;
        default:
            if (registered) {
                const Component = registered.component;
                control = (
                    <Component field={field} id={id} path={field.handle} definitionPath={field.handle} value={value} onChange={onChange} error={error} describedBy={describedBy} values={values} entryOptions={{}} />
                );
            } else {
                control = (
                    <div className="flex items-start gap-2.5 rounded-md border border-dashed border-line-strong bg-sunken px-3 py-2.5 text-sm text-muted">
                        <Icon name="alert" className="mt-0.5 text-warning" />
                        <div className="min-w-0">
                            <p>
                                This setting’s type, <code className="font-mono text-xs text-ink">{field.type}</code>, can’t be edited here. Its value is kept as it is when you save.
                            </p>
                            {value !== undefined && value !== null && value !== '' && <pre className="mt-1.5 overflow-x-auto font-mono text-xs text-subtle">{JSON.stringify(value)}</pre>}
                        </div>
                    </div>
                );
            }
    }

    return (
        <div role={grouped ? 'group' : undefined} aria-labelledby={grouped ? labelId : undefined} aria-describedby={grouped ? describedBy : undefined} data-setting={field.handle}>
            <LabelTag id={labelId} htmlFor={LabelTag === 'label' ? id : undefined} className="mb-1.5 block text-sm font-medium text-ink">
                {field.display || field.handle}
                {field.required && (
                    <>
                        <span aria-hidden="true" className="ml-0.5 text-danger">
                            *
                        </span>
                        <span className="sr-only"> (required)</span>
                    </>
                )}
            </LabelTag>
            {field.instructions && (
                <p id={helpId} className="-mt-0.5 mb-2 text-xs leading-relaxed text-muted">
                    {field.instructions}
                </p>
            )}
            <fieldset disabled={disabled} className="contents">
                {control}
            </fieldset>
            {error && <FieldError id={errorId} message={error} />}
        </div>
    );
}

// --- number ---

/** A number that may have decimals; empty leaves the setting out. */
function NumberInput({ id, value, onChange, describedBy, invalid }: { id: string; value: unknown; onChange: (v: unknown) => void; describedBy?: string; invalid: boolean }) {
    const [raw, setRaw] = useState(typeof value === 'number' ? String(value) : '');

    return (
        <input
            id={id}
            type="number"
            step="any"
            inputMode="decimal"
            className="sk-input w-40 max-w-full tabular-nums"
            value={raw}
            onChange={(event) => {
                const next = event.target.value;
                setRaw(next);
                onChange(next.trim() === '' || Number.isNaN(Number(next)) ? undefined : Number(next));
            }}
            aria-invalid={invalid ? true : undefined}
            aria-describedby={describedBy}
        />
    );
}

// --- list of words ---

/** A list of words typed with commas or spaces between them, such as file extensions. */
function ListInput({ id, value, onChange, describedBy, invalid, labelledBy }: { id: string; value: string[]; onChange: (v: unknown) => void; describedBy?: string; invalid: boolean; labelledBy: string }) {
    const [raw, setRaw] = useState(value.join(', '));
    // Follow the value when something else changes it, such as a reset.
    const last = useRef(value.join('\u0000'));
    useEffect(() => {
        const joined = value.join('\u0000');
        if (joined !== last.current) {
            last.current = joined;
            setRaw(value.join(', '));
        }
    }, [value]);

    return (
        <div>
            <input
                id={id}
                type="text"
                className="sk-input"
                value={raw}
                autoComplete="off"
                spellCheck={false}
                onChange={(event) => {
                    const next = event.target.value;
                    const words = next.split(/[\s,]+/).filter(Boolean);
                    setRaw(next);
                    last.current = words.join('\u0000');
                    onChange(words);
                }}
                aria-labelledby={labelledBy}
                aria-invalid={invalid ? true : undefined}
                aria-describedby={describedBy}
            />
            <p className="mt-1 text-xs text-subtle">Separate words with commas or spaces.</p>
        </div>
    );
}

// --- options ---

type OptionRow = { value: string; label?: string; image?: string };
type RowMeta = { key: string; manual: boolean };

function optionRows(value: unknown): OptionRow[] {
    if (!Array.isArray(value)) {
        return [];
    }

    return value.flatMap((item): OptionRow[] => {
        if (typeof item === 'string') {
            return [{ value: item }];
        }
        if (item && typeof item === 'object') {
            return [item as OptionRow];
        }

        return [];
    });
}

/**
 * The choices of a select, radio, checkboxes, image choice, or ranking
 * field: rows of a label and a value (and an image when the setting says
 * so). A new row's value follows its label until the value is edited.
 */
function OptionsEditor({ id, field, value, onChange, describedBy, announce, disabled }: { id: string; field: Field; value: unknown; onChange: (v: unknown) => void; describedBy?: string; announce?: (message: string) => void; disabled?: boolean }) {
    const rows = optionRows(value);
    const withImage = field.config.image === true;
    const [meta, setMeta] = useState<RowMeta[]>(() => rows.map((row) => ({ key: newKey('o'), manual: row.value !== '' && row.value !== suggestHandle(row.label ?? '') })));
    const live = meta.length === rows.length ? meta : rows.map((_, i) => meta[i] ?? { key: newKey('o'), manual: true });
    const focusRow = useRef<{ index: number; part: 'label' | 'move-up' | 'move-down' } | null>(null);

    useEffect(() => {
        const target = focusRow.current;
        if (target) {
            focusRow.current = null;
            document.getElementById(`${id}-${live[target.index]?.key}-${target.part}`)?.focus();
        }
    });

    const set = (nextRows: OptionRow[], nextMeta: RowMeta[]) => {
        setMeta(nextMeta);
        onChange(nextRows);
    };
    const update = (index: number, patch: Partial<OptionRow>, manual?: boolean) => {
        const nextRows = rows.map((row, i) => {
            if (i !== index) return row;
            const merged = { ...row, ...patch };
            if (merged.label === '') delete merged.label;
            if (merged.image === '') delete merged.image;

            return merged;
        });
        set(nextRows, live.map((m, i) => (i === index && manual !== undefined ? { ...m, manual } : m)));
    };
    const labelChange = (index: number, label: string) => {
        const patch: Partial<OptionRow> = { label };
        if (!live[index].manual) {
            patch.value = suggestHandle(label);
        }
        update(index, patch);
    };
    const add = () => {
        set([...rows, { value: '' }], [...live, { key: newKey('o'), manual: false }]);
        focusRow.current = { index: rows.length, part: 'label' };
    };
    const remove = (index: number) => {
        set(rows.filter((_, i) => i !== index), live.filter((_, i) => i !== index));
        announce?.(`Removed option ${index + 1}. ${rows.length - 1} remaining.`);
        focusRow.current = rows.length > 1 ? { index: Math.min(index, rows.length - 2), part: 'label' } : null;
        if (rows.length <= 1) document.getElementById(`${id}-add`)?.focus();
    };
    const move = (index: number, to: number) => {
        set(moveItem(rows, index, to), moveItem(live, index, to));
        announce?.(`Moved option ${index + 1} to position ${to + 1} of ${rows.length}.`);
        focusRow.current = { index: to, part: to < index ? 'move-up' : 'move-down' };
        // At either end the button is disabled, so land on the other one.
        if (to === 0 && to < index) focusRow.current = { index: to, part: 'move-down' };
        if (to === rows.length - 1 && to > index) focusRow.current = { index: to, part: 'move-up' };
    };

    const duplicated = (index: number) => rows[index].value !== '' && rows.some((other, i) => i !== index && other.value === rows[index].value);

    return (
        <div id={id} aria-describedby={describedBy}>
            {rows.length === 0 && <p className="mb-2 text-sm text-subtle">No options yet. A choice needs at least one.</p>}
            <ol className="space-y-2">
                {rows.map((row, index) => {
                    const key = live[index].key;
                    const base = `${id}-${key}`;
                    return (
                        <li key={key} className="rounded-md border border-line bg-sunken/50 p-2.5">
                            <div className="grid gap-2 sm:grid-cols-2">
                                <div>
                                    <label htmlFor={`${base}-label`} className="mb-1 block text-xs font-medium text-muted">
                                        Label <span className="sr-only">of option {index + 1}</span>
                                    </label>
                                    <input id={`${base}-label`} type="text" className="sk-input" value={row.label ?? ''} onChange={(e) => labelChange(index, e.target.value)} autoComplete="off" />
                                </div>
                                <div>
                                    <label htmlFor={`${base}-value`} className="mb-1 block text-xs font-medium text-muted">
                                        Value <span className="sr-only">of option {index + 1}</span>
                                    </label>
                                    <input
                                        id={`${base}-value`}
                                        type="text"
                                        className="sk-input font-mono text-xs"
                                        value={row.value}
                                        onChange={(e) => update(index, { value: e.target.value }, e.target.value !== '')}
                                        autoComplete="off"
                                        spellCheck={false}
                                        aria-invalid={duplicated(index) ? true : undefined}
                                    />
                                </div>
                                {withImage && (
                                    <div className="sm:col-span-2">
                                        <label htmlFor={`${base}-image`} className="mb-1 block text-xs font-medium text-muted">
                                            Image <span className="sr-only">of option {index + 1}</span> (path in the assets)
                                        </label>
                                        <input id={`${base}-image`} type="text" className="sk-input font-mono text-xs" value={row.image ?? ''} onChange={(e) => update(index, { image: e.target.value })} autoComplete="off" spellCheck={false} />
                                    </div>
                                )}
                            </div>
                            {duplicated(index) && <p className="mt-1.5 text-xs font-medium text-danger">Another option has this value. Values must differ.</p>}
                            <div className="mt-2 flex items-center gap-1">
                                <button id={`${base}-move-up`} type="button" className="sk-btn sk-btn-ghost p-1.5" onClick={() => move(index, index - 1)} disabled={index === 0 || disabled}>
                                    <Icon name="chevronDown" className="size-4 rotate-180" />
                                    <span className="sr-only">Move option {index + 1} up</span>
                                </button>
                                <button id={`${base}-move-down`} type="button" className="sk-btn sk-btn-ghost p-1.5" onClick={() => move(index, index + 1)} disabled={index === rows.length - 1 || disabled}>
                                    <Icon name="chevronDown" className="size-4" />
                                    <span className="sr-only">Move option {index + 1} down</span>
                                </button>
                                <button type="button" className="sk-btn sk-btn-ghost ml-auto p-1.5 hover:text-danger" onClick={() => remove(index)}>
                                    <Icon name="trash" className="size-4" />
                                    <span className="sr-only">Remove option {index + 1}</span>
                                </button>
                            </div>
                        </li>
                    );
                })}
            </ol>
            <button id={`${id}-add`} type="button" className="sk-btn sk-btn-secondary mt-2" onClick={add}>
                <Icon name="plus" />
                Add option
            </button>
        </div>
    );
}

// --- email addresses ---

/**
 * A list of email addresses: each a fixed address, or field:<handle> naming
 * one of the form's email fields, which a button adds.
 */
function AddressesEditor({ id, field, value, onChange, formFields, describedBy, announce }: { id: string; field: Field; value: string[]; onChange: (v: unknown) => void; formFields: FormFieldInfo[]; describedBy?: string; announce?: (message: string) => void }) {
    const max = typeof field.config.max_items === 'number' ? field.config.max_items : 50;
    const allowed = Array.isArray(field.config.fields) ? asStrings(field.config.fields) : null;
    const emails = formFields.filter((f) => f.email && (allowed === null || allowed.includes(f.handle)));
    const [keys, setKeys] = useState<string[]>(() => value.map(() => newKey('a')));
    const live = keys.length === value.length ? keys : value.map((_, i) => keys[i] ?? newKey('a'));
    const focusIndex = useRef<number | null>(null);

    useEffect(() => {
        if (focusIndex.current !== null) {
            document.getElementById(`${id}-${live[focusIndex.current]}`)?.focus();
            focusIndex.current = null;
        }
    });

    const set = (next: string[], nextKeys: string[]) => {
        setKeys(nextKeys);
        onChange(next);
    };
    const full = value.length >= max;

    return (
        <div aria-describedby={describedBy}>
            {value.length === 0 && <p className="mb-2 text-sm text-subtle">No addresses yet.</p>}
            <ul className="space-y-2">
                {value.map((address, index) => (
                    <li key={live[index]} className="flex items-center gap-2">
                        <label htmlFor={`${id}-${live[index]}`} className="sr-only">
                            {field.display || field.handle}, address {index + 1}
                        </label>
                        <input
                            id={`${id}-${live[index]}`}
                            type="text"
                            className="sk-input"
                            value={address}
                            placeholder="ada@example.com or field:email"
                            autoComplete="off"
                            spellCheck={false}
                            onChange={(e) => set(value.map((a, i) => (i === index ? e.target.value : a)), live)}
                        />
                        <button
                            type="button"
                            className="sk-btn sk-btn-ghost p-1.5 hover:text-danger"
                            onClick={() => {
                                set(value.filter((_, i) => i !== index), live.filter((_, i) => i !== index));
                                announce?.(`Removed address ${index + 1}.`);
                                focusIndex.current = value.length > 1 ? Math.min(index, value.length - 2) : null;
                                if (value.length <= 1) document.getElementById(`${id}-add`)?.focus();
                            }}
                        >
                            <Icon name="trash" className="size-4" />
                            <span className="sr-only">Remove address {index + 1}</span>
                        </button>
                    </li>
                ))}
            </ul>
            <div className="mt-2 flex flex-wrap items-center gap-2">
                <button
                    id={`${id}-add`}
                    type="button"
                    className="sk-btn sk-btn-secondary"
                    disabled={full}
                    onClick={() => {
                        set([...value, ''], [...live, newKey('a')]);
                        focusIndex.current = value.length;
                    }}
                >
                    <Icon name="plus" />
                    Add address
                </button>
                {emails.map((email) => {
                    const token = `field:${email.handle}`;
                    return (
                        <button
                            key={email.handle}
                            type="button"
                            className="sk-btn sk-btn-ghost border border-dashed border-line-strong text-xs"
                            disabled={full || value.includes(token)}
                            onClick={() => {
                                set([...value, token], [...live, newKey('a')]);
                                announce?.(`Added ${token}.`);
                            }}
                        >
                            <Icon name="plus" className="size-3" />
                            Use the “{email.label}” field
                        </button>
                    );
                })}
            </div>
            {full && <p className="mt-1.5 text-xs text-subtle">The most this setting takes is {max}.</p>}
            {emails.length === 0 && <p className="mt-1.5 text-xs text-subtle">The form has no email field to use as field:&lt;handle&gt;.</p>}
        </div>
    );
}

// --- text with {{tokens}} ---

/** Text in which {{handle}} stands for a field's value; each field is a chip that inserts its token. */
function TemplateInput({ id, field, value, onChange, formFields, describedBy, invalid }: { id: string; field: Field; value: string; onChange: (v: unknown) => void; formFields: FormFieldInfo[]; describedBy?: string; invalid: boolean }) {
    const multiline = field.config.markdown === true;
    const max = typeof field.config.max_length === 'number' ? field.config.max_length : 10000;
    const ref = useRef<HTMLInputElement & HTMLTextAreaElement>(null);
    const caret = useRef<number | null>(null);

    useEffect(() => {
        if (caret.current !== null && ref.current) {
            ref.current.focus();
            ref.current.setSelectionRange(caret.current, caret.current);
            caret.current = null;
        }
    });

    const insert = (handle: string) => {
        const token = `{{${handle}}}`;
        const el = ref.current;
        const start = el?.selectionStart ?? value.length;
        const end = el?.selectionEnd ?? value.length;
        caret.current = start + token.length;
        onChange(value.slice(0, start) + token + value.slice(end));
    };

    const shared = {
        id,
        value,
        maxLength: max,
        spellCheck: true,
        'aria-invalid': invalid ? true : undefined,
        'aria-describedby': describedBy,
    } as const;

    return (
        <div>
            {multiline ? (
                <textarea ref={ref} {...shared} rows={6} className="sk-input font-mono text-xs leading-relaxed" onChange={(e) => onChange(e.target.value)} />
            ) : (
                <input ref={ref} {...shared} type="text" className="sk-input" onChange={(e) => onChange(e.target.value)} />
            )}
            {formFields.length > 0 && (
                <div className="mt-2">
                    <p id={`${id}-tokens`} className="mb-1 text-xs text-muted">
                        Insert a field’s value:
                    </p>
                    <ul className="flex flex-wrap gap-1.5" aria-labelledby={`${id}-tokens`}>
                        {formFields.map((f) => (
                            <li key={f.handle}>
                                <button type="button" className="rounded-full border border-line-strong bg-surface px-2.5 py-0.5 text-xs text-ink hover:bg-sunken" onClick={() => insert(f.handle)} title={`{{${f.handle}}}`}>
                                    {f.label}
                                    <span className="sr-only">, inserts {`{{${f.handle}}}`}</span>
                                </button>
                            </li>
                        ))}
                    </ul>
                </div>
            )}
        </div>
    );
}

/** The options of a choice, for code that only needs to read them. */
export function choiceOptions(value: unknown): ChoiceOption[] {
    return optionRows(value).map((row) => ({ value: row.value, label: row.label || row.value }));
}
