import { useCallback, useRef } from 'react';
import { asObject } from '../lib/structured';
import { ChildField } from './ChildField';
import type { FieldProps } from './types';

/**
 * A group: one value for each of its fields, held in an object. A field
 * the group has no value for is left out of the object until it is edited,
 * so opening and saving a group changes nothing. FieldShell draws the
 * group's label as the legend of a fieldset and its own error above the
 * children; this draws the children, each a field in its own right.
 */
export function GroupField({ field, id, path, definitionPath, value, onChange, entryOptions, termOptions, formOptions }: FieldProps) {
    const group = asObject(value);
    // Children write through one stable function, so editing one leaves the
    // memoised others alone.
    const latest = useRef({ group, onChange });
    latest.current = { group, onChange };
    const change = useCallback((handle: string, next: unknown) => latest.current.onChange({ ...latest.current.group, [handle]: next }), []);

    return (
        <div
            id={id}
            tabIndex={-1}
            className="space-y-5 rounded-lg border border-line bg-sunken/40 p-4 focus:outline-none focus-visible:ring-2 focus-visible:ring-accent/40"
        >
            {(field.fields ?? []).length === 0 && <p className="text-sm text-muted">This group has no fields.</p>}
            {(field.fields ?? []).map((child) => (
                <ChildField
                    key={child.handle}
                    field={child}
                    parent={group}
                    onFieldChange={change}
                    path={`${path}.${child.handle}`}
                    definitionPath={`${definitionPath}.${child.handle}`}
                    entryOptions={entryOptions}
                    termOptions={termOptions}
                    formOptions={formOptions}
                />
            ))}
        </div>
    );
}
