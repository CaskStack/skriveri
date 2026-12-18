import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { FieldChange, RevisionShow } from '../types';
import { HistoryPanel, RevisionDialog } from './History';

vi.mock('../lib/revisions', async (importOriginal) => ({ ...(await importOriginal<typeof import('../lib/revisions')>()), fetchRevision: vi.fn(), fetchHistory: vi.fn(), restoreRevision: vi.fn() }));
import { fetchHistory, fetchRevision, restoreRevision } from '../lib/revisions';

const revision = { id: 'r1', subject: { type: 'entry', collection: 'pages', id: 'e1' }, action: 'updated', created_at: '2026-03-01T10:00:00Z', actor: { id: 'u1', name: 'Ann' }, message: null, title: 'Home' };

function show(changes: FieldChange[]): RevisionShow {
    return {
        revision: { ...revision, snapshot: { data: {} } },
        diff: { revision, against: 'current', older: { id: 'r1', current: false, created_at: null }, newer: { id: null, current: true, created_at: null }, changes },
        can_restore: false,
        edit_url: '/cp/collections/pages/e1',
    } as unknown as RevisionShow;
}

async function open(changes: FieldChange[]) {
    vi.mocked(fetchRevision).mockResolvedValue(show(changes));
    render(<RevisionDialog base="/cp" id="r1" onClose={() => {}} />);
    await screen.findByText(/fields? differ/);
}

/** The labels of a value's keys, without the Before and After headings. */
const keyLabels = () =>
    screen
        .getAllByRole('term')
        .map((t) => t.textContent)
        .filter((t) => t !== 'Before' && t !== 'After');

const change = (extra: Partial<FieldChange>): FieldChange => ({ field: 'blocks', change: 'changed', old: null, new: null, label: 'Blocks', type: 'replicator', ...extra });

describe('History value rendering', () => {
    it('lists the keys of a set in the order received, without sorting them', async () => {
        // type first, enabled second, then the blueprint's order (zeta before alpha), as the contract says.
        const set = { type: 'image', enabled: false, zeta: 'last in the alphabet', alpha: 'first in the alphabet', mid: 'between' };
        await open([change({ old: [], new: [set] })]);
        expect(keyLabels()).toEqual(['Type:', 'Visibility:', 'Zeta:', 'Alpha:', 'Mid:']);
    });

    it('keeps a group\'s fields in the blueprint order as sent', async () => {
        await open([change({ type: 'group', label: 'Seo', field: 'seo', old: { title: 'T', description: 'D' }, new: { description: 'D2', title: 'T2' } })]);
        const terms = keyLabels();
        // Before is listed in its own order and After in its own; neither is sorted.
        expect(terms).toEqual(['Title:', 'Description:', 'Description:', 'Title:']);
    });

    it('reads enabled: false in a set\'s value as "Hidden on the site"', async () => {
        await open([change({ old: [], new: [{ type: 'quote', enabled: false, text: 'x' }] })]);
        const visibility = screen.getByText('Visibility:');
        expect(visibility.nextElementSibling).toHaveTextContent('Hidden on the site');
        expect(screen.queryByText('false')).not.toBeInTheDocument();
    });

    it('reads a visibility change of a set as Hidden or Shown on the site, not as a stale field', async () => {
        const visibility: FieldChange = { field: 'blocks.0.enabled', change: 'changed', old: true, new: false, label: 'enabled', type: null, path_label: 'Blocks › 1st set (Image) › enabled' };
        const item: FieldChange = { field: 'blocks.0', change: 'changed', old: {}, new: {}, label: '1st set (Image)', type: 'set', path_label: 'Blocks › 1st set (Image)', children: [visibility] };
        await open([change({ children: [item] })]);
        expect(screen.getByText('Visibility')).toBeInTheDocument();
        expect(screen.queryByText(/no longer in the blueprint/)).not.toBeInTheDocument();
        const [beforeCell, afterCell] = ['Before', 'After'].map((t) => screen.getByText(t).nextElementSibling as HTMLElement);
        expect(beforeCell).toHaveTextContent('Shown on the site');
        expect(afterCell).toHaveTextContent('Hidden on the site');
        expect(within(afterCell).queryByText('false')).not.toBeInTheDocument();
    });

    it('shows a toggle as On or Off and drops empty values from a row', async () => {
        await open([change({ type: 'grid', old: [], new: [{ a: '', b: [], c: null, d: true, e: 'x' }] })]);
        expect(keyLabels()).toEqual(['D:', 'E:']);
        expect(screen.getByText('On')).toBeInTheDocument();
    });
});

