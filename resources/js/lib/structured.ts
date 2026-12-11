// Helpers for the structured fields (group, grid, replicator): values,
// previews, value paths, and finding a failing control. See "Structured
// fields" in docs/control-panel-contract.md.

import { flushSync } from 'react-dom';
import type { Field, FieldSet, FieldShape } from '../types';

export type Obj = Record<string, unknown>;

/** No list holds more than this many rows or sets, whatever the config says. */
export const MAX_ITEMS = 500;

const builtinShapes: Record<string, FieldShape> = { group: 'group', grid: 'grid', replicator: 'replicator' };

/**
 * The shape of a compound field's value, or undefined for any other field.
 * The server says it in `shape`, which covers an application's own compound
 * type; a field without it is a compound one only when its type is one of
 * the three built-in names.
 */
export const shapeOf = (field: Pick<Field, 'type' | 'shape'>): FieldShape | undefined =>
    field.shape ?? (Object.prototype.hasOwnProperty.call(builtinShapes, field.type) ? builtinShapes[field.type] : undefined);

/** Whether a field holds the values of other fields. */
export const isCompound = (field: Pick<Field, 'type' | 'shape'>): boolean => shapeOf(field) !== undefined;

export const isObject = (value: unknown): value is Obj => typeof value === 'object' && value !== null && !Array.isArray(value);

/** A group's, row's, or set's value; a missing or malformed one is empty. */
export const asObject = (value: unknown): Obj => (isObject(value) ? value : {});

/** A grid's or replicator's rows; a missing value is no rows. */
export function asList(value: unknown): Obj[] {
    return Array.isArray(value) ? value.map(asObject) : [];
}

/**
 * The id of the control of the field at a value path: `blocks.2.caption` is
 * `field-blocks.2.caption`. The path is kept as it is, because a handle may
 * hold "-" (and "_") but never ".", so two paths never share an id (joined
 * with "-", `cast-0` and `cast.0` would both be `field-cast-0`).
 */
export const pathId = (path: string): string => `field-${path}`;

/** The default of a field, when the blueprint gives one. */
function defaultOf(field: Field): unknown {
    const value = field.config.default;

    return value === undefined ? undefined : JSON.parse(JSON.stringify(value));
}

/**
 * A new row: `{}`, with each child that has a default taking it. Every
 * other child is left out, so it starts empty.
 */
export function newRow(fields: Field[]): Obj {
    const row: Obj = {};
    for (const field of fields) {
        const value = defaultOf(field);
        if (value !== undefined) row[field.handle] = value;
    }

    return row;
}

/** A new set: `{type}`, enabled (no `enabled` key), with the defaults of its fields. */
export function newSet(set: FieldSet): Obj {
    return { type: set.handle, ...newRow(set.fields) };
}

/** A copy of a value that shares nothing with it. */
export function cloneValue<T>(value: T): T {
    return JSON.parse(JSON.stringify(value)) as T;
}

/** Whether a value is "no value" to the server: null, "", [], {}, or a list or object of only such values. */
export function isEmptyValue(value: unknown): boolean {
    if (value === null || value === undefined || value === '') return true;
    if (Array.isArray(value)) return value.every(isEmptyValue);
    if (isObject(value)) return Object.values(value).every(isEmptyValue);

    return false;
}

/**
 * Whether a row or set holds something worth a confirmation before it is
 * removed: any value that is not empty. `type`, `enabled`, and a toggle
 * that is off don't count.
 */
export function hasContent(item: Obj): boolean {
    return Object.entries(item).some(([key, value]) => key !== 'type' && key !== 'enabled' && value !== false && !isEmptyValue(value));
}

const textLike = new Set(['text', 'textarea', 'markdown', 'email', 'slug', 'select']);

