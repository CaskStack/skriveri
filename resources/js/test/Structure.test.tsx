import { fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { type Catalog, type Definition } from '../lib/structure';
import StructureIndex from '../pages/Structure/Index';

const state = vi.hoisted(() => ({ props: {} as Record<string, unknown> }));
const router = vi.hoisted(() => ({
    on: () => () => {},
    replaceProp: vi.fn((_name, _data, options) => options.onFinish()),
    reload: vi.fn(),
}));
vi.mock('@inertiajs/react', () => ({
    Head: () => null,
    Link: ({ children, href }: { children: ReactNode; href: string }) => <a href={href}>{children}</a>,
    router,
    usePage: () => ({ props: state.props, url: '/admin/structure' }),
}));

const seo: Definition = { kind: 'fieldset', title: 'SEO', handle: 'seo', fields: [{ handle: 'headline', type: 'text' }] };
const page: Definition = { kind: 'blueprint', title: 'Page', handle: 'page', imports: ['seo'], fields: [
    { handle: 'body', type: 'markdown', config: { custom: { preserved: true } } },
    { handle: 'photo', type: 'assets' },
] };
const catalog: Catalog = { version: 'v1', definitions: [seo, page], field_types: ['text', 'markdown', 'select', 'assets', 'group', 'replicator'] };
const request = vi.fn();
const saved = (definition: Definition) => request.mockResolvedValueOnce(Response.json({ ...catalog, version: 'v2', definitions: [...catalog.definitions, definition] }));
const payload = (index = 0) => JSON.parse(request.mock.calls[index][1].body);
const button = (name: string | RegExp) => screen.getByRole('button', { name });
const input = (name: string, value: string) => fireEvent.change(screen.getByRole('textbox', { name }), { target: { value } });
const click = (name: string | RegExp) => fireEvent.click(button(name));

beforeEach(() => {
    request.mockReset();
    vi.clearAllMocks();
    vi.stubGlobal('fetch', request);
    vi.stubGlobal('matchMedia', () => ({ matches: true, addEventListener() {}, removeEventListener() {} }));
    state.props = {
        skriveri: { path: '/admin', version: 'test' }, nav: { structure: true, collections: [] },
        errors: {}, structure: catalog,
    };
});

afterEach(() => {
    vi.unstubAllGlobals();
    document.head.querySelector('meta[name="csrf-token"]')?.remove();
});

describe('Structure', () => {
    it('shows the sidebar link only when the server supplies the ability', () => {
        const { rerender } = render(<StructureIndex />);
        expect(screen.getByRole('link', { name: 'Structure' })).toHaveAttribute('href', '/admin/structure');
        state.props.nav = { collections: [] };
        rerender(<StructureIndex />);
        expect(screen.queryByRole('link', { name: 'Structure' })).toBeNull();
    });

    it('creates a fieldset, then imports its handle into a blueprint using the refreshed version', async () => {
        const meta = document.createElement('meta');
        meta.name = 'csrf-token';
        meta.content = 'token';
        document.head.appendChild(meta);
        render(<StructureIndex />);
        click('Fieldsets');
        click('New fieldset');
        input('Title', 'Related links');
        click('Add field');
        expect(screen.getByLabelText('Field label')).toHaveFocus();
        input('Field label', 'Link text');
        fireEvent.change(screen.getByLabelText('Maximum characters'), { target: { value: '60' } });
        fireEvent.click(screen.getByLabelText('Required'));
        const links = { kind: 'fieldset', handle: 'related_links', title: 'Related links', fields: [
            { handle: 'link_text', display: 'Link text', type: 'text', required: true, config: { max_length: 60 } },
        ] } satisfies Definition;
        saved(links);
        click('Create fieldset');
        expect(await screen.findByText('Saved “Related links”.')).toBeVisible();
        expect(request).toHaveBeenCalledWith('/admin/structure', expect.objectContaining({
            method: 'POST', headers: expect.objectContaining({ 'X-CSRF-TOKEN': 'token' }),
        }));
        expect(payload()).toEqual({ version: 'v1', create: true, definition: links });
        click('Blueprints');
        click('New blueprint');
        input('Title', 'Articles');
        for (const handle of ['related_links', 'seo']) {
            fireEvent.change(screen.getByLabelText('Import fieldset'), { target: { value: handle } });
            click('Import');
        }
        expect(screen.getByText('link_text')).toBeVisible();
        fireEvent.click(within(screen.getByRole('group', { name: 'Order or remove seo' })).getByRole('button', { name: 'Move up' }));
        const articles = { kind: 'blueprint', title: 'Articles', handle: 'articles', imports: ['seo', 'related_links'] } satisfies Definition;
        saved(articles);
        click('Create blueprint');
        expect(await screen.findByText('Saved “Articles”.')).toBeVisible();
        expect(payload(1)).toEqual({ version: 'v2', create: true, definition: articles });
    });

    it('moves fields by keyboard, preserves unknown settings and leaves imports separate', async () => {
        const user = userEvent.setup();
        render(<StructureIndex />);
        click('Edit page');
        expect(screen.getByLabelText('Handle')).toHaveAttribute('readonly');
        within(screen.getByRole('group', { name: 'Order or remove photo' })).getByRole('button', { name: 'Move up' }).focus();
        await user.keyboard('{Enter}');
        expect(screen.getByRole('status')).toHaveTextContent('Moved “photo”');
        request.mockResolvedValueOnce(Response.json(catalog));
        click('Save blueprint');
        await screen.findByText('Saved “Page”.');
        expect(payload()).toEqual({ version: 'v1', definition: { ...page, fields: [...page.fields!].reverse() } });
    });

    it('edits nested replicator fields, retaining the draft on invalid content and conflicting versions', async () => {
        render(<StructureIndex />);
        click('New blueprint');
        input('Title', 'Stories');
        click('Add field');
        input('Field label', 'Blocks');
        fireEvent.change(screen.getByLabelText('Field type'), { target: { value: 'replicator' } });
        click('Add block');
        input('Block label', 'Heading');
        fireEvent.click(screen.getAllByRole('button', { name: 'Add field' })[0]);
        fireEvent.change(screen.getAllByRole('textbox', { name: 'Field label' })[1], { target: { value: 'Headline' } });
        const leave = new Event('beforeunload', { cancelable: true });
        window.dispatchEvent(leave);
        expect(leave.defaultPrevented).toBe(true);
        request.mockResolvedValueOnce(Response.json({ message: 'Invalid settings' }, { status: 422 }));
        click('Create blueprint');
        expect(await screen.findByRole('alert')).toHaveTextContent('Invalid settings');
        expect(payload().definition.fields[0].sets).toEqual([{
            handle: 'heading', display: 'Heading', fields: [{ handle: 'headline', display: 'Headline', type: 'text' }],
        }]);
        request.mockResolvedValueOnce(Response.json({ code: 'structure_conflict', message: 'Version changed' }, { status: 409 }));
        click('Create blueprint');
        expect(await screen.findByRole('alert')).toHaveTextContent('Version changed');
        expect(screen.getByDisplayValue('Headline')).toBeVisible();
        expect(button('Create blueprint')).toBeDisabled();
        expect(button('reload the latest version')).toBeVisible();
    });

    it('refuses duplicate handles, collisions with imported fields and unsafe numeric settings before sending', () => {
        state.props.structure = { ...catalog, definitions: [...catalog.definitions, {
            kind: 'blueprint', title: 'Large', handle: 'large', fields: [{ handle: 'counter', type: 'integer', config: { max: 2 ** 60 } }],
        }] };
        render(<StructureIndex />);
        click('New blueprint');
        input('Title', 'Page');
        click('Create blueprint');
        expect(screen.getByRole('alert')).toHaveTextContent('already taken');
        input('Title', 'Stories');
        fireEvent.change(screen.getByLabelText('Import fieldset'), { target: { value: 'seo' } });
        click('Import');
        click('Add field');
        input('Field label', 'Headline');
        expect(screen.getByLabelText('Field handle')).toHaveValue('headline_2');
        input('Field handle', 'headline');
        click('Create blueprint');
        expect(screen.getByRole('alert')).toHaveTextContent('more than once');
        vi.stubGlobal('confirm', () => true);
        click('Cancel');
        click('Edit large');
        input('Title', 'Large numbers');
        click('Save blueprint');
        expect(screen.getByRole('alert')).toHaveTextContent('too large');
        expect(request).not.toHaveBeenCalled();
    });

    it('shares the form builder’s options editor and confirms field removal', async () => {
        render(<StructureIndex />);
        click('Edit page');
        const confirm = vi.fn().mockReturnValueOnce(false).mockReturnValueOnce(true);
        vi.stubGlobal('confirm', confirm);
        click('Remove photo');
        expect(button('Remove photo')).toBeVisible();
        click('Remove photo');
        expect(screen.queryByRole('button', { name: 'Remove photo' })).toBeNull();
        click('Add field');
        input('Field label', 'Style');
        fireEvent.change(screen.getByRole('combobox', { name: 'Field type' }), { target: { value: 'select' } });
        click('Add option');
        input('Label of option 1', 'Medium');
        fireEvent.click(screen.getByRole('switch', { name: 'Allow multiple choices' }));
        request.mockResolvedValueOnce(Response.json(catalog));
        click('Save blueprint');
        await screen.findByText('Saved “Page”.');
        expect(payload().definition.fields).toEqual([page.fields![0], {
            handle: 'style', type: 'select', display: 'Style',
            config: { options: [{ value: 'medium', label: 'Medium' }], multiple: true },
        }]);
    });

    it('edits collection sorting, preserves site membership and supports creating global sets', async () => {
        const collection = { kind: 'collection', title: 'News', handle: 'news', blueprint: 'page', sites: ['en'], sort: [{ field: 'date', dir: 'desc' }] };
        const refreshed = { ...catalog, definitions: [...catalog.definitions, collection] };
        state.props.structure = refreshed;
        render(<StructureIndex />);
        click('Collections');
        click('Edit news');
        input('Public route', '/news/{slug}');
        fireEvent.click(screen.getByLabelText('Use publication dates'));
        click('Add sort field');
        expect(screen.getByLabelText('Sort field 2')).toHaveValue('headline');
        fireEvent.change(screen.getByLabelText('Sort field 2'), { target: { value: 'slug' } });
        fireEvent.change(screen.getByLabelText('Sort direction 2'), { target: { value: 'desc' } });
        request.mockResolvedValueOnce(Response.json(refreshed));
        click('Save collection');
        await screen.findByText('Saved “News”.');
        expect(payload().definition).toEqual({
            ...collection, dated: true, route: '/news/{slug}', sort: [...collection.sort, { field: 'slug', dir: 'desc' }],
        });
        expect(router.reload).toHaveBeenCalledWith({ only: ['nav'] });
        click('Global sets');
        click('New global set');
        input('Title', 'Brand');
        fireEvent.change(screen.getByLabelText('Blueprint'), { target: { value: 'page' } });
        fireEvent.click(screen.getByLabelText('Record revisions'));
        fireEvent.change(screen.getByLabelText('Revisions to keep'), { target: { value: '0' } });
        request.mockResolvedValueOnce(Response.json(refreshed));
        click('Create global set');
        await screen.findByText('Saved “Brand”.');
        expect(payload(1).definition).toEqual({ kind: 'global', handle: 'brand', title: 'Brand', blueprint: 'page', revisions: true, revisions_keep: 0 });
    });
});
