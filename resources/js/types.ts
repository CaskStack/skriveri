// Types for the control panel's pages. They mirror
// docs/control-panel-contract.md; change both together.

import type { FormCan } from './lib/forms';

export type Status = 'draft' | 'published';

/** What the user may do with one collection's entries. */
export type CollectionAbilities = { view: boolean; create: boolean; edit: boolean; delete: boolean; publish: boolean };

/** What the user may do with a taxonomy's terms. Edit and delete imply view. */
export type TaxonomyAbilities = { view: boolean; edit: boolean; delete: boolean };

/** What the user may do with one global set's values. */
export type GlobalAbilities = { view: boolean; edit: boolean };

/** What the user may do with forms; the pages' `permissions` prop carries one form's. */
export type FormsAbilities = { create: boolean; forms: Record<string, FormCan> };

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
    /** The forms the user may view; absent from a backend that predates forms. */
    forms?: FormsAbilities;
};

/** One of the contexts a switcher offers. */
export type SwitcherOption = {
    value: string;
    title: string;
    /** Shown after the title, such as a locale. */
    detail?: string;
    /** The page to visit to switch to it. */
    url: string;
};

/**
 * A switcher between contexts the panel works in, such as sites, which an
 * extension shares. Absent without one.
 */
export type Switcher = {
    /** What the contexts are, such as "Site", for screen readers. */
    label: string;
    /** The value of the context the panel works in. */
    current: string;
    options: SwitcherOption[];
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
        /** The forms the user may view; absent from a backend that predates forms. */
        forms?: { handle: string; title: string }[];
        navigation?: boolean;
        structure?: boolean;
    };
    flash?: { success?: string; error?: string };
    errors: Record<string, string>;
    /** A switcher between the contexts the panel works in; absent unless an extension shares one. */
    switcher?: Switcher;
};

