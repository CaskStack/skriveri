// The panel's clipboard for blocks and grid rows: one copied item, which may
// be unpublished draft content, so it is never left at rest.
//
//   - It lives in memory in each tab, and is shared with the other open panel
//     tabs over a BroadcastChannel; a tab opened later asks for it.
//   - For a full reload (Inertia visits keep the JavaScript context, a reload
//     does not) it is handed over through sessionStorage, which is per tab. It
//     is written only as the page is being left (pagehide) and removed as soon
//     as the next page load has read it, so nothing sits there while the
//     editor works.
//   - It expires after clipboardLifetime, enforced when read in every tab.
//   - The old localStorage copy (skriveri.clipboard.v1) is deleted on load.
//   - Where the browser allows, the JSON is also written to the system
//     clipboard, which is the user's own.
//
// Sign-out: the panel has no sign-out of its own (the host application owns
// authentication and its /logout), so there is nothing here to observe. The
// expiry and the tab's lifetime are what bound it; clearClipboard() is there
// for a host that wants to call it.
//
// What remains: sessionStorage and a BroadcastChannel are same-origin, and the
// panel shares its origin with the public site. A script on the public site
// could listen on the channel (or ask for the clip) while a copy is live in an
// open panel tab, and one running in the same tab right after the panel is left
// could read the sessionStorage hand-over until it is expired. Nothing is left
// in localStorage, nothing survives the tab closing, and nothing outlives
// clipboardLifetime. Pushing content only after a tab asks would not narrow
// this (any script can ask), so copies are pushed to open tabs so Paste appears.

import { useMemo, useSyncExternalStore } from 'react';
import type { Field, FieldSet } from '../types';
import { removeStored } from './storage';
import { asList, asObject, cloneValue, isObject, setByHandle, shapeOf, type Obj } from './structured';

/** The key an earlier version kept the copy under in localStorage; removed on load. */
const legacyKey = 'skriveri.clipboard.v1';
const handoverKey = 'skriveri.clipboard.handover';
const channelName = 'skriveri.clipboard';

/** How long a copy stays pasteable, in milliseconds. */
export const clipboardLifetime = 30 * 60 * 1000;

/** What is on the panel clipboard. */
export type Clip =
    | { kind: 'block'; /** The block's set handle. */ type: string; value: Obj }
    | { kind: 'row'; /** The handles of the grid's fields it was copied from. */ handles: string[]; value: Obj };

function parseClip(clip: unknown): Clip | null {
    if (!isObject(clip) || !isObject(clip.value)) return null;
    if (clip.kind === 'block' && typeof clip.type === 'string') return { kind: 'block', type: clip.type, value: clip.value };
    if (clip.kind === 'row' && Array.isArray(clip.handles) && clip.handles.every((h) => typeof h === 'string')) {
        return { kind: 'row', handles: clip.handles as string[], value: clip.value };
    }

    return null;
}

/** A clip with when it was copied, or null when it is not one this panel wrote or is past its lifetime. */
function parseHeld(raw: unknown): { clip: Clip; at: number } | null {
    if (!isObject(raw) || typeof raw.at !== 'number' || !Number.isFinite(raw.at)) return null;
    const age = Date.now() - raw.at;
    if (age >= clipboardLifetime || age < -clipboardLifetime) return null;
    const clip = parseClip(raw.clip);

    return clip === null ? null : { clip, at: raw.at };
}

type Message = { t: 'copy'; held: unknown } | { t: 'request' } | { t: 'clear' };

let held: { clip: Clip; at: number } | null = null;
let started = false;
let channel: BroadcastChannel | null = null;
let timer: ReturnType<typeof setTimeout> | undefined;
const listeners = new Set<() => void>();

function post(message: Message): void {
    try {
        channel?.postMessage(message);
    } catch {
        // A closed channel or an uncloneable value: other tabs just don't hear.
    }
}

function emit(): void {
    for (const notify of [...listeners]) notify();
}

function set(next: { clip: Clip; at: number } | null): void {
    held = next;
    clearTimeout(timer);
    if (next !== null) timer = setTimeout(expire, Math.max(0, next.at + clipboardLifetime - Date.now()) + 5);
    emit();
}

function expire(): void {
    if (held !== null && Date.now() - held.at >= clipboardLifetime) set(null);
}

function onMessage(event: MessageEvent): void {
    const data: unknown = event.data;
    if (!isObject(data)) return;
    if (data.t === 'copy') {
        const next = parseHeld(data.held);
        if (next !== null) set(next);
    } else if (data.t === 'clear') {
        if (held !== null) set(null);
    } else if (data.t === 'request' && held !== null && Date.now() - held.at < clipboardLifetime) {
        post({ t: 'copy', held });
    }
}

/** Sets the clipboard up once per page: clean up the old key, take the reload hand-over, join the channel, ask the other tabs. */
function start(): void {
    if (started) return;
    started = true;
    removeStored(legacyKey);
    try {
        const raw = globalThis.sessionStorage?.getItem(handoverKey);
        if (raw != null) {
            globalThis.sessionStorage.removeItem(handoverKey);
            const taken = parseHeld(JSON.parse(raw));
            if (taken !== null) set(taken);
        }
    } catch {
        // No sessionStorage, or not ours: nothing handed over.
    }
    try {
        if (typeof BroadcastChannel === 'function') {
            channel = new BroadcastChannel(channelName);
            channel.onmessage = onMessage;
        }
    } catch {
        channel = null;
    }
    post({ t: 'request' });
    // Leaving the page (reload, or off to another page): hand it to this tab's next page.
    globalThis.addEventListener?.('pagehide', () => {
        if (held === null || Date.now() - held.at >= clipboardLifetime) return;
        try {
            globalThis.sessionStorage?.setItem(handoverKey, JSON.stringify(held));
        } catch {
            // Not kept; the copy is simply gone after the reload.
        }
    });
}

/** Puts a block or row on the panel clipboard, and as JSON on the system's when the browser lets the page. */
export function copyToClipboard(clip: Clip): void {
    start();
    const text = JSON.stringify({ skriveri: clip.kind, ...clip });
    const next = { clip, at: Date.now() };
    set(next);
    post({ t: 'copy', held: next });
    try {
        void globalThis.navigator?.clipboard?.writeText(text)?.catch(() => {});
    } catch {
        // The system clipboard is a courtesy; the panel's own is what paste reads.
    }
}

/** Empties the panel clipboard in this tab and every other open one. */
export function clearClipboard(): void {
    start();
    try {
        globalThis.sessionStorage?.removeItem(handoverKey);
    } catch {
        // Nothing to remove.
    }
    if (held !== null) set(null);
    post({ t: 'clear' });
}

const subscribe = (notify: () => void) => {
    start();
    listeners.add(notify);

    return () => {
        listeners.delete(notify);
    };
};

const snapshot = (): Clip | null => {
    if (held !== null && Date.now() - held.at >= clipboardLifetime) {
        held = null;
    }

    return held?.clip ?? null;
};

/** The panel clipboard's content, kept current across tabs; null once it has expired. */
export function useClipboardItem(): Clip | null {
    const clip = useSyncExternalStore(subscribe, snapshot, () => null);

    return useMemo(() => clip, [clip]);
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
