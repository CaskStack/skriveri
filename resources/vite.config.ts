import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';

// The control panel builds to the repository's dist/, which is committed and
// embedded in the Go package, so applications that install Skriveri don't
// need Node. Run npm from this directory, resources/. File names stay the
// same from one build to the next; Laravel adds a content hash to each URL.
//
// emptyOutDir clears dist/ at each build, so the public site's form script,
// which is plain JavaScript that needs no build, lives in resources/form/ as
// the publicDir: Vite copies it to dist/form.js after emptying. Keep nothing
// else in resources/form/.
export default defineConfig({
    base: '/vendor/skriveri/',
    publicDir: 'form',
    plugins: [react(), tailwindcss()],
    build: {
        outDir: '../dist',
        emptyOutDir: true,
        cssCodeSplit: false,
        rolldownOptions: {
            input: 'js/app.tsx',
            output: {
                entryFileNames: 'app.js',
                assetFileNames: '[name][extname]',
                codeSplitting: false,
            },
        },
    },
});
