// Types for the control panel's pages. They mirror
// docs/control-panel-contract.md; change both together.

export type Status = 'draft' | 'published';

/** What the user may do with one collection's entries. */
export type CollectionAbilities = { view: boolean; create: boolean; edit: boolean; delete: boolean; publish: boolean };

/** What the user may do with a taxonomy's terms. Edit and delete imply view. */
export type TaxonomyAbilities = { view: boolean; edit: boolean; delete: boolean };

/** What the user may do with one global set's values. */
export type GlobalAbilities = { view: boolean; edit: boolean };

/** What the user may do with assets. */
export type AssetAbilities = { view: boolean; upload: boolean; delete: boolean; folders: boolean };

/**
 * What the user may do, when the application describes its users and their
 * roles (Config.User). Absent otherwise: everyone let in may do everything.
 * collections lists only the collections the user may view.
 */
export type Abilities = {
    collections: Record<string, CollectionAbilities>;
    /** The global sets the user may view. Absent when the backend predates globals. */
    globals?: Record<string, GlobalAbilities>;
    assets: AssetAbilities;
    problems: boolean;
    /** The taxonomies the user may view; absent from a backend that predates taxonomies. */
    taxonomies?: Record<string, TaxonomyAbilities>;
    /** With several sites: whether the user may work in each. Absent with one site. */
    sites?: Record<string, boolean>;
};

/** A site of an installation with several sites, as sites.yaml defines it. */
export type Site = {
    handle: string;
    title: string;
    /** Such as "nb-NO". */
    locale: string;
    /** The site's root: a path such as "/no", or an absolute URL. */
    url: string;
    /** Whether it is the default site, the first in sites.yaml. */
    default: boolean;
};

/** Props every control panel page receives. */
export type SharedProps = {
    skriveri: { version: string; path: string };
    /** name and email are present when the application describes its users (Config.User). */
    user?: { id: string; name?: string; email?: string };
    can?: Abilities;
    nav: {
        collections: { handle: string; title: string }[];
        /** The global sets the user may view. Absent when the backend predates globals. */
        globals?: { handle: string; title: string }[];
        /** Absent when the backend predates assets. */
        assets?: { url: string };
        /** The taxonomies the user may view; absent from a backend that predates taxonomies. */
        taxonomies?: { handle: string; title: string }[];
    };
    flash?: { success?: string; error?: string };
    errors: Record<string, string>;
    /** With several sites: the site the panel works in. Absent with one site. */
    site?: Site;
    /** With several sites: the sites the user may work in, in order. Absent with one site. */
    sites?: Site[];
};

export type Collection = {
    handle: string;
    title: string;
    dated: boolean;
    route: string | null;
    blueprint: string;
    /** Whether changes to its entries are recorded as revisions. Absent when the backend predates revisions. */
    revisions?: boolean;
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
    | 'assets'
    | 'terms';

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
    /** The handle of the entry's site; absent from a backend that predates sites. */
    site?: string;
    /** The ID of the entry this one translates; null for an original. */
    origin?: string | null;
};

/** One version of an entry in one site, as the Localisations panel lists it. */
export type Localization = {
    site: string;
    title: string;
    locale: string;
    id: string;
    slug: string;
    status: Status;
    /** The original, which the others translate. */
    original: boolean;
    /** The entry the page edits. */
    current: boolean;
    /** Its page on the public site; null when the collection has no route there. */
    url: string | null;
    /** Its edit page, in its site. */
    cp_url: string;
};

/** What a relationship field shows of an entry it links to or offers. */
export type EntryOption = {
    id: string;
    title: string;
    slug: string;
    status: Status;
    /** Published, but dated in the future: not on the site until then. */
    scheduled: boolean;
    /** RFC 3339; absent when the entry has no date. */
    date?: string;
};

/**
 * A collection an entries field links to. access is "forbidden" when the
 * user may not view it (the field then shows the stored IDs read-only), and
 * "missing" when there is no such collection.
 */
export type EntriesTarget = { handle: string; title: string; access: 'ok' | 'forbidden' | 'missing' };

/** What the edit page sends for one entries field. */
export type EntriesFieldOptions = {
    collections: EntriesTarget[];
    /** The entries the field links to, by ID; null when none of the viewable targets holds the ID. */
    selected: Record<string, EntryOption | null>;
};

