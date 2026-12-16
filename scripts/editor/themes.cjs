// Run after the editor journey on its disposable starter, with the server still running.
const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const { readFileSync } = require('node:fs');
const cwd = process.argv[2];
const css = () => readFileSync(cwd + '/public/css/theme.css');

const baseURL = 'http://127.0.0.1:8000';
const settings = '/manage/appearance';
const accent = () => getComputedStyle(document.documentElement).getPropertyValue('--accent').trim();

async function signedIn(browser, user) {
    const page = await browser.newPage({baseURL, colorScheme:'light'});
    page.setDefaultTimeout(9000);
    await page.goto('/cp');
    await page.locator('#email').fill(user+'@example.test');
    await page.locator('#password').fill(process.env.EDITOR_PASSWORD);
    await page.getByRole('button',{name:'Sign in',exact:true}).click();
    await page.waitForURL(/\/cp\/?$/);
    return page;
}

// Use the same application commands for flat files and the database.
function snapshot() {
    const read = (...args) => JSON.parse(execFileSync('./site-app', [...args, '--json'], {cwd}));
    const draft = read('skriveri:entry','blog','notes-on-themes');
    const entry = read('skriveri:entry','pages','visit-the-vineyard');
    const upload = read('skriveri:assets').assets.find(file => file.name === 'square.png');
    assert.equal(draft.status,'draft');
    assert.equal(entry.status,'published');
    assert.ok(upload);
    return {draft, entry, upload};
}

async function appearance(browser) {
    const before = snapshot();
    const guest = await browser.newPage({baseURL, colorScheme:'light'});
    const bob = await signedIn(browser,'bob');
    for (const page of [guest,bob]) {
        assert.equal((await page.goto(settings)).status(),403);
        assert.equal(await page.locator('#appearance').count(),0);
    }
    await bob.close();
    const alice = await signedIn(browser,'alice');
    assert.equal((await alice.goto(settings)).status(),200);
    const form = alice.locator('#appearance');
    const original = '#b4441c', changed = '#16605b';
    const path = '/visit-the-vineyard';

    async function publicView(expected) {
        await guest.context().clearCookies();
        const sheet = await guest.request.get('/design/theme.css');
        assert.equal(sheet.status(),200);
        assert.match(sheet.headers()['cache-control'] || '', /no-store/);
        assert.ok((await sheet.text()).includes(expected));
        // Prime the page again if publishing an override invalidated the cache.
        for (let i = 0; i < 5; i++) {
            await guest.context().clearCookies();
            const response = await guest.goto(path);
            assert.equal(response.status(),200);
            assert.equal(await guest.locator('h1').innerText(),'Visit the vineyard');
            assert.equal(await guest.evaluate(accent),expected);
            if (response.headers()['x-skriveri-cache'] === 'HIT') break;
            assert.ok(i < 4, 'No anonymous cache hit for themed page');
        }
        assert.equal((await guest.request.get('/blog/notes-on-themes')).status(),404);
        assert.deepEqual(snapshot(),before);
    }

    async function change(action, expected) {
        const [response] = await Promise.all([
            alice.waitForResponse(r => r.url() === baseURL+settings && r.request().method() === 'POST'),
            alice.waitForEvent('load'),
            form.locator('button[value="'+action+'"]').click(),
        ]);
        assert.ok(response.ok(), action+' returned '+response.status());
        assert.equal(await form.locator('[name=accent]').inputValue(),expected);
        await publicView(expected);
    }

    await publicView(original);
    await form.locator('[data-width=mobile]').press('Enter');
    await alice.waitForFunction(() => document.querySelector('#preview').clientWidth <= 390);
    await form.locator('[name=accent]').fill('#ffffff');
    await form.locator('button[value=preview]').click();
    await alice.locator('#status[data-error]').filter({hasText:/contrast/i}).waitFor();
    await form.locator('[name=accent]').fill(changed);
    await form.locator('[name=dark_accent]').fill('#81d9c8');
    await form.locator('button[value=preview]').click();
    await alice.waitForFunction(color => {
        const doc = document.querySelector('#preview').contentDocument;
        return doc?.querySelector('style#draft') &&
            doc.defaultView.getComputedStyle(doc.documentElement).getPropertyValue('--accent').trim() === color;
    },changed);
    await publicView(original);
    await form.locator('[data-width=wide]').press('Enter');
    await alice.waitForFunction(() => document.querySelector('#preview').clientWidth > 390);
    await change('apply',changed);
    await change('reset',original);
    await change('rollback',changed);
    await change('reset',original);
    console.log('Appearance permissions, isolated preview, cached pages, apply, reset and rollback passed');
}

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
        await appearance(browser);
        assert.deepEqual(css(), original);
    } finally {
        await browser.close();
    }
}
run().catch(error => { console.error(error); process.exitCode = 1; });
