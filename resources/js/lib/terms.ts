// The terms field's search endpoint (docs/control-panel-contract.md,
// "Taxonomies"), and how the field turns typed text into a term's slug.

import type { TermSearchResult } from '../types';
import { requestJson } from './api';
import { cpUrl, withQuery } from './paths';

/** Calls a taxonomy's term search endpoint under the panel's path. */
export function termsApi(base: string) {
    return {
        /** Terms whose title or slug contains q, the most used first. */
        search: (taxonomy: string, params: { q: string; limit?: number }, signal?: AbortSignal) =>
            requestJson<TermSearchResult>(withQuery(cpUrl(base, 'taxonomies', taxonomy, 'terms', 'search'), params), { signal }),
    };
}

/** Letters the server writes as plain ASCII before making a slug; the rest lose their accents by NFKD. */
const folds: Record<string, string> = { æ: 'ae', œ: 'oe', ø: 'o', ß: 'ss', đ: 'd', ð: 'd', ł: 'l', þ: 'th' };

/**
 * Turns typed text into a term's slug as the server does (content.Slugify):
 * "Laravel Go" becomes "laravel-go", "Ærø" becomes "aero". Returns "" when
 * the text has no letters or digits to use.
 */
export function termSlug(text: string): string {
    const slug = text
        .toLowerCase()
        .replace(/[æœøßđðłþ]/g, (c) => folds[c] ?? c)
        .normalize('NFKD')
        .replace(/\p{Mn}/gu, '')
        .replace(/[^a-z0-9]+/g, '-')
        .replace(/^-+|-+$/g, '');
    if (slug.length <= 200) {
        return slug;
    }
    const cut = slug.slice(0, 200);

    return (slug[200] === '-' ? cut : cut.slice(0, Math.max(cut.lastIndexOf('-'), 0))).replace(/^-+|-+$/g, '');
}

/** A slug made readable, as the server titles a term without one: "laravel-go" is "Laravel Go". */
export function termTitle(slug: string): string {
    return slug
        .split(/[-_\s]+/)
        .filter(Boolean)
        .map((w) => w.charAt(0).toUpperCase() + w.slice(1))
        .join(' ');
}
