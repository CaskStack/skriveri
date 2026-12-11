// Browser storage the panel uses for small conveniences (which blocks are
// collapsed, the preview layout). Storage can be missing (a private window,
// a policy) or full, so every call is guarded: a failure means "not stored".

/** The stored text at a key; null when there is none or storage is unavailable. */
export function readStored(key: string): string | null {
    try {
        return globalThis.localStorage?.getItem(key) ?? null;
    } catch {
        return null;
    }
}

/** Stores text at a key; false when storage is unavailable or full. */
export function writeStored(key: string, value: string): boolean {
    try {
        globalThis.localStorage.setItem(key, value);

        return true;
    } catch {
        return false;
    }
}

/** Forgets a key. */
export function removeStored(key: string): void {
    try {
        globalThis.localStorage?.removeItem(key);
    } catch {
        // Nothing stored, nothing to forget.
    }
}
