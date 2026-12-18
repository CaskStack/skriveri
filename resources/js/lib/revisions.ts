// The panel's revisions endpoints: a subject's history, one revision
// compared with another version, and restoring one.

import { requestJson } from './api';
import { cpUrl, withQuery } from './paths';
import type { RestoreResult, RevisionPage, RevisionShow } from '../types';

/** The history URL of an entry, or of a global set. */
export function historyUrl(base: string, subject: { collection: string; entry: string } | { global: string }): string {
    return 'global' in subject
        ? cpUrl(base, 'globals', subject.global, 'revisions')
        : cpUrl(base, 'collections', subject.collection, subject.entry, 'revisions');
}

export function fetchHistory(url: string, page: number, signal?: AbortSignal): Promise<RevisionPage> {
    return requestJson<RevisionPage>(withQuery(url, { page: page === 1 ? undefined : page }), { signal });
}

export function fetchRevision(base: string, id: string, against: string, signal?: AbortSignal): Promise<RevisionShow> {
    return requestJson<RevisionShow>(withQuery(cpUrl(base, 'revisions', id), { against: against === 'current' ? undefined : against }), { signal });
}

/**
 * Restores a revision. `version` is the `current_version` the revision's page
 * showed: the restore is refused with 409 `version_conflict` when the entry or
 * set changed since. Leave it empty for a deleted entry.
 */
export function restoreRevision(base: string, id: string, message: string, version = ''): Promise<RestoreResult> {
    return requestJson<RestoreResult>(cpUrl(base, 'revisions', id, 'restore'), { method: 'POST', json: version ? { message, version } : { message } });
}

/** How a revision's action reads in the history. */
export const actionLabels: Record<string, string> = {
    created: 'Created',
    updated: 'Updated',
    published: 'Published',
    unpublished: 'Unpublished',
    restored: 'Restored',
    deleted: 'Deleted',
};
