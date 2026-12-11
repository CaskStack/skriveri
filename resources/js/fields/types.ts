import type { ComponentType } from 'react';
import type { EntriesFieldOptions, Field, FormFieldOptions, TermsFieldOptions } from '../types';

/** What the edit page passes to every field component. */
export type FieldProps<V = unknown> = {
    field: Field;
    /** The id of the field's main control; its label points at it. Derived from the value path, so it is unique on the page. */
    id: string;
    /**
     * The field's value path: its handle at the top, and inside a compound
     * field the path through the handles with each row's or set's position
     * (`blocks.2.caption`). Errors are keyed `data.<path>`.
     */
    path: string;
    /**
     * The field's definition path, which keys the page's options: the
     * handle at the top; `<group>.<field>`; `<grid>.<field>`;
     * `<replicator>.<set handle>.<field>`; deeper, the same again.
     */
    definitionPath: string;
    value: V;
    onChange: (value: V) => void;
    /** The field's validation message, if the last save failed. */
    error?: string;
    /** Ids of the instructions and error, for aria-describedby. */
    describedBy?: string;
    /**
     * The values of the object the field is in, for fields that derive from
     * others (an auto slug): the whole entry's data for a top-level field,
     * and for a field in a group, a grid row, or a set, that group's, row's,
     * or set's own values. A field never sees values outside its own object.
     */
    values: Record<string, unknown>;
    /** options.entries from the page: each relationship field's targets and selected entries. */
    entryOptions: Record<string, EntriesFieldOptions>;
    /** options.terms from the page: each terms field's taxonomy and the titles of its terms. */
    termOptions?: Record<string, TermsFieldOptions>;
    /** options.forms from the page: each form field's choices and its selected form. */
    formOptions?: Record<string, FormFieldOptions>;
};

export type Labelling = 'control' | 'group' | 'fieldset';

export type FieldComponent = ComponentType<FieldProps<any>>;

export type FieldTypeDefinition = {
    component: FieldComponent;
    /**
     * "control" when the label belongs to one form control with the field's
     * id; "group" when the field is several controls, labelled as a group;
     * "fieldset" for a compound field, which holds other fields: the label
     * is a legend, and the field's own error comes before its children.
     */
    labelling?: Labelling | ((field: Field) => Labelling);
    /** The value a new entry starts with, when the blueprint gives no default. */
    empty?: (field: Field) => unknown;
};
