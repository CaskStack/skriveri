import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { PreviewConfig } from '../../types';
import { debounceMs, forgetHandoff, usePreview, type PreviewBody } from './usePreview';

const config: PreviewConfig = {
    available: true,
    reason: null,
    start_url: '/cp/preview',
    update_url: '/cp/preview/{token}',
    end_url: '/cp/preview/{token}',
    parameter: 'skriveri_preview',
    lifetime_seconds: 1800,
};

const body = (title: string): PreviewBody => ({ collection: 'pages', entry: 'e1', slug: 'about', status: 'published', date: null, data: { title } });

type Call = { method: string; url: string; body: unknown; keepalive: boolean };
let calls: Call[];
/** Each call waits for its own release, so a test decides when a request returns. */
let pending: { resolve: (r: Response) => void }[];

const json = (status: number, data: unknown) => new Response(JSON.stringify(data), { status, headers: { 'Content-Type': 'application/json' } });
const answer = (token = 'tok1', problems: Record<string, string[]> = {}) => json(200, { token, url: `/about?skriveri_preview=${token}`, expires_at: null, problems });

beforeEach(() => {
    vi.useFakeTimers();
    calls = [];
    pending = [];
    vi.stubGlobal(
        'fetch',
        vi.fn((url: string, init: RequestInit) => {
            calls.push({ method: init.method ?? 'GET', url, body: init.body ? JSON.parse(init.body as string) : undefined, keepalive: init.keepalive === true });
            return new Promise<Response>((resolve) => pending.push({ resolve }));
        }),
    );
});

afterEach(() => {
    // A preview left for the next page must not be claimed by the next test.
    cleanup();
    forgetHandoff();
    vi.useRealTimers();
    vi.unstubAllGlobals();
});

/** Answers the oldest request that has not been answered. */
async function reply(response: Response) {
    await act(async () => {
        pending.shift()!.resolve(response);
        await vi.advanceTimersByTimeAsync(0);
    });
}

const advance = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));

function mount(initial: PreviewBody = body('A'), enabled = true, hold: string | null = null) {
    return renderHook((props: { body: PreviewBody; enabled: boolean; hold?: string | null }) => usePreview({ config, body: props.body, enabled: props.enabled, hold: props.hold }), {
        initialProps: { body: initial, enabled, hold } as { body: PreviewBody; enabled: boolean; hold?: string | null },
    });
}

