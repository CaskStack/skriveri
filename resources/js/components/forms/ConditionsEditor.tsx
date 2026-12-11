import { useEffect, useRef, useState } from 'react';
import { FieldError } from '../../fields/FieldShell';
import { newKey, type Candidate, type ConditionRule, type Conditions, type Operator } from '../../lib/formBuilder';
import { Icon } from '../Icon';

type ConditionsEditorProps = {
    value: Conditions | null | undefined;
    /** null removes the condition. */
    onChange: (next: Conditions | null) => void;
    /** The input fields a rule may name: those above what the condition is on. */
    candidates: Candidate[];
    operators: Operator[];
    /** Makes control ids unique when several editors are on a page. */
    idPrefix: string;
    /** What the condition decides, for its wording: "field", "section", or "connection". */
    noun: string;
    /** "Show" for what a visitor sees, "Run" for a connection. */
    verb?: string;
    error?: string;
    disabled?: boolean;
};

/**
 * Edits an `if`: whether all or any of its rules must hold, and each rule's
 * field, operator, and value. A rule may name only the candidates; the
 * operators and what a value looks like come from the server.
 */
export function ConditionsEditor({ value, onChange, candidates, operators, idPrefix, noun, verb = 'Show', error, disabled }: ConditionsEditorProps) {
    const rules = value?.rules ?? [];
    const [keys, setKeys] = useState<string[]>(() => rules.map(() => newKey('r')));
    const live = keys.length === rules.length ? keys : rules.map((_, i) => keys[i] ?? newKey('r'));
    const focusKey = useRef<string | null>(null);
    const errorId = `${idPrefix}-error`;
    const headingId = `${idPrefix}-heading`;

    useEffect(() => {
        if (focusKey.current) {
            document.getElementById(`${idPrefix}-${focusKey.current}`)?.focus();
            focusKey.current = null;
        }
    });

    const emit = (next: ConditionRule[], nextKeys: string[], match = value?.match) => {
        setKeys(nextKeys);
        const out: Conditions = { rules: next };
        if (match) out.match = match;
        onChange(out);
    };

    const start = () => {
        const key = newKey('r');
        setKeys([key]);
        onChange({ rules: [{ field: candidates[0]?.handle ?? '', is: operators[0]?.value ?? 'equals', value: '' }] });
        focusKey.current = `${key}-field`;
    };

    if (!value) {
        return (
            <div>
                <p id={headingId} className="mb-1.5 text-sm font-medium text-ink">
                    Conditions
                </p>
                <p className="mb-2 text-xs text-muted">{verb} this {noun} always.</p>
                <button id={`${idPrefix}-add-condition`} type="button" className="sk-btn sk-btn-secondary" onClick={start} disabled={disabled || candidates.length === 0} aria-describedby={error ? errorId : undefined}>
                    <Icon name="plus" />
                    Add a condition
                </button>
                {candidates.length === 0 && <p className="mt-1.5 text-xs text-subtle">A condition needs an answer to look at, and there is no question above this {noun} yet.</p>}
                {error && <FieldError id={errorId} message={error} />}
            </div>
        );
    }

    const match = value.match ?? 'all';

    return (
        <div role="group" aria-labelledby={headingId}>
            <p id={headingId} className="mb-2 text-sm font-medium text-ink">
                Conditions
            </p>
            <div className="mb-2 flex flex-wrap items-center gap-2 text-sm text-ink">
                <label htmlFor={`${idPrefix}-match`}>{verb} this {noun} when</label>
                <select id={`${idPrefix}-match`} className="sk-input w-auto py-1.5" value={match} onChange={(e) => emit(rules, live, e.target.value === 'any' ? 'any' : 'all')} disabled={disabled}>
                    <option value="all">all</option>
                    <option value="any">any</option>
                </select>
                <span>of these rules {match === 'any' ? 'is' : 'are'} met:</span>
            </div>
            <ul className="space-y-2">
                {rules.map((rule, index) => (
                    <RuleRow
                        key={live[index]}
                        id={`${idPrefix}-${live[index]}`}
                        index={index}
                        rule={rule}
                        candidates={candidates}
                        operators={operators}
                        disabled={disabled}
                        onChange={(next) => emit(rules.map((r, i) => (i === index ? next : r)), live)}
                        onRemove={() => {
                            if (rules.length === 1) {
                                setKeys([]);
                                onChange(null);
                                focusKey.current = 'add-condition';
                                return;
                            }
                            const rest = live.filter((_, i) => i !== index);
                            emit(rules.filter((_, i) => i !== index), rest);
                            focusKey.current = `${rest[Math.min(index, rest.length - 1)]}-field`;
                        }}
                    />
                ))}
            </ul>
            <div className="mt-2 flex flex-wrap gap-2">
                <button
                    type="button"
                    className="sk-btn sk-btn-secondary"
                    disabled={disabled}
                    onClick={() => {
                        const key = newKey('r');
                        emit([...rules, { field: candidates[0]?.handle ?? '', is: operators[0]?.value ?? 'equals', value: '' }], [...live, key]);
                        focusKey.current = `${key}-field`;
                    }}
                >
                    <Icon name="plus" />
                    Add a rule
                </button>
                <button
                    id={`${idPrefix}-remove`}
                    type="button"
                    className="sk-btn sk-btn-ghost hover:text-danger"
                    disabled={disabled}
                    onClick={() => {
                        setKeys([]);
                        onChange(null);
                        focusKey.current = 'add-condition';
                    }}
                >
                    Remove the condition
                </button>
            </div>
            {error && <FieldError id={errorId} message={error} />}
        </div>
    );
}

