// Which blocks of a list are collapsed, remembered across a reload and a
// save. The editor keeps the state by the items' client keys while the page
// is open; what is stored is the positions of the collapsed items at the
// last change, read once when the list first renders.

import { readStored, writeStored } from './storage';
import { MAX_ITEMS } from './structured';

const storageKey = 'skriveri.collapsed.v1';

/** At most this many lists are remembered; the least recently changed are forgotten first. */
export const MAX_REMEMBERED_LISTS = 200;

type Store = Record<string, number[]>;

function load(): Store {
    const raw = readStored(storageKey);
    if (raw === null) return {};
    try {
        const parsed: unknown = JSON.parse(raw);

        return typeof parsed === 'object' && parsed !== null && !Array.isArray(parsed) ? (parsed as Store) : {};
    } catch {
        return {};
    }
}

const keyOf = (scope: string, path: string) => `${scope}|${path}`;

/** The positions that were collapsed in a list; null when nothing is remembered for it. */
export function readCollapsed(scope: string, path: string): number[] | null {
    const stored = load()[keyOf(scope, path)];
    if (!Array.isArray(stored)) return null;

    return stored.filter((n) => Number.isInteger(n) && n >= 0 && n < MAX_ITEMS);
}

/** Remembers the collapsed positions of a list, forgetting the oldest lists beyond the cap. */
export function writeCollapsed(scope: string, path: string, positions: number[]): void {
    const store = load();
    const key = keyOf(scope, path);
    delete store[key];
    store[key] = positions.slice(0, MAX_ITEMS);
    const keys = Object.keys(store);
    for (const old of keys.slice(0, Math.max(0, keys.length - MAX_REMEMBERED_LISTS))) delete store[old];
    writeStored(storageKey, JSON.stringify(store));
}
