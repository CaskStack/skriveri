import { defineConfig } from 'vitest/config';

// Tests run in jsdom, apart from the build: vite.config.ts is the bundle's,
// and nothing imports a *.test.ts(x) file, so the tests never reach dist/.
export default defineConfig({
    test: {
        environment: 'jsdom',
        include: ['js/**/*.test.{ts,tsx}'],
        setupFiles: ['js/test/setup.ts'],
        restoreMocks: true,
    },
});
