import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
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

    it('adds a set from the menu as { type } with no enabled key, and no other keys', async () => {
        const onValue = recorder();
        render(<FieldHost field={blocksField()} initial={[]} onValue={onValue} />);
        expect(screen.getByText('No sets yet.')).toBeInTheDocument();
        await user.click(screen.getByRole('button', { name: 'Add set' }));
        const menu = screen.getByRole('menu', { name: 'Add a set to Blocks' });
        expect(within(menu).getAllByRole('menuitem').map((i) => i.textContent)).toEqual(['Text', 'Image', 'Quote']);
        await user.click(within(menu).getByRole('menuitem', { name: 'Image' }));
        expect(onValue.last()).toEqual([{ type: 'image' }]);
        expect(Object.keys(onValue.last()[0])).toEqual(['type']);
        expect(screen.queryByRole('menu')).not.toBeInTheDocument();
    });

    it('takes config.default into a new set, and a single kind of set adds directly', async () => {
        const onValue = recorder();
        const single = field('notes', 'replicator', { shape: 'replicator', sets: [set('note', [field('text', 'text', { config: { default: 'Hi' } })], { display: 'Note' })] });
        render(<FieldHost field={single} initial={[]} onValue={onValue} />);
        await user.click(screen.getByRole('button', { name: 'Add Note' }));
        expect(onValue.last()).toEqual([{ type: 'note', text: 'Hi' }]);
    });

    it('adds a set after another from the button between them, keeping the order', async () => {
        const onValue = recorder();
        render(<FieldHost field={blocksField()} initial={[{ type: 'text', body: 'one' }, { type: 'text', body: 'two' }]} onValue={onValue} />);
        await user.click(screen.getByRole('button', { name: 'Add a set after Text set 1' }));
        await user.click(screen.getByRole('menuitem', { name: 'Quote' }));
        expect(onValue.last()).toEqual([{ type: 'text', body: 'one' }, { type: 'quote' }, { type: 'text', body: 'two' }]);
    });

    it('closes the menu with Escape and returns focus to its button', async () => {
        render(<FieldHost field={blocksField()} initial={[]} />);
        const add = screen.getByRole('button', { name: 'Add set' });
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
        const toggle = screen.getByRole('switch', { name: 'Show Image set 1 on the site' });
        expect(toggle).toBeChecked();
        await user.click(toggle);
        expect(onValue.last()).toEqual([{ type: 'image', enabled: false, photo: 'a.jpg', caption: 'A dog' }]);
        expect(Object.keys(onValue.last()[0])).toEqual(['type', 'enabled', 'photo', 'caption']);
        expect(screen.getByText('Hidden on the site')).toBeInTheDocument();
        expect(screen.getByRole('switch', { name: 'Show Image set 1 on the site' })).not.toBeChecked();

        await user.click(screen.getByRole('switch', { name: 'Show Image set 1 on the site' }));
        expect(onValue.last()).toEqual([imageBlock]);
        expect('enabled' in onValue.last()[0]).toBe(false);
        expect(screen.queryByText('Hidden on the site')).not.toBeInTheDocument();
    });

    it('does not carry a stored enabled: true forward when a hidden set is shown', async () => {
        const onValue = recorder();
        render(<FieldHost field={blocksField()} initial={[{ type: 'text', enabled: false, body: 'x' }]} onValue={onValue} />);
        await user.click(screen.getByRole('switch', { name: 'Show Text set 1 on the site' }));
        expect(onValue.last()).toEqual([{ type: 'text', body: 'x' }]);
    });

    it('asks before removing a set with content, and not for one that is empty or only hidden', async () => {
        const onValue = recorder();
        render(<FieldHost field={blocksField()} initial={[{ type: 'text', enabled: false }, imageBlock]} onValue={onValue} />);
        await user.click(screen.getByRole('button', { name: 'Remove Text set 1' }));
        expect(onValue.last()).toEqual([imageBlock]);

        await user.click(screen.getByRole('button', { name: 'Remove Image set 1' }));
        const dialog = screen.getByRole('dialog');
        expect(within(dialog).getByRole('heading', { name: 'Remove Image set 1?' })).toBeInTheDocument();
        await user.click(within(dialog).getByRole('button', { name: 'Cancel' }));
        expect(onValue).toHaveBeenCalledTimes(1);
        await user.click(screen.getByRole('button', { name: 'Remove Image set 1' }));
        await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Remove' }));
        expect(onValue.last()).toEqual([]);
    });

    it('disables every way to add a set at max_sets and says so', () => {
        render(<FieldHost field={blocksField({ max_sets: 2 })} initial={[{ type: 'text' }, { type: 'text' }]} />);
        const add = screen.getByRole('button', { name: 'Add set' });
        expect(add).toBeDisabled();
        expect(add).toHaveAccessibleDescription('The maximum of 2 sets are reached. Remove one to add another.');
        expect(screen.getByRole('button', { name: 'Add a set after Text set 1' })).toBeDisabled();
        expect(screen.getByRole('button', { name: 'Duplicate Text set 1' })).toBeDisabled();
    });

    it('keeps Add enabled below max_sets and states the limit', () => {
        render(<FieldHost field={blocksField({ max_sets: 3 })} initial={[{ type: 'text' }]} />);
        expect(screen.getByRole('button', { name: 'Add set' })).toBeEnabled();
        expect(screen.getByText('Up to 3 sets.')).toBeInTheDocument();
    });

    it('gives every set a named, reachable move, duplicate and remove button, in tab order', async () => {
        render(<FieldHost field={blocksField()} initial={[{ type: 'text', body: 'a' }, imageBlock]} />);
        const first = screen.getByRole('region', { name: 'Text set 1' });
        const names = within(first)
            .getAllByRole('button')
            .map((b) => b.getAttribute('aria-label') ?? b.textContent);
        expect(names).toEqual(expect.arrayContaining(['Move Text set 1 up', 'Move Text set 1 down', 'Duplicate Text set 1', 'Remove Text set 1']));
        expect(screen.getByRole('button', { name: 'Move Text set 1 up' })).toBeDisabled();
        expect(screen.getByRole('button', { name: 'Move Image set 2 down' })).toBeDisabled();
        // The header button toggles the body, and says whether it is open.
        const toggle = within(first).getByRole('button', { expanded: true });
        await userEvent.click(toggle);
        expect(toggle).toHaveAttribute('aria-expanded', 'false');
    });

    it('moves a set down and writes the new order', async () => {
        const onValue = recorder();
        render(<FieldHost field={blocksField()} initial={[{ type: 'text', body: 'a' }, imageBlock]} onValue={onValue} />);
        await user.click(screen.getByRole('button', { name: 'Move Text set 1 down' }));
        expect(onValue.last()).toEqual([imageBlock, { type: 'text', body: 'a' }]);
        expect(screen.getByRole('status')).toHaveTextContent('Moved Text set 1 to position 2 of 2.');
    });

    it('marks the set, the field and the summary count for a nested server error', () => {
        const errors = { 'data.blocks.1.caption': 'This field is required.', 'label.data.blocks.1.caption': 'Blocks › 2nd set (Image) › Caption' };
        render(<FieldHost field={blocksField()} initial={[{ type: 'text', body: 'a' }, { type: 'image', photo: 'p' }]} errors={errors} />);
        const failing = screen.getByRole('region', { name: 'Image set 2' });
        expect(within(failing).getByText('Needs attention')).toBeInTheDocument();
        expect(within(failing).getByText('This field is required.')).toBeInTheDocument();
        // The caption's control carries the id the summary links to.
        expect(within(failing).getByLabelText(/Caption/)).toHaveAttribute('id', 'field-blocks.1.caption');
        expect(screen.getAllByText('Needs attention')).toHaveLength(1);
        expect(within(screen.getByRole('region', { name: 'Text set 1' })).queryByText('Needs attention')).not.toBeInTheDocument();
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
        const card = screen.getByRole('region', { name: 'video set 1' });
        expect(within(card).getByText(/is no longer in the blueprint/)).toBeInTheDocument();
        expect(within(card).getByText(/the sets are Text, Image, Quote/)).toBeInTheDocument();
        expect(within(card).getByText('Choose one of the sets: Text, Image, Quote.')).toBeInTheDocument();
        expect(within(card).getByText(/"url": "x"/)).toBeInTheDocument();
        // It can't be shown or duplicated, only moved and removed.
        expect(within(card).queryByRole('switch')).not.toBeInTheDocument();
        expect(within(card).queryByRole('button', { name: /Duplicate/ })).not.toBeInTheDocument();
        await user.click(within(card).getByRole('button', { name: 'Remove this set' }));
        // It holds a url, so removing asks first.
        await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Remove' }));
        expect(onValue.last()).toEqual([]);
    });

    it('describes a set with no type at all', () => {
        render(<FieldHost field={blocksField()} initial={[{ photo: 'x' }]} />);
        expect(screen.getByRole('region', { name: 'Unknown set 1' })).toHaveTextContent('This set has no type');
    });

    it('shows a notice instead of an Add button when the field has no kinds of set', () => {
        render(<FieldHost field={field('empty', 'replicator', { shape: 'replicator', sets: [] })} initial={[]} />);
        expect(screen.getByText('This field has no kinds of set.')).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: /Add/ })).not.toBeInTheDocument();
    });

    it('is edited by the replicator component when an application type has shape replicator', async () => {
        const onValue = recorder();
        const custom = { ...blocksField(), handle: 'sections', type: 'sections', display: 'Sections' };
        render(<FieldHost field={custom} initial={[]} onValue={onValue} />);
        await user.click(screen.getByRole('button', { name: 'Add set' }));
        await user.click(screen.getByRole('menuitem', { name: 'Text' }));
        expect(onValue.last()).toEqual([{ type: 'text' }]);
    });
});
