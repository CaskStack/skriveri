// The live preview's conversation with the server: start, update (debounced,
// one request at a time), restart when the token has expired, end. See "Live
// preview" in docs/control-panel-contract.md. The hook holds no DOM: the
// pane shows what it returns.

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { ApiError, requestJson } from '../../lib/api';
import type { PreviewAnswer, PreviewConfig } from '../../types';

/** How long after the last change the values are sent. */
export const debounceMs = 400;

/** The body of a preview request: what a save would send, plus the entry. */
export type PreviewBody = {
    collection: string;
    entry: string | null;
    slug: string;
    status: string;
    date: string | null;
    data: Record<string, unknown>;
};

export type PreviewError = {
    message: string;
    /** `stale`: the last good preview still shows and the next change tries again. */
    code: string;
};

export type PreviewState = {
    /** The iframe's address from the latest answer; null before the first. */
    url: string | null;
    /** The preview's token; null until the first answer. */
    token: string | null;
    /** Changes after every successful answer, even with the same url: the frame loads again. */
    version: number;
    /** A request is in flight, or one is waiting for its debounce. */
    updating: boolean;
    problems: Record<string, string[]>;
    error: PreviewError | null;
    /** Why nothing is being sent: the values can't be previewed yet. Null when they can. */
    held: string | null;
    /** Sends the values now and reloads the frame. */
    refresh: () => void;
    /** Reloads the frame, sending the values first when they changed and have not gone yet. */
    reload: () => void;
    /** Tries again after an error. */
    retry: () => void;
};

/**
 * Saving an entry makes the page mount again with the saved entry, and the
 * new page would end this preview and start another. Instead, a preview
 * whose page unmounts waits a moment to be claimed by the page that takes
 * its place (the same entry of the same collection); if none does, it ends.
 */
const handoffMs = 1500;
let orphan: { id: string; token: string; url: string | null; timer: ReturnType<typeof setTimeout> } | null = null;

/** Forgets a preview waiting for the next page, without ending it (for tests, which share this module). */
export function forgetHandoff(): void {
    if (orphan) clearTimeout(orphan.timer);
    orphan = null;
}

function claim(id: string): { token: string; url: string | null } | null {
    if (!orphan || orphan.id !== id) return null;
    clearTimeout(orphan.timer);
    const found = { token: orphan.token, url: orphan.url };
    orphan = null;

    return found;
}

const withToken = (template: string, token: string) => template.replace('{token}', encodeURIComponent(token));

/** The words of a failed request: the entry's own validation message when there is one. */
function messageOf(error: unknown): string {
    if (error instanceof ApiError) {
        const first = Object.entries(error.errors).find(([key]) => !key.startsWith('label.'))?.[1][0];

        return first ?? error.message;
    }

    return error instanceof Error ? error.message : 'The preview could not be updated.';
}

/** A 404 of the token, or a body that names another preview's entry: start again. */
function restartable(error: unknown): boolean {
    if (!(error instanceof ApiError)) return false;
    if (error.status === 404 && (error.code === 'preview_not_found' || error.code === '')) return true;

    return error.status === 422 && ('collection' in error.errors || 'id' in error.errors);
}

