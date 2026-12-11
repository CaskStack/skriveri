import '@testing-library/jest-dom/vitest';
import { cleanup } from '@testing-library/react';
import { afterEach } from 'vitest';

afterEach(() => cleanup());

// jsdom has no layout, so the pieces of the browser the panel measures or
// opens are given the smallest working stand-ins.
class ResizeObserverStub {
    observe() {}
    unobserve() {}
    disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub;

Element.prototype.scrollIntoView ??= () => {};

// <dialog>: showModal and close set the `open` attribute and fire "close",
// as a browser does.
const dialog = HTMLDialogElement.prototype;
if (typeof dialog.showModal !== 'function') {
    dialog.showModal = function showModal(this: HTMLDialogElement) {
        this.setAttribute('open', '');
    };
}
if (typeof dialog.close !== 'function') {
    dialog.close = function close(this: HTMLDialogElement) {
        if (!this.hasAttribute('open')) return;
        this.removeAttribute('open');
        this.dispatchEvent(new Event('close'));
    };
}