type RuleRowProps = {
    id: string;
    index: number;
    rule: ConditionRule;
    candidates: Candidate[];
    operators: Operator[];
    onChange: (rule: ConditionRule) => void;
    onRemove: () => void;
    disabled?: boolean;
};

function RuleRow({ id, index, rule, candidates, operators, onChange, onRemove, disabled }: RuleRowProps) {
    const candidate = candidates.find((c) => c.handle === rule.field);
    const op = operators.find((o) => o.value === rule.is);

    const setOperator = (value: string) => {
        const next = operators.find((o) => o.value === value);
        const patch: ConditionRule = { field: rule.field, is: value };
        if (next?.takes_value) {
            patch.value = next.takes_list ? (Array.isArray(rule.value) ? rule.value : []) : Array.isArray(rule.value) ? (rule.value[0] ?? '') : (rule.value ?? '');
        }
        onChange(patch);
    };

    return (
        <li className="rounded-md border border-line bg-sunken/50 p-2.5">
            <div className="grid gap-2 sm:grid-cols-2">
                <div>
                    <label htmlFor={`${id}-field`} className="mb-1 block text-xs font-medium text-muted">
                        Rule {index + 1}: question
                    </label>
                    <select id={`${id}-field`} className="sk-input" value={rule.field} onChange={(e) => onChange({ ...rule, field: e.target.value, ...(Array.isArray(rule.value) ? { value: [] } : {}) })} disabled={disabled}>
                        <option value="">Choose a question…</option>
                        {!candidate && rule.field !== '' && <option value={rule.field}>{rule.field} (not above this)</option>}
                        {candidates.map((c) => (
                            <option key={c.handle} value={c.handle}>
                                {c.label} ({c.handle})
                            </option>
                        ))}
                    </select>
                </div>
                <div>
                    <label htmlFor={`${id}-is`} className="mb-1 block text-xs font-medium text-muted">
                        Rule {index + 1}: operator
                    </label>
                    <select id={`${id}-is`} className="sk-input" value={rule.is} onChange={(e) => setOperator(e.target.value)} disabled={disabled}>
                        {!op && <option value={rule.is}>{rule.is}</option>}
                        {operators.map((o) => (
                            <option key={o.value} value={o.value}>
                                {o.label}
                            </option>
                        ))}
                    </select>
                </div>
                {op?.takes_value && (
                    <div className="sm:col-span-2">
                        <ValueInput id={`${id}-value`} index={index} rule={rule} op={op} options={candidate?.options} onChange={(value) => onChange({ ...rule, value })} disabled={disabled} />
                    </div>
                )}
            </div>
            <div className="mt-2 flex justify-end">
                <button type="button" className="sk-btn sk-btn-ghost p-1.5 hover:text-danger" onClick={onRemove} disabled={disabled}>
                    <Icon name="trash" className="size-4" />
                    <span className="sr-only">Remove rule {index + 1}</span>
                </button>
            </div>
        </li>
    );
}