describe('usePreview', () => {
    it('starts at once when opened, with the form\'s values and the entry', async () => {
        const view = mount();
        expect(calls).toHaveLength(1);
        expect(calls[0]).toMatchObject({ method: 'POST', url: '/cp/preview', body: body('A') });
        await reply(answer());
        expect(view.result.current.url).toBe('/about?skriveri_preview=tok1');
        expect(view.result.current.version).toBe(1);
        expect(view.result.current.updating).toBe(false);
    });

    it('sends nothing while the values can\'t be previewed, and starts when they can', async () => {
        const view = mount(body(''), true, 'Add a title.');
        await advance(2000);
        expect(calls).toHaveLength(0);
        expect(view.result.current.held).toBe('Add a title.');
        view.rerender({ body: body('Hi'), enabled: true, hold: null });
        expect(calls).toHaveLength(1);
        expect(calls[0]).toMatchObject({ method: 'POST', body: body('Hi') });
        expect(view.result.current.held).toBeNull();
    });

    it('sends nothing while closed', async () => {
        mount(body('A'), false);
        await advance(5000);
        expect(calls).toHaveLength(0);
    });

    it('sends the latest values once, 400 ms after the last change', async () => {
        const view = mount();
        await reply(answer());
        view.rerender({ body: body('AB'), enabled: true });
        await advance(debounceMs - 100);
        view.rerender({ body: body('ABC'), enabled: true });
        await advance(debounceMs - 1);
        expect(calls).toHaveLength(1);
        await advance(1);
        expect(calls).toHaveLength(2);
        expect(calls[1]).toMatchObject({ method: 'PUT', url: '/cp/preview/tok1', body: body('ABC') });
        expect(view.result.current.updating).toBe(true);
        await reply(answer());
        expect(view.result.current.version).toBe(2);
        expect(view.result.current.updating).toBe(false);
    });

    it('never has two requests in flight, and sends exactly one more with the latest values when it returns', async () => {
        const view = mount();
        await reply(answer());
        view.rerender({ body: body('B'), enabled: true });
        await advance(debounceMs);
        expect(calls).toHaveLength(2);
        // Changes while the PUT is out, past the debounce.
        view.rerender({ body: body('BC'), enabled: true });
        await advance(debounceMs);
        view.rerender({ body: body('BCD'), enabled: true });
        await advance(debounceMs * 3);
        expect(calls).toHaveLength(2);
        await reply(answer());
        expect(calls).toHaveLength(3);
        expect(calls[2]).toMatchObject({ method: 'PUT', body: body('BCD') });
        await reply(answer());
        await advance(5000);
        expect(calls).toHaveLength(3);
        expect(view.result.current.updating).toBe(false);
    });

    it('waits for the pause when the request returns before it is over', async () => {
        const view = mount();
        await reply(answer());
        view.rerender({ body: body('B'), enabled: true });
        await advance(debounceMs);
        view.rerender({ body: body('BC'), enabled: true });
        await advance(100);
        await reply(answer());
        expect(calls).toHaveLength(2);
        await advance(debounceMs);
        expect(calls).toHaveLength(3);
        expect(calls[2].body).toEqual(body('BC'));
    });

    it('starts a new preview, without an error, when the token has expired', async () => {
        const view = mount();
        await reply(answer('old'));
        view.rerender({ body: body('B'), enabled: true });
        await advance(debounceMs);
        await reply(json(404, { message: 'The preview has ended.', code: 'preview_not_found' }));
        expect(calls).toHaveLength(3);
        expect(calls[2]).toMatchObject({ method: 'POST', url: '/cp/preview', body: body('B') });
        await reply(answer('new'));
        expect(view.result.current.error).toBeNull();
        expect(view.result.current.url).toContain('new');
        // The next update goes to the new token.
        view.rerender({ body: body('BC'), enabled: true });
        await advance(debounceMs);
        expect(calls[3]).toMatchObject({ method: 'PUT', url: '/cp/preview/new' });
    });

    it('ends the preview with keepalive when unmounted, and when closed', async () => {
        const view = mount();
        await reply(answer('tok9'));
        view.rerender({ body: body('A'), enabled: false });
        expect(calls.at(-1)).toMatchObject({ method: 'DELETE', url: '/cp/preview/tok9', keepalive: true });
        expect(view.result.current.url).toBeNull();
        await reply(json(200, { token: 'tok9', url: null, expires_at: null, problems: {} }));

        view.rerender({ body: body('A'), enabled: true });
        await reply(answer('tok10'));
        view.unmount();
        // Leaving the page: it ends, once no page has taken it over.
        expect(calls.at(-1)).toMatchObject({ method: 'POST' });
        await advance(1500);
        expect(calls.at(-1)).toMatchObject({ method: 'DELETE', url: '/cp/preview/tok10', keepalive: true });
    });

    it('hands the preview of an entry to the page that replaces it (a save), without ending it', async () => {
        const first = mount();
        await reply(answer('keep'));
        first.unmount();
        const second = mount(body('A'));
        expect(second.result.current.url).toBe('/about?skriveri_preview=keep');
        expect(calls.at(-1)).toMatchObject({ method: 'PUT', url: '/cp/preview/keep' });
        await reply(answer('keep'));
        await advance(5000);
        expect(calls.filter((c) => c.method === 'DELETE')).toHaveLength(0);
        expect(calls.filter((c) => c.method === 'POST')).toHaveLength(1);
        second.unmount();
        await advance(1500);
        expect(calls.filter((c) => c.method === 'DELETE')).toHaveLength(1);
    });

    it('does not hand a preview of an unsaved entry to another page', async () => {
        const first = mount({ ...body('A'), entry: null });
        await reply(answer('draft'));
        first.unmount();
        expect(calls.at(-1)).toMatchObject({ method: 'DELETE', url: '/cp/preview/draft' });
    });

    it('ends the preview that was still starting when it was closed', async () => {
        const view = mount();
        view.rerender({ body: body('A'), enabled: false });
        await reply(answer('late'));
        expect(calls.at(-1)).toMatchObject({ method: 'DELETE', url: '/cp/preview/late' });
        expect(view.result.current.url).toBeNull();
    });

    it('ends the preview when the page is hidden', async () => {
        mount();
        await reply(answer('tok2'));
        window.dispatchEvent(new Event('pagehide'));
        expect(calls.at(-1)).toMatchObject({ method: 'DELETE', url: '/cp/preview/tok2', keepalive: true });
    });

    it('keeps the last good page and the server\'s words when a value is refused, and tries again on the next change', async () => {
        const view = mount();
        await reply(answer());
        view.rerender({ body: { ...body('B'), slug: 'Bad Slug' }, enabled: true });
        await advance(debounceMs);
        await reply(json(422, { message: 'The entry is invalid.', errors: { slug: ['Use lowercase letters, digits, and single hyphens.'] } }));
        expect(view.result.current.error?.message).toBe('Use lowercase letters, digits, and single hyphens.');
        expect(view.result.current.url).toBe('/about?skriveri_preview=tok1');
        await advance(5000);
        expect(calls).toHaveLength(2);
        view.rerender({ body: body('C'), enabled: true });
        await advance(debounceMs);
        await reply(answer());
        expect(view.result.current.error).toBeNull();
    });

    it('shows a refusal (403) and sends again only after a change or a retry', async () => {
        const view = mount();
        await reply(json(403, { message: 'You may not publish.', code: 'forbidden' }));
        expect(view.result.current.error).toMatchObject({ message: 'You may not publish.', code: 'forbidden' });
        expect(view.result.current.url).toBeNull();
        await advance(5000);
        expect(calls).toHaveLength(1);
        act(() => view.result.current.retry());
        expect(calls).toHaveLength(2);
        await reply(answer());
        expect(view.result.current.error).toBeNull();
    });

    it('replaces the problems with every answer', async () => {
        const view = mount();
        await reply(answer('t', { 'data.rating': ['Enter a number.'], 'label.data.rating': ['Rating'] }));
        expect(view.result.current.problems).toEqual({ 'data.rating': ['Enter a number.'], 'label.data.rating': ['Rating'] });
        view.rerender({ body: body('B'), enabled: true });
        await advance(debounceMs);
        await reply(answer('t'));
        expect(view.result.current.problems).toEqual({});
    });

    it('keeps the last good page when the values are too large, and clears the note when a later update succeeds', async () => {
        const view = mount(body('A'));
        await reply(answer());
        view.rerender({ body: body('B'.repeat(10)), enabled: true });
        await advance(debounceMs);
        await reply(json(422, { code: 'preview_too_large', message: 'The page is too large to preview.' }));
        expect(view.result.current.error).toEqual({ code: 'preview_too_large', message: 'The page is too large to preview.' });
        expect(view.result.current.url).toBe('/about?skriveri_preview=tok1');
        expect(view.result.current.token).toBe('tok1');
        view.rerender({ body: body('C'), enabled: true });
        await advance(debounceMs);
        await reply(answer());
        expect(view.result.current.error).toBeNull();
    });

    it('refresh sends the same values again and loads the page again', async () => {
        const view = mount();
        await reply(answer());
        act(() => view.result.current.refresh());
        expect(calls).toHaveLength(2);
        expect(calls[1]).toMatchObject({ method: 'PUT', body: body('A') });
        await reply(answer());
        expect(view.result.current.version).toBe(2);
    });

    it('reload loads the frame again without sending anything when nothing changed', async () => {
        const view = mount();
        await reply(answer());
        act(() => view.result.current.reload());
        expect(calls).toHaveLength(1);
        expect(view.result.current.version).toBe(2);
    });
});
