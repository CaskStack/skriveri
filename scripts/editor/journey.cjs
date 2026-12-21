// Run only against the throwaway site created by run.sh.
const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const baseURL = 'http://127.0.0.1:8000';
const button = (p, name) => p.getByRole('button', {name, exact: typeof name === 'string'});
const field = (p, path) => p.locator('[id="field-' + path + '"]');
const step = name => console.log('Checking', name);

async function editor(browser, user) {
    const p = await browser.newPage({baseURL, timezoneId:'UTC', viewport:{width:1440,height:900}});
    await signIn(p,user);
    return p;
}

async function signIn(p,user) {
    p.setDefaultTimeout(9000);
    p.on('pageerror', e => console.error(e.message));
    await p.goto('/cp');
    await p.locator('#email').fill(user+'@example.test');
    await p.locator('#password').fill(process.env.EDITOR_PASSWORD);
    await button(p,'Sign in').click();
    await p.waitForURL(/\/cp\/?$/);
}

// A test-only extension uses Chromium's tab zoom. Pinch emulation and
// deviceScaleFactor alone do not exercise browser text and layout zoom.
async function zoomCheck(edit) {
    const fs = require('node:fs');
    const dir = fs.mkdtempSync(require('node:path').join(require('node:os').tmpdir(),'editor-zoom-'));
    fs.writeFileSync(dir+'/manifest.json', JSON.stringify({
        manifest_version:3, name:'Editor zoom check', version:'1.0',
        background:{service_worker:'worker.js'}
    }));
    fs.writeFileSync(dir+'/worker.js', 'chrome.runtime.onInstalled.addListener(() => {});');
    let ctx;
    try {
        ctx = await chromium.launchPersistentContext('', {
            baseURL,channel:'chromium',headless:true,viewport:{width:1440,height:900},
            args:['--disable-extensions-except='+dir,'--load-extension='+dir],
        });
        const worker = ctx.serviceWorkers()[0] || await ctx.waitForEvent('serviceworker',{timeout:10000});
        const p = ctx.pages()[0];
        await signIn(p,'alice');
        await p.goto(edit);
        await field(p,'title').waitFor();
        const factor = await worker.evaluate(async () => {
            const [tab] = await chrome.tabs.query({active:true,currentWindow:true});
            await chrome.tabs.setZoom(tab.id,2);
            return chrome.tabs.getZoom(tab.id);
        });
        assert.equal(factor,2);
        await p.waitForFunction(()=>innerWidth<=721 && document.documentElement.scrollWidth<=innerWidth);
        await field(p,'title').focus();
        await p.keyboard.press('Tab');
        await p.waitForFunction(() => {
            const el = document.activeElement;
            if (!el.matches(':focus-visible') || el === document.body) return false;
            const rect = el.getBoundingClientRect();
            return el.contains(document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2));
        });
        const saveButton = p.locator('button[form="entry-form"]');
        await saveButton.click({trial:true});
        console.log('Browser zoom',factor,'CSS width',await p.evaluate(()=>innerWidth));
    } finally {
        await ctx?.close();
        fs.rmSync(dir,{recursive:true,force:true});
    }
}

