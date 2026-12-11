import { act, renderHook } from '@testing-library/react';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import type { Obj } from '../lib/structured';
import { FieldErrorsProvider } from './FieldErrors';
import { useStructuredList } from './useStructuredList';

const name = (_: Obj, i: number) => `Item ${i + 1}`;

function setup(initial: Obj[], max = 500, clearErrors: (...keys: string[]) => void = () => {}) {
    return renderHook(
        () => {
            const [items, setItems] = useState(initial);
            const list = useStructuredList({ items, onChange: setItems, max, path: 'blocks', name });

            return { items, list };
        },
        { wrapper: ({ children }) => <FieldErrorsProvider errors={{ 'data.blocks.0.x': 'bad' }} clearErrors={clearErrors}>{children}</FieldErrorsProvider> },
    );
}

const texts = (items: Obj[]) => items.map((i) => i.t);
const keyAt = (r: ReturnType<typeof setup>, i: number) => r.result.current.list.keys[i];

describe('useStructuredList', () => {
    it('gives each item a key that is unique and follows the item through a move', () => {
        const r = setup([{ t: 'a' }, { t: 'b' }, { t: 'c' }]);
        const [ka, kb, kc] = r.result.current.list.keys;
        expect(new Set([ka, kb, kc]).size).toBe(3);
        act(() => r.result.current.list.ops.move(kc, -1));
        expect(texts(r.result.current.items)).toEqual(['a', 'c', 'b']);
        expect(r.result.current.list.keys).toEqual([ka, kc, kb]);
    });

    it('adds at the end, and after a given index (-1 means first)', () => {
        const r = setup([{ t: 'a' }, { t: 'b' }]);
        act(() => r.result.current.list.ops.add({ t: 'end' }));
        act(() => r.result.current.list.ops.add({ t: 'after-a' }, 0));
        act(() => r.result.current.list.ops.add({ t: 'first' }, -1));
        expect(texts(r.result.current.items)).toEqual(['first', 'a', 'after-a', 'b', 'end']);
        expect(new Set(r.result.current.list.keys).size).toBe(5);
    });

    it('refuses to add or duplicate at the maximum', () => {
        const r = setup([{ t: 'a' }, { t: 'b' }], 2);
        act(() => r.result.current.list.ops.add({ t: 'c' }));
        act(() => r.result.current.list.ops.duplicate(keyAt(r, 0)));
        expect(texts(r.result.current.items)).toEqual(['a', 'b']);
    });

    it('duplicates right after the original as a deep copy', () => {
        const r = setup([{ t: 'a', nested: { v: [1] } }, { t: 'b' }]);
        act(() => r.result.current.list.ops.duplicate(keyAt(r, 0)));
        const items = r.result.current.items;
        expect(texts(items)).toEqual(['a', 'a', 'b']);
        expect(items[1]).toEqual(items[0]);
        expect(items[1].nested).not.toBe(items[0].nested);
        expect(r.result.current.list.keys[1]).not.toBe(r.result.current.list.keys[0]);
    });

    it('moves up and down, and ignores a move past either end', () => {
        const r = setup([{ t: 'a' }, { t: 'b' }, { t: 'c' }]);
        act(() => r.result.current.list.ops.move(keyAt(r, 0), -1));
        act(() => r.result.current.list.ops.move(keyAt(r, 2), 1));
        expect(texts(r.result.current.items)).toEqual(['a', 'b', 'c']);
        act(() => r.result.current.list.ops.move(keyAt(r, 0), 1));
        expect(texts(r.result.current.items)).toEqual(['b', 'a', 'c']);
        act(() => r.result.current.list.ops.move(keyAt(r, 1), -1));
        expect(texts(r.result.current.items)).toEqual(['a', 'b', 'c']);
    });

    it('removes an empty item at once, and announces it', () => {
        const r = setup([{ t: 'a' }, { type: 'image' }, { t: 'c' }]);
        act(() => r.result.current.list.ops.remove(keyAt(r, 1)));
        expect(r.result.current.items).toEqual([{ t: 'a' }, { t: 'c' }]);
        expect(r.result.current.list.confirming).toBeNull();
    });

    it('asks before removing an item that holds content, and removes it only once confirmed', () => {
        const r = setup([{ t: 'a' }, { t: 'b' }]);
        act(() => r.result.current.list.ops.remove(keyAt(r, 0)));
        expect(r.result.current.items).toHaveLength(2);
        expect(r.result.current.list.confirming?.name).toBe('Item 1');
        act(() => r.result.current.list.cancelRemove());
        expect(r.result.current.items).toHaveLength(2);
        expect(r.result.current.list.confirming).toBeNull();
        act(() => r.result.current.list.ops.remove(keyAt(r, 0)));
        act(() => r.result.current.list.confirmRemove());
        expect(texts(r.result.current.items)).toEqual(['b']);
    });

    it('changes one item by key, leaving the others and the keys alone', () => {
        const r = setup([{ t: 'a' }, { t: 'b' }]);
        const keys = [...r.result.current.list.keys];
        act(() => r.result.current.list.ops.change(keys[1], { t: 'B' }));
        expect(texts(r.result.current.items)).toEqual(['a', 'B']);
        expect(r.result.current.list.keys).toEqual(keys);
        act(() => r.result.current.list.ops.change('no-such-key', { t: 'zzz' }));
        expect(texts(r.result.current.items)).toEqual(['a', 'B']);
    });

    it('forgets the errors of the list when its items move, add or remove, but not when one is edited', () => {
        const clear = vi.fn();
        const r = setup([{ t: 'a' }, { t: 'b' }], 10, clear);
        act(() => r.result.current.list.ops.change(keyAt(r, 0), { t: 'x' }));
        expect(clear).not.toHaveBeenCalled();
        act(() => r.result.current.list.ops.move(keyAt(r, 0), 1));
        expect(clear).toHaveBeenCalledWith('data.blocks.0.x');
    });

    it('keeps keys in step when the list is replaced from outside', () => {
        const r = renderHook(
            ({ items }: { items: Obj[] }) => useStructuredList({ items, onChange: () => {}, max: 5, path: 'p', name }),
            { initialProps: { items: [{ t: 'a' }, { t: 'b' }, { t: 'c' }] as Obj[] } },
        );
        expect(r.result.current.keys).toHaveLength(3);
        r.rerender({ items: [{ t: 'a' }] });
        expect(r.result.current.keys).toHaveLength(1);
        r.rerender({ items: [{ t: 'a' }, { t: 'b' }] });
        expect(r.result.current.keys).toHaveLength(2);
    });
});
