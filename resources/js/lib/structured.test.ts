import { describe, expect, it } from 'vitest';
import { field, set } from '../test/fixtures';
import { asList, asObject, blockWording, hasContent, isCompound, isEmptyValue, newRow, newSet, ordinal, pathId, previewOf, setByHandle, shapeOf } from './structured';

describe('pathId', () => {
    it('keeps the value path, so paths that differ never share an id', () => {
        expect(pathId('blocks.2.caption')).toBe('field-blocks.2.caption');
        // Handles may hold "-" and "_" but never ".": "cast-0" the handle and "cast.0" the row differ.
        const paths = ['cast-0', 'cast.0', 'cast_0', 'cast.0.a-b', 'cast.0.a_b', 'cast-0.a', 'cast.0-a'];
        expect(new Set(paths.map(pathId)).size).toBe(paths.length);
    });
});

describe('shapeOf and isCompound', () => {
    it('reads the shape the server sends, which covers an application-defined type', () => {
        const links = field('links', 'links', { shape: 'grid' });
        expect(shapeOf(links)).toBe('grid');
        expect(isCompound(links)).toBe(true);
    });

    it('prefers shape over the name of the type', () => {
        expect(shapeOf(field('x', 'group', { shape: 'replicator' }))).toBe('replicator');
    });

    it('falls back to the three built-in type names when shape is absent', () => {
        expect(shapeOf(field('a', 'group'))).toBe('group');
        expect(shapeOf(field('a', 'grid'))).toBe('grid');
        expect(shapeOf(field('a', 'replicator'))).toBe('replicator');
    });

    it('is undefined for any other field', () => {
        for (const type of ['text', 'entries', 'links', 'constructor', 'toString', '__proto__', 'hasOwnProperty']) {
            expect(shapeOf(field('a', type))).toBeUndefined();
            expect(isCompound(field('a', type))).toBe(false);
        }
    });
});

describe('asObject and asList', () => {
    it('reads a missing or malformed value as empty', () => {
        expect(asObject(undefined)).toEqual({});
        expect(asObject(null)).toEqual({});
        expect(asObject([1])).toEqual({});
        expect(asObject('x')).toEqual({});
        expect(asList(undefined)).toEqual([]);
        expect(asList({ a: 1 })).toEqual([]);
        expect(asList([{ a: 1 }, 'bad', null])).toEqual([{ a: 1 }, {}, {}]);
    });
});

describe('blank builders', () => {
    it('builds a row with only the defaults, and shares nothing with the blueprint', () => {
        const config = { default: { nested: ['a'] } };
        const fields = [field('a', 'text'), field('b', 'text', { config: { default: 'Hi' } }), field('c', 'group', { config })];
        const row = newRow(fields);
        expect(row).toEqual({ b: 'Hi', c: { nested: ['a'] } });
        expect('a' in row).toBe(false);
        (row.c as { nested: string[] }).nested.push('b');
        expect(config.default.nested).toEqual(['a']);
    });

    it('keeps a falsy default such as false or 0', () => {
        const row = newRow([field('t', 'toggle', { config: { default: false } }), field('n', 'integer', { config: { default: 0 } })]);
        expect(row).toEqual({ t: false, n: 0 });
    });

    it('builds a set with type first and no enabled key', () => {
        const image = set('image', [field('photo', 'text'), field('caption', 'text', { config: { default: 'None' } })]);
        const built = newSet(image);
        expect(built).toEqual({ type: 'image', caption: 'None' });
        expect(Object.keys(built)[0]).toBe('type');
        expect('enabled' in built).toBe(false);
        expect(Object.keys(newSet(set('empty', [])))).toEqual(['type']);
    });
});

describe('emptiness', () => {
    it('treats null, "", [], {} and nests of only those as no value', () => {
        for (const value of [null, undefined, '', [], {}, [[]], { a: '' }, { a: [null, { b: '' }] }, [{}, { a: null }]]) {
            expect(isEmptyValue(value)).toBe(true);
        }
    });

    it('does not treat false, 0 or a filled value as empty', () => {
        for (const value of [false, 0, 'x', [0], { a: false }, [{ a: [' '] }]]) {
            expect(isEmptyValue(value)).toBe(false);
        }
    });

    it('hasContent ignores type, enabled, an off toggle and empty values', () => {
        expect(hasContent({})).toBe(false);
        expect(hasContent({ type: 'image' })).toBe(false);
        expect(hasContent({ type: 'image', enabled: false })).toBe(false);
        expect(hasContent({ type: 'image', photo: '', tags: [], nested: { a: '' } })).toBe(false);
        expect(hasContent({ type: 'image', toggle: false })).toBe(false);
    });

    it('hasContent sees anything else, including a deeply nested value, an on toggle and 0', () => {
        expect(hasContent({ type: 'image', caption: 'x' })).toBe(true);
        expect(hasContent({ nested: [{ deep: { v: 'x' } }] })).toBe(true);
        expect(hasContent({ toggle: true })).toBe(true);
        expect(hasContent({ count: 0 })).toBe(true);
    });
});

describe('previewOf', () => {
    const fields = [field('photo', 'assets'), field('caption', 'text'), field('body', 'markdown')];

    it('uses the first text child that has text, without Markdown', () => {
        expect(previewOf(fields, { caption: '', body: '# A **bold** [link](http://x) start' })).toBe('A bold link start');
    });

    it('falls back to a count for a child that is not text', () => {
        expect(previewOf(fields, { photo: ['a', 'b'] })).toBe('2 files');
        expect(previewOf([field('rows', 'grid', { shape: 'grid' })], { rows: [{ a: 1 }] })).toBe('1 row');
    });

    it('is empty for nothing and truncates a long text with an ellipsis', () => {
        expect(previewOf(fields, {})).toBe('');
        const long = previewOf(fields, { caption: 'x'.repeat(200) }, 20);
        expect(long).toHaveLength(20);
        expect(long.endsWith('…')).toBe(true);
    });
});

describe('ordinal and setByHandle', () => {
    it('words English ordinals, including the teens', () => {
        expect([1, 2, 3, 4, 11, 12, 13, 21, 22, 101, 111].map(ordinal)).toEqual(['1st', '2nd', '3rd', '4th', '11th', '12th', '13th', '21st', '22nd', '101st', '111th']);
    });

    it('finds a set by handle, and nothing for an unknown or non-string type', () => {
        const f = field('blocks', 'replicator', { sets: [set('image', [])] });
        expect(setByHandle(f, 'image')?.handle).toBe('image');
        expect(setByHandle(f, 'video')).toBeUndefined();
        expect(setByHandle(f, undefined)).toBeUndefined();
        expect(setByHandle(f, 3)).toBeUndefined();
    });
});

describe('blockWording', () => {
    it('says block for the server\'s set in labels, trails, and counts, and leaves other words alone', () => {
        expect(blockWording('Blocks › 2nd set (Image) › Caption')).toBe('Blocks › 2nd block (Image) › Caption');
        expect(blockWording('3rd set')).toBe('3rd block');
        expect(blockWording('1 set')).toBe('1 block');
        expect(blockWording('4 sets')).toBe('4 blocks');
        expect(blockWording('Settings › 11th set')).toBe('Settings › 11th block');
        expect(blockWording('2 rows')).toBe('2 rows');
    });
});
