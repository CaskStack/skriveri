// Every panel URL is built from the shared skriveri.path prop, so the panel
// works wherever SKRIVERI_CP_PATH puts it.

/** Joins the panel's path with the given segments, encoding each one. */
export function cpUrl(base: string, ...segments: string[]): string {
    const root = base.replace(/\/+$/, '');
    const rest = segments.map((s) => encodeURIComponent(s)).join('/');

    return rest === '' ? root || '/' : `${root}/${rest}`;
}

/** Appends the non-empty values of params as a query string. */
export function withQuery(url: string, params: Record<string, string | number | undefined | null>): string {
    const query = new URLSearchParams();
    for (const [key, value] of Object.entries(params)) {
        if (value !== undefined && value !== null && value !== '') {
            query.set(key, String(value));
        }
    }
    const qs = query.toString();

    return qs === '' ? url : `${url}?${qs}`;
}
