import { render, screen, fireEvent } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { FieldHost } from '../test/FieldHost';
import { field } from '../test/fixtures';
import { VisualEditor } from './VisualEditor';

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
