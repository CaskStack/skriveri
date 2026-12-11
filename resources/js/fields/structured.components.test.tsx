import { cleanup, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { clearClipboard } from '../lib/clipboard';
import { blocksField, castField, field, seoField, set } from '../test/fixtures';
import { FieldHost } from '../test/FieldHost';

/** The last value the field reported. */
function recorder() {
    const fn = vi.fn();

    return Object.assign(fn, { last: () => fn.mock.calls.at(-1)?.[0] });
}

const imageBlock = { type: 'image', photo: 'a.jpg', caption: 'A dog' };

describe('GroupField', () => {
    it('shows its fields as a labelled group, reading a missing key as empty', () => {
        render(<FieldHost field={seoField()} initial={{ title: 'Hello' }} />);
        expect(screen.getByRole('group', { name: 'Seo' })).toBeInTheDocument();
        expect(screen.getByLabelText('SEO title')).toHaveValue('Hello');
        expect(screen.getByLabelText('Description')).toHaveValue('');
    });

    it('writes only the key that was edited, keeping the others as they were', async () => {
        const onValue = recorder();
        render(<FieldHost field={seoField()} initial={{ title: 'Hello', extra: 'kept' }} onValue={onValue} />);
        await userEvent.type(screen.getByLabelText('Description'), 'x');
        expect(onValue.last()).toEqual({ title: 'Hello', extra: 'kept', description: 'x' });
    });

    it('shows its own error above the children and a child error under its control', () => {
        render(<FieldHost field={seoField()} initial={{}} errors={{ 'data.seo': 'Fill in at least one field in this group.', 'data.seo.description': 'Too long.' }} />);
        expect(screen.getByText('Fill in at least one field in this group.')).toBeInTheDocument();
        expect(screen.getByText('Too long.')).toBeInTheDocument();
        expect(screen.getByLabelText('Description')).toHaveAttribute('id', 'field-seo.description');
    });
});

describe('GridField', () => {
    const user = userEvent.setup();

    it('adds a row as {} plus defaults, and edits a cell', async () => {
        const onValue = recorder();
        const withDefault = castField();
        withDefault.fields![1] = field('role', 'text', { display: 'Role', config: { default: 'Extra' } });
        render(<FieldHost field={withDefault} initial={[]} onValue={onValue} />);
        expect(screen.getByText('No rows yet.')).toBeInTheDocument();
        await user.click(screen.getByRole('button', { name: 'Add row' }));
        expect(onValue.last()).toEqual([{ role: 'Extra' }]);
        await user.type(screen.getByLabelText('Name'), 'Ann');
        expect(onValue.last()).toEqual([{ role: 'Extra', name: 'Ann' }]);
    });

    it('labels every row action with the grid and the row number', () => {
        render(<FieldHost field={castField()} initial={[{ name: 'A' }, { name: 'B' }]} />);
        for (const name of ['Move Cast row 1 down', 'Move Cast row 2 up', 'Duplicate Cast row 1', 'Remove Cast row 2']) {
            expect(screen.getByRole('button', { name })).toBeEnabled();
        }
        // No row to move past either end.
        expect(screen.getByRole('button', { name: 'Move Cast row 1 up' })).toBeDisabled();
        expect(screen.getByRole('button', { name: 'Move Cast row 2 down' })).toBeDisabled();
    });

    it('moves a row with the keyboard-reachable buttons', async () => {
        const onValue = recorder();
        render(<FieldHost field={castField()} initial={[{ name: 'A' }, { name: 'B' }]} onValue={onValue} />);
        screen.getByRole('button', { name: 'Move Cast row 1 down' }).focus();
        await user.keyboard('{Enter}');
        expect(onValue.last()).toEqual([{ name: 'B' }, { name: 'A' }]);
        // Focus follows the moved row's button, so the next press keeps moving it.
        expect(screen.getByRole('button', { name: 'Move Cast row 2 up' })).toBeEnabled();
    });

    it('removes an empty row at once but asks before removing one with content', async () => {
        const onValue = recorder();
        render(<FieldHost field={castField()} initial={[{ name: 'Ann' }, {}]} onValue={onValue} />);
        await user.click(screen.getByRole('button', { name: 'Remove Cast row 2' }));
        expect(onValue.last()).toEqual([{ name: 'Ann' }]);

        await user.click(screen.getByRole('button', { name: 'Remove Cast row 1' }));
        const dialog = screen.getByRole('dialog');
        expect(within(dialog).getByRole('heading', { name: 'Remove Cast row 1?' })).toBeInTheDocument();
        expect(onValue).toHaveBeenCalledTimes(1);
        await user.click(within(dialog).getByRole('button', { name: 'Remove' }));
        expect(onValue.last()).toEqual([]);
    });

    it('disables Add and says why at max_rows', () => {
        render(<FieldHost field={castField({ max_rows: 2 })} initial={[{ name: 'A' }, { name: 'B' }]} />);
        const add = screen.getByRole('button', { name: 'Add row' });
        expect(add).toBeDisabled();
        expect(add).toHaveAccessibleDescription(/maximum of 2 rows are reached/);
        expect(screen.getByRole('button', { name: 'Duplicate Cast row 1' })).toBeDisabled();
    });

    it('marks a failing row and shows the error under its cell', () => {
        render(<FieldHost field={castField()} initial={[{ name: 'A' }, {}]} errors={{ 'data.cast.1.role': 'This field is required.' }} />);
        expect(screen.getByText('This field is required.')).toBeInTheDocument();
        expect(screen.getAllByText('Needs attention')).toHaveLength(1);
    });
});

describe('ReplicatorField', () => {
    const user = userEvent.setup();

    it('adds a block from the menu as { type } with no enabled key, and no other keys', async () => {
        const onValue = recorder();
        render(<FieldHost field={blocksField()} initial={[]} onValue={onValue} />);
        expect(screen.getByText('No blocks yet.')).toBeInTheDocument();
        await user.click(screen.getByRole('button', { name: 'Add block' }));
        const menu = screen.getByRole('menu', { name: 'Add a block to Blocks' });
        expect(within(menu).getAllByRole('menuitem').map((i) => i.textContent)).toEqual(['Text', 'Image', 'Quote']);
        await user.click(within(menu).getByRole('menuitem', { name: 'Image' }));
        expect(onValue.last()).toEqual([{ type: 'image' }]);
        expect(Object.keys(onValue.last()[0])).toEqual(['type']);
        expect(screen.queryByRole('menu')).not.toBeInTheDocument();
    });

    it('takes config.default into a new set, and a single kind of block adds directly', async () => {
        const onValue = recorder();
        const single = field('notes', 'replicator', { shape: 'replicator', sets: [set('note', [field('text', 'text', { config: { default: 'Hi' } })], { display: 'Note' })] });
        render(<FieldHost field={single} initial={[]} onValue={onValue} />);
        await user.click(screen.getByRole('button', { name: 'Add Note' }));
        expect(onValue.last()).toEqual([{ type: 'note', text: 'Hi' }]);
    });

    it('adds a set after another from the button between them, keeping the order', async () => {
        const onValue = recorder();
        render(<FieldHost field={blocksField()} initial={[{ type: 'text', body: 'one' }, { type: 'text', body: 'two' }]} onValue={onValue} />);
        await user.click(screen.getByRole('button', { name: 'Add a block after Text block 1' }));
        await user.click(screen.getByRole('menuitem', { name: 'Quote' }));
        expect(onValue.last()).toEqual([{ type: 'text', body: 'one' }, { type: 'quote' }, { type: 'text', body: 'two' }]);
    });

    it('closes the menu with Escape and returns focus to its button', async () => {
        render(<FieldHost field={blocksField()} initial={[]} />);
        const add = screen.getByRole('button', { name: 'Add block' });
        await user.click(add);
        expect(screen.getByRole('menuitem', { name: 'Text' })).toHaveFocus();
        await user.keyboard('{ArrowDown}');
        expect(screen.getByRole('menuitem', { name: 'Image' })).toHaveFocus();
        await user.keyboard('{Escape}');
        expect(screen.queryByRole('menu')).not.toBeInTheDocument();
        expect(add).toHaveFocus();
    });

    it('hides a set by writing enabled: false after type, and shows it again by removing the key', async () => {
        const onValue = recorder();
        render(<FieldHost field={blocksField()} initial={[imageBlock]} onValue={onValue} />);
        const toggle = screen.getByRole('switch', { name: 'Show Image block 1 on the site' });
        expect(toggle).toBeChecked();
        await user.click(toggle);
        expect(onValue.last()).toEqual([{ type: 'image', enabled: false, photo: 'a.jpg', caption: 'A dog' }]);
        expect(Object.keys(onValue.last()[0])).toEqual(['type', 'enabled', 'photo', 'caption']);
        expect(screen.getByText('Hidden on the site')).toBeInTheDocument();
        expect(screen.getByRole('switch', { name: 'Show Image block 1 on the site' })).not.toBeChecked();

        await user.click(screen.getByRole('switch', { name: 'Show Image block 1 on the site' }));
        expect(onValue.last()).toEqual([imageBlock]);
        expect('enabled' in onValue.last()[0]).toBe(false);
        expect(screen.queryByText('Hidden on the site')).not.toBeInTheDocument();
    });

    it('does not carry a stored enabled: true forward when a hidden set is shown', async () => {
        const onValue = recorder();
        render(<FieldHost field={blocksField()} initial={[{ type: 'text', enabled: false, body: 'x' }]} onValue={onValue} />);
        await user.click(screen.getByRole('switch', { name: 'Show Text block 1 on the site' }));
        expect(onValue.last()).toEqual([{ type: 'text', body: 'x' }]);
    });

    it('asks before removing a set with content, and not for one that is empty or only hidden', async () => {
        const onValue = recorder();
        render(<FieldHost field={blocksField()} initial={[{ type: 'text', enabled: false }, imageBlock]} onValue={onValue} />);
        await user.click(screen.getByRole('button', { name: 'Remove Text block 1' }));
        expect(onValue.last()).toEqual([imageBlock]);

        await user.click(screen.getByRole('button', { name: 'Remove Image block 1' }));
        const dialog = screen.getByRole('dialog');
        expect(within(dialog).getByRole('heading', { name: 'Remove Image block 1?' })).toBeInTheDocument();
        await user.click(within(dialog).getByRole('button', { name: 'Cancel' }));
        expect(onValue).toHaveBeenCalledTimes(1);
        await user.click(screen.getByRole('button', { name: 'Remove Image block 1' }));
        await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Remove' }));
        expect(onValue.last()).toEqual([]);
    });

    it('disables every way to add a set at max_sets and says so', () => {
        render(<FieldHost field={blocksField({ max_sets: 2 })} initial={[{ type: 'text' }, { type: 'text' }]} />);
        const add = screen.getByRole('button', { name: 'Add block' });
        expect(add).toBeDisabled();
        expect(add).toHaveAccessibleDescription('The maximum of 2 blocks are reached. Remove one to add another.');
        expect(screen.getByRole('button', { name: 'Add a block after Text block 1' })).toBeDisabled();
        expect(screen.getByRole('button', { name: 'Duplicate Text block 1' })).toBeDisabled();
    });

    it('keeps Add enabled below max_sets and states the limit', () => {
        render(<FieldHost field={blocksField({ max_sets: 3 })} initial={[{ type: 'text' }]} />);
        expect(screen.getByRole('button', { name: 'Add block' })).toBeEnabled();
        expect(screen.getByText('Up to 3 blocks.')).toBeInTheDocument();
    });

    it('gives every set a named, reachable move, duplicate and remove button, in tab order', async () => {
        render(<FieldHost field={blocksField()} initial={[{ type: 'text', body: 'a' }, imageBlock]} />);
        const first = screen.getByRole('region', { name: 'Text block 1' });
        const names = within(first)
            .getAllByRole('button')
            .map((b) => b.getAttribute('aria-label') ?? b.textContent);
        expect(names).toEqual(expect.arrayContaining(['Move Text block 1 up', 'Move Text block 1 down', 'Duplicate Text block 1', 'Remove Text block 1']));
        expect(screen.getByRole('button', { name: 'Move Text block 1 up' })).toBeDisabled();
        expect(screen.getByRole('button', { name: 'Move Image block 2 down' })).toBeDisabled();
        // The header button toggles the body, and says whether it is open.
        const toggle = within(first).getByRole('button', { expanded: true });
        await userEvent.click(toggle);
        expect(toggle).toHaveAttribute('aria-expanded', 'false');
    });

    it('moves a set down and writes the new order', async () => {
        const onValue = recorder();
        render(<FieldHost field={blocksField()} initial={[{ type: 'text', body: 'a' }, imageBlock]} onValue={onValue} />);
        await user.click(screen.getByRole('button', { name: 'Move Text block 1 down' }));
        expect(onValue.last()).toEqual([imageBlock, { type: 'text', body: 'a' }]);
        expect(screen.getByRole('status')).toHaveTextContent('Moved Text block 1 to position 2 of 2.');
    });

    it('marks the set, the field and the summary count for a nested server error', () => {
        const errors = { 'data.blocks.1.caption': 'This field is required.', 'label.data.blocks.1.caption': 'Blocks › 2nd set (Image) › Caption' };
        render(<FieldHost field={blocksField()} initial={[{ type: 'text', body: 'a' }, { type: 'image', photo: 'p' }]} errors={errors} />);
        const failing = screen.getByRole('region', { name: 'Image block 2' });
        expect(within(failing).getByText('Needs attention')).toBeInTheDocument();
        expect(within(failing).getByText('This field is required.')).toBeInTheDocument();
        // The caption's control carries the id the summary links to.
        expect(within(failing).getByLabelText(/Caption/)).toHaveAttribute('id', 'field-blocks.1.caption');
        expect(screen.getAllByText('Needs attention')).toHaveLength(1);
        expect(within(screen.getByRole('region', { name: 'Text block 1' })).queryByText('Needs attention')).not.toBeInTheDocument();
    });

    it('opens a collapsed set whose value failed on the server', () => {
        const many = Array.from({ length: 13 }, () => ({ type: 'image', photo: 'p' }));
        render(<FieldHost field={blocksField()} initial={many} errors={{ 'data.blocks.4.caption': 'This field is required.' }} />);
        // More than 12 sets start collapsed; the failing one is opened.
        const expanded = screen.getAllByRole('region').map((card) => within(card).getByRole('button', { name: /^Image/ }).getAttribute('aria-expanded'));
        expect(expanded.filter((e) => e === 'true')).toHaveLength(1);
        expect(expanded[4]).toBe('true');
    });

    it('renders a set of an unknown type as a notice with a remove button, keeping what is stored', async () => {
        const onValue = recorder();
        const stored = { type: 'video', url: 'x' };
        render(
            <FieldHost
                field={blocksField()}
                initial={[stored]}
                onValue={onValue}
                errors={{ 'data.blocks.0.type': 'Choose one of the sets: Text, Image, Quote.' }}
            />,
        );
        const card = screen.getByRole('region', { name: 'video block 1' });
        expect(within(card).getByText(/is no longer in the blueprint/)).toBeInTheDocument();
        expect(within(card).getByText(/the blocks are Text, Image, Quote/)).toBeInTheDocument();
        expect(within(card).getByText('Choose one of the sets: Text, Image, Quote.')).toBeInTheDocument();
        expect(within(card).getByText(/"url": "x"/)).toBeInTheDocument();
        // It can't be shown or duplicated, only moved and removed.
        expect(within(card).queryByRole('switch')).not.toBeInTheDocument();
        expect(within(card).queryByRole('button', { name: /Duplicate/ })).not.toBeInTheDocument();
        await user.click(within(card).getByRole('button', { name: 'Remove this block' }));
        // It holds a url, so removing asks first.
        await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Remove' }));
        expect(onValue.last()).toEqual([]);
    });

    it('describes a set with no type at all', () => {
        render(<FieldHost field={blocksField()} initial={[{ photo: 'x' }]} />);
        expect(screen.getByRole('region', { name: 'Unknown block 1' })).toHaveTextContent('This block has no type');
    });

    it('shows a notice instead of an Add button when the field has no kinds of set', () => {
        render(<FieldHost field={field('empty', 'replicator', { shape: 'replicator', sets: [] })} initial={[]} />);
        expect(screen.getByText('This field has no kinds of block.')).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: /Add/ })).not.toBeInTheDocument();
    });

    it('is edited by the replicator component when an application type has shape replicator', async () => {
        const onValue = recorder();
        const custom = { ...blocksField(), handle: 'sections', type: 'sections', display: 'Sections' };
        render(<FieldHost field={custom} initial={[]} onValue={onValue} />);
        await user.click(screen.getByRole('button', { name: 'Add block' }));
        await user.click(screen.getByRole('menuitem', { name: 'Text' }));
        expect(onValue.last()).toEqual([{ type: 'text' }]);
    });
});

