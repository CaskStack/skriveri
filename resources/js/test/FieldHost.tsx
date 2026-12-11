import { useCallback, useState } from 'react';
import '../fields';
import { FieldErrorsProvider } from '../fields/FieldErrors';
import { FieldShell } from '../fields/FieldShell';
import type { Field, KeptSet } from '../types';

/**
 * Renders one top-level field the way an edit page does: through FieldShell,
 * with the page's errors in context and the value held in state. The latest
 * value is reported to onValue, so a test can assert on exactly what would
 * be sent to the server.
 */
export function FieldHost({
    field,
    initial,
    errors = {},
    onValue,
    onClearErrors,
    keptSets,
    scope,
}: {
    field: Field;
    initial: unknown;
    errors?: Record<string, string>;
    onValue?: (value: unknown) => void;
    onClearErrors?: (...keys: string[]) => void;
    keptSets?: KeptSet[];
    /** What the page edits, which keys what the panel remembers. */
    scope?: string | null;
}) {
    const [value, setValue] = useState(initial);
    const change = useCallback(
        (next: unknown) => {
            setValue(next);
            onValue?.(next);
        },
        [onValue],
    );

    return (
        <FieldErrorsProvider errors={errors} clearErrors={onClearErrors ?? (() => {})} keptSets={keptSets} scope={scope}>
            <FieldShell field={field} value={value} onChange={change} error={errors[`data.${field.handle}`]} values={{}} entryOptions={{}} />
        </FieldErrorsProvider>
    );
}
