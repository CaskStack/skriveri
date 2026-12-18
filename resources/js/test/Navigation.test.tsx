import { act, fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { move } from '../lib/tree';
import { itemsFrom, problem, rowsFrom, type MenuItem } from '../lib/navigation';
import NavigationEdit from '../pages/Navigation/Edit';
import NavigationIndex from '../pages/Navigation/Index';

const form = vi.hoisted(() => ({
    errors: {} as Record<string, string>, transform: vi.fn(), put: vi.fn(), post: vi.fn(), delete: vi.fn(), clearErrors: vi.fn(),
}));
const state = vi.hoisted(() => ({ props: {} as Record<string, unknown> }));
vi.mock('@inertiajs/react', () => ({
    Head: () => null,
    Link: ({ children, href }: { children: ReactNode; href: string }) => <a href={href}>{children}</a>,
    router: { on: () => () => {} },
    useForm: () => form,
    usePage: () => ({ props: state.props, url: '/admin/navigation' }),
}));

const search = vi.hoisted(() => vi.fn());
vi.mock('../lib/entries', () => ({ entriesApi: () => ({ search }) }));

const link = (label: string, children?: MenuItem[]): MenuItem => ({ label, url: '/' + label, ...(children ? { children } : {}) });
const button = (name: string) => screen.getByRole('button', { name });

afterEach(() => vi.useRealTimers());

beforeEach(() => {
    vi.clearAllMocks();
    form.errors = {};
    search.mockResolvedValue({ entries: [{ id: 'a', title: 'About', slug: 'about' }] });
    vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: true, addEventListener() {}, removeEventListener() {} })));
    state.props = {
        skriveri: { path: '/admin', version: 'test' },
        nav: { navigation: true, collections: [{ handle: 'pages', title: 'Pages' }, { handle: 'posts', title: 'Posts' }] },
        errors: {}, creating: false, can_edit: true, can_delete: true,
        menu: { handle: 'main', title: 'Main', items: [link('One'), link('Two')] },
        live_version: 'v1',
        entries: [{ id: 'a', title: 'About', collection: 'pages', slug: 'about' }],
    };
});

describe('Menu branches', () => {
    it('keeps nested links together and refuses dropping into a descendant', () => {
        const a = link('A', [link('B')]);
        const rows = rowsFrom([a, link('C')]);
        expect(move(rows, 0, { at: 1, after: false })).toBe(rows);
        expect(itemsFrom(move(rows, 0, { at: 2, after: true }))).toEqual([link('C'), a]);
        expect(itemsFrom(move(rows, 2, 'indent'))).toEqual([link('A', [link('B'), link('C')])]);
        expect(itemsFrom(move(rows, 1, 'outdent'))).toEqual([link('A'), link('B'), link('C')]);
    });

    it('checks the entire subtree against the depth limit', () => {
        let branch = link('leaf');
        for (let i = 0; i < 7; i++) branch = link(String(i), [branch]);
        const rows = rowsFrom([link('A'), branch]);
        expect(move(rows, 1, 'indent')).toBe(rows);
        expect(move(rows, 0, { at: 8, after: false })[7].depth).toBe(8);
    });

    it('rejects invalid extra fields', () => {
        const row = rowsFrom([link('A')])[0];
        for (const extra of ['null', '[]', '{', '{"value":9007199254740993}']) {
            expect(problem({ ...row, extra })).toBeTruthy();
        }
    });
});

