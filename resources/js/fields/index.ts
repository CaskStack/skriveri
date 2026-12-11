// The built-in field types. Importing this module registers them.
import { AssetsField } from './AssetsField';
import { DateField } from './DateField';
import { EmailField } from './EmailField';
import { EntriesField } from './EntriesField';
import { FormField } from './FormField';
import { GridField } from './GridField';
import { GroupField } from './GroupField';
import { IntegerField } from './IntegerField';
import { MarkdownField } from './MarkdownField';
import { registerFieldType } from './registry';
import { ReplicatorField } from './ReplicatorField';
import { SelectField } from './SelectField';
import { SlugField } from './SlugField';
import { TextareaField } from './TextareaField';
import { TermsField } from './TermsField';
import { TextField } from './TextField';
import { ToggleField } from './ToggleField';

registerFieldType('text', { component: TextField, empty: () => '' });
registerFieldType('email', { component: EmailField, empty: () => '' });
registerFieldType('textarea', { component: TextareaField, empty: () => '' });
registerFieldType('markdown', { component: MarkdownField, empty: () => '' });
registerFieldType('toggle', { component: ToggleField, empty: () => false });
registerFieldType('select', {
    component: SelectField,
    labelling: (field) => (field.config.multiple === true ? 'group' : 'control'),
    empty: (field) => (field.config.multiple === true ? [] : ''),
});
registerFieldType('date', { component: DateField, empty: () => null });
registerFieldType('integer', { component: IntegerField, empty: () => null });
registerFieldType('slug', { component: SlugField, empty: () => '' });
registerFieldType('entries', { component: EntriesField, empty: () => [] });
registerFieldType('assets', { component: AssetsField, labelling: 'group', empty: () => [] });
registerFieldType('terms', { component: TermsField, empty: () => [] });
registerFieldType('form', { component: FormField, empty: () => '' });
registerFieldType('group', { component: GroupField, labelling: 'fieldset', empty: () => ({}) });
registerFieldType('grid', { component: GridField, labelling: 'fieldset', empty: () => [] });
registerFieldType('replicator', { component: ReplicatorField, labelling: 'fieldset', empty: () => [] });

export { blankValue, emptyValue, fieldDefinition, fieldType, registerFieldType } from './registry';
export type { FieldComponent, FieldProps, FieldTypeDefinition } from './types';
