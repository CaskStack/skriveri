// The server belongs to the throwaway installation in run.sh.
const { chromium } = require('playwright');
const assert = require('node:assert/strict');

async function check() {
    const browser = await chromium.launch();
    try {
        const page = await browser.newPage({baseURL: 'http://127.0.0.1:8000'});
        page.setDefaultTimeout(5000);
        for (const [width, colorScheme] of [[320, 'light'], [390, 'dark'], [1280, 'light']]) {
            await page.setViewportSize({width, height: 800});
            await page.emulateMedia({colorScheme});
            for (const path of ['/', '/about', '/contact', '/blog/field-notes', '/hours']) {
                const response = await page.goto(path);
                assert.equal(response.status(), 200, path);
                assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
                    path + ' overflows at ' + width);
                await page.keyboard.press('Tab');
                assert.ok(await page.evaluate(() => document.activeElement.matches('.skip-link:focus-visible')
                    && getComputedStyle(document.activeElement).outlineStyle !== 'none'), path);
                await page.keyboard.press('Enter');
                await page.locator('main:focus').waitFor();
            }
            await page.goto('/');
            await page.locator('img[src="/kit.svg"]').evaluate(img => img.decode());
            const contact = page.locator('nav[aria-label=Main] a[href="/contact"]:focus-visible');
            for (let i = 0; i < 12 && !(await contact.count()); i++) {
                await page.keyboard.press('Tab');
            }
            assert.ok(await contact.isVisible(), 'Tab to Contact');
            await page.keyboard.press('Enter');
            await page.waitForURL('**/contact');
            await page.locator('#skriveri-form-contact [name=name]').waitFor();
        }
    } finally {
        await browser.close();
    }
}
check().catch(error => { console.error(error); process.exitCode = 1; });
