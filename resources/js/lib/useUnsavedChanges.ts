import { router } from '@inertiajs/react';
import { useEffect } from 'react';

/** Warn on a visit away or a reload, without intercepting the editor's own save. */
export function useUnsavedChanges(dirty: boolean) {
    useEffect(() => {
        if (!dirty) return;
        const warn = (event: BeforeUnloadEvent) => event.preventDefault();
        window.addEventListener('beforeunload', warn);
        const off = router.on('before', (event) => {
            if (event.detail.visit.method === 'get' && !window.confirm('You have unsaved changes. Leave this page and lose them?')) event.preventDefault();
        });
        return () => {
            window.removeEventListener('beforeunload', warn);
            off();
        };
    }, [dirty]);
}
