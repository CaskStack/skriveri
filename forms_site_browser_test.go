package skriveri_test

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// browserYAML is the form the browser test fills in.
const browserYAML = `title: Browser
success: Thank you, browser.
fields:
  - {handle: kind, type: radio, display: Kind, required: true, config: {options: [a, b]}}
  - {handle: extra, type: text, display: Extra, required: true, if: {match: all, rules: [{field: kind, is: equals, value: b}]}}
  - {handle: rank, type: ranking, display: Rank, config: {options: [x, y, z]}}
  - {handle: stars, type: rating, display: Stars, config: {max: 5}}
  - {handle: note, type: textarea, display: Note}
`

// browserScript drives the form in Chromium with Playwright and exits
// non-zero, saying what failed, when the form misbehaves.
const browserScript = `
const { chromium } = require('playwright');
const base = process.argv[2];
const results = [];
function check(name, ok, detail) { results.push({ name, ok: !!ok, detail }); }
(async () => {
  const browser = await chromium.launch();
  const page = await browser.newPage();
  const errors = [];
  page.on('pageerror', e => errors.push(String(e)));
  page.on('console', m => { if (m.type() === 'error') errors.push(m.text()); });

  // A failed submission: the error summary takes focus.
  await page.goto(base + '/form/browser');
  await Promise.all([page.waitForNavigation(), page.click('button[type=submit]')]);
  check('summary has focus after errors', await page.evaluate(() => document.activeElement && document.activeElement.hasAttribute('data-skriveri-errors')));
  check('the kind error is listed', (await page.locator('[data-skriveri-errors] a').allInnerTexts()).some(t => t.startsWith('Kind')));

  await page.goto(base + '/form/browser');
  const extra = page.locator('[data-skriveri-field=extra]');
  check('conditional field hidden at first', await extra.evaluate(e => e.hidden && e.hasAttribute('data-skriveri-hidden')));
  check('hidden field input disabled', await page.locator('#skriveri-browser-extra').isDisabled());
  await page.check('#skriveri-browser-kind-2');
  check('shown when the condition is met', await extra.evaluate(e => !e.hidden));
  check('enabled when shown', await page.locator('#skriveri-browser-extra').isEnabled());
  await page.check('#skriveri-browser-kind-1');
  check('hidden again when it is not met', await extra.evaluate(e => e.hidden));

  // Ranking: a list with buttons, in the order of the options at first.
  const labels = () => page.locator('.skriveri-form__rank-list li .skriveri-form__rank-label').allInnerTexts();
  check('ranking is a list', (await labels()).join() === 'x,y,z');
  check('positional selects are not shown', await page.locator('.skriveri-form__rank-item').first().evaluate(e => e.hidden));
  await page.click('button[aria-label="Move z up"]');
  await page.click('button[aria-label="Move z up"]');
  check('z moved to the top', (await labels()).join() === 'z,x,y');
  check('first item cannot go up', await page.locator('.skriveri-form__rank-list li').first().locator('.skriveri-form__rank-up').isDisabled());
  check('move is announced', (await page.locator('[data-skriveri-live]').innerText()).includes('position 1 of 3'));
  check('the order is posted as hidden inputs', (await page.locator('input[type=hidden][name="rank[]"]').evaluateAll(l => l.map(i => i.value))).join() === 'z,x,y');
  check('the selects are not posted', await page.locator('select[name="rank[]"]').evaluateAll(l => l.every(s => s.disabled)));

  // Rating: stars.
  check('rating is drawn as stars', await page.locator('.skriveri-form__rating--stars').count() === 1);
  await page.click('#skriveri-browser-stars-4');
  check('four stars on after a click', await page.locator('.skriveri-form__rating-option.is-on').count() === 4);
  await page.hover('#skriveri-browser-stars-2');
  check('hovering paints up to the star', await page.locator('.skriveri-form__rating-option.is-on').count() === 2);
  await page.mouse.move(0, 0);
  check('leaving restores the choice', await page.locator('.skriveri-form__rating-option.is-on').count() === 4);

  // A full round trip, with the conditional field.
  await page.check('#skriveri-browser-kind-2');
  await page.fill('#skriveri-browser-extra', 'Hello <b>there</b>');
  await page.fill('#skriveri-browser-note', 'A note');
  await Promise.all([page.waitForNavigation(), page.click('button[type=submit]')]);
  check('success message replaces the form', (await page.locator('[role=status]').allInnerTexts()).join() === 'Thank you, browser.' && await page.locator('form').count() === 0);
  check('the URL keeps the page', page.url().startsWith(base + '/form/browser'));

  // Second round: the condition is not met, so the hidden required field is not asked.
  await page.goto(base + '/form/browser');
  await page.check('#skriveri-browser-kind-1');
  await Promise.all([page.waitForNavigation(), page.click('button[type=submit]')]);
  check('a hidden required field is not asked', (await page.locator('[role=status]').count()) === 1);

  // Old input with the script: errors keep the visitor's choices and the ranking order.
  await page.goto(base + '/form/browser');
  await page.check('#skriveri-browser-kind-2');
  await page.click('button[aria-label="Move y down"]');
  await Promise.all([page.waitForNavigation(), page.click('button[type=submit]')]);
  check('error for the empty extra field', (await page.locator('[data-skriveri-errors] a').allInnerTexts()).some(t => t.startsWith('Extra')));
  check('the choice is kept', await page.locator('#skriveri-browser-kind-2').isChecked());
  check('the conditional field is shown again', await page.locator('[data-skriveri-field=extra]').evaluate(e => !e.hidden));
  check('the ranking order is kept', (await labels()).join() === 'x,z,y');
  check('no script errors', errors.length === 0, errors.join('; '));

  await browser.close();
  console.log(JSON.stringify(results, null, 1));
  process.exit(results.every(r => r.ok) ? 0 : 1);
})().catch(e => { console.log(JSON.stringify(results, null, 1)); console.error(e); process.exit(2); });
`

