import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent, type ReactNode } from 'react';
import { cloneValue, hasContent, type Obj } from '../lib/structured';
import { useClearFieldErrors } from './FieldErrors';

let counter = 0;

/** A key for a row or set that lives only in the browser: it is never sent to the server. */
const newItemKey = () => `item${++counter}`;

const dragType = 'application/x-skriveri-item';

/** Where a dragged item would land relative to the card it is over. */
export type DropEdge = 'before' | 'after' | null;

type Focus =
    | { kind: 'first'; key: string }
    | { kind: 'action'; key: string; action: string }
    | { kind: 'add' };

type Options = {
    /** The list's rows or sets. */
    items: Obj[];
    onChange: (next: Obj[]) => void;
    /** The most items it may hold. */
    max: number;
    /** The list's value path, whose errors are forgotten when its items move. */
    path: string;
    /** Names an item for announcements and confirmations: "Image set 3". */
    name: (item: Obj, index: number) => string;
};

/** What a row or set card calls. All of it is stable, and works by key, so cards can be memoised. */
export type ListOps = {
    change: (key: string, next: Obj) => void;
    /** Inserts the new item after the item at index (-1: first; undefined: last). */
    add: (item: Obj, after?: number) => void;
    duplicate: (key: string) => void;
    /** Removes the item, asking first when it holds content. */
    remove: (key: string) => void;
    /** Removes the item without asking. */
    removeNow: (key: string) => void;
    move: (key: string, direction: -1 | 1) => void;
    dragStart: (key: string, event: DragEvent<HTMLElement>) => void;
    dragOver: (key: string, event: DragEvent<HTMLElement>) => void;
    dragEnd: () => void;
    drop: (event: DragEvent<HTMLElement>) => void;
};

/**
 * The behaviour a grid and a replicator share: stable client keys for the
 * rows (never sent), the operations on a list with their focus handling and
 * announcements, a confirmation before removing something that holds
 * content, and dragging to reorder with the HTML5 API.
 */
