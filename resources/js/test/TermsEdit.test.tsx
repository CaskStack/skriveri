import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState, type ReactNode } from 'react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { field } from './fixtures';

// The page's props, and the smallest Inertia that lets the page render and keep form state.
const state = vi.hoisted(() => ({ props: {} as Record<string, unknown>, sent: vi.fn() }));

vi.mock('@inertiajs/react', () => ({
    Head: () => null,
    Link: ({ href, children }: { href: string; children: ReactNode }) => <a href={href}>{children}</a>,
    router: { on: () => () => {}, get: vi.fn(), post: vi.fn() },
    usePage: () => ({ props: state.props, url: '/cp/taxonomies/tags/go' }),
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
            put: (url: string) => state.sent(url, transform(data)),
            post: vi.fn(),
        };
    },
}));

import TermsEdit from '../pages/Terms/Edit';

const term = (title: string, summary: string) => ({
    slug: 'go', title, display: title, data: { summary }, stored: true, count: 1, url: null, created_at: null, updated_at: null,
});

beforeEach(() => {
    state.sent.mockClear();
    vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} })));
    state.props = {
        skriveri: { version: 'test', path: '/cp' },
        nav: { collections: [], taxonomies: [{ handle: 'tags', title: 'Tags' }] },
        errors: {},
        taxonomy: { handle: 'tags', title: 'Tags', route: null, blueprint: 'tag' },
        blueprint: { handle: 'tag', fields: [field('summary', 'text')] },
        term: term('Go', 'Simple.'),
        live_version: 'v1',
        entries: [],
        options: {},
        kept_sets: [],
    };
});

afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
});

it('sends the version it read and keeps the edits through a conflict', async () => {
    const user = userEvent.setup();
    const view = render(<TermsEdit />);
    const title = screen.getByLabelText('Title');
    await user.clear(title);
    await user.type(title, 'Go language');
    await user.click(screen.getByRole('button', { name: 'Save' }));
    expect(state.sent).toHaveBeenLastCalledWith('/cp/taxonomies/tags/go', { version: 'v1', title: 'Go language', data: { summary: 'Simple.' } });

    // Someone else changed the summary first.
    state.props = { ...state.props, live_version: 'v2', term: term('Go', 'Still simple.'), errors: { version_conflict: 'The saved version changed or is missing.' } };
    view.rerender(<TermsEdit />);
    expect(screen.getByRole('heading', { name: 'Review newer changes' })).toBeInTheDocument();
    expect(screen.getByLabelText('Title')).toHaveValue('Go language');
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    expect(screen.queryByRole('alert')).toBeNull();

    await user.click(screen.getByRole('button', { name: 'Apply changes to form' }));
    expect(screen.queryByRole('heading', { name: 'Review newer changes' })).toBeNull();
    state.props = { ...state.props, errors: {} };
    view.rerender(<TermsEdit />);
    await user.click(screen.getByRole('button', { name: 'Save' }));
    expect(state.sent).toHaveBeenLastCalledWith('/cp/taxonomies/tags/go', { version: 'v2', title: 'Go language', data: { summary: 'Still simple.' } });
});