// TestTheFormWorksInARealBrowser loads rendered forms in Chromium, through
// Playwright, and checks the script: conditions, the ranking, the stars, and
// a submission, over a real HTTP server. It is skipped where Node or
// Playwright is not installed, unless SKRIVERI_REQUIRE_BROWSER is set (CI sets
// it), when that is a failure.
func TestTheFormWorksInARealBrowser(t *testing.T) {
	missing := t.Skipf
	if os.Getenv("SKRIVERI_REQUIRE_BROWSER") != "" {
		missing = t.Fatalf
	}
	node, err := exec.LookPath("node")
	if err != nil {
		missing("node is not installed")
	}
	if out, err := exec.Command(node, "-e", "require('playwright')").CombinedOutput(); err != nil {
		missing("playwright is not installed: %s", bytes.TrimSpace(out))
	}
	s := newPageSite(t, formOptions{noContact: true, forms: map[string]string{"browser.yaml": browserYAML}})

	// The server hands each request of the browser to the application.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		req, err := http.NewRequest(r.Method, r.URL.RequestURI(), bytes.NewReader(body))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		req.Header = r.Header.Clone()
		req.Host = r.Host
		res := s.Client.Client.WithoutRedirects().Do(req)
		for k, v := range res.Header {
			w.Header()[k] = v
		}
		w.WriteHeader(res.Status)
		_, _ = io.WriteString(w, res.Body)
	}))
	defer server.Close()

	dir := t.TempDir()
	script := filepath.Join(dir, "browser.js")
	if err := os.WriteFile(script, []byte(browserScript), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, script, server.URL)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the browser check failed: %v\n%s", err, out.String())
		}
	case <-time.After(90 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("the browser check timed out:\n%s", out.String())
	}
	t.Logf("browser check:\n%s", out.String())

	got := s.stored(t, "browser")
	if len(got) != 2 {
		t.Fatalf("stored %v", got)
	}
	// Newest first: the second round, then the full one.
	full, second := got[1], got[0]
	if fmt.Sprintf("%v|%v|%v|%v|%v", full["kind"], full["extra"], full["rank"], full["stars"], full["note"]) != "b|Hello <b>there</b>|[z x y]|4|A note" {
		t.Errorf("full round = %v", full)
	}
	if _, ok := second["extra"]; ok || second["kind"] != "a" {
		t.Errorf("second round = %v", second)
	}
	if strings.Contains(fmt.Sprint(got), "fax_number") {
		t.Errorf("the honeypot was stored: %v", got)
	}
}
