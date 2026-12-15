import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState, type ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { forgetHandoff } from '../components/preview/usePreview';
import { storageKey } from '../components/preview/remembered';
import { field } from './fixtures';

// The page's props, and the smallest Inertia that lets the page render and keep form state.
const state = vi.hoisted(() => ({ props: {} as Record<string, unknown>, sent: vi.fn() }));

vi.mock('@inertiajs/react', () => ({
    Head: () => null,
    Link: ({ href, children, ...rest }: { href: string; children: ReactNode }) => (
        <a href={href} {...rest}>
            {children}
        </a>
    ),
    router: { on: () => () => {}, get: vi.fn(), post: vi.fn() },
    usePage: () => ({ props: state.props, url: '/cp/collections/pages/e1' }),
    useForm: (initial: Record<string, unknown>) => {
        const [data, setDataState] = useState(initial);
        let transform = (value: typeof data): object => value;
        return {
            data,
            errors: state.props.errors,
            processing: false,
            isDirty: JSON.stringify(data) !== JSON.stringify(initial),
            setData: (a: unknown, b?: unknown) => setDataState((prev) => (typeof a === 'string' ? { ...prev, [a]: b } : typeof a === 'function' ? (a as (p: typeof prev) => typeof prev)(prev) : (a as typeof prev))),
            clearErrors: () => {},
            transform: (fn: typeof transform) => { transform = fn; },
            put: vi.fn(),
            post: (url: string) => state.sent(url, transform(data)),
        };
    },
}));

import EntriesEdit from '../pages/Entries/Edit';

const previewProp = (extra: Record<string, unknown> = {}) => ({
    available: true,
    reason: null,
    start_url: '/cp/preview',
    update_url: '/cp/preview/{token}',
    end_url: '/cp/preview/{token}',
    parameter: 'skriveri_preview',
    lifetime_seconds: 1800,
    ...extra,
});

function setProps(preview: unknown) {
    state.props = {
        skriveri: { version: 'test', path: '/cp' },
        nav: { collections: [{ handle: 'pages', title: 'Pages' }] },
        errors: {},
        collection: { handle: 'pages', title: 'Pages', dated: false, route: '/{slug}', blueprint: 'page' },
        blueprint: { handle: 'page', fields: [field('title', 'text', { required: true })] },
        entry: { id: 'e1', slug: 'about', status: 'published', date: null, scheduled: false, data: { title: 'About' } },
        options: {},
        preview,
    };
}

let calls: { method: string; url: string; body: Record<string, unknown> | undefined }[];

function stubWide(wide: boolean) {
    vi.stubGlobal(
        'matchMedia',
        vi.fn(() => ({ matches: wide, addEventListener: () => {}, removeEventListener: () => {} })),
    );
}

beforeEach(() => {
    window.localStorage.clear();
    calls = [];
    state.sent.mockClear();
    stubWide(true);
    vi.stubGlobal(
        'fetch',
        vi.fn(async (url: string, init: RequestInit) => {
            calls.push({ method: init.method ?? 'GET', url, body: init.body ? JSON.parse(init.body as string) : undefined });
            return new Response(JSON.stringify({ token: 'tok', url: '/about?skriveri_preview=tok', expires_at: null, problems: {} }), { status: 200 });
        }),
    );
});

afterEach(() => {
    cleanup();
    forgetHandoff();
    vi.unstubAllGlobals();
    window.localStorage.clear();
});

it('focuses the mounted error summary without taking focus back during correction', async () => {
    setProps(previewProp({ available: false }));
    const view = render(<EntriesEdit />);
    state.props.errors = { 'data.title': 'Enter a title.', slug: 'Enter a slug.' };
    view.rerender(<EntriesEdit />);
    const summary = screen.getByRole('alert', { name: /problems with this entry/ });
    expect(summary).toHaveFocus();
    const input = document.getElementById('field-title')!;
    input.focus();
    await userEvent.keyboard('s');
    expect(input).toHaveFocus();
    state.props.errors = { 'data.title': 'Enter a shorter title.' };
    view.rerender(<EntriesEdit />);
    expect(input).toHaveFocus();
});