describe('History list items compared by content', () => {
    const item = (extra: Partial<FieldChange>): FieldChange => ({ field: 'blocks.0', change: 'changed', old: { type: 'text' }, new: { type: 'text' }, label: '1st set (Text)', type: 'set', ...extra });
    const list = (children: FieldChange[]) => change({ old: [], new: [], children, summary: { old: '3 sets', new: '2 sets' } });

    it('words a removed block with where it was, and calls it a block', async () => {
        await open([list([item({ field: 'blocks.2', change: 'removed', new: null, label: '3rd set (Text)', position: 2, old_position: 2, new_position: null })])]);
        expect(screen.getByText('Removed (was 3rd)')).toBeInTheDocument();
        expect(screen.getByText('3rd block (Text)')).toBeInTheDocument();
        expect(screen.queryByText(/\bset\b/)).not.toBeInTheDocument();
    });

    it('words an added block with its position', async () => {
        await open([list([item({ field: 'blocks.3', change: 'added', old: null, label: '4th set (Text)', position: 3, old_position: null, new_position: 3 })])]);
        expect(screen.getByText('Added as 4th')).toBeInTheDocument();
    });

    it('words a moved block, once, with where it was and where it is', async () => {
        const moved = { type: 'quote', quote: 'Q' };
        await open([list([item({ field: 'blocks.1', change: 'moved', old: moved, new: moved, label: '2nd set (Quote)', position: 1, old_position: 4, new_position: 1 })])]);
        expect(screen.getByText('Moved from 5th to 2nd')).toBeInTheDocument();
        // No before and after: it did not change.
        expect(screen.queryByText('Before')).not.toBeInTheDocument();
    });

    it('shows a changed block with before and after, and where it was when it shifted', async () => {
        await open([list([item({ field: 'blocks.1', old: { type: 'text', body: 'old' }, new: { type: 'text', body: 'new' }, label: '2nd set (Text)', position: 1, old_position: 3, new_position: 1 })])]);
        expect(screen.getByText('Changed (was 4th)')).toBeInTheDocument();
        expect(screen.getByText('Before')).toBeInTheDocument();
        expect(screen.getByText('After')).toBeInTheDocument();
    });

    it('lists a removed and an added item that share a field, each once, and no longer says lists are compared by position', async () => {
        const removed = item({ field: 'blocks.1', change: 'removed', new: null, label: '2nd set (Text)', position: 1, old_position: 1, new_position: null });
        const added = item({ field: 'blocks.1', change: 'added', old: null, label: '2nd set (Text)', position: 1, old_position: null, new_position: 1 });
        const errors = vi.spyOn(console, 'error').mockImplementation(() => {});
        await open([list([removed, added])]);
        expect(screen.getByText('Removed (was 2nd)')).toBeInTheDocument();
        expect(screen.getByText('Added as 2nd')).toBeInTheDocument();
        expect(screen.queryByText(/compared by position/)).not.toBeInTheDocument();
        // Two children with the same key would make React warn.
        expect(errors).not.toHaveBeenCalled();
        errors.mockRestore();
    });

    it('shows a kept block, whose set is null, with its raw values', async () => {
        await open([list([item({ field: 'blocks.1', change: 'removed', old: { type: 'video', url: 'x' }, new: null, label: '2nd set', set: null, position: 1, old_position: 1, new_position: null })])]);
        expect(screen.getByText('2nd block')).toBeInTheDocument();
        expect(screen.getByText('x')).toBeInTheDocument();
    });

    it('keeps the nested changes of a changed block', async () => {
        const caption: FieldChange = { field: 'blocks.1.caption', change: 'changed', old: 'a', new: 'b', label: 'Caption', type: 'text', path_label: 'Blocks › 2nd set (Image) › Caption' };
        await open([list([item({ field: 'blocks.1', label: '2nd set (Image)', position: 1, old_position: 1, new_position: 1, old: {}, new: {}, children: [caption], path_label: 'Blocks › 2nd set (Image)' })])]);
        expect(screen.getByText('Caption')).toBeInTheDocument();
        expect(screen.getByText('b')).toBeInTheDocument();
    });
});


it('compares two selected revisions across history pages', async () => {
    const data = show([]);
    data.diff.against = 'r1';
    vi.mocked(fetchRevision).mockResolvedValue(data);
    vi.mocked(fetchHistory).mockImplementation(async (_, page) => ({
        revisions: [{ ...data.diff.revision, id: 'r' + page, message: 'Edit ' + page }],
        pagination: { total: 2, page, per_page: 1 },
    }));
    render(<HistoryPanel base="/cp" url="/history" />);
    fireEvent.click(await screen.findByRole('checkbox', { name: /Edit 1/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Older changes' }));
    fireEvent.click(await screen.findByRole('checkbox', { name: /Edit 2/ }));
    expect(await screen.findByText('The selected versions have the same values.')).toBeInTheDocument();
    expect(fetchRevision).toHaveBeenCalledWith('/cp', 'r2', 'r1', expect.any(AbortSignal));
});

it('restores against the version the revision was compared with', async () => {
    const data = { ...show([]), can_restore: true, current_version: 'v-seen' };
    vi.mocked(fetchRevision).mockResolvedValue(data);
    vi.mocked(restoreRevision).mockReturnValue(new Promise(() => {}));
    render(<RevisionDialog base="/cp" id="r1" onClose={() => {}} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Restore…' }));
    fireEvent.click(screen.getByRole('button', { name: 'Restore this version' }));
    expect(restoreRevision).toHaveBeenCalledWith('/cp', 'r1', '', 'v-seen');
});
