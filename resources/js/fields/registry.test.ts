import { describe, expect, it } from 'vitest';
import { field } from '../test/fixtures';
import { blankValue, emptyValue, fieldDefinition, fieldType, registerFieldType } from './index';
import { GridField } from './GridField';
import { GroupField } from './GroupField';
import { ReplicatorField } from './ReplicatorField';
import { UnsupportedField } from './UnsupportedField';

// The field types the control panel contract lists (docs/control-panel-contract.md, "Shapes").
const contractTypes = ['text', 'textarea', 'markdown', 'email', 'toggle', 'select', 'date', 'integer', 'slug', 'entries', 'assets', 'terms', 'form', 'group', 'grid', 'replicator'];

describe('field registry', () => {
    it.each(contractTypes)('resolves %s to a component', (type) => {
        const definition = fieldDefinition(field('f', type));
        expect(definition?.component).toBeTypeOf('function');
        expect(fieldType(type)).toBe(definition);
    });

    it('gives the three compound types the fieldset labelling and their own component', () => {
        expect(fieldType('group')?.component).toBe(GroupField);
        expect(fieldType('grid')?.component).toBe(GridField);
        expect(fieldType('replicator')?.component).toBe(ReplicatorField);
        for (const type of ['group', 'grid', 'replicator']) expect(fieldType(type)?.labelling).toBe('fieldset');
    });

    it('falls back to the component of the shape for an unknown type that has one', () => {
        expect(fieldDefinition(field('links', 'links', { shape: 'grid' }))?.component).toBe(GridField);
        expect(fieldDefinition(field('seo', 'seo-card', { shape: 'group' }))?.component).toBe(GroupField);
        expect(fieldDefinition(field('s', 'sections', { shape: 'replicator' }))?.component).toBe(ReplicatorField);
        expect(blankValue(field('links', 'links', { shape: 'grid' }))).toEqual([]);
    });

    it('prefers the definition registered for the type over its shape, and has none for an unknown plain type', () => {
        const mine = () => null;
        registerFieldType('tmp-custom-grid', mine);
        expect(fieldDefinition(field('x', 'tmp-custom-grid', { shape: 'grid' }))?.component).toBe(mine);
        expect(fieldDefinition(field('x', 'no-such-type'))).toBeUndefined();
        expect(fieldDefinition(field('x', 'no-such-type', { shape: undefined }))).toBeUndefined();
    });

    it('starts each compound type with the right empty value, and a config default over it', () => {
        expect(blankValue(field('a', 'group'))).toEqual({});
        expect(blankValue(field('a', 'grid'))).toEqual([]);
        expect(blankValue(field('a', 'replicator'))).toEqual([]);
        expect(blankValue(field('a', 'toggle'))).toBe(false);
        expect(blankValue(field('a', 'unknown'))).toBe('');
        expect(emptyValue(field('a', 'toggle', { config: { default: true } }))).toBe(true);
        // blankValue is what a missing key means, so a default does not apply.
        expect(blankValue(field('a', 'toggle', { config: { default: true } }))).toBe(false);
    });

    it('has a component for a type nothing handles, which names the type', () => {
        expect(UnsupportedField).toBeTypeOf('function');
    });
});
