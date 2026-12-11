import type { Field, EntriesFieldOptions, FormFieldOptions, TermsFieldOptions } from '../types';
import { fieldType } from './registry';
import { UnsupportedField } from './UnsupportedField';

type FieldShellProps = {
    field: Field;
    value: unknown;
    onChange: (value: unknown) => void;
    error?: string;
    values: Record<string, unknown>;
    entryOptions: Record<string, EntriesFieldOptions>;
    termOptions?: Record<string, TermsFieldOptions>;
    formOptions?: Record<string, FormFieldOptions>;
};

/** The id of a blueprint field's control, used by labels and the error summary. */
export const fieldId = (handle: string) => `field-${handle}`;

/**
 * Renders one blueprint field: its label, required marker, instructions,
 * the registered component for its type, and its validation error.
 */
export function FieldShell({ field, value, onChange, error, values, entryOptions, termOptions, formOptions }: FieldShellProps) {
    const id = fieldId(field.handle);
    const labelId = `${id}-label`;
    const helpId = `${id}-help`;
    const errorId = `${id}-error`;
    const definition = fieldType(field.type);
    const labelling =
        typeof definition?.labelling === 'function' ? definition.labelling(field) : (definition?.labelling ?? 'control');
    const group = labelling === 'group';
    const describedBy = [field.instructions ? helpId : '', error ? errorId : ''].filter(Boolean).join(' ') || undefined;
    const Component = definition?.component;
    const LabelTag = group || !Component ? 'span' : 'label';

    return (
        <div
            role={group ? 'group' : undefined}
            aria-labelledby={group ? labelId : undefined}
            aria-describedby={group ? describedBy : undefined}
            data-field={field.handle}
        >
            <LabelTag id={labelId} htmlFor={LabelTag === 'label' ? id : undefined} className="mb-1.5 block text-sm font-medium text-ink">
                {field.display || field.handle}
                {field.required && (
                    <>
                        <span aria-hidden="true" className="ml-0.5 text-danger">
                            *
                        </span>
                        <span className="sr-only"> (required)</span>
                    </>
                )}
            </LabelTag>
            {field.instructions && (
                <p id={helpId} className="-mt-0.5 mb-2 text-xs leading-relaxed text-muted">
                    {field.instructions}
                </p>
            )}
            {Component ? (
                <Component
                    field={field}
                    id={id}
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
            {error && <FieldError id={errorId} message={error} />}
        </div>
    );
}

export function FieldError({ id, message }: { id: string; message: string }) {
    return (
        <p id={id} className="mt-1.5 flex items-start gap-1.5 text-xs font-medium text-danger">
            <svg aria-hidden="true" viewBox="0 0 20 20" className="mt-px size-3.5 shrink-0" fill="currentColor">
                <path fillRule="evenodd" d="M10 18a8 8 0 1 0 0-16 8 8 0 0 0 0 16Zm0-12a.9.9 0 0 1 .9.9v3.6a.9.9 0 1 1-1.8 0V6.9A.9.9 0 0 1 10 6Zm0 8.6a1 1 0 1 0 0-2 1 1 0 0 0 0 2Z" />
            </svg>
            {message}
        </p>
    );
}
