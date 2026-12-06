import type { FieldProps } from './types';
import { asString, configNumber, configString } from './util';

export function TextField({ field, id, value, onChange, error, describedBy }: FieldProps) {
    return (
        <input
            id={id}
            type="text"
            className="sk-input"
            value={asString(value)}
            onChange={(event) => onChange(event.target.value)}
            placeholder={configString(field.config, 'placeholder')}
            maxLength={configNumber(field.config, 'character_limit')}
            required={field.required}
            aria-invalid={error ? true : undefined}
            aria-describedby={describedBy}
        />
    );
}
