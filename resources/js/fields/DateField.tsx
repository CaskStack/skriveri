import { fromLocalInput, timeZoneLabel, toLocalInput } from '../lib/dates';
import type { FieldProps } from './types';
import { asString } from './util';

// Dates are stored as YYYY-MM-DD. With config.time they are stored in UTC
// and edited in local time: the input shows the local date and time, and
// the value sent back carries the local offset, which the server converts
// to UTC. An RFC 3339 value in a date-only field shows its date part.
export function DateField({ field, id, value, onChange, error, describedBy }: FieldProps) {
    const withTime = field.config.time === true;
    const raw = asString(value);
    const zoneId = `${id}-zone`;

    if (!withTime) {
        return (
            <input
                id={id}
                type="date"
                className="sk-input w-auto max-w-full min-w-48"
                value={raw.slice(0, 10)}
                onChange={(event) => onChange(event.target.value === '' ? null : event.target.value)}
                required={field.required}
                aria-invalid={error ? true : undefined}
                aria-describedby={describedBy}
            />
        );
    }

    return (
        <div>
            <input
                id={id}
                type="datetime-local"
                className="sk-input w-auto max-w-full min-w-48"
                value={toLocalInput(raw)}
                onChange={(event) => onChange(fromLocalInput(event.target.value))}
                required={field.required}
                aria-invalid={error ? true : undefined}
                aria-describedby={describedBy ? `${describedBy} ${zoneId}` : zoneId}
            />
            <p id={zoneId} className="mt-1 text-xs text-muted">
                Time zone: {timeZoneLabel()}
            </p>
        </div>
    );
}