describe('the Preview button', () => {
    it('is absent, with nothing to open, when the preview is not available', () => {
        setProps(previewProp({ available: false, reason: 'This collection has no public page.' }));
        render(<EntriesEdit />);
        expect(screen.queryByRole('button', { name: /Preview/ })).not.toBeInTheDocument();
        expect(screen.queryByRole('region', { name: 'Live preview' })).not.toBeInTheDocument();
        expect(calls).toHaveLength(0);
    });

    it('does nothing for the shortcut when not available', async () => {
        setProps(previewProp({ available: false }));
        render(<EntriesEdit />);
        await userEvent.keyboard('{Control>}{Alt>}p{/Alt}{/Control}');
        expect(screen.queryByRole('region', { name: 'Live preview' })).not.toBeInTheDocument();
    });

    it('opens the preview, which starts with the entry\'s values, and closes it', async () => {
        setProps(previewProp());
        render(<EntriesEdit />);
        const button = screen.getByRole('button', { name: 'Preview' });
        expect(button).toHaveAttribute('aria-pressed', 'false');
        expect(calls).toHaveLength(0);
        await userEvent.click(button);
        expect(await screen.findByRole('region', { name: 'Live preview' })).toBeInTheDocument();
        expect(calls[0]).toMatchObject({ method: 'POST', url: '/cp/preview', body: { collection: 'pages', entry: 'e1', slug: 'about', status: 'published', data: { title: 'About' } } });
        expect(button).toHaveAttribute('aria-pressed', 'true');
        await userEvent.click(screen.getByRole('button', { name: 'Close preview' }));
        expect(screen.queryByRole('region', { name: 'Live preview' })).not.toBeInTheDocument();
        await act(async () => {});
        expect(calls.at(-1)).toMatchObject({ method: 'DELETE', url: '/cp/preview/tok' });
    });

    it('toggles with Ctrl+Alt+P', async () => {
        setProps(previewProp());
        render(<EntriesEdit />);
        await userEvent.keyboard('{Control>}{Alt>}p{/Alt}{/Control}');
        expect(await screen.findByRole('region', { name: 'Live preview' })).toBeInTheDocument();
        await userEvent.keyboard('{Control>}{Alt>}p{/Alt}{/Control}');
        expect(screen.queryByRole('region', { name: 'Live preview' })).not.toBeInTheDocument();
    });
});

describe('what the browser remembers', () => {
    it('keeps whether the preview is open, the width, and the divider', async () => {
        setProps(previewProp());
        const first = render(<EntriesEdit />);
        await userEvent.click(screen.getByRole('button', { name: 'Preview' }));
        await userEvent.click(await screen.findByRole('button', { name: /Tablet/ }));
        screen.getByRole('separator').focus();
        await userEvent.keyboard('{ArrowLeft}');
        expect(JSON.parse(window.localStorage.getItem(storageKey)!)).toEqual({ open: true, width: 'tablet', split: 0.52 });
        first.unmount();

        // A new visit opens it as it was left.
        render(<EntriesEdit />);
        expect(await screen.findByRole('region', { name: 'Live preview' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: /Tablet/ })).toHaveAttribute('aria-pressed', 'true');
        expect(screen.getByRole('separator')).toHaveAttribute('aria-valuenow', '52');
    });

    it('remembers a closed preview', async () => {
        window.localStorage.setItem(storageKey, JSON.stringify({ open: true, width: 'full', split: 0.5 }));
        setProps(previewProp());
        render(<EntriesEdit />);
        await userEvent.click(await screen.findByRole('button', { name: 'Close preview' }));
        expect(JSON.parse(window.localStorage.getItem(storageKey)!).open).toBe(false);
    });

    it('does not open by itself on a narrow screen, though it remembers it was open', () => {
        stubWide(false);
        window.localStorage.setItem(storageKey, JSON.stringify({ open: true, width: 'phone', split: 0.4 }));
        setProps(previewProp());
        render(<EntriesEdit />);
        expect(screen.queryByRole('region', { name: 'Live preview' })).not.toBeInTheDocument();
        expect(calls).toHaveLength(0);
        expect(JSON.parse(window.localStorage.getItem(storageKey)!).open).toBe(true);
    });

    it('works when storage is unavailable', async () => {
        vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
            throw new DOMException('denied', 'SecurityError');
        });
        vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
            throw new DOMException('denied', 'SecurityError');
        });
        setProps(previewProp());
        render(<EntriesEdit />);
        await userEvent.click(screen.getByRole('button', { name: 'Preview' }));
        expect(await screen.findByRole('region', { name: 'Live preview' })).toBeInTheDocument();
    });

    it('ignores nonsense in storage', () => {
        window.localStorage.setItem(storageKey, '{"open":"yes","width":"huge","split":9}');
        setProps(previewProp());
        render(<EntriesEdit />);
        expect(screen.queryByRole('region', { name: 'Live preview' })).not.toBeInTheDocument();
    });
});

