import type { Field } from '../types';
import type { FieldComponent, FieldTypeDefinition } from './types';

// Field components are looked up by the blueprint field's type, so an
// add-on can register its own types without changing the edit page.
const registry = new Map<string, FieldTypeDefinition>();

/** Registers (or replaces) the component that edits fields of type. */
export function registerFieldType(type: string, definition: FieldTypeDefinition | FieldComponent): void {
    registry.set(type, typeof definition === 'function' ? { component: definition } : definition);
}

/** The definition for type, or undefined when nothing handles it. */
export function fieldType(type: string): FieldTypeDefinition | undefined {
    return registry.get(type);
}

/** The value a new entry starts with for field. */
export function emptyValue(field: Field): unknown {
    if ('default' in field.config && field.config.default !== undefined) {
        return field.config.default;
    }

    return registry.get(field.type)?.empty?.(field) ?? '';
}

/**
 * The value a field has when it has none: what a missing key in a row or
 * group means. Unlike emptyValue it ignores config.default, which only a
 * new row or entry takes.
 */
export function blankValue(field: Field): unknown {
    return registry.get(field.type)?.empty?.(field) ?? '';
}
