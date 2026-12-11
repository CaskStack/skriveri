// What the editor remembers about the preview between pages and visits:
// whether it is open, the width choice, and where the divider is. One key,
// nothing personal. Storage may be missing or full (private windows, blocked
// cookies); then the choices last only until the page is left.

export type PreviewWidth = 'phone' | 'tablet' | 'full';

export type Remembered = {
    open: boolean;
    width: PreviewWidth;
    /** The preview's share of the space beside the sidebar, from minSplit to maxSplit. */
    split: number;
};

export const storageKey = 'skriveri.preview';
export const minSplit = 0.25;
export const maxSplit = 0.75;
export const defaultRemembered: Remembered = { open: false, width: 'full', split: 0.5 };

/** Keeps a divider position inside the range the page can lay out. */
export function clampSplit(value: number): number {
    return Number.isFinite(value) ? Math.min(maxSplit, Math.max(minSplit, value)) : defaultRemembered.split;
}

export function loadRemembered(): Remembered {
    try {
        const raw = window.localStorage.getItem(storageKey);
        if (!raw) return { ...defaultRemembered };
        const data = JSON.parse(raw) as Partial<Remembered> | null;
        if (!data || typeof data !== 'object') return { ...defaultRemembered };

        return {
            open: data.open === true,
            width: data.width === 'phone' || data.width === 'tablet' || data.width === 'full' ? data.width : defaultRemembered.width,
            split: typeof data.split === 'number' ? clampSplit(data.split) : defaultRemembered.split,
        };
    } catch {
        return { ...defaultRemembered };
    }
}

export function saveRemembered(value: Remembered): void {
    try {
        window.localStorage.setItem(storageKey, JSON.stringify(value));
    } catch {
        // Storage is unavailable or full: the choice is not kept.
    }
}
