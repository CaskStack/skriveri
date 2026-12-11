import { memo } from 'react';
import { pathId } from '../lib/structured';
import type { Field, EntriesFieldOptions, FormFieldOptions, TermsFieldOptions } from '../types';
import { fieldDefinition } from './registry';
import type { Labelling } from './types';
import { UnsupportedField } from './UnsupportedField';

type FieldShellProps = {
    field: Field;
    value: unknown;
    onChange: (value: unknown) => void;
    error?: string;
    /** The values of the object the field is in; see FieldProps.values. */
    values: Record<string, unknown>;
    entryOptions: Record<string, EntriesFieldOptions>;
    termOptions?: Record<string, TermsFieldOptions>;
    formOptions?: Record<string, FormFieldOptions>;
    /** The field's value path; its handle when it is a top-level field. */
    path?: string;
    /** The field's definition path, which keys the options; its handle when it is a top-level field. */
    definitionPath?: string;
    /**
     * "hidden" keeps the label for screen readers only, for a field in a
     * table cell whose column header says what it is. labelSuffix then
     * says which row, such as ", row 3".
     */
    labelMode?: 'visible' | 'hidden';
    labelSuffix?: string;
};

/** The id of a top-level blueprint field's control, used by labels and the error summary. */
export const fieldId = (handle: string) => pathId(handle);

/**
 * Renders one blueprint field: its label, required marker, instructions,
 * the registered component for its type, and its validation error. A field
 * inside a compound field gets its path from the field that holds it, so
 * its id is unique on the page and its options are the ones of its definition.
 */
export const FieldShell = memo(function FieldShell({
    field,
    value,
    onChange,
    error,
    values,
    entryOptions,
    termOptions,
    formOptions,
    path = field.handle,
    definitionPath = field.handle,
    labelMode = 'visible',
    labelSuffix = '',
}: FieldShellProps) {
    const id = pathId(path);
    const labelId = `${id}-label`;
    const helpId = `${id}-help`;
    const errorId = `${id}-error`;
    const definition = fieldDefinition(field);
    const labelling: Labelling =
        typeof definition?.labelling === 'function' ? definition.labelling(field) : (definition?.labelling ?? 'control');
    const fieldset = labelling === 'fieldset';
    const group = labelling === 'group';
    const hidden = labelMode === 'hidden';
    const describedBy = [field.instructions ? helpId : '', error ? errorId : ''].filter(Boolean).join(' ') || undefined;
    const Component = definition?.component;
    const LabelTag = fieldset ? 'legend' : group || !Component ? 'span' : 'label';
    const labelClass = hidden ? 'sr-only' : `mb-1.5 block text-sm font-medium text-ink ${fieldset ? 'p-0' : ''}`;
    const WrapperTag = fieldset ? 'fieldset' : 'div';

    return (
        <WrapperTag
            role={group ? 'group' : undefined}
            aria-labelledby={group ? labelId : undefined}
            aria-describedby={group || fieldset ? describedBy : undefined}
            data-field={field.handle}
            className={fieldset ? 'mx-0 min-w-0 border-0 p-0' : undefined}
        >
            <LabelTag id={labelId} htmlFor={LabelTag === 'label' ? id : undefined} className={labelClass}>
                {field.display || field.handle}
                {field.required && (
                    <>
                        <span aria-hidden="true" className="ml-0.5 text-danger">
                            *
                        </span>
                        <span className="sr-only"> (required)</span>
                    </>
                )}
                {labelSuffix && <span className="sr-only">{labelSuffix}</span>}
            </LabelTag>
            {field.instructions && (
                <p id={helpId} className={hidden ? 'sr-only' : '-mt-0.5 mb-2 text-xs leading-relaxed text-muted'}>
                    {field.instructions}
                </p>
            )}
            {/* A compound field's own error comes before its children's. */}
            {fieldset && error && <FieldError id={errorId} message={error} className="mb-2" />}
            {Component ? (
                <Component
                    field={field}
                    id={id}
                    path={path}
                    definitionPath={definitionPath}
                    value={value}
                    onChange={onChange}
                    error={error}
                    describedBy={describedBy}
                    values={values}
                    entryOptions={entryOptions}
                    termOptions={termOptions}
                    formOptions={formOptions}
                />
            ) : (
                <UnsupportedField field={field} value={value} />
            )}
            {!fieldset && error && <FieldError id={errorId} message={error} />}
        </WrapperTag>
    );
});

export function FieldError({ id, message, className = 'mt-1.5' }: { id: string; message: string; className?: string }) {
    return (
        <p id={id} className={`${className} flex items-start gap-1.5 text-xs font-medium text-danger`}>
            <svg aria-hidden="true" viewBox="0 0 20 20" className="mt-px size-3.5 shrink-0" fill="currentColor">
                <path fillRule="evenodd" d="M10 18a8 8 0 1 0 0-16 8 8 0 0 0 0 16Zm0-12a.9.9 0 0 1 .9.9v3.6a.9.9 0 1 1-1.8 0V6.9A.9.9 0 0 1 10 6Zm0 8.6a1 1 0 1 0 0-2 1 1 0 0 0 0 2Z" />
            </svg>
            {message}
        </p>
    );
}
