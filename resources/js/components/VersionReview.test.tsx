import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { VersionReview } from './VersionReview';

afterEach(cleanup);

it('combines separate edits only on request, keeping newer entry attributes', async () => {
    const apply = vi.fn();
    const user = userEvent.setup();
    const original = { slug: 'first', status: 'draft', data: { title: 'Old', body: 'Old' } };
    const current = { slug: 'current', status: 'published', data: { title: 'New', body: 'Old' } };
    const mine = { ...original, data: { title: 'Old', body: 'Edited' } };
    render(<VersionReview original={original} current={current} mine={mine} onApply={apply} />);
    expect(screen.getByRole('heading')).toHaveFocus();
    expect(apply).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: 'Apply changes to form' }));
    expect(apply).toHaveBeenCalledWith({ ...current, data: { title: 'New', body: 'Edited' } });
    expect(current.data.body).toBe('Old');
});

it.each(['Currently saved', 'Your edits'])('requires an explicit choice for overlapping redirect grids (%s)', async (choice) => {
    const apply = vi.fn();
    const user = userEvent.setup();
    const snapshot = (to: string) => ({ data: { rules: [{ from: '/old', to }] }, overrides: ['rules'] });
    const current = snapshot('/current');
    const mine = snapshot('/mine');
    render(<VersionReview original={snapshot('/before')} current={current} mine={mine} onApply={apply} />);
    expect(screen.getByText(/\/current/)).toBeVisible();
    expect(screen.getByText(/\/mine/)).toBeVisible();
    const button = screen.getByRole('button');
    expect(button).toBeDisabled();
    await user.click(screen.getByRole('radio', { name: new RegExp(choice) }));
    await user.click(button);
    expect(apply).toHaveBeenCalledWith(choice === 'Your edits' ? mine : current);
});