describe('Navigation panel', () => {
    it('honors the panel path and creation permission', () => {
        state.props.menus = [{ handle: 'main', title: 'Main' }];
        render(<NavigationIndex />);
        expect(screen.getByRole('link', { name: /Main/ })).toHaveAttribute('href', '/admin/navigation/main/edit');
        expect(screen.queryByText('New menu')).toBeNull();
    });

    it('searches a collection with a debounce and picks an entry', async () => {
        vi.useFakeTimers({ shouldAdvanceTime: true });
        const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) });
        Object.assign(state.props, { creating: true, menu: { title: '', handle: '', items: [] } });
        render(<NavigationEdit />);
        await user.click(button('Add link'));
        await user.selectOptions(screen.getByRole('combobox', { name: 'Link to' }), 'entry');
        expect(search).not.toHaveBeenCalled();
        await act(() => vi.advanceTimersByTimeAsync(200));
        expect(search).toHaveBeenCalledTimes(1);
        expect(search).toHaveBeenLastCalledWith('pages', { q: '', limit: 20 }, expect.anything());

        await user.type(screen.getByLabelText('Search entries'), 'abo');
        expect(search).toHaveBeenCalledTimes(1);
        await act(() => vi.advanceTimersByTimeAsync(200));
        expect(search).toHaveBeenCalledTimes(2);
        expect(search).toHaveBeenLastCalledWith('pages', { q: 'abo', limit: 20 }, expect.anything());

        await user.selectOptions(screen.getByLabelText('Collection'), 'posts');
        await act(() => vi.advanceTimersByTimeAsync(200));
        expect(search).toHaveBeenLastCalledWith('posts', { q: 'abo', limit: 20 }, expect.anything());

        await user.selectOptions(screen.getByLabelText('Choose an entry'), 'a');
        expect(screen.getByText('About', { selector: 'span.text-muted' })).toBeInTheDocument();
        await user.click(button('Create menu'));
        expect(form.post).not.toHaveBeenCalled();
    });

    it('creates an entry link with a suggested handle and extra fields', async () => {
        vi.useFakeTimers({ shouldAdvanceTime: true });
        const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) });
        Object.assign(state.props, { creating: true, menu: { title: '', handle: '', items: [] } });
        render(<NavigationEdit />);
        await user.type(screen.getByLabelText('Title'), 'Top bar');
        await user.click(button('Add link'));
        await user.selectOptions(screen.getByRole('combobox', { name: 'Link to' }), 'entry');
        await act(() => vi.advanceTimersByTimeAsync(200));
        await user.selectOptions(screen.getByLabelText('Choose an entry'), 'a');
        const fields = screen.getByLabelText('Extra fields (JSON)');
        await user.type(fields, 'null');
        await user.click(button('Create menu'));
        expect(form.post).not.toHaveBeenCalled();
        expect(screen.getByRole('alert')).toHaveTextContent('JSON object');
        fireEvent.change(fields, { target: { value: '{"badge":"New"}' } });
        await user.click(button('Create menu'));
        expect(form.post).toHaveBeenCalledWith('/admin/navigation', expect.anything());
        expect(form.transform.mock.calls[0][0]()).toEqual({
            title: 'Top bar', handle: 'top-bar', items: [{ entry: 'a', data: { badge: 'New' } }],
        });
    });

    it('nests with the keyboard and only deletes after confirmation', async () => {
        const user = userEvent.setup();
        render(<NavigationEdit />);
        const group = screen.getByRole('group', { name: 'Move or remove Two' });
        within(group).getByRole('button', { name: 'Indent' }).focus();
        await user.keyboard('{Enter}');
        await user.click(button('Save menu'));
        expect(form.transform.mock.calls[0][0]().items).toEqual([link('One', [link('Two')])]);
        expect(form.put).toHaveBeenCalledWith('/admin/navigation/main', expect.anything());
        await user.click(button('Delete menu'));
        expect(form.delete).not.toHaveBeenCalled();
        await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Delete menu' }));
        expect(form.delete).toHaveBeenCalledWith('/admin/navigation/main', expect.anything());
    });

    it('drags a link before another and warns before losing a change', async () => {
        const user = userEvent.setup();
        const { container } = render(<NavigationEdit />);
        const links = container.querySelectorAll('ol li.sk-card');
        const dataTransfer = { setData: vi.fn() };
        fireEvent.dragStart(links[1].querySelector('[draggable]')!, { dataTransfer });
        fireEvent.dragOver(links[0], { dataTransfer });
        fireEvent.drop(links[0], { dataTransfer });
        const leave = new Event('beforeunload', { cancelable: true });
        window.dispatchEvent(leave);
        expect(leave.defaultPrevented).toBe(true);
        await user.click(button('Save menu'));
        expect(form.transform.mock.calls[0][0]().items).toEqual([link('Two'), link('One')]);
    });

    it('sends the version it read and keeps the edits through a conflict', async () => {
        const user = userEvent.setup();
        const view = render(<NavigationEdit />);
        await user.clear(screen.getByLabelText('Title'));
        await user.type(screen.getByLabelText('Title'), 'Primary');
        await user.click(button('Save menu'));
        expect(form.transform.mock.calls[0][0]()).toMatchObject({ version: 'v1', title: 'Primary' });

        // Someone else added a link first: the save comes back with a conflict and the newer menu.
        form.errors = { version_conflict: 'The saved version changed or is missing.' };
        state.props = { ...state.props, live_version: 'v2', menu: { handle: 'main', title: 'Main', items: [link('One'), link('Two'), link('Three')] } };
        view.rerender(<NavigationEdit />);
        expect(screen.getByRole('heading', { name: 'Review newer changes' })).toBeInTheDocument();
        expect(screen.getByLabelText('Title')).toHaveValue('Primary');
        expect(button('Save menu')).toBeDisabled();
        expect(screen.queryByText('The saved version changed or is missing.')).toBeNull();

        await user.click(button('Apply changes to form'));
        expect(screen.queryByRole('heading', { name: 'Review newer changes' })).toBeNull();
        expect(screen.getByLabelText('Title')).toHaveValue('Primary');
        await user.click(button('Save menu'));
        expect(form.transform.mock.calls.at(-1)![0]()).toEqual({
            version: 'v2', handle: 'main', title: 'Primary', items: [link('One'), link('Two'), link('Three')],
        });
    });

    it('offers no write controls for viewers', () => {
        Object.assign(state.props, { can_edit: false, can_delete: false });
        render(<NavigationEdit />);
        expect(screen.getByLabelText('Title')).toHaveAttribute('readonly');
        expect(screen.queryByRole('button', { name: /Save menu|Add link|Move down|Delete menu/ })).toBeNull();
    });
});
