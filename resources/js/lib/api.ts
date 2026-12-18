// A small client for the panel's JSON endpoints (the asset browser, its
// uploads and lookups). Pages still use Inertia; these calls are plain
// fetch (or XMLHttpRequest, for upload progress) with the CSRF token.

/** A refused request, parsed from the endpoint's { message, code, errors } body. */
export class ApiError extends Error {
    readonly status: number;
    readonly code: string;
    readonly errors: Record<string, string[]>;
    /** The whole JSON body, for endpoints that send more, such as a restore's slug_taken entry. */
    readonly body: Record<string, unknown>;

    constructor(status: number, message: string, code = '', errors: Record<string, string[]> = {}, body: Record<string, unknown> = {}) {
        super(message);
        this.name = 'ApiError';
        this.status = status;
        this.code = code;
        this.errors = errors;
        this.body = body;
    }

    /** The first message for key, or for any key that starts with `${key}.`. */
    first(key: string): string | undefined {
        const exact = this.errors[key]?.[0];
        if (exact) {
            return exact;
        }
        const nested = Object.keys(this.errors).find((k) => k.startsWith(`${key}.`));

        return nested ? this.errors[nested][0] : undefined;
    }
}

/**
 * The headers that carry the CSRF token. Laravel's ValidateCSRFToken
 * accepts X-CSRF-TOKEN (from a csrf-token meta tag, when the layout has one)
 * or X-XSRF-TOKEN (from the XSRF-TOKEN cookie it sets on every response,
 * which is what Inertia's own requests send). Both are read on every
 * request, because the token changes when the user signs in or out.
 */
export function csrfHeaders(): Record<string, string> {
    const headers: Record<string, string> = {};
    const meta = document.querySelector<HTMLMetaElement>('meta[name="csrf-token"]')?.content;
    if (meta) {
        headers['X-CSRF-TOKEN'] = meta;
    }
    const cookie = document.cookie.split('; ').find((c) => c.startsWith('XSRF-TOKEN='));
    if (cookie) {
        headers['X-XSRF-TOKEN'] = decodeURIComponent(cookie.slice('XSRF-TOKEN='.length));
    }

    return headers;
}

const fallbackMessages: Record<number, string> = {
    401: 'Your session has ended. Reload the page and sign in again.',
    403: 'You don’t have permission to do that.',
    404: 'That wasn’t found. It may have been moved or deleted.',
    413: 'The file is larger than the server accepts.',
    429: 'Too many requests. Wait a moment and try again.',
    503: 'Assets aren’t available right now.',
};

const expired = 'The page has expired. Reload it and try again.';

/**
 * An ApiError from a response's status, body text (JSON or not), and
 * X-CSRF-Error header. The framework refuses a stale CSRF token with a 403
 * and `X-CSRF-Error: token-mismatch`; reloading the page is the fix.
 */
export function errorFrom(status: number, body: string, csrfError: string | null = null): ApiError {
    if (csrfError === 'token-mismatch') {
        return new ApiError(status, expired);
    }
    try {
        const data = JSON.parse(body) as { message?: unknown; code?: unknown; errors?: unknown };
        if (data && typeof data === 'object') {
            const errors: Record<string, string[]> = {};
            if (data.errors && typeof data.errors === 'object') {
                for (const [key, value] of Object.entries(data.errors as Record<string, unknown>)) {
                    const list = (Array.isArray(value) ? value : [value]).filter((v): v is string => typeof v === 'string');
                    if (list.length > 0) {
                        errors[key] = list;
                    }
                }
            }
            const message = typeof data.message === 'string' && data.message !== '' ? data.message : fallback(status);

            return new ApiError(status, message, typeof data.code === 'string' ? data.code : '', errors, data as Record<string, unknown>);
        }
    } catch {
        // Not JSON, such as a proxy's error page.
    }

    return new ApiError(status, fallback(status));
}

function fallback(status: number): string {
    return fallbackMessages[status] ?? (status === 0 ? 'The server couldn’t be reached. Check your connection and try again.' : `The request failed (HTTP ${status}).`);
}

/** Sends a request and parses its JSON response; throws ApiError when it fails. */
export async function requestJson<T>(url: string, init: { method?: string; json?: unknown; signal?: AbortSignal; keepalive?: boolean } = {}): Promise<T> {
    const headers: Record<string, string> = { Accept: 'application/json', 'X-Requested-With': 'XMLHttpRequest', ...csrfHeaders() };
    if (init.json !== undefined) {
        headers['Content-Type'] = 'application/json';
    }
    let response: Response;
    try {
        response = await fetch(url, {
            method: init.method ?? 'GET',
            headers,
            body: init.json === undefined ? undefined : JSON.stringify(init.json),
            credentials: 'same-origin',
            signal: init.signal,
            keepalive: init.keepalive,
        });
    } catch (error) {
        if (error instanceof DOMException && error.name === 'AbortError') {
            throw error;
        }
        throw new ApiError(0, fallback(0));
    }
    const body = await response.text();
    if (!response.ok) {
        throw errorFrom(response.status, body, response.headers.get('X-CSRF-Error'));
    }
    try {
        return JSON.parse(body) as T;
    } catch {
        throw new ApiError(response.status, 'The server sent a response the panel couldn’t read.');
    }
}

/**
 * Posts form data with XMLHttpRequest, which, unlike fetch, reports upload
 * progress. onProgress receives a fraction from 0 to 1.
 */
export function postForm<T>(url: string, form: FormData, onProgress?: (fraction: number) => void, signal?: AbortSignal): Promise<T> {
    return new Promise((resolve, reject) => {
        const xhr = new XMLHttpRequest();
        xhr.open('POST', url);
        xhr.withCredentials = true;
        xhr.setRequestHeader('Accept', 'application/json');
        xhr.setRequestHeader('X-Requested-With', 'XMLHttpRequest');
        for (const [name, value] of Object.entries(csrfHeaders())) {
            xhr.setRequestHeader(name, value);
        }
        if (onProgress) {
            xhr.upload.addEventListener('progress', (event) => {
                if (event.lengthComputable && event.total > 0) {
                    onProgress(event.loaded / event.total);
                }
            });
        }
        xhr.addEventListener('load', () => {
            if (xhr.status >= 200 && xhr.status < 300) {
                try {
                    resolve(JSON.parse(xhr.responseText) as T);
                } catch {
                    reject(new ApiError(xhr.status, 'The server sent a response the panel couldn’t read.'));
                }
            } else {
                reject(errorFrom(xhr.status, xhr.responseText, xhr.getResponseHeader('X-CSRF-Error')));
            }
        });
        xhr.addEventListener('error', () => reject(errorFrom(0, '')));
        xhr.addEventListener('abort', () => reject(new DOMException('The upload was cancelled.', 'AbortError')));
        signal?.addEventListener('abort', () => xhr.abort());
        xhr.send(form);
    });
}