/** Text without its Markdown, on one line. */
function plainLine(text: string): string {
    return text
        .replace(/```[\s\S]*?```/g, ' ')
        .replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1')
        .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
        .replace(/^[\s>#*+-]+/gm, '')
        .replace(/[*_`~]/g, '')
        .replace(/\s+/g, ' ')
        .trim();
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

/** What a field holds, in a few words; '' when it holds nothing. */
function describeValue(field: Field, value: unknown): string {
    if (isEmptyValue(value)) return '';
    switch (shapeOf(field)) {
        case 'grid':
            return Array.isArray(value) ? plural(value.length, 'row', 'rows') : '';
        case 'replicator':
            return Array.isArray(value) ? plural(value.length, 'block', 'blocks') : '';
        case 'group':
            return previewOf(field.fields ?? [], asObject(value));
    }
    switch (field.type) {
        case 'assets':
            return Array.isArray(value) ? plural(value.length, 'file', 'files') : '';
        case 'entries':
            return Array.isArray(value) ? plural(value.length, 'entry', 'entries') : '';
        case 'terms':
            return Array.isArray(value) ? plural(value.length, 'term', 'terms') : '';
        case 'toggle':
            return '';
        case 'date':
        case 'form':
        case 'integer':
            return String(value);
        default:
            return typeof value === 'string' ? plainLine(value) : '';
    }
}

/**
 * A one-line preview of a row or set for its collapsed header: the first
 * child with text in it, truncated; failing that, the first child that
 * holds anything, as a count for files, entries, terms, rows, and sets.
 */
export function previewOf(fields: Field[], item: Obj, limit = 90): string {
    let text = '';
    for (const field of fields) {
        if (!textLike.has(field.type)) continue;
        const value = item[field.handle];
        if (typeof value === 'string') {
            text = plainLine(value);
        } else if (Array.isArray(value)) {
            text = value.filter((v) => typeof v === 'string').join(', ');
        }
        if (text !== '') break;
    }
    if (text === '') {
        for (const field of fields) {
            if (textLike.has(field.type)) continue;
            text = describeValue(field, item[field.handle]);
            if (text !== '') break;
        }
    }

    return text.length > limit ? `${text.slice(0, limit - 1).trimEnd()}…` : text;
}

/** An English ordinal: 1st, 2nd, 3rd, 4th. */
export function ordinal(n: number): string {
    const mod100 = n % 100;
    if (mod100 >= 11 && mod100 <= 13) return `${n}th`;

    return `${n}${{ 1: 'st', 2: 'nd', 3: 'rd' }[n % 10] ?? 'th'}`;
}

/**
 * The server words a replicator's items "2nd set (Image)" and its summary
 * "3 sets"; the panel calls them blocks. Rewrites those words in such a label,
 * trail, or summary.
 */
export const blockWording = (text: string): string =>
    text
        .replace(/\b(\d+(?:st|nd|rd|th)) set\b/g, '$1 block')
        .replace(/\b(\d+) sets\b/g, '$1 blocks')
        .replace(/\b1 set\b/g, '1 block');

/** The sets of a replicator, by handle. */
export function setByHandle(field: Field, handle: unknown): FieldSet | undefined {
    return typeof handle === 'string' ? field.sets?.find((s) => s.handle === handle) : undefined;
}

// --- finding a failing control ---

/** Fired on the document to ask collapsed sets that hold a value path to open. */
export const revealEvent = 'skriveri:reveal';

/**
 * Opens whatever hides the value at path (a collapsed set, at any depth)
 * and moves focus to its control. A path no control has (a set whose type
 * names no set, a key no field defines) falls back to the nearest
 * enclosing control. Returns whether anything was focused.
 */
export function focusValuePath(path: string): boolean {
    // Each pass opens one level: a set not opened before has not rendered
    // the list inside it, which listens only once it has.
    for (let pass = 0; pass < 4; pass++) {
        flushSync(() => {
            document.dispatchEvent(new CustomEvent(revealEvent, { detail: path }));
        });
    }
    const segments = path.split('.');
    while (segments.length > 0) {
        const target = document.getElementById(pathId(segments.join('.')));
        if (target) {
            target.scrollIntoView({ block: 'center' });
            target.focus({ preventScroll: true });

            return true;
        }
        segments.pop();
    }

    return false;
}
