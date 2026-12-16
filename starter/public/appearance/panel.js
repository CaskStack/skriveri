'use strict';

const form = document.querySelector('#appearance');
const frame = document.querySelector('#preview');
const feedback = document.querySelector('#status');
const colors = form.querySelectorAll('input[type=color]');
const widths = form.querySelectorAll('[data-width]');
let previewCSS;
let timer;
let sequence = 0;
let writing = false;

function statusMessage(message, error = false) {
    feedback.toggleAttribute('data-error', error);
    feedback.textContent = message;
}

function render() {
    const doc = frame.contentDocument;
    if (!doc || !doc.head || previewCSS === undefined) return;
    const link = doc.querySelector('link[href="/design/theme.css"]');
    if (link) link.disabled = true;
    let draft = doc.getElementById('draft');
    if (!draft) {
        draft = doc.createElement('style');
        draft.id = 'draft';
        doc.head.append(draft);
    }
    draft.textContent = previewCSS;
}
frame.addEventListener('load', render);

for (const button of widths) {
    button.addEventListener('click', () => {
        for (const option of widths) option.setAttribute('aria-pressed', String(option === button));
        frame.classList.toggle('phone', button.dataset.width === 'mobile');
    });
}

async function request(action) {
    if (writing) return;
    clearTimeout(timer);
    const current = ++sequence;
    const body = new URLSearchParams(new FormData(form));
    body.set('action', action);
    writing = action !== 'preview';
    const controls = form.querySelectorAll('fieldset, button[type=submit]');
    if (writing) {
        for (const control of controls) control.disabled = true;
        statusMessage('Updating site…');
    }
    try {
        const response = await fetch(form.getAttribute('action'), {
            method: 'POST', body, headers: {Accept: 'application/json'}, redirect: 'error'
        });
        const result = await response.json();
        if (current !== sequence) return;
        if (!response.ok || result.error) {
            statusMessage(result.error || 'Check your settings and try again.', true);
            return;
        }
        if (writing) {
            window.location.reload();
            return;
        }
        if (typeof result.css !== 'string') throw new Error('Missing preview');
        previewCSS = result.css;
        render();
        statusMessage(result.message || 'Preview updated. Apply to change the public site.');
    } catch {
        if (current === sequence) statusMessage('Could not verify the update. Reload the page and check your settings.', true);
    } finally {
        if (current === sequence && writing) {
            for (const control of controls) control.disabled = false;
            writing = false;
        }
    }
}

form.addEventListener('input', () => {
    if (writing) return;
    for (const color of colors) document.getElementById(color.name).textContent = color.value;
    document.querySelector('#measure').textContent = form.elements.measure.value + ' rem';
    ++sequence;
    clearTimeout(timer);
    timer = setTimeout(() => request('preview'), 240);
});

form.addEventListener('submit', event => {
    event.preventDefault();
    request(event.submitter?.value || 'preview');
});
