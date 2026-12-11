import type { ComponentType } from 'react';
import type { EntriesFieldOptions, Field, FormFieldOptions, TermsFieldOptions } from '../types';

/** What the edit page passes to every field component. */
export type FieldProps<V = unknown> = {
    field: Field;
    /** The id of the field's main control; its label points at it. */
    id: string;
    value: V;
    onChange: (value: V) => void;
    /** The field's validation message, if the last save failed. */
    error?: string;
    /** Ids of the instructions and error, for aria-describedby. */
    describedBy?: string;
    /** The whole entry's field values, for fields that derive from others. */
    values: Record<string, unknown>;
    /** options.entries from the page: each relationship field's targets and selected entries. */
    entryOptions: Record<string, EntriesFieldOptions>;
    /** options.terms from the page: each terms field's taxonomy and the titles of its terms. */
    termOptions?: Record<string, TermsFieldOptions>;
    /** options.forms from the page: each form field's choices and its selected form. */
    formOptions?: Record<string, FormFieldOptions>;
};

export type FieldComponent = ComponentType<FieldProps<any>>;

export type FieldTypeDefinition = {
    component: FieldComponent;
    /**
     * "control" when the label belongs to one form control with the field's
     * id; "group" when the field is several controls, labelled as a group.
     */
    labelling?: 'control' | 'group' | ((field: Field) => 'control' | 'group');
    /** The value a new entry starts with, when the blueprint gives no default. */
    empty?: (field: Field) => unknown;
};
