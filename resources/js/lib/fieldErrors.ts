// What the edit pages do with a failed save's errors: the keys the summary
// lists, their order, wording, and targets. See "Errors of nested fields" in
// docs/control-panel-contract.md.

import type { Field } from '../types';
import { asList, asObject, blockWording, isCompound, isObject, pathId, setByHandle, shapeOf } from './structured';

const dataPrefix = 'data.';

/** The errors a summary lists: `label.*` keys only word the others, and are never errors themselves. */
export function summaryKeys(errors: Record<string, string>): string[] {
    return Object.keys(errors).filter((key) => !key.startsWith('label.'));
}

/** The value path of a `data.<path>` key; null for any other key. */
export function valuePathOf(key: string): string | null {
    return key.startsWith(dataPrefix) ? key.slice(dataPrefix.length) : null;
}

/** The handle of the top-level field a key belongs to; null for any other key. */
export function topHandleOf(key: string): string | null {
    return valuePathOf(key)?.split('.')[0] ?? null;
}

/**
 * The words that name a failing value in the summary: the server's trail
 * ("Blocks › 2nd block (Image) › Caption") for a nested one, else the
 * top-level field's own display.
 */
export function errorLabel(key: string, errors: Record<string, string>, fields: Field[], fallback: (key: string) => string): string {
    const trail = errors[`label.${key}`];
    if (trail) return blockWording(trail);
    const handle = topHandleOf(key);
    const field = handle === null ? undefined : fields.find((f) => f.handle === handle);

    return field ? field.display || field.handle : fallback(key);
}

/** The id of the control a key's summary link goes to. */
export function errorTargetId(key: string, fallback: (key: string) => string): string {
    const path = valuePathOf(key);

    return path === null ? fallback(key) : pathId(path);
}

/**
 * Where a key sorts in the summary: by the blueprint's order at every
 * depth, and by position within a list. A key that is not a value's sorts
 * where rank puts it: a position among the top-level fields, such as
 * fields.length for after all of them.
 */
export function errorOrder(key: string, fields: Field[], data: Record<string, unknown>, rank: (key: string) => number): number[] {
    const path = valuePathOf(key);
    if (path === null) return [rank(key)];
    const vector: number[] = [];
    const segments = path.split('.');
    let list = fields;
    let value: unknown = data;
    let field: Field | undefined;
    for (let i = 0; i < segments.length; i++) {
        const segment = segments[i];
        const shape = field ? shapeOf(field) : undefined;
        if (field && (shape === 'grid' || shape === 'replicator')) {
            // A position, then the item's own fields.
            const position = Number.parseInt(segment, 10);
            vector.push(Number.isNaN(position) ? 0 : position);
            const item = asList(value)[position] ?? {};
            list = shape === 'grid' ? (field.fields ?? []) : (setByHandle(field, item.type)?.fields ?? []);
            value = item;
            field = undefined;
            continue;
        }
        const index = list.findIndex((f) => f.handle === segment);
        vector.push(index === -1 ? list.length : index);
        field = index === -1 ? undefined : list[index];
        value = isObject(value) ? asObject(value)[segment] : undefined;
        if (field && shapeOf(field) === 'group') {
            list = field.fields ?? [];
            field = undefined;
        } else if (!field) {
            break;
        }
    }

    return vector;
}

/** Compares two order vectors. */
export function compareOrder(a: number[], b: number[]): number {
    for (let i = 0; i < Math.max(a.length, b.length); i++) {
        const diff = (a[i] ?? -1) - (b[i] ?? -1);
        if (diff !== 0) return diff;
    }

    return 0;
}

/**
 * The message a top-level field shows. A compound field shows only its own
 * (its children show theirs); another field falls back to the first error
 * under its path, as for a value the server reports one level down.
 */
export function topLevelError(field: Field, errors: Record<string, string>): string | undefined {
    const key = `data.${field.handle}`;
    if (errors[key]) return errors[key];
    if (isCompound(field)) return undefined;
    const nested = Object.keys(errors).find((k) => k.startsWith(`${key}.`));

    return nested ? errors[nested] : undefined;
}
