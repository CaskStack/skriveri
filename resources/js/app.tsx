import { createInertiaApp } from '@inertiajs/react';
import type { ComponentType } from 'react';
import { createRoot } from 'react-dom/client';
import '../css/app.css';
import './fields';

// The panel ships as one bundle, so every page is part of it.
const pages = import.meta.glob<{ default: ComponentType }>('./pages/**/*.tsx', { eager: true });

createInertiaApp({
    // The id matches RootID in the panel's inertia.Middleware (cp.go).
    id: 'skriveri',
    resolve: (name) => {
        const page = pages[`./pages/${name}.tsx`];
        if (!page) {
            throw new Error(`Skriveri has no control panel page named ${name}.`);
        }

        return page;
    },
    setup({ el, App, props }) {
        createRoot(el).render(<App {...props} />);
    },
    // The accent variable, so the bar follows the colour scheme.
    progress: { color: 'var(--sk-accent)', delay: 150 },
});
