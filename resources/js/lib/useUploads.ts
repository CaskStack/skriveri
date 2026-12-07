import { useCallback, useEffect, useRef, useState } from 'react';
import type { Asset, UploadRules } from '../types';
import { ApiError } from './api';
import { type AssetsApi, precheck } from './assets';

export type UploadStatus = 'queued' | 'uploading' | 'done' | 'error';

export type UploadItem = {
    id: number;
    name: string;
    size: number;
    status: UploadStatus;
    /** 0 to 1 while uploading. */
    progress: number;
    error?: string;
    asset?: Asset;
};

let nextId = 1;

/** How many files upload at once. */
const parallel = 2;

/**
 * A queue of uploads. Each file is sent in its own request, so each has its
 * own progress and its own error, and one refused file doesn't hold back the
 * rest. Files the browser can tell would be refused (type, size) are marked
 * at once and not sent.
 *
 * onBatchDone runs once every file of a call to add has finished, with the
 * assets that were stored.
 */
export function useUploads(api: AssetsApi, onBatchDone: (stored: Asset[]) => void) {
    const [items, setItems] = useState<UploadItem[]>([]);
    const done = useRef(onBatchDone);
    done.current = onBatchDone;
    const aborts = useRef(new Set<AbortController>());

    useEffect(() => () => aborts.current.forEach((a) => a.abort()), []);

    const patch = useCallback((id: number, change: Partial<UploadItem>) => {
        setItems((list) => list.map((item) => (item.id === id ? { ...item, ...change } : item)));
    }, []);

    const add = useCallback(
        (files: File[], dir: string, rules: UploadRules | undefined) => {
            if (files.length === 0) {
                return;
            }
            const batch = files.map((file) => {
                const problem = precheck(file, rules);

                return {
                    file,
                    item: {
                        id: nextId++,
                        name: file.name,
                        size: file.size,
                        status: problem ? 'error' : 'queued',
                        progress: 0,
                        error: problem ?? undefined,
                    } satisfies UploadItem,
                };
            });
            setItems((list) => [...list.filter((i) => i.status !== 'done'), ...batch.map((b) => b.item)]);

            const pending = batch.filter((b) => b.item.status === 'queued');
            const stored: Asset[] = [];
            let cursor = 0;
            const worker = async () => {
                while (cursor < pending.length) {
                    const { file, item } = pending[cursor++];
                    const abort = new AbortController();
                    aborts.current.add(abort);
                    patch(item.id, { status: 'uploading' });
                    try {
                        const assets = await api.upload(dir, [file], (progress) => patch(item.id, { progress }), abort.signal);
                        stored.push(...assets);
                        patch(item.id, { status: 'done', progress: 1, asset: assets[0] });
                    } catch (error) {
                        if (error instanceof DOMException && error.name === 'AbortError') {
                            return;
                        }
                        patch(item.id, { status: 'error', error: uploadMessage(error) });
                    } finally {
                        aborts.current.delete(abort);
                    }
                }
            };
            void Promise.all(Array.from({ length: Math.min(parallel, pending.length) }, worker)).then(() => {
                if (pending.length > 0) {
                    done.current(stored);
                }
            });
        },
        [api, patch],
    );

    const dismiss = useCallback((id: number) => setItems((list) => list.filter((i) => i.id !== id)), []);
    const clearFinished = useCallback(() => setItems((list) => list.filter((i) => i.status === 'queued' || i.status === 'uploading')), []);

    // Successful uploads leave the list after a few seconds; errors stay
    // until dismissed.
    useEffect(() => {
        if (!items.some((i) => i.status === 'done')) {
            return;
        }
        const timer = window.setTimeout(() => setItems((list) => list.filter((i) => i.status !== 'done')), 6000);

        return () => window.clearTimeout(timer);
    }, [items]);

    const busy = items.some((i) => i.status === 'queued' || i.status === 'uploading');

    return { items, add, dismiss, clearFinished, busy };
}

/** The message for one file's failed upload: its own error, else the response's. */
function uploadMessage(error: unknown): string {
    if (error instanceof ApiError) {
        return error.first('files') ?? error.first('dir') ?? error.message;
    }

    return 'The upload failed. Try again.';
}
