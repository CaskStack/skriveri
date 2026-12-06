import type { FieldProps } from './types';
import { configNumber } from './util';

// An empty input stores null; anything else stores the number, and the
// server says when it isn't a whole number in range.
export function IntegerField({ field, id, value, onChange, error, describedBy }: FieldProps) {
    return (
        <input
            id={id}
            type="number"
            inputMode="numeric"
            step={1}
            min={configNumber(field.config, 'min')}
            max={configNumber(field.config, 'max')}
            className="sk-input w-40 max-w-full tabular-nums"
            value={typeof value === 'number' ? value : ''}
            onChange={(event) => {
                const next = event.target.value.trim();
                onChange(next === '' ? null : Number(next));
            }}
            required={field.required}
            aria-invalid={error ? true : undefined}
            aria-describedby={describedBy}
        />
    );
}
