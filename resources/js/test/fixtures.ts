import type { Field, FieldSet } from '../types';

/** A blueprint field as the server sends it, with the keys a test does not care about filled in. */
export function field(handle: string, type: string, extra: Partial<Field> = {}): Field {
    return { handle, type, display: handle.charAt(0).toUpperCase() + handle.slice(1), instructions: '', required: false, config: {}, ...extra };
}

export function set(handle: string, fields: Field[], extra: Partial<FieldSet> = {}): FieldSet {
    return { handle, display: handle.charAt(0).toUpperCase() + handle.slice(1), instructions: '', fields, ...extra };
}

/** The contract's `blocks` replicator: text, image and quote sets (docs/control-panel-contract.md, "Structured fields"). */
export function blocksField(config: Record<string, unknown> = {}): Field {
    return field('blocks', 'replicator', {
        shape: 'replicator',
        config,
        sets: [
            set('text', [field('body', 'textarea')], { display: 'Text' }),
            set('image', [field('photo', 'text', { display: 'Photo' }), field('caption', 'text', { display: 'Caption', required: true })], { display: 'Image' }),
            set('quote', [field('quote', 'text', { display: 'Quote' }), field('author', 'text', { display: 'Author' })], { display: 'Quote' }),
        ],
    });
}

/** The contract's `cast` grid: an actor and a role per row. */
export function castField(config: Record<string, unknown> = {}): Field {
    return field('cast', 'grid', {
        shape: 'grid',
        config,
        fields: [field('name', 'text', { display: 'Name' }), field('role', 'text', { display: 'Role' })],
    });
}

/** The contract's `seo` group. */
export function seoField(): Field {
    return field('seo', 'group', {
        shape: 'group',
        fields: [field('title', 'text', { display: 'SEO title' }), field('description', 'text', { display: 'Description', config: { default: 'Hello' } })],
    });
}