const numericOperators = new Set(['greater_than', 'less_than']);

function ValueInput({ id, index, rule, op, options, onChange, disabled }: { id: string; index: number; rule: ConditionRule; op: Operator; options?: { value: string; label: string }[]; onChange: (value: unknown) => void; disabled?: boolean }) {
    const label = `Rule ${index + 1}: ${op.takes_list ? 'values' : 'value'}`;

    if (op.takes_list && options && options.length > 0) {
        const selected = Array.isArray(rule.value) ? rule.value.map(String) : [];
        return (
            <fieldset disabled={disabled}>
                <legend className="mb-1 text-xs font-medium text-muted">{label}</legend>
                <div className="grid gap-x-4 gap-y-1.5 sm:grid-cols-2">
                    {options.map((option) => (
                        <label key={option.value} className="flex cursor-pointer items-center gap-2.5 text-sm text-ink">
                            <input
                                type="checkbox"
                                className="size-4 rounded border-line-strong accent-(--sk-accent)"
                                checked={selected.includes(option.value)}
                                onChange={() => onChange(options.map((o) => o.value).filter((v) => (v === option.value ? !selected.includes(v) : selected.includes(v))))}
                            />
                            {option.label}
                        </label>
                    ))}
                </div>
            </fieldset>
        );
    }
    if (op.takes_list) {
        return <ListValue id={id} label={label} value={Array.isArray(rule.value) ? rule.value.map(String) : []} onChange={onChange} disabled={disabled} />;
    }
    if (options && options.length > 0 && (op.value === 'equals' || op.value === 'not')) {
        const current = rule.value === undefined || rule.value === null ? '' : String(rule.value);
        return (
            <>
                <label htmlFor={id} className="mb-1 block text-xs font-medium text-muted">
                    {label}
                </label>
                <select id={id} className="sk-input" value={current} onChange={(e) => onChange(e.target.value)} disabled={disabled}>
                    <option value="">Choose…</option>
                    {current !== '' && !options.some((o) => o.value === current) && <option value={current}>{current}</option>}
                    {options.map((o) => (
                        <option key={o.value} value={o.value}>
                            {o.label}
                        </option>
                    ))}
                </select>
            </>
        );
    }
    const numeric = numericOperators.has(op.value);

    return (
        <>
            <label htmlFor={id} className="mb-1 block text-xs font-medium text-muted">
                {label}
            </label>
            <input
                id={id}
                type={numeric ? 'number' : 'text'}
                step={numeric ? 'any' : undefined}
                className="sk-input"
                value={rule.value === undefined || rule.value === null ? '' : String(rule.value)}
                onChange={(e) => {
                    const next = e.target.value;
                    onChange(numeric && next.trim() !== '' && !Number.isNaN(Number(next)) ? Number(next) : next);
                }}
                autoComplete="off"
                disabled={disabled}
            />
        </>
    );
}

/** Values typed with commas between them, for "is one of" on a question without choices. */
function ListValue({ id, label, value, onChange, disabled }: { id: string; label: string; value: string[]; onChange: (value: unknown) => void; disabled?: boolean }) {
    const [raw, setRaw] = useState(value.join(', '));

    return (
        <>
            <label htmlFor={id} className="mb-1 block text-xs font-medium text-muted">
                {label} (separated by commas)
            </label>
            <input
                id={id}
                type="text"
                className="sk-input"
                value={raw}
                autoComplete="off"
                disabled={disabled}
                onChange={(e) => {
                    setRaw(e.target.value);
                    onChange(e.target.value.split(',').map((v) => v.trim()).filter(Boolean));
                }}
            />
        </>
    );
}
