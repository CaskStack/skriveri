// The asset endpoints (docs/control-panel-contract.md, "Assets") and the
// helpers the Assets page and the assets field share.

import type { Asset, AssetFolder, AssetListing, AssetReference, UploadRules } from '../types';
import { postForm, requestJson } from './api';
import { cpUrl, withQuery } from './paths';

/** The Assets page for dir. */
export function assetsPageUrl(base: string, dir = ''): string {
    return withQuery(cpUrl(base, 'assets'), { dir });
}

/** Calls the asset endpoints under the panel's path. */
export function assetsApi(base: string) {
    const url = (...segments: string[]) => cpUrl(base, 'assets', ...segments);

    return {
        browse: (dir: string, signal?: AbortSignal) => requestJson<AssetListing>(withQuery(url('browse'), { dir }), { signal }),

        lookup: async (paths: string[], signal?: AbortSignal): Promise<Record<string, Asset | null>> => {
            const query = new URLSearchParams();
            for (const path of paths) {
                query.append('path', path);
            }
            const result = await requestJson<{ assets: Record<string, Asset | null> }>(`${url('lookup')}?${query}`, { signal });

            return result.assets ?? {};
        },

        /** Uploads files into dir; nothing is stored unless every file passes. */
        upload: async (dir: string, files: File[], onProgress?: (fraction: number) => void, signal?: AbortSignal): Promise<Asset[]> => {
            const form = new FormData();
            form.append('dir', dir);
            for (const file of files) {
                form.append('files[]', file, file.name);
            }
            const result = await postForm<{ assets: Asset[] }>(url(), form, onProgress, signal);

            return result.assets ?? [];
        },

        createFolder: async (dir: string, name: string): Promise<AssetFolder> =>
            (await requestJson<{ folder: AssetFolder }>(url('folders'), { method: 'POST', json: { dir, name } })).folder,

        thumbnail: async (path: string, signal: AbortSignal) =>
            (await requestJson<{ url: string }>(withQuery(url('thumbnail'), { path }), { signal })).url,

        metadata: async (path: string, alt: string, caption: string) =>
            (await requestJson<{ asset: Asset }>(url('metadata'), { method: 'POST', json: { path, alt, caption } })).asset,

        move: async (from: string, to: string) =>
            (await requestJson<{ asset: Asset }>(url('move'), { method: 'POST', json: { from, to } })).asset,

        references: async (path: string): Promise<AssetReference[]> =>
            (await requestJson<{ references: AssetReference[] }>(withQuery(url('references'), { path }))).references ?? [],

        deleteAsset: (path: string) => requestJson<{ deleted: string }>(withQuery(url(), { path }), { method: 'DELETE' }),

        deleteFolder: (path: string) => requestJson<{ deleted: string }>(withQuery(url('folders'), { path }), { method: 'DELETE' }),
    };
}

export type AssetsApi = ReturnType<typeof assetsApi>;

const units = ['bytes', 'KB', 'MB', 'GB'];

/** 1536 → "1.5 KB"; 17000000 → "16.2 MB". */
export function formatBytes(bytes: number): string {
    if (!Number.isFinite(bytes) || bytes < 0) {
        return '';
    }
    if (bytes < 1024) {
        return bytes === 1 ? '1 byte' : `${bytes} bytes`;
    }
    let value = bytes;
    let unit = 0;
    while (value >= 1024 && unit < units.length - 1) {
        value /= 1024;
        unit++;
    }

    // One decimal below 100, so 16.2 MB isn't shown as the 16 MB limit.
    const shown = value >= 100 ? String(Math.round(value)) : value.toFixed(1).replace(/\.0$/, '');

    return `${shown} ${units[unit]}`;
}

/** "Cover.JPG" → "jpg"; "" when the name has none. */
export function extensionOf(name: string): string {
    const dot = name.lastIndexOf('.');

    return dot > 0 ? name.slice(dot + 1).toLowerCase() : '';
}

/**
 * Why the server would refuse file, as far as the browser can tell, or null.
 * The server still decides: it also checks the file's content.
 */
export function precheck(file: File, rules: UploadRules | undefined): string | null {
    if (!rules) {
        return null;
    }
    const ext = extensionOf(file.name);
    const allowed = rules.extensions.map((e) => e.toLowerCase().replace(/^\./, ''));
    if (allowed.length > 0 && !allowed.includes(ext)) {
        return ext === ''
            ? `This file has no extension. Allowed types: ${allowed.join(', ')}.`
            : `.${ext} files aren’t allowed. Allowed types: ${allowed.join(', ')}.`;
    }
    if (rules.max_bytes > 0 && file.size > rules.max_bytes) {
        return `This file is ${formatBytes(file.size)}; the limit is ${formatBytes(rules.max_bytes)}.`;
    }
    if (file.size === 0) {
        return 'This file is empty.';
    }

    return null;
}

/** The accept attribute for a file input, from the allowed extensions. */
export function acceptFor(rules: UploadRules | undefined): string | undefined {
    if (!rules || rules.extensions.length === 0) {
        return undefined;
    }

    return rules.extensions.map((e) => `.${e.replace(/^\./, '')}`).join(',');
}

/** The asset's URL made absolute against the current page. */
export function absoluteUrl(url: string): string {
    try {
        return new URL(url, window.location.href).href;
    } catch {
        return url;
    }
}

/** Copies text to the clipboard; resolves false when the browser refuses. */
export async function copyText(text: string): Promise<boolean> {
    try {
        if (navigator.clipboard && window.isSecureContext) {
            await navigator.clipboard.writeText(text);

            return true;
        }
    } catch {
        // Fall back below.
    }
    // Plain HTTP on a LAN address has no clipboard API.
    const area = document.createElement('textarea');
    area.value = text;
    area.setAttribute('readonly', '');
    area.style.position = 'fixed';
    area.style.opacity = '0';
    const active = document.activeElement as HTMLElement | null;
    document.body.appendChild(area);
    area.select();
    let ok = false;
    try {
        ok = document.execCommand('copy');
    } catch {
        ok = false;
    }
    area.remove();
    active?.focus();

    return ok;
}

/** A plain description of an asset's kind. */
export function kindLabel(asset: Pick<Asset, 'kind' | 'name'>): string {
    const ext = extensionOf(asset.name).toUpperCase();
    const kind = { image: 'Image', video: 'Video', audio: 'Audio', document: 'Document', other: 'File' }[asset.kind] ?? 'File';

    return ext ? `${kind} (${ext})` : kind;
}
