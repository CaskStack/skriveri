// Types for the control panel's pages. They mirror
// docs/control-panel-contract.md; change both together.

export type Status = 'draft' | 'published';

/** Props every control panel page receives. */
export type SharedProps = {
    skriveri: { version: string; path: string };
    user?: { id: string };
    nav: { collections: { handle: string; title: string }[] };
    flash?: { success?: string; error?: string };
    errors: Record<string, string>;
};

export type Collection = {
    handle: string;
    title: string;
    dated: boolean;
    route: string | null;
    blueprint: string;
};

export type FieldType =
    | 'text'
    | 'textarea'
    | 'markdown'
    | 'toggle'
    | 'select'
    | 'date'
    | 'integer'
    | 'slug'
    | 'entries'
    | 'assets';

export type Field = {
    handle: string;
    /** One of FieldType for the built-in types; add-ons may register more. */
    type: FieldType | (string & {});
    display: string;
    instructions: string;
    required: boolean;
    config: Record<string, unknown>;
};

export type SelectOption = { value: string; label: string };

export type Blueprint = { handle: string; title: string; fields: Field[] };

export type EntrySummary = {
    id: string;
    slug: string;
    title: string;
    status: Status;
    /** Published, but dated in the future: not on the site until then. */
    scheduled: boolean;
    date: string | null;
    updated_at: string;
};

export type Entry = {
    id: string;
    slug: string;
    status: Status;
    /** Published, but dated in the future: not on the site until then. */
    scheduled: boolean;
    date: string | null;
    data: Record<string, unknown>;
};

export type EntryOption = { id: string; title: string };

/**
 * unreadable: the file was skipped, so its entry isn't on the site.
 * invalid: it was read and is still shown, but has values that break its blueprint.
 * missing: the content directory wasn't found, so there is no content at all.
 */
export type ProblemKind = 'unreadable' | 'invalid' | 'missing';

export type Problem = { path: string; message: string; kind: ProblemKind };

export type DashboardProps = SharedProps & {
    collections: (Collection & { count: number })[];
    problems: Problem[];
};

export type Filters = { search: string; status: '' | Status };

export type Pagination = { page: number; per_page: number; total: number };

export type EntriesIndexProps = SharedProps & {
    collection: Collection;
    entries: EntrySummary[];
    filters: Filters;
    pagination: Pagination;
};

export type EntriesEditProps = SharedProps & {
    collection: Collection;
    blueprint: Blueprint;
    entry: Entry | null;
    options: { entries?: Record<string, EntryOption[]> };
};

/** The JSON body of POST and PUT /collections/{collection}[/{entry}]. */
export type EntryPayload = {
    slug: string;
    status: Status;
    date: string | null;
    data: Record<string, unknown>;
};
