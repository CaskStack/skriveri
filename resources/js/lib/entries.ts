// The relationship field's endpoints (docs/control-panel-contract.md,
// "Relationship fields").

import type { EntryOption, EntrySearchResult } from '../types';
import { requestJson } from './api';
import { cpUrl, withQuery } from './paths';

/** The most IDs one lookup takes. */
export const maxEntryLookups = 100;

/** Calls the entry search and lookup endpoints under the panel's path. */
export function entriesApi(base: string) {
    const url = (collection: string, action: 'search' | 'lookup') => cpUrl(base, 'collections', collection, 'entries', action);

    return {
        /** Entries whose title or slug contains q; the most recent first when q is empty. */
        search: (collection: string, params: { q: string; limit?: number; exclude?: string }, signal?: AbortSignal) =>
            requestJson<EntrySearchResult>(withQuery(url(collection, 'search'), params), { signal }),

        /** The entries with the IDs, null for those the collection doesn't hold. */
        lookup: async (collection: string, ids: string[], signal?: AbortSignal): Promise<Record<string, EntryOption | null>> => {
            const found: Record<string, EntryOption | null> = {};
            for (let start = 0; start < ids.length; start += maxEntryLookups) {
                const query = new URLSearchParams();
                for (const id of ids.slice(start, start + maxEntryLookups)) {
                    query.append('id', id);
                }
                const result = await requestJson<{ entries: Record<string, EntryOption | null> }>(`${url(collection, 'lookup')}?${query}`, { signal });
                Object.assign(found, result.entries ?? {});
            }

            return found;
        },
    };
}

export type EntriesApi = ReturnType<typeof entriesApi>;
