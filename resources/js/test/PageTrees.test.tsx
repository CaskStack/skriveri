import { fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import EntriesIndex from '../pages/Entries/Index';
import PageTreeEdit from '../pages/PageTrees/Edit';
import { canMove, move } from '../lib/tree';

const form = vi.hoisted(() => ({ errors: {}, transform: vi.fn(), put: vi.fn() }));
const state = vi.hoisted(() => ({ props: {} as Record<string, unknown> }));
vi.mock('@inertiajs/react', () => ({
    Head: () => null,
    Link: ({ children, href, ...rest }: { children: ReactNode; href: string }) => <a href={href} {...rest}>{children}</a>,
    router: { on: () => () => {} },
    useForm: () => form,
    usePage: () => ({ props: state.props, url: '/admin/collections/pages/tree' }),
}));

const page = (entry: string) => ({ entry, title: entry, slug: entry.toLowerCase(), status: 'published', children: [] });
const control = (title: string, name: string) =>
    within(screen.getByRole('group', { name: 'Move ' + title })).getByRole('button', { name });
const save = () => screen.getByRole('button', { name: 'Save tree' });

beforeEach(() => {
    vi.clearAllMocks();
    vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: true, addEventListener() {}, removeEventListener() {} })));
    state.props = {
        skriveri: { path: '/admin', version: 'test' },
        nav: { collections: [] },
        errors: {}, can_edit: true,
        collection: { handle: 'pages', title: 'Pages', tree: true },
        items: [page('Home'), { ...page('About'), children: [{ ...page('Team'), status: 'draft' }] }],
    };
});
afterEach(() => vi.unstubAllGlobals());

describe('Collection page trees', () => {
    it('links from the entries list only for an opted-in collection', () => {
        Object.assign(state.props, { entries: [], filters: {}, pagination: { page: 1, per_page: 10, total: 0 } });
        const view = render(<EntriesIndex />);
        expect(screen.getByRole('link', { name: 'Page tree' })).toHaveAttribute('href', '/admin/collections/pages/tree');
        state.props.collection = { handle: 'posts', title: 'Posts' };
        view.rerender(<EntriesIndex />);
        expect(screen.queryByRole('link', { name: 'Page tree' })).toBeNull();
    });

    it('moves the entire subtree by keyboard, updates paths and submits only IDs and children', async () => {
        const user = userEvent.setup();
        render(<PageTreeEdit />);
        expect(save()).toBeDisabled();
        control('About', 'Indent').focus();
        await user.keyboard('{Enter}');
        expect(screen.getByText('Level 3 · home/about/team')).toBeInTheDocument();
        expect(screen.getByRole('status')).toHaveTextContent('level 2');
        expect(window.dispatchEvent(new Event('beforeunload', { cancelable: true }))).toBe(false);
        await user.click(save());
        expect(form.put).toHaveBeenCalledWith('/admin/collections/pages/tree', expect.anything());
        expect(form.transform.mock.calls[0][0]()).toEqual({
            items: [{ entry: 'Home', children: [{ entry: 'About', children: [{ entry: 'Team', children: [] }] }] }],
        });
        await user.click(control('About', 'Outdent'));
        expect(save()).toBeDisabled();
        expect(window.dispatchEvent(new Event('beforeunload', { cancelable: true }))).toBe(true);
    });

    it('refuses a drop inside a descendant and allows a drop before a sibling', () => {
        render(<PageTreeEdit />);
        const [home, about, team] = within(screen.getByRole('list', { name: 'Pages' })).getAllByRole('listitem');
        const dataTransfer = { setData: vi.fn() };
        const drag = () => fireEvent.dragStart(about.querySelector('[draggable]')!, { dataTransfer });
        drag();
        fireEvent.drop(team, { dataTransfer });
        expect(save()).toBeDisabled();
        drag();
        fireEvent.drop(home, { dataTransfer });
        expect(save()).toBeEnabled();
        expect(screen.getByRole('status')).toHaveTextContent('position 1');
    });

    it('shows viewers the hierarchy and draft status without controls', () => {
        state.props.can_edit = false;
        render(<PageTreeEdit />);
        expect(screen.getByText('Level 2 · about/team')).toBeInTheDocument();
        expect(screen.getByText('Draft')).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: /Save tree|Indent|Outdent|Move up/ })).toBeNull();
    });

    it('permits sixteen levels and more than five hundred pages', () => {
        const rows = [...Array.from({ length: 501 }, () => ({ depth: 1 })), ...Array.from({ length: 15 }, (_, i) => ({ depth: i + 1 }))];
        const nested = move(rows, 501, 'indent', 16);
        expect(nested.at(-1)?.depth).toBe(16);
        expect(canMove(nested, 500, 'indent', 16)).toBe(false);
    });
});
