// Run after the editor journey on its disposable starter, with the server still running.
const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const { readFileSync } = require('node:fs');
const cwd = process.argv[2];
const css = () => readFileSync(cwd + '/public/css/theme.css');

async function run() {
    const original = css();
    const browser = await chromium.launch();
    try {
        for (const [name, light, dark] of [
            ['nord', '#16605b', '#81d9c8'],
            ['classic', '#b4441c', '#f0895c'],
        ]) {
            execFileSync('./theme-tool', ['activate', name], {cwd});
            const page = await browser.newPage({viewport: {width: 390, height: 844}});
            await page.emulateMedia({colorScheme: 'light'});
            const response = await page.goto('http://127.0.0.1:8000/blog');
            assert.equal(response.status(), 200);
            const accent = () => page.evaluate(() =>
                getComputedStyle(document.documentElement).getPropertyValue('--accent').trim());
            assert.equal(await accent(), light);
            await page.keyboard.press('Tab');
            assert.equal(await page.evaluate(() => document.activeElement.matches('.skip-link:focus-visible')
                && getComputedStyle(document.activeElement).outlineStyle === 'solid'), true);
            await page.emulateMedia({colorScheme: 'dark'});
            assert.equal(await accent(), dark);
            await page.close();
        }
        assert.deepEqual(css(), original);
        console.log('Theme switch, focus and rollback passed');
    } finally {
        await browser.close();
    }
}
run().catch(error => { console.error(error); process.exitCode = 1; });
