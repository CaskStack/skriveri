import { baseKeymap, chainCommands } from 'prosemirror-commands';
import { EditorState, TextSelection } from 'prosemirror-state';
import { parseVisual, schema } from '../lib/visualMarkdown';
import { render, screen, fireEvent } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { FieldHost } from '../test/FieldHost';
import { field } from '../test/fixtures';
import { VisualEditor, enter } from './VisualEditor';

// jsdom has no text layout for ProseMirror's selection scrolling.
Range.prototype.getClientRects ??= () => [] as unknown as DOMRectList;
Range.prototype.getBoundingClientRect ??= () => new DOMRect();

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); });
afterEach(() => vi.restoreAllMocks());

const body = field('body', 'markdown', { config: { visual: true } });
const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }));

it('keeps Markdown fields unchanged unless enabled', () => {
    render(<FieldHost field={field('body','markdown')} initial="Hi" />);
    expect(screen.queryByText('Visual editor')).toBeNull();
    expect(screen.getByLabelText('Body')).toHaveValue('Hi');
});

it('preserves unsupported source instead of rewriting it', () => {
    const change = vi.fn();
    render(<FieldHost field={body} initial="![cover](/image.jpg)" onValue={change} />);
    click('Visual editor');
    click('Back to Write');
    expect(screen.getByLabelText('Body')).toHaveValue('![cover](/image.jpg)');
    expect(change).not.toHaveBeenCalled();
});

it('requires explicit apply and protects a discarded draft', () => {
    const change = vi.fn();
    render(<FieldHost field={body} initial="Hello" onValue={change} />);
    click('Visual editor');
    click('Heading 2');
    expect(screen.getByRole('heading', { name: 'Hello' })).toBeInTheDocument();
    expect(change).not.toHaveBeenCalled();
    click('Cancel');
    click('Discard changes');
    expect(change).not.toHaveBeenCalled();
    click('Visual editor');
    click('Quote');
    click('Apply changes');
    expect(change).toHaveBeenCalledExactlyOnceWith('> Hello');
});

it('blocks excessive length and concurrent replacement', () => {
    const props = { value: 'Hello', label: 'Body', onApply: vi.fn(), onClose: vi.fn() };
    const { rerender } = render(<VisualEditor {...props} limit={6} />);
    click('Heading 2');
    expect(screen.getByText(/Shorten/)).toBeVisible();
    rerender(<VisualEditor {...props} value="Different" />);
    expect(screen.getByText(/changed outside/)).toBeVisible();
    expect(screen.getByRole('button', { name: 'Apply changes' })).toBeDisabled();
});

it('returns focus on Escape and asks before abandoning a modified draft', () => {
    render(<FieldHost field={body} initial="Hello" />);
    const trigger = screen.getByRole('button', { name: 'Visual editor' });
    click('Visual editor');
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
    expect(trigger).toHaveFocus();
    click('Visual editor');
    click('Bullets');
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
    click('Keep editing');
    click('Apply changes');
    expect(trigger).toHaveFocus();
    expect(screen.getByLabelText('Body')).toHaveValue('- Hello');
});

const press = chainCommands(enter, baseKeymap.Enter);

it('splits a heading or quote on Enter and leaves it only when empty', () => {
    const { nodes } = schema;
    const at = (doc: ReturnType<typeof parseVisual>, pos: number) => {
        let state = EditorState.create({ doc: doc!, selection: TextSelection.create(doc!, pos) });
        press(state, tr => { state = state.apply(tr); });
        return state;
    };
    const heading = at(parseVisual('## Harvest'), 4);
    expect(heading.doc.childCount).toBe(2);
    expect(heading.doc.child(0).type).toBe(nodes.heading);
    expect(heading.doc.child(1).type).toBe(nodes.heading);
    const tail = at(parseVisual('> Boots'), 6);
    expect(tail.doc.child(0).type).toBe(nodes.quote);
    expect(tail.doc.child(1).type).toBe(nodes.paragraph);
    const empty = EditorState.create({ doc: schema.node('doc', null, [schema.node('heading', { level: 2 }), schema.node('paragraph')]),
        selection: TextSelection.create(schema.node('doc', null, [schema.node('heading', { level: 2 }), schema.node('paragraph')]), 1) });
    let after = empty;
    press(empty, tr => { after = empty.apply(tr); });
    expect(after.doc.child(0).type).toBe(nodes.paragraph);
});
