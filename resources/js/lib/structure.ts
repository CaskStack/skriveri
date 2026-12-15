import type { Field } from '../types';

// Editable sources have no inferred labels or expanded imports. Keep material
// the editor does not change (including custom field config) on every update.
export type StructureField = {
    handle: string;
    type: string;
    display?: string;
    instructions?: string;
    required?: boolean;
    config?: Record<string, unknown>;
    fields?: StructureField[];
    sets?: BlockType[];
};

export type BlockType = {
    handle: string;
    display?: string;
    instructions?: string;
    fields: StructureField[];
};

export type Definition = {
    kind: 'blueprint' | 'fieldset' | 'collection' | 'global';
    handle: string;
    title: string;
    fields?: StructureField[];
    imports?: string[];
    blueprint?: string;
    route?: string;
    dated?: boolean;
    tree?: boolean;
    revisions?: boolean;
    revisions_keep?: number;
    sites?: string[];
    sort?: { field: string; dir?: string }[];
};

export type Catalog = {
    version: string;
    field_types: string[];
    definitions: Definition[];
};

export const kinds = {
    blueprint: { tab: 'Blueprints', name: 'blueprint', hint: 'Define the fields editors fill in for each kind of content.' },
    fieldset: { tab: 'Fieldsets', name: 'fieldset', hint: 'Group fields once and import them into several blueprints.' },
    collection: { tab: 'Collections', name: 'collection', hint: 'Choose a blueprint, public route and publishing settings for a group of entries.' },
    global: { tab: 'Global sets', name: 'global set', hint: 'Choose the blueprint that holds shared values such as a site name or footer.' },
};

// JavaScript parses JSON numbers as doubles. Refuse to submit a rounded
// value even if the only intentional change is to an unrelated property.
export function unsafeNumber(value: unknown): boolean {
    if (typeof value === 'number') return !Number.isFinite(value) || (Number.isInteger(value) && !Number.isSafeInteger(value));
    return !!value && typeof value === 'object' && Object.values(value).some(unsafeNumber);
}

export function problem(d: Definition, catalog: Catalog, original: Definition | null): string | undefined {
    if (unsafeNumber(original) || unsafeNumber(d)) return 'This definition contains a number too large to edit safely here. Edit the source file instead.';
    if (!/^[a-z0-9][a-z0-9_-]{0,63}$/.test(d.handle)) {
        return 'Start the handle with a lowercase letter or digit. Use up to 64 lowercase letters, digits, hyphens or underscores.';
    }
    if (!original && catalog.definitions.some((v) => v.kind === d.kind && v.handle === d.handle)) {
        return 'That ' + kinds[d.kind].name + ' handle is already taken. Choose another handle.';
    }
    if (d.kind === 'collection' || d.kind === 'global') {
        if (!catalog.definitions.some((b) => b.kind === 'blueprint' && b.handle === (d.blueprint || d.handle))) {
            return 'Choose a blueprint. You can create one in Blueprints first.';
        }
    }
    const used = new Set<string>();
    const imported = (d.imports ?? []).flatMap((h) => catalog.definitions.find((v) => v.kind === 'fieldset' && v.handle === h)?.fields ?? []);
    for (const field of [...imported, ...(d.fields ?? [])]) {
        if (field.handle && used.has(field.handle)) return 'The field “' + field.handle + '” appears more than once. Check local fields and imports.';
        used.add(field.handle);
    }
}

// ConfigFields is shared with the form builder. Register the options of
// built-in content types here, preserving extra application settings.
export function settings(type: string): Field[] {
    const field = (handle: string, display: string, type = 'integer', config: Record<string, unknown> = {}): Field =>
        ({ handle, display, type, config, instructions: '', required: false });
    const maxItems = field('max_items', 'Maximum items', 'integer', { min: 1 });
    switch (type) {
        case 'text':
        case 'textarea':
            return [field('max_length', 'Maximum characters', 'integer', { min: 1 })];
        case 'markdown':
            return [field('max_length', 'Maximum characters', 'integer', { min: 1 }), field('visual', 'Enable visual editor', 'toggle')];
        case 'select':
            return [field('options', 'Options', 'options'), field('multiple', 'Allow multiple choices', 'toggle'), maxItems];
        case 'entries':
            return [field('collection', 'Collection handle', 'text'), maxItems];
        case 'assets':
            return [maxItems];
        case 'terms':
            return [field('taxonomy', 'Taxonomy handle', 'text'), maxItems];
        case 'form':
            return [field('forms', 'Allowed form handles (comma separated)', 'list')];
        case 'integer':
            return [field('min', 'Minimum'), field('max', 'Maximum')];
        case 'date':
            return [field('time', 'Include time', 'toggle')];
        case 'grid':
            return [field('min_rows', 'Minimum rows', 'integer', { min: 0, max: 500 }), field('max_rows', 'Maximum rows', 'integer', { min: 1, max: 500 })];
        case 'replicator':
            return [field('max_sets', 'Maximum blocks', 'integer', { min: 1, max: 500 })];
        default:
            return [];
    }
}
