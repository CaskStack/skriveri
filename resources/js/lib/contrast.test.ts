import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

// The panel's colour tokens live in css/app.css. Text must reach 4.5:1 and
// UI component boundaries 3:1 (WCAG 2.2 SC 1.4.3 and 1.4.11), in both schemes.
const css = readFileSync('css/app.css', 'utf8');

function tokens(block: string): Record<string, string> {
    const out: Record<string, string> = {};
    for (const m of block.matchAll(/--sk-([a-z-]+):\s*(#[0-9a-fA-F]{6});/g)) out[m[1]] = m[2];
    return out;
}

const darkStart = css.indexOf('prefers-color-scheme: dark');
const light = tokens(css.slice(0, darkStart));
const dark = { ...light, ...tokens(css.slice(darkStart, css.indexOf('@theme'))) };

function luminance(hex: string): number {
    const [r, g, b] = [1, 3, 5].map((i) => {
        const c = parseInt(hex.slice(i, i + 2), 16) / 255;
        return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
    });
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function ratio(a: string, b: string): number {
    const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
    return (hi + 0.05) / (lo + 0.05);
}

describe.each([
    ['light', light],
    ['dark', dark],
])('%s colours', (_name, t) => {
    it.each(['surface', 'canvas', 'sunken'])('subtle text reaches 4.5:1 on %s', (bg) => {
        expect(ratio(t['subtle'], t[bg])).toBeGreaterThanOrEqual(4.5);
    });

    it.each(['surface', 'canvas', 'sunken'])('accent text reaches 4.5:1 on %s', (bg) => {
        expect(ratio(t['accent'], t[bg])).toBeGreaterThanOrEqual(4.5);
    });

    it.each(['surface', 'canvas'])('control borders reach 3:1 on %s', (bg) => {
        expect(ratio(t['line-strong'], t[bg])).toBeGreaterThanOrEqual(3);
    });
});