/** GET {cp}/collections/{collection}/entries/search. */
export type EntrySearchResult = { entries: EntryOption[]; has_more: boolean };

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
    options: { entries?: Record<string, EntriesFieldOptions>; terms?: Record<string, TermsFieldOptions> };
    /** With several sites, for an entry: its versions, one per site. */
    localizations?: Localization[];
    /** With several sites, for an entry: the sites it may be translated for. */
    localize_to?: { handle: string; title: string }[];
};

export type Taxonomy = {
    handle: string;
    title: string;
    /** The site's route of a term's page, such as "/tags/{slug}"; null without one. */
    route: string | null;
    /** The blueprint of the terms' fields; null when terms have only a title. */
    blueprint: string | null;
};

/** One term as the terms index lists it. */
export type TermSummary = {
    slug: string;
    /** The term's title, or its slug made readable when it has none. */
    title: string;
    /** How many entries use the term, of every status and collection. */
    count: number;
    /** Whether the term has stored data; a term entries use exists without it. */
    stored: boolean;
    updated_at: string | null;
};

export type TermFilters = { search: string; sort: 'title' | 'slug' | 'count'; direction: 'asc' | 'desc' };

export type TaxonomiesIndexProps = SharedProps & {
    taxonomy: Taxonomy;
    terms: TermSummary[];
    filters: TermFilters;
    pagination: Pagination;
};

export type Term = {
    slug: string;
    /** As stored: "" when the term has no title of its own. */
    title: string;
    /** The title, or the slug made readable. */
    display: string;
    data: Record<string, unknown>;
    stored: boolean;
    count: number;
    /** The term's page on the site; null when the taxonomy has no route. */
    url: string | null;
    created_at: string | null;
    updated_at: string | null;
};

export type TermsEditProps = SharedProps & {
    taxonomy: Taxonomy;
    blueprint: Blueprint;
    term: Term | null;
    /** The first entries that use the term, of the collections the user may view. */
    entries: (EntryOption & { collection: string })[];
    options: { entries?: Record<string, EntriesFieldOptions>; terms?: Record<string, TermsFieldOptions> };
};

/** The JSON body of POST /taxonomies/{taxonomy} and PUT /taxonomies/{taxonomy}/{term}. */
export type TermPayload = { slug?: string; title: string; data: Record<string, unknown> };

/** A term as a terms field shows it. */
export type TermOption = { slug: string; title: string; count?: number; stored?: boolean };

/**
 * What the edit page sends for one terms field. access is "forbidden" when
 * the user may not view the taxonomy's terms (the field then offers no
 * suggestions), and "missing" when there is no such taxonomy.
 */
export type TermsFieldOptions = {
    taxonomy: { handle: string; title: string; access: 'ok' | 'forbidden' | 'missing' };
    /** The terms the field holds, by slug. */
    selected: Record<string, TermOption>;
};

/** GET {cp}/taxonomies/{taxonomy}/terms/search. */
export type TermSearchResult = { terms: TermOption[]; has_more: boolean };

/** The JSON body of POST and PUT /collections/{collection}[/{entry}]. */
export type EntryPayload = {
    slug: string;
    status: Status;
    date: string | null;
    data: Record<string, unknown>;
    /** What changed and why, for the entry's history. Optional. */
    message?: string;
};

export type AssetKind = 'image' | 'video' | 'audio' | 'document' | 'other';

/** A file on the assets disk. Its path is what an assets field stores. */
export type Asset = {
    /** "images/cover.jpg", relative to the assets root. */
    path: string;
    name: string;
    /** The folder's path; "" for the root. */
    dir: string;
    url: string;
    size: number;
    mime: string;
    kind: AssetKind;
    modified_at: string;
    width?: number;
    height?: number;
};

export type AssetFolder = { name: string; path: string };

/** The first crumb is { name: "Assets", dir: "" }. */
export type AssetCrumb = { name: string; dir: string };

export type UploadRules = {
    /** The most bytes one file may have. */
    max_bytes: number;
    /** The most files one upload request may carry. The panel sends one file per request. */
    max_files?: number;
    /** Lowercase, without the dot. */
    extensions: string[];
};

/** One folder of the assets disk: the Assets page's props and browse's response. */
export type AssetListing = {
    dir: string;
    breadcrumbs: AssetCrumb[];
    folders: AssetFolder[];
    assets: Asset[];
    upload: UploadRules;
    /** False when the disk has no public URLs or can't be used. */
    available: boolean;
    /** Why, worded for people, when available is false. */
    problem?: string;
};

