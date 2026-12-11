import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { readCollapsed, writeCollapsed } from './collapsed';

// Each "tab" is its own copy of the clipboard module; the fake channel below
// carries messages between them as a browser would (never back to the sender).
type Tab = typeof import('./clipboard');
type Listener = { onmessage: ((e: MessageEvent) => void) | null };
let peers: Listener[] = [];
let tabs = 0;

class FakeChannel implements Listener {
    onmessage: ((e: MessageEvent) => void) | null = null;
    constructor(public name: string) {
        peers.push(this);
    }
    postMessage(data: unknown) {
        for (const peer of peers) if (peer !== this) queueMicrotask(() => peer.onmessage?.({ data: structuredClone(data) } as MessageEvent));
    }
    close() {}
}

async function openTab(): Promise<Tab> {
    // A query string makes a separate instance of the module (its own state),
    // as a second browser tab has, while React stays shared.
    tabs += 1;
    return import(/* @vite-ignore */ `./clipboard?tab=${tabs}`) as Promise<Tab>;
}
const flush = () => new Promise((r) => setTimeout(r, 0));
const quote = { kind: 'block' as const, type: 'quote', value: { quote: 'Secret draft' } };


beforeEach(() => {
    peers = [];
    vi.stubGlobal('BroadcastChannel', FakeChannel);
    localStorage.clear();
    sessionStorage.clear();
});
afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
});

async function seen(tab: Tab) {
    const { renderHook, act } = await import('@testing-library/react');
    const hook = renderHook(() => tab.useClipboardItem());
    await act(async () => {
        await flush();
    });
    return hook;
}

describe('the panel clipboard', () => {
    it('copies in one tab and pastes in another through the channel', async () => {
        const a = await openTab();
        const b = await openTab();
        const reader = await seen(b);
        expect(reader.result.current).toBeNull();
        const { act } = await import('@testing-library/react');
        await act(async () => {
            a.copyToClipboard(quote);
            await flush();
        });
        expect(reader.result.current).toEqual(quote);
    });

    it('a tab opened later asks the others for the current clipboard', async () => {
        const a = await openTab();
        a.copyToClipboard(quote);
        const b = await openTab();
        const reader = await seen(b);
        expect(reader.result.current).toEqual(quote);
    });

    it('expires in every tab, on read', async () => {
        vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
        const a = await openTab();
        const b = await openTab();
        const { renderHook, act } = await import('@testing-library/react');
        const reader = renderHook(() => b.useClipboardItem());
        await act(async () => {
            a.copyToClipboard(quote);
            await vi.advanceTimersByTimeAsync(10);
        });
        expect(reader.result.current).toEqual(quote);
        await act(async () => {
            await vi.advanceTimersByTimeAsync(a.clipboardLifetime + 10);
        });
        expect(reader.result.current).toBeNull();
        const late = await openTab();
        const lateReader = renderHook(() => late.useClipboardItem());
        await act(async () => {
            await vi.advanceTimersByTimeAsync(10);
        });
        expect(lateReader.result.current).toBeNull();
    });

    it('removes the old localStorage key on load and never writes to localStorage', async () => {
        localStorage.setItem('skriveri.clipboard.v1', JSON.stringify(quote));
        const setItem = vi.spyOn(Storage.prototype, 'setItem');
        const a = await openTab();
        await seen(a);
        expect(localStorage.getItem('skriveri.clipboard.v1')).toBeNull();
        a.copyToClipboard(quote);
        window.dispatchEvent(new Event('pagehide'));
        expect(localStorage.length).toBe(0);
        expect(setItem.mock.instances.every((i) => i === sessionStorage)).toBe(true);
        setItem.mockRestore();
    });

    it('leaves nothing in sessionStorage while working, hands over on page hide, and takes it back on load', async () => {
        const a = await openTab();
        a.copyToClipboard(quote);
        expect(sessionStorage.length).toBe(0);
        window.dispatchEvent(new Event('pagehide'));
        expect(sessionStorage.length).toBe(1);
        vi.stubGlobal('BroadcastChannel', undefined);
        const reloaded = await openTab();
        const reader = await seen(reloaded);
        expect(reader.result.current).toEqual(quote);
        expect(sessionStorage.length).toBe(0);
    });

    it('does not take an expired or foreign hand-over', async () => {
        sessionStorage.setItem('skriveri.clipboard.handover', JSON.stringify({ at: Date.now() - 3 * 3600_000, clip: quote }));
        const a = await openTab();
        expect((await seen(a)).result.current).toBeNull();
        sessionStorage.setItem('skriveri.clipboard.handover', '{nope');
        const b = await openTab();
        expect((await seen(b)).result.current).toBeNull();
    });

    it('clears in every tab', async () => {
        const a = await openTab();
        const b = await openTab();
        const reader = await seen(b);
        const { act } = await import('@testing-library/react');
        await act(async () => {
            a.copyToClipboard(quote);
            await flush();
        });
        expect(reader.result.current).toEqual(quote);
        await act(async () => {
            a.clearClipboard();
            await flush();
        });
        expect(reader.result.current).toBeNull();
    });

    it('ignores malformed messages and clips', async () => {
        const a = await openTab();
        const reader = await seen(a);
        const { act } = await import('@testing-library/react');
        await act(async () => {
            for (const held of [null, { at: Date.now(), clip: { kind: 'block', type: 5, value: {} } }, { at: 'x', clip: quote }, { clip: quote }]) {
                peers[0].onmessage?.({ data: { t: 'copy', held } } as MessageEvent);
            }
            peers[0].onmessage?.({ data: 'junk' } as MessageEvent);
        });
        expect(reader.result.current).toBeNull();
    });

    it('works with no BroadcastChannel and no storage', async () => {
        vi.stubGlobal('BroadcastChannel', undefined);
        const get = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
            throw new Error('denied');
        });
        const set = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
            throw new Error('denied');
        });
        const a = await openTab();
        const reader = await seen(a);
        a.copyToClipboard(quote);
        window.dispatchEvent(new Event('pagehide'));
        const { act } = await import('@testing-library/react');
        await act(async () => flush());
        expect(reader.result.current).toEqual(quote);
        get.mockRestore();
        set.mockRestore();
    });

    it('survives a channel that throws', async () => {
        vi.stubGlobal('BroadcastChannel', class {
            constructor() {
                throw new Error('no');
            }
        });
        const a = await openTab();
        expect(() => a.copyToClipboard(quote)).not.toThrow();
    });
});

describe('the other remembered keys hold no content', () => {
    it('collapsed state is positions only', () => {
        writeCollapsed('entry:pages:e1', 'body.blocks', [0, 2]);
        const raw = localStorage.getItem('skriveri.collapsed.v1')!;
        expect(JSON.parse(raw)).toEqual({ 'entry:pages:e1|body.blocks': [0, 2] });
        expect(readCollapsed('entry:pages:e1', 'body.blocks')).toEqual([0, 2]);
    });

    it('preview layout is a boolean, a width name and a number', async () => {
        const { saveRemembered, storageKey } = await import('../components/preview/remembered');
        saveRemembered({ open: true, width: 'tablet', split: 0.4 });
        expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual({ open: true, width: 'tablet', split: 0.4 });
    });
});
