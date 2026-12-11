// Types and helpers for the control panel's form pages. They mirror the
// "Forms" section of docs/control-panel-contract.md; change both together.
import type { Pagination } from '../types';

/** What the user may do with one form: submissions (view, edit, delete) and its configuration. */
export type FormCan = { view: boolean; edit: boolean; delete: boolean; configure: boolean };

/** The page prop `permissions` of every form page; the tab bar reads it. */
export type FormPermissions = FormCan;

export type FormSummary = { handle: string; title: string; stores: boolean };

export type SubmissionStatus = 'submitted' | 'spam';

export type FormListItem = FormSummary & { count: number; spam: number; latest: string | null; can: FormCan };

export type FormsIndexProps = {
    forms: FormListItem[];
    permissions: { create: boolean };
};

/** One form on the dashboard. */
export type DashboardForm = { handle: string; title: string; count: number; latest: string | null };

export type SubmissionRow = {
    id: string;
    created_at: string;
    status: SubmissionStatus;
    fake: boolean;
    site: string;
    values: Record<string, string>;
};

export type SubmissionFile = { name: string; size: number; type: string; path: string | null; url: string | null; kept: boolean };

export type SubmissionField = {
    handle: string;
    label: string;
    type: string;
    value: unknown;
    display: string;
    files?: SubmissionFile[];
};

export type SubmissionDetail = {
    id: string;
    status: SubmissionStatus;
    fake: boolean;
    site: string;
    created_at: string;
    finalized_at: string | null;
    sections: { display: string; instructions: string; fields: SubmissionField[] }[];
    unknown: { handle: string; value: unknown; display: string }[];
};

export type ExportFormat = { handle: string; title: string; extension: string };

export type FormSubmissionsProps = {
    form: FormSummary;
    permissions: FormCan;
    columns: { handle: string; label: string; type: string }[];
    submissions: SubmissionRow[];
    filters: { status: SubmissionStatus; all_sites: boolean };
    pagination: Pagination;
    counts: { submitted: number; spam: number };
    all_sites_available: boolean;
    export: { url: string; formats: ExportFormat[]; columns: { handle: string; label: string }[] };
    fake: { available: boolean; count: number };
    embed: string;
};

export type FormSubmissionProps = { form: FormSummary; permissions: FormCan; submission: SubmissionDetail };

export type BulkResult = {
    results: { id: string; ok: boolean; code?: 'submission_not_found' | 'forbidden' | 'failed'; message?: string }[];
    succeeded: number;
    failed: number;
    message: string;
};

export type BulkAction = 'delete' | 'spam' | 'not-spam';

/** Turns a title into a form handle suggestion: runs of other characters become "-", at most 64 characters. */
export function suggestHandle(title: string, slugify: (value: string) => string): string {
    return slugify(title).slice(0, 64).replace(/-+$/, '');
}

/** The form's pages, as the tab bar and the pages link to them. */
export function formUrls(base: string, handle: string) {
    const root = `${base.replace(/\/+$/, '')}/forms/${encodeURIComponent(handle)}`;

    return {
        index: `${base.replace(/\/+$/, '')}/forms`,
        submissions: root,
        submission: (id: string) => `${root}/submissions/${encodeURIComponent(id)}`,
        build: `${root}/build`,
        connect: `${root}/connect`,
        settings: `${root}/settings`,
        fake: `${root}/fake`,
        bulk: (action: BulkAction) => `${root}/submissions/${action}`,
    };
}

/** A URL safe to link to: same-site paths and http(s) only. */
export function safeHref(url: string | null | undefined): string | null {
    if (!url) {
        return null;
    }
    if (url.startsWith('/') && !url.startsWith('//')) {
        return url;
    }
    try {
        const parsed = new URL(url);

        return parsed.protocol === 'https:' || parsed.protocol === 'http:' ? parsed.href : null;
    } catch {
        return null;
    }
}

/** A mailto: link for a visitor-typed address, or null when it doesn't look like one. */
export function mailtoHref(address: string): string | null {
    const value = address.trim();

    return /^[^\s@<>]+@[^\s@<>]+$/.test(value) ? `mailto:${encodeURIComponent(value).replace(/%40/g, '@')}` : null;
}
