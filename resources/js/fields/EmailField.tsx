import type { FieldProps } from './types';
import { asString, configNumber, configString } from './util';

/** An email address: one line, at most 254 characters. */
export function EmailField({ field, id, value, onChange, error, describedBy }: FieldProps) {
    return (
        <input
            id={id}
            type="email"
            inputMode="email"
            autoComplete="off"
            spellCheck={false}
            className="sk-input"
            value={asString(value)}
            onChange={(event) => onChange(event.target.value)}
            placeholder={configString(field.config, 'placeholder')}
            maxLength={configNumber(field.config, 'max_length') ?? 254}
            required={field.required}
            aria-invalid={error ? true : undefined}
            aria-describedby={describedBy}
        />
    );
}