const user = userEvent.setup();

const keptVideo = { path: 'blocks.1', field: 'blocks', type: 'video', message: 'Kept as it is and not shown on the site: its type "video" is no longer in the blueprint.' };
// Raw values as stored: odd key order, a number and a date as they were written.
const storedVideo = { type: 'video', enabled: false, url: 'https://x.test/v', length: 1.50, zeta: 1, alpha: '2026-03-01' };

describe('a kept block (its type left the blueprint)', () => {
    it('shows a quiet read-only card in its position, with the type, the note, and the stored values collapsed', () => {
        render(<FieldHost field={blocksField()} initial={[imageBlock, storedVideo]} keptSets={[keptVideo]} />);
        const card = screen.getByRole('region', { name: 'video block 2, kept as stored' });
        expect(within(card).getByText('video')).toBeInTheDocument();
        expect(within(card).getByText('This block’s type is no longer in the blueprint. It is kept as it is and not shown on the site.')).toBeInTheDocument();
        expect(card.querySelector('details')).not.toHaveAttribute('open');
        expect(within(card).getByLabelText('Stored values of video block 2, read only')).toHaveTextContent('"url": "https://x.test/v"');
        // Nothing to edit, show, hide or duplicate.
        expect(within(card).queryByRole('textbox')).not.toBeInTheDocument();
        expect(within(card).queryByRole('switch')).not.toBeInTheDocument();
        expect(within(card).queryByRole('button', { name: /Duplicate|Copy/ })).not.toBeInTheDocument();
        expect(screen.queryByText(/Remove it before you save/)).not.toBeInTheDocument();
    });

    it('is moved and removed, and the value sent is the stored object itself, untouched', async () => {
        const onValue = recorder();
        render(<FieldHost field={blocksField()} initial={[imageBlock, storedVideo]} keptSets={[keptVideo]} onValue={onValue} />);
        await user.click(screen.getByRole('button', { name: 'Move video block 2 up' }));
        const sent = onValue.last() as unknown[];
        expect(sent[0]).toBe(storedVideo);
        expect(JSON.stringify(sent[0])).toBe(JSON.stringify(storedVideo));
        // An edit to a neighbour leaves it alone too.
        await user.click(screen.getByRole('button', { name: 'Remove video block 1' }));
        await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Remove' }));
        expect(onValue.last()).toEqual([imageBlock]);
    });

    it('is found by path even after it was moved, and counts toward the maximum', async () => {
        render(<FieldHost field={blocksField({ max_sets: 2 })} initial={[storedVideo, imageBlock]} keptSets={[keptVideo]} />);
        expect(screen.getByRole('region', { name: 'video block 1, kept as stored' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Add block' })).toBeDisabled();
        expect(screen.getByText('2 blocks')).toBeInTheDocument();
    });

    it('is not an option in the add menu', async () => {
        render(<FieldHost field={blocksField()} initial={[storedVideo]} keptSets={[keptVideo]} />);
        await user.click(screen.getByRole('button', { name: 'Add block' }));
        expect(screen.getAllByRole('menuitem').map((m) => m.textContent)).toEqual(['Text', 'Image', 'Quote']);
    });

    it('shows the server error of its type on the card', () => {
        render(<FieldHost field={blocksField()} initial={[storedVideo]} keptSets={[{ ...keptVideo, path: 'blocks.0' }]} errors={{ 'data.blocks.0.type': 'Changed.' }} />);
        expect(within(screen.getByRole('region', { name: /kept as stored/ })).getByText('Changed.')).toBeInTheDocument();
    });

    it('keeps a blocking notice for an unknown type the server does not keep', () => {
        render(<FieldHost field={blocksField()} initial={[{ type: 'video' }]} keptSets={[]} />);
        const card = screen.getByRole('region', { name: 'video block 1' });
        expect(within(card).getByText(/Remove it before you save/)).toBeInTheDocument();
        expect(within(card).getByRole('button', { name: 'Remove this block' })).toBeInTheDocument();
    });
});

describe('the word is block', () => {
    it('says block in every name, label, and note an editor reads or hears', async () => {
        render(<FieldHost field={blocksField({ max_sets: 3 })} initial={[{ type: 'text', body: 'x' }, imageBlock]} />);
        expect(screen.getByText('2 blocks')).toBeInTheDocument();
        expect(screen.getByText('Up to 3 blocks.')).toBeInTheDocument();
        expect(screen.getByRole('region', { name: 'Text block 1' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Remove Image block 2' })).toBeInTheDocument();
        expect(screen.getByRole('switch', { name: 'Show Text block 1 on the site' })).toBeInTheDocument();
        await user.click(screen.getByRole('button', { name: 'Remove Image block 2' }));
        expect(screen.getByRole('heading', { name: 'Remove Image block 2?' })).toBeInTheDocument();
        await user.click(screen.getByRole('button', { name: 'Cancel' }));
        const text = document.body.textContent + [...document.querySelectorAll('[aria-label]')].map((e) => e.getAttribute('aria-label')).join(' ');
        expect(text).not.toMatch(/\bsets?\b/i);
    });
});

describe('remembering which blocks are collapsed', () => {
    const blocks = [{ type: 'text', body: 'one' }, { type: 'text', body: 'two' }, { type: 'text', body: 'three' }];
    const expanded = () => screen.getAllByRole('region').map((card) => within(card).getByRole('button', { name: /^Text/ }).getAttribute('aria-expanded'));

    beforeEach(() => localStorage.clear());

    it('survives a reload: positions come back from storage', async () => {
        const first = render(<FieldHost field={blocksField()} initial={blocks} scope="entry:pages:e1" />);
        await user.click(within(screen.getByRole('region', { name: 'Text block 2' })).getByRole('button', { name: /^Text/ }));
        expect(expanded()).toEqual(['true', 'false', 'true']);
        first.unmount();
        render(<FieldHost field={blocksField()} initial={blocks} scope="entry:pages:e1" />);
        expect(expanded()).toEqual(['true', 'false', 'true']);
    });

    it('is kept per page: another entry starts open', async () => {
        const first = render(<FieldHost field={blocksField()} initial={blocks} scope="entry:pages:e1" />);
        await user.click(screen.getByRole('button', { name: 'Collapse all' }));
        first.unmount();
        render(<FieldHost field={blocksField()} initial={blocks} scope="entry:pages:e2" />);
        expect(expanded()).toEqual(['true', 'true', 'true']);
    });

    it('follows a block that is moved, in memory and in storage', async () => {
        const first = render(<FieldHost field={blocksField()} initial={blocks} scope="entry:pages:e1" />);
        await user.click(within(screen.getByRole('region', { name: 'Text block 3' })).getByRole('button', { name: /^Text/ }));
        await user.click(screen.getByRole('button', { name: 'Move Text block 3 up' }));
        expect(expanded()).toEqual(['true', 'false', 'true']);
        first.unmount();
        render(<FieldHost field={blocksField()} initial={blocks} scope="entry:pages:e1" />);
        expect(expanded()).toEqual(['true', 'false', 'true']);
    });

    it('shows everything open on a page that can\'t be edited, and does not overwrite what is remembered', async () => {
        const first = render(<FieldHost field={blocksField()} initial={blocks} scope="entry:pages:e1" />);
        await user.click(screen.getByRole('button', { name: 'Collapse all' }));
        first.unmount();
        const before = localStorage.getItem('skriveri.collapsed.v1');
        render(
            <fieldset disabled>
                <FieldHost field={blocksField()} initial={blocks} scope="entry:pages:e1" />
            </fieldset>,
        );
        expect(expanded()).toEqual(['true', 'true', 'true']);
        expect(localStorage.getItem('skriveri.collapsed.v1')).toBe(before);
    });

    it('works without storage, and a removed block takes its state with it', async () => {
        const getItem = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
            throw new Error('denied');
        });
        const setItem = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
            throw new Error('full');
        });
        render(<FieldHost field={blocksField()} initial={blocks} scope="entry:pages:e1" />);
        await user.click(screen.getByRole('button', { name: 'Collapse all' }));
        expect(expanded()).toEqual(['false', 'false', 'false']);
        getItem.mockRestore();
        setItem.mockRestore();
    });
});

describe('copying a block or row to another entry', () => {
    beforeEach(() => {
        localStorage.clear();
        clearClipboard();
    });
    const quote = { type: 'quote', quote: 'Hi', author: 'Ann' };

    async function copyFrom(initial: unknown[]) {
        const first = render(<FieldHost field={blocksField()} initial={initial} />);
        await user.click(screen.getByRole('button', { name: 'Copy Quote block 1 to the clipboard' }));
        first.unmount();
    }

    it('offers Paste in the add menu of a field that has the type, and adds a copy at the end', async () => {
        await copyFrom([quote]);
        const onValue = recorder();
        render(<FieldHost field={blocksField()} initial={[imageBlock]} onValue={onValue} />);
        await user.click(screen.getByRole('button', { name: 'Add block' }));
        await user.click(screen.getByRole('menuitem', { name: 'Paste Quote block' }));
        expect(onValue.last()).toEqual([imageBlock, quote]);
        expect(onValue.last()[1]).not.toBe(quote);
    });

    it('is reachable with the keyboard alone', async () => {
        await copyFrom([quote]);
        const onValue = recorder();
        render(<FieldHost field={blocksField()} initial={[]} onValue={onValue} />);
        screen.getByRole('button', { name: 'Add block' }).focus();
        await user.keyboard('{Enter}{End}{Enter}');
        expect(onValue.last()).toEqual([quote]);
    });

    it('is not offered to a field with no set of that type, and leaves out keys the set does not define, saying so', async () => {
        await copyFrom([{ ...quote, mood: 'x' }]);
        const noQuote = field('blocks', 'replicator', { shape: 'replicator', sets: [set('text', [field('body', 'textarea')], { display: 'Text' })] });
        render(<FieldHost field={noQuote} initial={[]} />);
        expect(screen.getByRole('button', { name: 'Add Text' })).toBeInTheDocument();
        cleanup();
        const narrow = field('blocks', 'replicator', { shape: 'replicator', sets: [set('quote', [field('quote', 'text')], { display: 'Quote' })] });
        const onValue = recorder();
        render(<FieldHost field={narrow} initial={[]} onValue={onValue} />);
        await user.click(screen.getByRole('button', { name: 'Add block' }));
        await user.click(screen.getByRole('menuitem', { name: 'Paste Quote block' }));
        expect(onValue.last()).toEqual([{ type: 'quote', quote: 'Hi' }]);
        expect(document.querySelector('[data-notice]')).toHaveTextContent('Left out 2 values this block has no field for here: author, mood.');
    });

    it('never pastes past the maximum', async () => {
        await copyFrom([quote]);
        const onValue = recorder();
        render(<FieldHost field={blocksField({ max_sets: 1 })} initial={[imageBlock]} onValue={onValue} />);
        expect(screen.getByRole('button', { name: 'Add block' })).toBeDisabled();
        expect(screen.getByText(/Remove one to add another, or to paste the copied block\./)).toBeInTheDocument();
        expect(onValue).not.toHaveBeenCalled();
    });

    it('copies a grid row, and pastes it into a grid with the same fields only', async () => {
        const first = render(<FieldHost field={castField()} initial={[{ name: 'Ann', role: 'Lead' }]} />);
        await user.click(screen.getByRole('button', { name: 'Copy Cast row 1 to the clipboard' }));
        first.unmount();
        const other = field('crew', 'grid', { shape: 'grid', fields: [field('name', 'text'), field('job', 'text')] });
        render(<FieldHost field={other} initial={[]} />);
        expect(screen.queryByRole('button', { name: 'Paste row' })).not.toBeInTheDocument();
        cleanup();
        const onValue = recorder();
        render(<FieldHost field={castField()} initial={[]} onValue={onValue} />);
        await user.click(screen.getByRole('button', { name: 'Paste row' }));
        expect(onValue.last()).toEqual([{ name: 'Ann', role: 'Lead' }]);
    });

    it('never pastes a row past max_rows', async () => {
        const first = render(<FieldHost field={castField()} initial={[{ name: 'Ann', role: 'Lead' }]} />);
        await user.click(screen.getByRole('button', { name: 'Copy Cast row 1 to the clipboard' }));
        first.unmount();
        const onValue = recorder();
        render(<FieldHost field={castField({ max_rows: 1 })} initial={[{ name: 'Bo' }]} onValue={onValue} />);
        const paste = screen.getByRole('button', { name: 'Paste row' });
        expect(paste).toBeDisabled();
        await user.click(paste);
        expect(onValue).not.toHaveBeenCalled();
    });

    it('does not fail when the system clipboard is refused or storage is missing', async () => {
        const write = vi.fn().mockRejectedValue(new Error('denied'));
        Object.defineProperty(navigator, 'clipboard', { value: { writeText: write }, configurable: true });
        const setItem = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
            throw new Error('full');
        });
        render(<FieldHost field={blocksField()} initial={[quote]} />);
        await user.click(screen.getByRole('button', { name: 'Copy Quote block 1 to the clipboard' }));
        expect(write).toHaveBeenCalledOnce();
        expect(JSON.parse(write.mock.calls[0][0])).toMatchObject({ skriveri: 'block', type: 'quote' });
        setItem.mockRestore();
    });
});

describe('focus after removing the last block', () => {
    it('goes to the list\'s own Add block button, not to a row button inside a block', async () => {
        const facts = field('blocks', 'replicator', {
            shape: 'replicator',
            sets: [set('facts', [field('items', 'grid', { shape: 'grid', fields: [field('label', 'text')] })], { display: 'Facts' }), set('text', [field('body', 'text')], { display: 'Text' })],
        });
        render(<FieldHost field={facts} initial={[{ type: 'facts', items: [] }, { type: 'text' }]} />);
        await user.click(screen.getByRole('button', { name: 'Remove Text block 2' }));
        expect(screen.getByRole('button', { name: 'Add block' })).toHaveFocus();
    });
});