export type Collection = {
    handle: string;
    title: string;
    dated: boolean;
    tree?: boolean;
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
    | 'terms'
    | 'form'
    | 'group'
    | 'grid'
    | 'replicator';

/** The layout of a compound field's value; see "Structured fields" in the control panel contract. */
export type FieldShape = 'group' | 'grid' | 'replicator';

export type Field = {
    handle: string;
    /** One of FieldType for the built-in types; add-ons may register more. */
    type: FieldType | (string & {});
    display: string;
    instructions: string;
    required: boolean;
    config: Record<string, unknown>;
    /**
     * Present on a compound field (a group, grid, replicator, or an
     * application's own type built on one): how its value is laid out.
     * Absent when the server predates it; shapeOf then goes by the built-in
     * type names.
     */
    shape?: FieldShape;
    /** Group and grid shapes only: the child fields, in order. */
    fields?: Field[];
    /** Replicator shape only: the kinds of set it may hold, in order. */
    sets?: FieldSet[];
};

/** One kind of set a replicator may hold. */
export type FieldSet = { handle: string; display: string; instructions: string; fields: Field[] };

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

/** One related version of an entry, as a versions panel lists it. */
export type Version = {
    key: string;
    title: string;
    /** Shown after the title, such as a locale. */
    detail?: string;
    /** Shown after the detail, such as "original". */
    note?: string;
    status: Status;
    /** The entry the page edits. */
    current: boolean;
    /** Its edit page. */
    url: string;
};

/**
 * A panel of an entry's related versions, such as its translations, which
 * an extension adds to the entry's page, with buttons that create a new
 * version: each POSTs {[field]: value} to url.
 */
export type Versions = {
    title: string;
    items: Version[];
    create?: {
        url: string;
        field: string;
        options: { value: string; label: string }[];
        /** Asked before leaving the page with unsaved changes. */
        confirm?: string;
    };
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
/** `warning`: nothing is lost or broken, but a developer should look (a kept block whose type left the blueprint). */
export type ProblemKind = 'unreadable' | 'invalid' | 'missing' | 'warning';

export type Problem = { path: string; message: string; kind: ProblemKind };

export type DashboardProps = SharedProps & {
    collections: (Collection & { count: number })[];
    problems: Problem[];
};

export type Filters = { search: string; full_text: boolean; status: '' | Status };

export type Pagination = { page: number; per_page: number; total: number };

export type EntriesIndexProps = SharedProps & {
    collection: Collection;
    entries: EntrySummary[];
    filters: Filters;
    pagination: Pagination;
};

/** A replicator set whose type left the blueprint, which the server keeps as it is. */
export type KeptSet = {
    /** The set's value path in the data: "blocks.1". */
    path: string;
    /** The definition path of the replicator that holds it: "blocks", "blocks.image.credits.notes". */
    field: string;
    type: string;
    /** The sentence to show, written for people. */
    message: string;
};

export type EntriesEditProps = SharedProps & {
    live_version?: string;
    /** Present when the editor can save a private copy of the published entry. */
    working_copy?: { version: string; entry: Entry | null; publish_at: string | null; stale: boolean; can_publish: boolean };
    collection: Collection;
    blueprint: Blueprint;
    entry: Entry | null;
    options: { entries?: Record<string, EntriesFieldOptions>; terms?: Record<string, TermsFieldOptions>; forms?: Record<string, FormFieldOptions> };
    /** The entry's related versions, when an extension lists them. */
    versions?: Versions;
    /** The entry's page on the public site, when an extension says where it is; otherwise the panel works it out from the collection's route. */
    live_url?: string | null;
    /** Live preview of the entry beside the form; see "Live preview" in docs/control-panel-contract.md. */
    preview: PreviewConfig;
    kept_sets: KeptSet[];
};

/** The edit page's `preview` prop. */
export type PreviewConfig = {
    /** A preview can be started; the Preview button shows only when true. */
    available: boolean;
    /** When not available: why, in words for an editor. */
    reason: string | null;
    start_url: string;
    /** Has a `{token}` placeholder. */
    update_url: string;
    /** Has a `{token}` placeholder. */
    end_url: string;
    /** The query parameter that carries the token on the public URL. */
    parameter: string;
    /** How long a preview lasts after its last start or update. */
    lifetime_seconds: number;
};

/** What the preview routes answer. */
export type PreviewAnswer = {
    token: string;
    url: string | null;
    expires_at: string | null;
    /** Values the preview left out: `data.<path>` keys, and `label.data.<path>` names. Advisory, not errors. */
    problems: Record<string, string[]>;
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
    /** The term's version, sent back with a save; empty while creating. */
    live_version: string;
    taxonomy: Taxonomy;
    blueprint: Blueprint;
    term: Term | null;
    /** The first entries that use the term, of the collections the user may view. */
    entries: (EntryOption & { collection: string })[];
    options: { entries?: Record<string, EntriesFieldOptions>; terms?: Record<string, TermsFieldOptions>; forms?: Record<string, FormFieldOptions> };
    kept_sets: KeptSet[];
};

/** The JSON body of POST /taxonomies/{taxonomy} and PUT /taxonomies/{taxonomy}/{term}. */
export type TermPayload = { version?: string; slug?: string; title: string; data: Record<string, unknown> };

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

/**
 * What the edit page sends for one form field: the forms the user may view
 * (limited to config.forms), and the form the field holds. access is
 * "forbidden" when it exists but the user may not view it, and "missing"
 * when there is no such form; configure says the user may open its builder.
 */
export type FormSelection = { handle: string; title: string; access: 'ok' | 'forbidden' | 'missing'; configure: boolean };

export type FormFieldOptions = {
    choices: { handle: string; title: string }[];
    selected: FormSelection | null;
    /**
     * A form field inside a grid or a replicator has no single selection:
     * known describes each distinct form its rows hold, by handle.
     */
    known?: Record<string, FormSelection>;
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
    alt?: string;
    caption?: string;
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
    /** What holds the file: an entry, a global set's values, or a term. Absent means an entry. */
    kind?: 'entry' | 'global' | 'term';
    /** The site of an entry or global values; empty for the default site. */
    site?: string;
    /** The entry's collection, the global set, or the term's taxonomy. */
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
};

/**
 * Values that fall back, field by field, to values elsewhere, such as
 * another site's, which an extension sets up.
 */
export type Fallback = {
    /** Where the inherited values come from, such as "English". */
    from: string;
    /** Where the page's own values are, such as "Norsk". */
    here: string;
    /** The fields whose values are inherited. */
    inherited: string[];
    /** The values inherited fields show. */
    defaults: Record<string, unknown>;
};

export type GlobalsEditProps = SharedProps & {
    live_version: string;
    global: GlobalSet;
    blueprint: Blueprint;
    /** The values by field handle; empty before they are first saved. */
    values: Record<string, unknown>;
    options: { entries?: Record<string, EntriesFieldOptions>; terms?: Record<string, TermsFieldOptions>; forms?: Record<string, FormFieldOptions> };
    /** When the values fall back to values elsewhere; absent otherwise. */
    fallback?: Fallback;
    /** Why the values can't be changed here, when an extension says so. */
    readonly_reason?: string;
    /** More rows for the page's details, such as the site the values are in. */
    details?: { label: string; value: string }[];
    kept_sets: KeptSet[];
};

/**
 * The JSON body of PUT /globals/{global}: every value of the set; with a
 * fallback, the values the page overrides.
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
    /** `moved` is for a list item only: an item both versions have, equal, at another position. */
    change: 'added' | 'removed' | 'changed' | 'moved';
    old: unknown;
    new: unknown;
    label: string;
    /** The field's type; "attribute" for an entry's slug, status, and date; "row" or "set" for an item of a grid or replicator; null for a field the blueprint no longer has. */
    type: string | null;
    lines?: DiffLine[];
    /** For a list of strings, such as a terms field's slugs: the items only in the newer version, and only in the older. */
    items?: { added: string[]; removed: string[] };
    /** A changed compound field: the changes inside it. */
    children?: FieldChange[];
    /** Children only: the labels from the top-level field down, joined by " › ". */
    path_label?: string;
    /** Compound fields only: a one-line description of each value, such as "3 rows". */
    summary?: { old: string | null; new: string | null };
    /** List items only: the item's position, from 0: its new position, or its old one when it was removed. */
    position?: number;
    /** List items only: where the item was in the older list; null when it was added. */
    old_position?: number | null;
    /** List items only: where the item is in the newer list; null when it was removed. */
    new_position?: number | null;
    /** Set items only: its kind; null when the blueprint has no such set. */
    set?: { handle: string; display: string } | null;
    /** No longer sent: items of different kinds are never paired. */
    previous_set?: { handle: string; display: string };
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
export type RevisionShow = { revision: RevisionDetail; diff: RevisionDiff; can_restore: boolean; edit_url: string; current_version: string };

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
