import { fireEvent, render, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import EntriesIndex from '../pages/Entries/Index';

const state = vi.hoisted(() => ({ props: {} as Record<string, unknown>, get: vi.fn() }));
vi.mock('@inertiajs/react', () => ({
    Head: () => null,
    Link: ({ children, href, ...rest }: { children: ReactNode; href: string; preserveScroll?: boolean }) => {
        const { preserveScroll, ...attrs } = rest;
        return <a href={href} {...attrs}>{children}</a>;
    },
    router: { on: () => () => {}, get: state.get },
    usePage: () => ({ props: state.props, url: '/admin/collections/blog' }),
}));

beforeEach(() => {
    vi.clearAllMocks();
    vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: true, addEventListener() {}, removeEventListener() {} })));
    state.props = {
        skriveri: { path: '/admin', version: 'test' },
        nav: { collections: [] }, errors: {},
        collection: { handle: 'blog', title: 'Blog' },
        entries: [], filters: { search: 'garden', status: 'draft', full_text: true },
        pagination: { page: 2, per_page: 25, total: 60 },
    };
});
afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
});

it('keeps full text in pagination and status changes, resetting the page on filter changes', () => {
    render(<EntriesIndex />);
    const checkbox = screen.getByRole('checkbox', { name: 'Full text' });
    expect(checkbox).toBeChecked();
    const url = new URL(screen.getByRole('link', { name: 'Next page' }).getAttribute('href')!, 'https://example.test');
    expect(Object.fromEntries(url.searchParams)).toEqual({ search: 'garden', status: 'draft', full_text: '1', page: '3' });
    fireEvent.click(screen.getByRole('button', { name: 'Published' }));
    expect(state.get).toHaveBeenCalledWith('/admin/collections/blog', { search: 'garden', status: 'published', full_text: '1' }, expect.anything());
    fireEvent.click(checkbox);
    expect(state.get).toHaveBeenLastCalledWith('/admin/collections/blog', { search: 'garden', status: 'draft' }, expect.anything());
});

it('combines an unsubmitted query with a mode switch and cancels the pending search', () => {
    vi.useFakeTimers();
    state.props.filters = { search: '', status: '' };
    render(<EntriesIndex />);
    const checkbox = screen.getByRole('checkbox', { name: 'Full text' });
    expect(checkbox).not.toBeChecked();
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: '  winter garden ' } });
    fireEvent.click(checkbox);
    vi.advanceTimersByTime(350);
    expect(state.get).toHaveBeenCalledTimes(1);
    expect(state.get).toHaveBeenCalledWith('/admin/collections/blog', { search: 'winter garden', full_text: '1' }, expect.anything());
});
