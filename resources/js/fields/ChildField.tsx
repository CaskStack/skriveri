import { memo, useCallback } from 'react';
import type { EntriesFieldOptions, Field, FormFieldOptions, TermsFieldOptions } from '../types';
import { useFieldErrors } from './FieldErrors';
import { FieldShell } from './FieldShell';
import { blankValue } from './registry';

type ChildFieldProps = {
    field: Field;
    /** The object that holds the field's value: its group, row, or set. It is the field's `values`. */
    parent: Record<string, unknown>;
    /** Writes the field's value into that object. Must be stable, or the memo is lost. */
    onFieldChange: (handle: string, value: unknown) => void;
    /** The field's value path, with the positions of its rows and sets. */
    path: string;
    /** The field's definition path, which keys the options. */
    definitionPath: string;
    entryOptions: Record<string, EntriesFieldOptions>;
    termOptions?: Record<string, TermsFieldOptions>;
    formOptions?: Record<string, FormFieldOptions>;
    labelMode?: 'visible' | 'hidden';
    labelSuffix?: string;
};

/**
 * One field of a group, a grid row, or a set, rendered through the same
 * shell as a top-level field. A missing key is an empty value, not the
 * field's default (which only a new row takes). It re-renders only when its
 * own value or its object changes, so editing one row leaves the others be.
 */
export const ChildField = memo(function ChildField({
    field,
    parent,
    onFieldChange,
    path,
    definitionPath,
    entryOptions,
    termOptions,
    formOptions,
    labelMode,
    labelSuffix,
}: ChildFieldProps) {
    const errors = useFieldErrors();
    const onChange = useCallback((value: unknown) => onFieldChange(field.handle, value), [onFieldChange, field.handle]);
    const stored = parent[field.handle];
    const value = stored === undefined || stored === null ? blankValue(field) : stored;

    return (
        <FieldShell
            field={field}
            value={value}
            onChange={onChange}
            error={errors[`data.${path}`]}
            values={parent}
            entryOptions={entryOptions}
            termOptions={termOptions}
            formOptions={formOptions}
            path={path}
            definitionPath={definitionPath}
            labelMode={labelMode}
            labelSuffix={labelSuffix}
        />
    );
});
