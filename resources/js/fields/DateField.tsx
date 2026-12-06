import type { FieldProps } from './types';
import { asString } from './util';

// Dates are stored as YYYY-MM-DD; with config.time, as a local date and
// time (YYYY-MM-DDTHH:MM). An RFC 3339 value from elsewhere shows its date
// part.
export function DateField({ field, id, value, onChange, error, describedBy }: FieldProps) {
    const withTime = field.config.time === true;
    const raw = asString(value);
    const shown = withTime ? raw.slice(0, 16) : raw.slice(0, 10);

    return (
        <input
            id={id}
            type={withTime ? 'datetime-local' : 'date'}
            className="sk-input w-auto max-w-full min-w-48"
            value={shown}
            onChange={(event) => onChange(event.target.value === '' ? null : event.target.value)}
            required={field.required}
            aria-invalid={error ? true : undefined}
            aria-describedby={describedBy}
        />
    );
}