export function useStructuredList({ items, onChange, max, path, name }: Options) {
    const keys = useRef<string[]>([]);
    // Keys follow the list's length; operations here keep them in step with
    // the items, and this covers a list replaced from outside.
    while (keys.current.length < items.length) keys.current.push(newItemKey());
    if (keys.current.length > items.length) keys.current.length = items.length;

    const container = useRef<HTMLDivElement>(null);
    const clearErrors = useClearFieldErrors();
    const pending = useRef<Focus | null>(null);
    const [announcement, setAnnouncement] = useState({ text: '', n: 0 });
    const announce = useCallback((text: string) => setAnnouncement((a) => ({ text, n: a.n + 1 })), []);
    const [drag, setDrag] = useState<{ key: string | null; over: { key: string; after: boolean } | null }>({ key: null, over: null });
    const [confirming, setConfirming] = useState<{ key: string; name: string } | null>(null);

    const latest = useRef({ items, onChange, max, path, name, clearErrors, drag });
    latest.current = { items, onChange, max, path, name, clearErrors, drag };

    // Moves focus where an operation says, once the list has rendered.
    useEffect(() => {
        const want = pending.current;
        if (!want) return;
        pending.current = null;
        const root = container.current;
        if (!root) return;
        if (want.kind === 'add') {
            // This list's own Add button, not one of a list inside one of its items.
            Array.from(root.querySelectorAll<HTMLElement>('[data-add-button]:not(:disabled)'))
                .find((button) => {
                    const card = button.closest('[data-item-key]');

                    return card === null || !root.contains(card);
                })
                ?.focus();
            return;
        }
        const card = root.querySelector<HTMLElement>(`[data-item-key="${want.key}"]`);
        if (!card) return;
        if (want.kind === 'action') {
            const own = (selector: string) => Array.from(card.querySelectorAll<HTMLElement>(selector)).find((el) => el.closest('[data-item-key]') === card);
            (own(`[data-action="${want.action}"]:not(:disabled)`) ?? own('[data-action]:not(:disabled)'))?.focus();
            return;
        }
        const body = card.querySelector<HTMLElement>('[data-item-body]') ?? card;
        const control = body.querySelector<HTMLElement>(
            'input:not([disabled]):not([type="hidden"]), textarea:not([disabled]), select:not([disabled]), [role="switch"]:not([disabled]), button:not([disabled]):not([role="tab"])',
        );
        (control ?? card).focus();
    });

    const ops = useMemo<ListOps>(() => {
        const indexOf = (key: string) => keys.current.indexOf(key);
        const commit = (next: Obj[]) => {
            latest.current.clearErrors(latest.current.path);
            latest.current.onChange(next);
        };
        const place = <T,>(list: T[], at: number, item: T): T[] => [...list.slice(0, at), item, ...list.slice(at)];
        const moveTo = (key: string, to: number, action: string | null) => {
            const { items, name } = latest.current;
            const from = indexOf(key);
            if (from === -1 || to < 0 || to >= items.length || to === from) return;
            const label = name(items[from], from);
            const next = [...items];
            const [item] = next.splice(from, 1);
            next.splice(to, 0, item);
            const k = [...keys.current];
            k.splice(to, 0, ...k.splice(from, 1));
            keys.current = k;
            if (action !== null) pending.current = { kind: 'action', key, action };
            announce(`Moved ${label} to position ${to + 1} of ${items.length}.`);
            commit(next);
        };
        const removeNow = (key: string) => {
            const { items, name } = latest.current;
            const at = indexOf(key);
            if (at === -1) return;
            const label = name(items[at], at);
            const next = items.filter((_, i) => i !== at);
            keys.current = keys.current.filter((_, i) => i !== at);
            // The next item takes focus; after the last, the Add button.
            pending.current = at < next.length ? { kind: 'action', key: keys.current[at], action: 'toggle' } : { kind: 'add' };
            announce(`Removed ${label}. ${next.length} left.`);
            commit(next);
        };

        return {
            change(key, next) {
                const at = indexOf(key);
                if (at === -1) return;
                const items = latest.current.items;
                latest.current.onChange(items.map((item, i) => (i === at ? next : item)));
            },
            add(item, after) {
                const { items, max, name } = latest.current;
                if (items.length >= max) return;
                const at = after === undefined ? items.length : after + 1;
                const key = newItemKey();
                keys.current = place(keys.current, at, key);
                pending.current = { kind: 'first', key };
                announce(`Added ${name(item, at)} at position ${at + 1} of ${items.length + 1}.`);
                commit(place(items, at, item));
            },
            duplicate(key) {
                const { items, max, name } = latest.current;
                const from = indexOf(key);
                if (from === -1 || items.length >= max) return;
                const copy = cloneValue(items[from]);
                const copyKey = newItemKey();
                keys.current = place(keys.current, from + 1, copyKey);
                pending.current = { kind: 'action', key: copyKey, action: 'toggle' };
                announce(`Duplicated ${name(items[from], from)} as position ${from + 2} of ${items.length + 1}.`);
                commit(place(items, from + 1, copy));
            },
            remove(key) {
                const { items, name } = latest.current;
                const at = indexOf(key);
                if (at === -1) return;
                if (hasContent(items[at])) {
                    setConfirming({ key, name: name(items[at], at) });
                    return;
                }
                removeNow(key);
            },
            removeNow,
            move(key, direction) {
                moveTo(key, indexOf(key) + direction, direction < 0 ? 'up' : 'down');
            },
            dragStart(key, event) {
                // A read-only page (a disabled fieldset) can't be rearranged.
                if (event.currentTarget.closest('fieldset:disabled')) {
                    event.preventDefault();
                    return;
                }
                event.stopPropagation();
                event.dataTransfer.effectAllowed = 'move';
                event.dataTransfer.setData(dragType, key);
                const card = event.currentTarget.closest<HTMLElement>('[data-item-key]');
                if (card) event.dataTransfer.setDragImage(card, 16, 16);
                setDrag({ key, over: null });
            },
            dragOver(key, event) {
                const dragging = latest.current.drag.key;
                if (dragging === null || !event.dataTransfer.types.includes(dragType)) return;
                event.preventDefault();
                event.stopPropagation();
                event.dataTransfer.dropEffect = 'move';
                const box = event.currentTarget.getBoundingClientRect();
                const after = event.clientY > box.top + box.height / 2;
                const over = latest.current.drag.over;
                if (over?.key !== key || over.after !== after) setDrag({ key: dragging, over: { key, after } });
            },
            dragEnd() {
                setDrag({ key: null, over: null });
            },
            drop(event) {
                const { key, over } = latest.current.drag;
                if (key === null) return;
                event.preventDefault();
                event.stopPropagation();
                setDrag({ key: null, over: null });
                if (over === null) return;
                const from = indexOf(key);
                let to = indexOf(over.key) + (over.after ? 1 : 0);
                if (from === -1 || to === -1) return;
                if (from < to) to -= 1;
                moveTo(key, to, null);
            },
        };
    }, [announce]);

    const confirmRemove = useCallback(() => {
        const key = confirming?.key;
        setConfirming(null);
        if (key !== undefined) ops.removeNow(key);
    }, [confirming, ops]);

    const live: ReactNode = (
        <div role="status" aria-live="polite" className="sr-only" key={announcement.n}>
            {announcement.text}
        </div>
    );

    /** Which edge of a card a dragged item would drop on. */
    const edgeOf = (key: string): DropEdge => (drag.over?.key === key && drag.key !== key ? (drag.over.after ? 'after' : 'before') : null);

    return {
        keys: keys.current,
        ops,
        container,
        live,
        announce,
        dragKey: drag.key,
        edgeOf,
        confirming,
        cancelRemove: () => setConfirming(null),
        confirmRemove,
        setFocus: (focus: Focus) => {
            pending.current = focus;
        },
    };
}
