import { renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useUnsavedChanges } from './useUnsavedChanges';

vi.mock('@inertiajs/react', () => ({ router: { on: () => () => {} } }));

describe('useUnsavedChanges', () => {
    afterEach(() => vi.restoreAllMocks());

    it('asks before Back leaves a dirty page, and keeps the page when refused', () => {
        window.history.replaceState({ page: 'edit' }, '', '/cp/edit');
        const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
        const inertia = vi.fn();
        window.addEventListener('popstate', inertia);
        renderHook(() => useUnsavedChanges(true));
        const push = vi.spyOn(window.history, 'pushState');

        window.dispatchEvent(new PopStateEvent('popstate', { state: { page: 'other' } }));

        expect(confirm).toHaveBeenCalledTimes(1);
        expect(inertia).not.toHaveBeenCalled();
        expect(push).toHaveBeenCalledWith({ page: 'edit' }, '', window.location.href);
        window.removeEventListener('popstate', inertia);
    });

    it('lets Back through once the editor agrees, and when it is clean', () => {
        const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true);
        const inertia = vi.fn();
        window.addEventListener('popstate', inertia);
        const { rerender } = renderHook(({ d }) => useUnsavedChanges(d), { initialProps: { d: true } });
        window.dispatchEvent(new PopStateEvent('popstate'));
        expect(inertia).toHaveBeenCalledTimes(1);
        rerender({ d: false });
        window.dispatchEvent(new PopStateEvent('popstate'));
        expect(inertia).toHaveBeenCalledTimes(2);
        expect(confirm).toHaveBeenCalledTimes(1);
        window.removeEventListener('popstate', inertia);
    });
});
