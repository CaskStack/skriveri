import { SlugInput } from './SlugInput';
import type { FieldProps } from './types';
import { asString, configString } from './util';

// Generates from the field named by config.from (title by default) until
// the user edits the slug by hand.
export function SlugField({ field, id, value, onChange, values, error, describedBy }: FieldProps) {
    const from = configString(field.config, 'from') ?? 'title';

    return (
        <SlugInput
            id={id}
            value={asString(value)}
            onChange={onChange}
            source={asString(values[from])}
            sourceLabel={from}
            required={field.required}
            error={error}
            describedBy={describedBy}
        />
    );
}