export type AssetReference = {
    collection: string;
    collection_title: string;
    id: string;
    slug: string;
    title: string;
    /** The assets field's handle. */
    field: string;
    field_display?: string;
    edit_url: string;
};

export type AssetsIndexProps = SharedProps & AssetListing;

/** The Forbidden page: a request the user's roles don't allow. */
export type ForbiddenProps = SharedProps & {
    status: 403;
    code: 'forbidden';
    message: string;
    /** The permission that is missing, such as "edit blog entries". */
    permission: string;
};

/** A global set: site-wide values edited in one place. */
export type GlobalSet = {
    handle: string;
    title: string;
    blueprint: string;
    /** When the values last changed; null before they are first saved. */
    updated_at: string | null;
    /** Whether changes are recorded as revisions. Absent when the backend predates revisions. */
    revisions?: boolean;
    /** With several sites: the site the values are for. */
    site?: string;
};

export type GlobalsEditProps = SharedProps & {
    global: GlobalSet;
    blueprint: Blueprint;
    /** The values by field handle; empty before they are first saved. */
    values: Record<string, unknown>;
    options: { entries?: Record<string, EntriesFieldOptions>; terms?: Record<string, TermsFieldOptions> };
    /** With several sites: the fields whose values are the default site's. */
    inherited?: string[];
    /** With several sites, outside the default site: the default site's values. */
    defaults?: Record<string, unknown> | null;
};

/**
 * The JSON body of PUT /globals/{global}: every value of the set; outside
 * the default site, the values the site overrides.
 */
export type GlobalPayload = { data: Record<string, unknown>; message?: string };

export type RevisionAction = 'created' | 'updated' | 'published' | 'unpublished' | 'restored' | 'deleted';

/** What a revision is of: an entry, or a global set. */
export type RevisionSubject = { kind: 'entry'; collection: string; entry: string } | { kind: 'global'; global: string };

/** One recorded change: who made it, when, and why. */
export type Revision = {
    id: string;
    subject: RevisionSubject;
    action: RevisionAction;
    created_at: string;
    /** Who made the change: a panel user, "MCP", or "console"; null when unknown. */
    actor: { id: string; name: string } | null;
    message: string | null;
    /** The snapshot's title: an entry's title or slug, or the global set's title. */
    title: string;
    /** For an entry's revision. */
    slug?: string;
    status?: Status;
};

/** A revision with its snapshot. */
export type RevisionDetail = Revision & {
    snapshot: { data: Record<string, unknown>; slug?: string; status?: Status; date?: string | null };
};

/** One line of a long text field's line diff. */
export type DiffLine = { op: 'equal' | 'delete' | 'insert'; text: string };

/** How one field differs between two versions. */
export type FieldChange = {
    field: string;
    change: 'added' | 'removed' | 'changed';
    old: unknown;
    new: unknown;
    label: string;
    /** The field's type; "attribute" for an entry's slug, status, and date; null for a field the blueprint no longer has. */
    type: string | null;
    lines?: DiffLine[];
    /** For a list of strings, such as a terms field's slugs: the items only in the newer version, and only in the older. */
    items?: { added: string[]; removed: string[] };
};

/** One side of a comparison: a revision, or the current version (id null); null when that version doesn't exist. */
export type DiffVersion = { id: string | null; current: boolean; created_at: string | null; action?: RevisionAction } | null;

export type RevisionDiff = {
    revision: Revision;
    against: string;
    older: DiffVersion;
    newer: DiffVersion;
    changes: FieldChange[];
};

/** GET {cp}/collections/{collection}/{entry}/revisions and GET {cp}/globals/{global}/revisions. */
export type RevisionPage = { revisions: Revision[]; pagination: Pagination };

/** GET {cp}/revisions/{revision}?against=. */
export type RevisionShow = { revision: RevisionDetail; diff: RevisionDiff; can_restore: boolean; edit_url: string };

/** POST {cp}/revisions/{revision}/restore. */
export type RestoreResult = {
    restored: Revision;
    recorded: Revision | null;
    dropped: string[];
    recreated: boolean;
    message: string;
    redirect: string;
};

export type EntriesDeletedProps = SharedProps & {
    collection: Collection;
    /** Each deleted entry, as the revision of its deletion, newest first. */
    entries: (Revision & { date: string | null })[];
    can_restore: boolean;
    now: string;
};
