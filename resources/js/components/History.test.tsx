import { render, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { FieldChange, RevisionShow } from '../types';
import { RevisionDialog } from './History';

vi.mock('../lib/revisions', async (importOriginal) => ({ ...(await importOriginal<typeof import('../lib/revisions')>()), fetchRevision: vi.fn() }));
import { fetchRevision } from '../lib/revisions';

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
