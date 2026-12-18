import { router } from '@inertiajs/react';
import { useEffect } from 'react';

/**
 * Warn on a visit away, on Back or Forward, and on a reload, without
 * intercepting the editor's own save (only GET visits ask).
 *
 * Inertia fires no cancellable event for a popstate, so the hook listens in the
 * capture phase, ahead of Inertia's own listener. When the editor refuses, the
 * entry the browser moved to is pushed back over with the page's own URL and
 * state, so the form stays and its edits survive.
 */
export function useUnsavedChanges(dirty: boolean) {
    useEffect(() => {
        if (!dirty) return;
        const message = 'You have unsaved changes. Leave this page and lose them?';
        const url = window.location.href;
        const state = window.history.state;
        const warn = (event: BeforeUnloadEvent) => event.preventDefault();
        const onPop = (event: PopStateEvent) => {
            if (window.confirm(message)) return;
            event.stopImmediatePropagation();
            window.history.pushState(state, '', url);
        };
        window.addEventListener('beforeunload', warn);
        window.addEventListener('popstate', onPop, true);
        const off = router.on('before', (event) => {
            if (event.detail.visit.method === 'get' && !window.confirm(message)) event.preventDefault();
        });
        return () => {
            window.removeEventListener('beforeunload', warn);
            window.removeEventListener('popstate', onPop, true);
            off();
        };
    }, [dirty]);
}