export function usePreview({ config, body, enabled, hold = null }: { config: PreviewConfig; body: PreviewBody; enabled: boolean; hold?: string | null }): PreviewState {
    const [url, setUrl] = useState<string | null>(null);
    const [version, setVersion] = useState(0);
    const [token, setToken] = useState<string | null>(null);
    const [updating, setUpdating] = useState(false);
    const [problems, setProblems] = useState<Record<string, string[]>>({});
    const [error, setError] = useState<PreviewError | null>(null);

    const key = useMemo(() => JSON.stringify(body), [body]);

    // Everything the asynchronous parts read lives in one ref, so a request
    // that returns late sees the page as it is now, not as it was.
    const st = useRef({
        enabled: false,
        generation: 0,
        token: null as string | null,
        inflight: false,
        dirty: false,
        timer: null as ReturnType<typeof setTimeout> | null,
        started: false,
        lastKey: null as string | null,
        body,
        key,
        config,
    });
    st.current.body = body;
    st.current.key = key;
    st.current.config = config;

    const entryId = `${config.start_url}|${body.collection}|${body.entry ?? ''}`;
    const unmounting = useRef(false);
    useEffect(
        () => () => {
            unmounting.current = true;
        },
        [],
    );
    const urlRef = useRef<string | null>(null);

    const end = useCallback((token: string, keepalive = true) => {
        // Not ending a preview is harmless (it expires); a failure here is no one's business.
        requestJson(withToken(st.current.config.end_url, token), { method: 'DELETE', keepalive }).catch(() => {});
    }, []);

    const send = useCallback(async (): Promise<PreviewAnswer> => {
        const s = st.current;
        const sent = s.body;
        if (s.token) {
            try {
                return await requestJson<PreviewAnswer>(withToken(s.config.update_url, s.token), { method: 'PUT', json: sent });
            } catch (e) {
                if (!restartable(e)) throw e;
                // Expired or ended: nothing is lost, the values are in the form.
                s.token = null;
            }
        }

        return requestJson<PreviewAnswer>(s.config.start_url, { method: 'POST', json: sent });
    }, []);

    const pump = useCallback(async () => {
        const s = st.current;
        if (!s.enabled || s.inflight || !s.dirty) return;
        s.dirty = false;
        s.inflight = true;
        s.started = true;
        const generation = s.generation;
        const sentKey = s.key;
        setUpdating(true);
        try {
            const answer = await send();
            if (generation !== s.generation) {
                // Closed while the request was out: don't leave its preview behind.
                end(answer.token);

                return;
            }
            s.token = answer.token;
            setToken(answer.token);
            s.lastKey = sentKey;
            if (answer.url) {
                urlRef.current = answer.url;
                setUrl(answer.url);
            }
            setVersion((v) => v + 1);
            setProblems(answer.problems ?? {});
            setError(null);
        } catch (e) {
            if (generation !== s.generation) return;
            setError({ message: messageOf(e), code: e instanceof ApiError ? e.code || String(e.status) : 'network' });
        } finally {
            if (generation === s.generation) {
                s.inflight = false;
                if (s.dirty && s.timer === null) {
                    // Values changed while the request was out: send them now (a waiting debounce will do it otherwise).
                    void pump();
                } else if (!s.dirty && s.timer === null) {
                    setUpdating(false);
                }
            }
        }
    }, [send, end]);

    // Open and close.
    useEffect(() => {
        if (!enabled) return;
        const s = st.current;
        s.enabled = true;
        s.generation += 1;
        s.started = false;
        s.lastKey = null;
        const handed = body.entry === null ? null : claim(entryId);
        if (handed) {
            s.token = handed.token;
            setToken(handed.token);
            urlRef.current = handed.url;
            setUrl(handed.url);
        }

        return () => {
            s.enabled = false;
            s.generation += 1;
            s.inflight = false;
            s.dirty = false;
            if (s.timer !== null) clearTimeout(s.timer);
            s.timer = null;
            if (s.token) {
                const token = s.token;
                if (unmounting.current && body.entry !== null) {
                    // Leave it to the page that replaces this one, or end it shortly.
                    if (orphan) end(orphan.token);
                    if (orphan) clearTimeout(orphan.timer);
                    orphan = {
                        id: entryId,
                        token,
                        url: urlRef.current,
                        timer: setTimeout(() => {
                            orphan = null;
                            end(token);
                        }, handoffMs),
                    };
                } else {
                    end(token);
                }
            }
            s.token = null;
            urlRef.current = null;
            setUrl(null);
            setToken(null);
            setProblems({});
            setError(null);
            setUpdating(false);
        };
    // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [enabled, end]);

    // A change to the values: the first goes at once, the rest after a pause.
    useEffect(() => {
        const s = st.current;
        if (!enabled) return;
        if (hold) {
            // Values the server could only refuse: wait until they can be previewed.
            if (s.timer !== null) clearTimeout(s.timer);
            s.timer = null;
            s.dirty = false;
            if (!s.inflight) setUpdating(false);

            return;
        }
        if (s.lastKey === key) return;
        s.dirty = true;
        if (s.timer !== null) clearTimeout(s.timer);
        const fire = () => {
            s.timer = null;
            void pump();
        };
        if (!s.started) {
            s.timer = null;
            void pump();
        } else {
            setUpdating(true);
            s.timer = setTimeout(fire, debounceMs);
        }

        return undefined;
    }, [key, enabled, hold, pump]);

    // Leaving the page: the unmount above covers a client-side visit; this covers closing the tab.
    useEffect(() => {
        if (!enabled) return;
        const onHide = () => {
            const token = st.current.token;
            if (token) end(token);
            if (orphan) end(orphan.token);
        };
        window.addEventListener('pagehide', onHide);

        return () => window.removeEventListener('pagehide', onHide);
    }, [enabled, end]);

    const flush = useCallback(() => {
        const s = st.current;
        if (s.timer !== null) clearTimeout(s.timer);
        s.timer = null;
        void pump();
    }, [pump]);

    const refresh = useCallback(() => {
        const s = st.current;
        if (!s.enabled) return;
        s.dirty = true;
        flush();
    }, [flush]);

    const reload = useCallback(() => {
        const s = st.current;
        if (s.dirty) {
            flush();
        } else if (s.token) {
            setVersion((v) => v + 1);
        }
    }, [flush]);

    const retry = useCallback(() => {
        setError(null);
        refresh();
    }, [refresh]);

    return { url, token, version, updating, problems, error, held: enabled ? hold : null, refresh, reload, retry };
}
