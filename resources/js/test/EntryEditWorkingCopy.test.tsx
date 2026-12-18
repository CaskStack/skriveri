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


const entry = (title: string) => ({ id: 'e1', slug: 'about', status: 'published', date: null, scheduled: false, data: { title } });
const copyProp = (version: string, title: string) => ({ version, entry: entry(title), publish_at: null, stale: false, can_publish: true });

function setProps() {
    state.props = {
        skriveri: { version: 'test', path: '/cp' },
        nav: { collections: [{ handle: 'pages', title: 'Pages' }] },
        errors: {},
        collection: { handle: 'pages', title: 'Pages', dated: false, route: '/{slug}', blueprint: 'page' },
        blueprint: { handle: 'page', fields: [field('title', 'text', { required: true })] },
        entry: entry('About'),
        live_version: 'live1',
        options: {},
        preview: { available: false, reason: null },
        working_copy: copyProp('c1', 'Copy one'),
    };
}

beforeEach(() => {
    window.localStorage.clear();
    state.sent.mockClear();
    vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} })));
});

afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
});

it('lets an editor resolve a working-copy conflict in place and retry with the new version', async () => {
    setProps();
    const view = render(<EntriesEdit />);
    const title = document.getElementById('field-title') as HTMLInputElement;
    await userEvent.clear(title);
    await userEvent.type(title, 'My edit');

    // Another editor saved the copy; the failed save returns fresh props.
    state.props = { ...state.props, working_copy: copyProp('c2', 'Copy one'), errors: { working_copy: 'The entry or working copy changed since this form opened. Review it on this page; your edits stay in the form.' } };
    view.rerender(<EntriesEdit />);
    expect(screen.getByRole('heading', { name: 'Review newer changes' })).toBeInTheDocument();
    for (const b of screen.getAllByRole('button', { name: 'Save working copy' })) expect(b).toBeDisabled();
    expect((document.getElementById('field-title') as HTMLInputElement).value).toBe('My edit');

    await userEvent.click(screen.getByRole('button', { name: 'Apply changes to form' }));
    expect(screen.queryByRole('heading', { name: 'Review newer changes' })).not.toBeInTheDocument();
    expect((document.getElementById('field-title') as HTMLInputElement).value).toBe('My edit');
    await userEvent.click(screen.getAllByRole('button', { name: 'Save working copy' })[0]);
    expect(state.sent).toHaveBeenCalledWith('/cp/collections/pages/e1/working-copy', expect.objectContaining({ version: 'c2' }));
});

it('shows a copy that went stale under the live entry, keeping the form and offering discard', async () => {
    setProps();
    const view = render(<EntriesEdit />);
    const title = document.getElementById('field-title') as HTMLInputElement;
    await userEvent.clear(title);
    await userEvent.type(title, 'My edit');
    for (const b of screen.getAllByRole('button', { name: 'Save working copy' })) expect(b).toBeEnabled();

    // Someone saved the live entry: the same copy version comes back stale.
    state.props = { ...state.props, working_copy: { ...copyProp('c1', 'Copy one'), stale: true }, errors: { working_copy: 'The entry or working copy changed since this form opened. Review it on this page; your edits stay in the form.' } };
    view.rerender(<EntriesEdit />);
    expect(await screen.findByText(/The published entry changed/)).toBeInTheDocument();
    for (const b of screen.getAllByRole('button', { name: 'Save working copy' })) expect(b).toBeDisabled();
    expect(screen.getByRole('button', { name: /Discard/ })).toBeInTheDocument();
    expect((document.getElementById('field-title') as HTMLInputElement).value).toBe('My edit');
});