async function save(p, name) {
    const submit = name ? button(p,name).first() : p.locator('button[form="entry-form"]');
    await p.evaluate(() => {
        window.editorSaved = false;
        document.addEventListener('inertia:finish', event => {
            if (event.detail.visit.method.toLowerCase() !== 'get') {
                window.editorSaved = true;
            }
        }, {once:true});
    });
    await submit.click();
    await p.waitForFunction(() => window.editorSaved);
    await p.evaluate(() => new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
}

async function run(browser) {
    step('two signed-in editors and a separate visitor');
    const a = await editor(browser,'alice'), b = await editor(browser,'bob');
    const guest = await browser.newPage({baseURL});
    let path = '/old-visit';
    const title = 'Visit the vineyard';
    const alt = 'Blue square';
    async function visit(expected, url=path) {
        await guest.context().clearCookies();
        const response = await guest.goto(url);
        assert.equal(response.status(),expected ? 200 : 404);
        if (!expected) {
            assert.ok(!(await guest.locator('body').innerText()).includes('Accessible parking'));
            return;
        }
        assert.equal(await guest.locator('h1').innerText(),expected);
        assert.equal(await guest.locator('article .prose strong').innerText(), 'Cellar hours');
        assert.match(await guest.title(),/Vineyard directions/);
        assert.match(await guest.locator('article').innerText(),/Accessible parking/);
        assert.equal(await guest.locator('article img').getAttribute('alt'),alt);
        // A watcher reload between get and put changes the cache generation.
        // That render is served without storage or a MISS header. Allow one
        // such race on files only. Still require fresh HTML and a real HIT.
        let allowUnstored = process.argv[4] === 'flatfile';
        for (let attempt=0; attempt<5; attempt++) {
            await guest.context().clearCookies();
            const warm = await guest.request.get(path);
            assert.equal(warm.status(),200);
            const html = await warm.text();
            assert.ok(html.includes('<h1>'+expected+'</h1>'));
            assert.ok(html.includes('<strong>Cellar hours</strong>'));
            const cache = warm.headers()['x-skriveri-cache'];
            if (cache==='HIT') return;
            if (cache === undefined && allowUnstored) {
                allowUnstored = false;
                console.log('Retrying one uncached flat-file response', path);
                continue;
            }
            assert.equal(cache,'MISS');
        }
        assert.fail('No cache hit after five anonymous requests');
    }
    try {
        const version = process.argv[3];
        step(process.argv[2] + ' module version ' + version);
        assert.equal(await a.locator('aside span.tabular-nums').filter({hasText:/^v[0-9]/}).first().innerText(), version);
        step('asset upload, alt text and keyboard focus return');
        await a.goto('/cp/assets');
        const png = await a.evaluate(() => {
            const c = document.createElement('canvas');
            c.width=c.height=32;
            const ctx=c.getContext('2d');
            ctx.fillStyle='blue'; ctx.fillRect(0,0,32,32);
            return c.toDataURL().split(',')[1];
        });
        await a.locator('input[type=file]').setInputFiles({name:'square.png',mimeType:'image/png',buffer:Buffer.from(png,'base64')});
        const opener=button(a,/^square\.png/).first();
        await opener.press('Enter');
        await a.getByLabel('Alt text',{exact:true}).fill(alt);
        await button(a,'Save details').click();
        await a.getByText('Asset details saved.').first().waitFor();
        await a.keyboard.press('Escape');
        await a.waitForFunction(() => document.activeElement.textContent.includes('square.png') && document.activeElement.tagName==='BUTTON');
        await visit(null);

        step('keyboard menu reorder and public navigation');
        await a.goto('/cp/navigation/training/edit');
        const up = button(a,'Move up').last();
        await up.focus();
        await a.keyboard.press('Shift+Tab');
        await a.keyboard.press('Tab');
        assert.ok(await up.evaluate(el=>el.matches(':focus-visible') &&
            (getComputedStyle(el).outlineStyle!=='none'||getComputedStyle(el).boxShadow!=='none')));
        await up.press('Enter');
        await a.getByRole('status').filter({hasText:'Blog moved to position 1, level 1.'}).waitFor();
        await a.locator('button[id^="menu-toggle-"]:focus').filter({hasText:'Blog'}).waitFor();
        await save(a,'Save menu');
        await guest.goto('/about');
        assert.deepEqual(await guest.locator('nav[aria-label=Main] a').allTextContents(),['Blog','About']);

        step('nested validation and accessible correction');
        await a.goto('/cp/collections/pages/create');
        await field(a,'title').fill(title);
        {
            step('visual Markdown, undo, plain-text paste and explicit apply');
            await button(a,'Visual editor').click();
            const modal = a.getByRole('dialog',{name:'Edit Content visually'});
            const box = modal.getByRole('textbox',{name:'Content'});
            await box.focus();
            await box.evaluate(el => {
                const data = new DataTransfer();
                data.setData('text/html','<b>Untrusted</b>');
                data.setData('text/plain','Cellar hours');
                el.dispatchEvent(new ClipboardEvent('paste',{clipboardData:data,bubbles:true,cancelable:true}));
            });
            assert.equal(await box.innerText(),'Cellar hours');
            assert.equal(await box.locator('b,strong').count(),0);
            await box.press('Control+a');
            await button(modal,'Bold').click();
            await box.locator('strong').waitFor();
            await button(modal,'Undo').click();
            assert.equal(await box.locator('strong').count(),0);
            await button(modal,'Redo').click();
            await box.locator('strong').waitFor();
            await a.setViewportSize({width:320,height:800});
            assert.ok(await modal.evaluate(el=>el.scrollWidth<=el.clientWidth));
            await button(modal,'Apply changes').click();
            await a.setViewportSize({width:1440,height:900});
            assert.equal(await field(a,'content').inputValue(),'**Cellar hours**');
        }
        await field(a,'seo.title').fill('Vineyard directions');
        await a.locator('#entry-slug').fill(path.slice(1));
        await button(a,'Add block').click();
        await a.getByRole('menuitem',{name:'Text',exact:true}).click();
        await save(a);
        const alert=a.locator('[role=alert][aria-labelledby=error-summary-title]');
        await alert.waitFor();
        await a.waitForFunction(()=>document.activeElement.getAttribute('role')==='alert');
        await alert.getByRole('link').first().press('Enter');
        await a.waitForFunction(()=>document.activeElement.id==='field-blocks.0.body');
        const body = field(a,'blocks.0.body');
        assert.equal(await body.getAttribute('aria-invalid'),'true');
        assert.ok(await body.evaluate(el => el.getAttribute('aria-describedby')?.split(/\s+/).some(id =>
            id === el.id + '-error' && document.getElementById(id)?.textContent.trim())));
        await body.fill('Accessible parking beside the gate.');
        await button(a.getByLabel('Cover image',{exact:true}),'Choose a file').click();
        await button(a,/square\.png/).first().click();
        await button(a,'Add file').click();
        await save(a);
        await a.waitForURL(/\/pages\/[A-Za-z0-9]{26}$/);
        const edit = a.url();
        {
            assert.equal(await field(a,'content').inputValue(),'**Cellar hours**');
            await button(a,'Visual editor').click();
            await a.locator('dialog .ProseMirror strong').waitFor();
            await a.keyboard.press('Escape');
            await a.getByRole('dialog',{name:'Edit Content visually'}).waitFor({state:'hidden'});
            await a.waitForFunction(()=>document.activeElement.textContent.trim()==='Visual editor');
        }
        await visit(null);
        step('narrow layout and preview without public disclosure');
        for (const width of [320,390,720]) {
            await a.setViewportSize({width,height:800});
            await a.waitForFunction(()=>document.documentElement.scrollWidth<=innerWidth);
            await field(a,'title').waitFor();
        }
        await a.setViewportSize({width:1440,height:900});
        await button(a,'Preview').first().click();
        await a.frameLocator('iframe:not([aria-hidden=true])').getByText(/Accessible parking/).first().waitFor();
        await a.frameLocator('iframe:not([aria-hidden=true])').locator('article .prose strong').filter({hasText:'Cellar hours'}).waitFor();
        await visit(null);
        await a.goto(edit);
        await a.locator('label').filter({has:a.locator('#entry-status-published')}).click();
        await save(a);
        await visit(title);
        step('move a published page and invalidate its old address');
        path = '/visit-the-vineyard';
        await a.locator('#entry-slug').fill(path.slice(1));
        await a.locator('#change-message').fill('Opening edition');
        await save(a);
        await visit(title);

        await visit(null,'/old-visit');
        step('concurrent edit and explicit choice');
        await b.goto(edit);
        await field(b,'title').fill('Saturday visits');
        await field(a,'title').fill('Weekend visits');
        await save(a);
        await visit('Weekend visits');
        await save(b);
        await b.waitForFunction(()=>document.activeElement.id==='version-review');
        await visit('Weekend visits');
        await b.getByRole('radio',{name:/Your edits/}).check();
        await button(b,'Apply changes to form').click();
        await save(b);
        await visit('Saturday visits');

        step('schedule and publish a working copy');
        await b.getByLabel('Work on a copy').check();
        await field(b,'title').fill('Open for visits');
        await b.locator('#publish_at').fill(new Date(Date.now()+86400000).toISOString().slice(0,16));
        await save(b,'Save and schedule');
        await button(b,'Publish now').waitFor();
        await visit('Saturday visits');
        await save(b,'Publish now');
        await visit('Open for visits');

        step('redirect and revision restore');
        await a.goto('/cp/globals/redirects');
        await button(a,'Add row').click();
        await field(a,'rules.0.from').fill('/old-visit');
        await field(a,'rules.0.to').fill(path);
        await field(a,'rules.0.status').selectOption('302');
        await save(a,'Save');
        const redirect=await guest.request.get('/old-visit',{maxRedirects:0});
        assert.equal(redirect.status(),302);
        assert.equal(new URL(redirect.headers().location,baseURL).pathname,path);
        await visit('Open for visits','/old-visit');
        await b.goto(edit);
        await button(b,/Opening edition.*Compare and restore/).click();
        await button(b,'Restore…').click();
        await button(b,'Restore this version').click();
        await b.waitForFunction(t=>document.getElementById('field-title')?.value===t,title);
        await visit(title);
        await visit(title,'/old-visit');
        step('200% browser zoom');
        await zoomCheck(edit);
    } catch (error) {
        for(const p of [a,b]) console.log(new URL(p.url()).pathname,
            (await p.locator('body').innerText()).slice(0,1300),await p.evaluate(()=>document.activeElement.id));
        throw error;
    }
}

(async()=>{
    const browser=await chromium.launch();
    console.log('Chromium',browser.version());
    try { await run(browser); console.log('editor journeys passed: 1'); }
    finally { await browser.close(); }
})().catch(error=>{console.error(error);process.exitCode=1;});
