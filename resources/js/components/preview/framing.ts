// Whether the application lets its pages be shown in a frame. A page that
// forbids it leaves the split view blank, and the page's script cannot read
// why, so the panel asks for the page's headers once per preview. See "When
// the page cannot be framed" in docs/control-panel-contract.md.

import { useEffect, useRef, useState } from 'react';

/** True when the headers forbid showing the page in a frame on `origin`. */
export function forbidsFraming(headers: Headers, origin: string): boolean {
    if (headers.get('X-Skriveri-Preview-Frame')?.trim().toLowerCase() === 'blocked') return true;
    if (
        (headers.get('X-Frame-Options') ?? '')
            .split(',')
            .some((v) => v.trim().toUpperCase() === 'DENY')
    ) {
        return true;
    }

    // Several policies may be joined with commas; the page must pass each of them.
    for (const policy of (headers.get('Content-Security-Policy') ?? '').split(',')) {
        for (const directive of policy.split(';')) {
            const [name, ...sources] = directive.trim().split(/\s+/);
            if (name?.toLowerCase() !== 'frame-ancestors') continue;
            const listed = sources.map((s) => s.toLowerCase());
            const own = origin.toLowerCase();
            const ownHost = own.replace(/^[a-z][a-z0-9+.-]*:\/\//, '');
            if (!listed.some((s) => s === '*' || s === "'self'" || s === own || s === ownHost)) return true;
            break;
        }
    }

    return false;
}

/**
 * Whether the preview page, asked for once per token, says it can't be
 * framed. A failed request, or a page on another origin, is no evidence:
 * the answer stays false then.
 */
export function useFramingBlocked(url: string | null, token: string | null): boolean {
    const [blocked, setBlocked] = useState(false);
    const urlRef = useRef(url);
    urlRef.current = url;
    const hasUrl = url !== null;

    useEffect(() => {
        setBlocked(false);
        const address = urlRef.current;
        if (!token || !address) return;
        let target: URL;
        try {
            target = new URL(address, window.location.href);
        } catch {
            return;
        }
        if (target.origin !== window.location.origin) return;
        let current = true;
        fetch(address, { method: 'HEAD', credentials: 'same-origin', cache: 'no-store' })
            .then((response) => {
                if (current && response.type !== 'opaque' && forbidsFraming(response.headers, window.location.origin)) setBlocked(true);
            })
            .catch(() => {});

        return () => {
            current = false;
        };
        // Once per token (and once the address is known for it).
    }, [token, hasUrl]);

    return blocked;
}
