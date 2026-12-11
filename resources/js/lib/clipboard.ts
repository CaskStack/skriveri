// The panel's clipboard for blocks and grid rows: one copied item, kept in
// localStorage so it reaches other entries and other tabs, and (where the
// browser allows) also written to the system clipboard as JSON.

import { useMemo, useSyncExternalStore } from 'react';
import type { Field, FieldSet } from '../types';
import { readStored, writeStored } from './storage';
import { asList, asObject, cloneValue, isObject, setByHandle, shapeOf, type Obj } from './structured';

const storageKey = 'skriveri.clipboard.v1';
const changed = 'skriveri:clipboard';

/** What is on the panel clipboard. */
export type Clip =
    | { kind: 'block'; /** The block's set handle. */ type: string; value: Obj }
    | { kind: 'row'; /** The handles of the grid's fields it was copied from. */ handles: string[]; value: Obj };

function parse(raw: string | null): Clip | null {
    if (raw === null) return null;
    try {
        const clip: unknown = JSON.parse(raw);
        if (!isObject(clip) || !isObject(clip.value)) return null;
        if (clip.kind === 'block' && typeof clip.type === 'string') return { kind: 'block', type: clip.type, value: clip.value };
        if (clip.kind === 'row' && Array.isArray(clip.handles) && clip.handles.every((h) => typeof h === 'string')) {
            return { kind: 'row', handles: clip.handles as string[], value: clip.value };
        }
    } catch {
        // Not something this panel wrote.
    }

    return null;
}

/** Puts a block or row on the panel clipboard, and as JSON on the system's when the browser lets the page. */
export function copyToClipboard(clip: Clip): void {
    const text = JSON.stringify({ skriveri: clip.kind, ...clip });
    writeStored(storageKey, JSON.stringify(clip));
    globalThis.dispatchEvent?.(new Event(changed));
    try {
        void globalThis.navigator?.clipboard?.writeText(text)?.catch(() => {});
    } catch {
        // The system clipboard is a courtesy; the panel's own is what paste reads.
    }
}

const subscribe = (notify: () => void) => {
    const onStorage = (event: StorageEvent) => {
        if (event.key === null || event.key === storageKey) notify();
    };
    globalThis.addEventListener(changed, notify);
    globalThis.addEventListener('storage', onStorage);

    return () => {
        globalThis.removeEventListener(changed, notify);
        globalThis.removeEventListener('storage', onStorage);
    };
};

/** The panel clipboard's content, kept current across tabs. */
export function useClipboardItem(): Clip | null {
    const raw = useSyncExternalStore(
        subscribe,
        () => readStored(storageKey),
        () => null,
    );

    return useMemo(() => parse(raw), [raw]);
}

/** What fitting a value to a field's definition leaves out: value paths the definition has no field for. */
export type Fit<T> = { value: T; dropped: string[] };

function fitFields(fields: Field[], source: Obj, prefix: string, dropped: string[]): Obj {
    const out: Obj = {};
    for (const [key, value] of Object.entries(source)) {
        const field = fields.find((f) => f.handle === key);
        if (!field) {
            dropped.push(`${prefix}${key}`);
            continue;
        }
        out[key] = fitValue(field, value, `${prefix}${key}.`, dropped);
    }

    return out;
}

function fitValue(field: Field, value: unknown, prefix: string, dropped: string[]): unknown {
    switch (shapeOf(field)) {
        case 'group':
            return isObject(value) ? fitFields(field.fields ?? [], value, prefix, dropped) : value;
        case 'grid':
            return Array.isArray(value) ? asList(value).map((row, i) => fitFields(field.fields ?? [], row, `${prefix}${i + 1}.`, dropped)) : value;
        case 'replicator':
            if (!Array.isArray(value)) return value;

            return asList(value).flatMap((item, i) => {
                const set = setByHandle(field, item.type);
                if (!set) {
                    dropped.push(`${prefix}${i + 1}`);

                    return [];
                }

                return [fitSet(set, item, `${prefix}${i + 1}.`, dropped)];
            });
        default:
            return value;
    }
}

function fitSet(set: FieldSet, item: Obj, prefix: string, dropped: string[]): Obj {
    const { type, enabled, ...rest } = item;
    const fitted = fitFields(set.fields, rest, prefix, dropped);

    return enabled === undefined ? { type: set.handle, ...fitted } : { type: set.handle, enabled, ...fitted };
}

/** The block on the clipboard as this replicator takes it, or null when it has no set of that type. Values its set doesn't define are left out and listed. */
export function blockFor(clip: Clip | null, field: Field): Fit<Obj> | null {
    if (clip?.kind !== 'block') return null;
    const set = setByHandle(field, clip.type);
    if (!set) return null;
    const dropped: string[] = [];

    return { value: fitSet(set, cloneValue(clip.value), '', dropped), dropped };
}

/** The row on the clipboard as this grid takes it, or null when it was copied from a grid with other fields. */
export function rowFor(clip: Clip | null, fields: Field[]): Fit<Obj> | null {
    if (clip?.kind !== 'row') return null;
    const own = fields.map((f) => f.handle).sort();
    const theirs = [...clip.handles].sort();
    if (own.length !== theirs.length || own.some((h, i) => h !== theirs[i])) return null;
    const dropped: string[] = [];

    return { value: fitFields(fields, asObject(cloneValue(clip.value)), '', dropped), dropped };
}

/** "Left out 2 values this block has no field for: a, b." */
export function droppedNotice(dropped: string[], what: 'block' | 'row'): string {
    if (dropped.length === 0) return '';
    const shown = dropped.slice(0, 4).join(', ');
    const more = dropped.length > 4 ? `, and ${dropped.length - 4} more` : '';

    return `Left out ${dropped.length} ${dropped.length === 1 ? 'value' : 'values'} this ${what} has no field for here: ${shown}${more}.`;
}