describe('the form beside the preview', () => {
    it('sends the form\'s new value, a moment after typing, without saving', async () => {
        vi.useFakeTimers({ shouldAdvanceTime: true });
        try {
            setProps(previewProp());
            render(<EntriesEdit />);
            await userEvent.click(screen.getByRole('button', { name: 'Preview' }));
            await screen.findByRole('region', { name: 'Live preview' });
            const input = screen.getByRole('textbox', { name: /Title/ });
            await userEvent.clear(input);
            await userEvent.type(input, 'Hello');
            expect(calls.filter((c) => c.method === 'PUT')).toHaveLength(0);
            await act(async () => {
                await vi.advanceTimersByTimeAsync(450);
            });
            const puts = calls.filter((c) => c.method === 'PUT');
            expect(puts).toHaveLength(1);
            expect(puts[0].body).toMatchObject({ data: { title: 'Hello' } });
        } finally {
            vi.useRealTimers();
        }
    });

    it('asks nothing of the server for a new entry until it has a title or a slug', async () => {
        setProps(previewProp());
        (state.props as { entry: unknown }).entry = null;
        render(<EntriesEdit />);
        await userEvent.click(screen.getByRole('button', { name: 'Preview' }));
        expect(await screen.findByText('Add a title or a slug to see a preview of this entry.')).toBeInTheDocument();
        expect(calls).toHaveLength(0);
        await userEvent.type(screen.getByRole('textbox', { name: /Title/ }), 'Hello');
        // The first letter starts the preview; the rest follow as updates.
        await vi.waitFor(() => expect(calls[0]).toMatchObject({ method: 'POST', body: { entry: null, data: { title: 'H' } } }));
        await vi.waitFor(() => expect(calls.at(-1)).toMatchObject({ method: 'PUT', body: { data: { title: 'Hello' } } }));
    });

    it('shows the editor\'s cards under the form while the preview is open', async () => {
        setProps(previewProp());
        render(<EntriesEdit />);
        await userEvent.click(screen.getByRole('button', { name: 'Preview' }));
        const aside = screen.getByRole('complementary', { name: 'Entry settings' });
        expect(aside.className).not.toContain('lg:sticky');
        expect(aside.parentElement?.className).not.toContain('grid-cols-[');
    });
});

describe('working copies', () => {
    function edit(overrides: Record<string, unknown> = {}) {
        setProps(previewProp({ available: false }));
        state.props.working_copy = {
            entry: { id: 'e1', slug: 'next', status: 'published', data: { title: 'New title' }, date: null },
            version: 'v1', publish_at: null, stale: false, can_publish: true,
            ...overrides,
        };
        render(<EntriesEdit />);
    }

    const url = '/cp/collections/pages/e1/working-copy';
    const save = () => userEvent.keyboard('{Control>}s{/Control}');

    it('schedules the first copy with the base version and local wall time', async () => {
        edit({ entry: null });
        await userEvent.click(screen.getByLabelText('Work on a copy'));
        const local = '2035-06-15T12:20';
        fireEvent.change(screen.getByLabelText(/Publish at/), { target: { value: local } });
        await save();
        expect(state.sent).toHaveBeenCalledWith(url, expect.objectContaining({
            version: 'v1', publish_at: new Date(local).toISOString(), data: { title: 'About' },
        }));
    });

    it('uses saved values and clears the schedule without changing the public URL', async () => {
        edit({ publish_at: '2035-06-15T12:20:00Z' });
        expect(screen.getByDisplayValue('New title')).toBeInTheDocument();
        expect(document.querySelector('a[href="/about"]')).not.toBeNull();
        await userEvent.click(screen.getByText('Clear time'));
        expect(screen.getByText('Publish now')).toBeDisabled();
        await save();
        expect(state.sent).toHaveBeenCalledWith(url, expect.objectContaining({ slug: 'next', publish_at: null }));
    });

    it('publishes only the saved version', async () => {
        edit();
        await userEvent.click(screen.getByText('Publish now'));
        expect(state.sent).toHaveBeenCalledWith(url + '/publish', { version: 'v1' });
    });

    it('blocks stale saves and asks before discarding', async () => {
        edit({ stale: true });
        await save();
        expect(screen.queryByText('Publish now')).toBeNull();
        vi.stubGlobal('confirm', vi.fn().mockReturnValueOnce(false).mockReturnValueOnce(true));
        await userEvent.click(screen.getByText('Discard working copy'));
        expect(state.sent).not.toHaveBeenCalled();
        await userEvent.click(screen.getByText('Discard working copy'));
        expect(state.sent).toHaveBeenCalledWith(url + '/discard', { version: 'v1' });
    });

    it('protects scheduled copies from changes by non-publishers', async () => {
        edit({ can_publish: false, publish_at: '2035-06-15T12:20:00Z' });
        expect(screen.getByText(/Only a publisher/)).toBeInTheDocument();
        expect(screen.queryByText('Discard working copy')).toBeNull();
        await save();
        expect(state.sent).not.toHaveBeenCalled();
    });

    it('restricts contributors to copy saves when publishing is unavailable', async () => {
        edit({ can_publish: false });
        expect(screen.queryByText('Publish now')).toBeNull();
        expect(screen.queryByLabelText(/Publish at/)).toBeNull();
        await save();
        expect(state.sent).toHaveBeenCalledWith(url, expect.objectContaining({ version: 'v1' }));
    });
});
