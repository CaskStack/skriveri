import type { FieldProps } from './types';
import { asString, configNumber, configString } from './util';

export function TextareaField({ field, id, value, onChange, error, describedBy }: FieldProps) {
    return (
        <textarea
            id={id}
            className="sk-input min-h-24 resize-y leading-relaxed"
            rows={configNumber(field.config, 'rows') ?? 4}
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
