import type { FieldProps } from './types';
import { asString, asStrings, configNumber, selectOptions } from './util';

export function SelectField({ field, id, value, onChange, error, describedBy }: FieldProps) {
    const options = selectOptions(field.config);

    if (field.config.multiple === true) {
        const selected = asStrings(value);
        const max = configNumber(field.config, 'max_items');
        const full = max !== undefined && selected.length >= max;
        const toggle = (option: string) =>
            onChange(
                selected.includes(option)
                    ? selected.filter((v) => v !== option)
                    : options.map((o) => o.value).filter((v) => v === option || selected.includes(v)),
            );

        return (
            <div id={id} className="grid gap-x-4 gap-y-2 sm:grid-cols-2" aria-describedby={describedBy}>
                {options.map((option) => (
                    <label key={option.value} className="flex cursor-pointer items-center gap-2.5 text-sm text-ink">
                        <input
                            type="checkbox"
                            className="size-4 rounded border-line-strong accent-(--sk-accent)"
                            checked={selected.includes(option.value)}
                            disabled={full && !selected.includes(option.value)}
                            onChange={() => toggle(option.value)}
                            aria-invalid={error ? true : undefined}
                        />
                        {option.label}
                    </label>
                ))}
                {options.length === 0 && <p className="text-sm text-subtle">This field has no options.</p>}
                {full && options.length > 0 && (
                    <p className="text-xs text-subtle sm:col-span-2">
                        The maximum of {max} {max === 1 ? 'option is' : 'options are'} selected.
                    </p>
                )}
            </div>
        );
    }

    const current = asString(value);
    const known = options.some((o) => o.value === current);

    return (
        <div className="relative">
            <select
                id={id}
                className="sk-input appearance-none pr-9"
                value={current}
                onChange={(event) => onChange(event.target.value)}
                required={field.required}
                aria-invalid={error ? true : undefined}
                aria-describedby={describedBy}
            >
                <option value="">{field.required ? 'Choose…' : '—'}</option>
                {!known && current !== '' && <option value={current}>{current}</option>}
                {options.map((option) => (
                    <option key={option.value} value={option.value}>
                        {option.label}
                    </option>
                ))}
            </select>
            <svg aria-hidden="true" viewBox="0 0 24 24" className="pointer-events-none absolute top-1/2 right-3 size-4 -translate-y-1/2 text-subtle" fill="none" stroke="currentColor" strokeWidth={1.75}>
                <path d="m6 9 6 6 6-6" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
        </div>
    );
}
