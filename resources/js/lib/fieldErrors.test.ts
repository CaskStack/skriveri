import { describe, expect, it } from 'vitest';
import { blocksField, castField, seoField } from '../test/fixtures';
import { field } from '../test/fixtures';
import { hasErrorsUnder } from '../fields/FieldErrors';
import { compareOrder, errorLabel, errorOrder, errorTargetId, summaryKeys, topHandleOf, topLevelError, valuePathOf } from './fieldErrors';

// The errors of the contract's worked example ("Errors of nested fields").
const errors: Record<string, string> = {
    'data.seo.description': 'Must be 20 characters or fewer.',
    'label.data.seo.description': 'SEO › Description',
    'data.cast': 'Use 3 rows or fewer.',
    'data.cast.0.role': 'This field is required.',
    'label.data.cast.0.role': 'Cast › 1st row › Role',
    'data.blocks.1.caption': 'This field is required.',
    'label.data.blocks.1.caption': 'Blocks › 2nd set (Image) › Caption',
    'data.blocks.2.type': 'Choose one of the sets: Text, Image, Quote.',
    'label.data.blocks.2.type': 'Blocks › 3rd set › Type',
    'data.title': 'This field is required.',
    slug: 'Taken.',
};

describe('summaryKeys', () => {
    it('lists every error and never a label.* key', () => {
        const keys = summaryKeys(errors);
        expect(keys.filter((k) => k.startsWith('label.'))).toEqual([]);
        expect(keys).toHaveLength(Object.keys(errors).filter((k) => !k.startsWith('label.')).length);
        expect(keys).toContain('slug');
    });

    it('is the count shown for "needs attention"', () => {
        expect(summaryKeys(errors)).toHaveLength(7);
        expect(summaryKeys({})).toEqual([]);
        expect(summaryKeys({ 'label.data.a.0.b': 'only a label' })).toEqual([]);
    });
});

describe('value paths', () => {
    it('reads the path and top handle of a data.* key only', () => {
        expect(valuePathOf('data.blocks.2.caption')).toBe('blocks.2.caption');
        expect(topHandleOf('data.blocks.2.caption')).toBe('blocks');
        expect(valuePathOf('slug')).toBeNull();
        expect(topHandleOf('slug')).toBeNull();
        expect(valuePathOf('label.data.blocks')).toBeNull();
    });

    it('targets the control with the path id, and the fallback for other keys', () => {
        expect(errorTargetId('data.blocks.2.caption', () => 'x')).toBe('field-blocks.2.caption');
        expect(errorTargetId('slug', (k) => `field-${k}`)).toBe('field-slug');
    });
});

describe('errorLabel', () => {
    const fields = [field('title', 'text', { display: 'Title' }), blocksField()];
    const fallback = (key: string) => `fallback:${key}`;

    it('uses the server trail for a nested key', () => {
        expect(errorLabel('data.blocks.1.caption', errors, fields, fallback)).toBe('Blocks › 2nd block (Image) › Caption');
    });

    it('uses the top-level field display without a trail, and the fallback for an unknown key', () => {
        expect(errorLabel('data.title', errors, fields, fallback)).toBe('Title');
        expect(errorLabel('data.gone', errors, fields, fallback)).toBe('fallback:data.gone');
        expect(errorLabel('slug', errors, fields, fallback)).toBe('fallback:slug');
    });
});

describe('hasErrorsUnder', () => {
    it('matches the path itself and anything under it, but not a sibling that shares a prefix', () => {
        expect(hasErrorsUnder(errors, 'blocks.1')).toBe(true);
        expect(hasErrorsUnder(errors, 'blocks')).toBe(true);
        expect(hasErrorsUnder(errors, 'cast')).toBe(true);
        expect(hasErrorsUnder(errors, 'blocks.1.caption')).toBe(true);
        expect(hasErrorsUnder(errors, 'blocks.0')).toBe(false);
        expect(hasErrorsUnder(errors, 'blocks.10')).toBe(false);
        expect(hasErrorsUnder(errors, 'cast.1')).toBe(false);
        expect(hasErrorsUnder({ 'data.blocksX.1': 'x' }, 'blocks')).toBe(false);
    });

    it('ignores label.* keys', () => {
        expect(hasErrorsUnder({ 'label.data.blocks.1.caption': 'Blocks › 2nd' }, 'blocks.1')).toBe(false);
    });
});

describe('topLevelError', () => {
    it('shows a compound field only its own error, not its children', () => {
        expect(topLevelError(castField(), errors)).toBe('Use 3 rows or fewer.');
        expect(topLevelError(blocksField(), errors)).toBeUndefined();
        expect(topLevelError(seoField(), errors)).toBeUndefined();
    });

    it('lets another field fall back to the first error one level down', () => {
        expect(topLevelError(field('tags', 'terms'), { 'data.tags.0': 'Unknown term.' })).toBe('Unknown term.');
        expect(topLevelError(field('tags', 'terms'), { 'data.tags': 'Own.', 'data.tags.0': 'Nested.' })).toBe('Own.');
        expect(topLevelError(field('tags', 'terms'), { 'data.tagsX': 'Other.' })).toBeUndefined();
    });
});

describe('errorOrder', () => {
    const fields = [field('title', 'text'), seoField(), castField(), blocksField()];
    const data = { blocks: [{ type: 'text' }, { type: 'image' }, { type: 'nope' }] };
    const rank = () => fields.length;
    const sorted = (keys: string[]) => [...keys].sort((a, b) => compareOrder(errorOrder(a, fields, data, rank), errorOrder(b, fields, data, rank)));

    it('sorts by blueprint order, then position, then the set kind\'s own field order', () => {
        const keys = ['data.blocks.1.caption', 'data.blocks.1.photo', 'data.cast.1.name', 'data.cast.0.role', 'data.seo.description', 'data.seo.title', 'data.title', 'data.cast'];
        expect(sorted(keys)).toEqual([
            'data.title',
            'data.seo.title',
            'data.seo.description',
            'data.cast',
            'data.cast.0.role',
            'data.cast.1.name',
            'data.blocks.1.photo',
            'data.blocks.1.caption',
        ]);
    });

    it('sorts positions numerically, not as text', () => {
        expect(sorted(['data.cast.10.name', 'data.cast.2.name'])).toEqual(['data.cast.2.name', 'data.cast.10.name']);
    });

    it('places a key that is not a value after the fields, by its rank', () => {
        expect(errorOrder('slug', fields, data, () => 99)).toEqual([99]);
        expect(compareOrder([1], [1, 0])).toBeLessThan(0);
        expect(compareOrder([2], [1, 5])).toBeGreaterThan(0);
        expect(compareOrder([1, 2], [1, 2])).toBe(0);
    });
});
