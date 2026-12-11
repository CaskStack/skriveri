import { usePage } from '@inertiajs/react';
import { useEffect, useId, useMemo, useRef, useState, type RefObject } from 'react';
import { Icon } from '../components/Icon';
import { Spinner } from '../components/Spinner';
import { ApiError } from '../lib/api';
import { entryPermission } from '../lib/can';
import { entriesApi } from '../lib/entries';
import type { EntriesEditProps, EntriesTarget, EntryOption, EntrySearchResult } from '../types';
import type { FieldProps } from './types';
import { asStrings, configNumber, configString } from './util';

/** What is known of a linked ID: its entry, null when it no longer exists, absent while unknown. */
type Known = Record<string, EntryOption | null>;

/** How many results one search shows. */
const searchLimit = 20;
/** How long typing must pause before the field searches. */
const debounceMs = 200;

/**
 * A relationship field: the linked entries in order, with buttons to
 * reorder and remove them, and a searchable combobox (the WAI-ARIA
 * pattern, with a list popup) that asks the server for entries to add.
 * The value stays a list of entry IDs.
 */
export function EntriesField({ field, id, definitionPath, value, onChange, entryOptions, error, describedBy }: FieldProps) {
    const page = usePage<EntriesEditProps>().props;
    const api = useMemo(() => entriesApi(page.skriveri.path), [page.skriveri.path]);
    const label = field.display || field.handle;
    const ids = asStrings(value);
    const max = configNumber(field.config, 'max_items');
    const full = max !== undefined && ids.length >= max;

    const fieldOptions = entryOptions[definitionPath];
    const targets: EntriesTarget[] = fieldOptions?.collections?.length
        ? fieldOptions.collections
        : [{ handle: configString(field.config, 'collection') ?? page.collection.handle, title: '', access: 'ok' }];
    const searchable = targets.filter((t) => t.access === 'ok');
    const searchableKey = searchable.map((t) => t.handle).join(',');
    const [targetIndex, setTargetIndex] = useState(0);
    const target = searchable[Math.min(targetIndex, searchable.length - 1)];

    // What the page sent for the stored IDs, and what lookups and picks add.
    const [known, setKnown] = useState<Known>(() => ({ ...(fieldOptions?.selected ?? {}) }));
    const sent = fieldOptions?.selected;
    useEffect(() => {
        if (sent) setKnown((prev) => ({ ...prev, ...sent }));
    }, [sent]);

    // Look up IDs the page didn't describe, such as a blueprint default.
    const [lookupFailed, setLookupFailed] = useState(false);
    const unknown = searchable.length === 0 ? [] : ids.filter((i) => !(i in known));
    const unknownKey = unknown.join(',');
    useEffect(() => {
        if (unknown.length === 0 || lookupFailed) return;
        const abort = new AbortController();
        Promise.all(searchable.map((t) => api.lookup(t.handle, unknown, abort.signal))).then(
            (results) =>
                setKnown((prev) => {
                    const next = { ...prev };
                    for (const i of unknown) next[i] = results.map((r) => r[i]).find((o) => o) ?? null;
                    return next;
                }),
            (err) => {
                if (!(err instanceof DOMException)) setLookupFailed(true);
            },
        );

        return () => abort.abort();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [unknownKey, searchableKey, api, lookupFailed]);

    // Keep focus on the control that moved, or the next one after a removal.
    const list = useRef<HTMLUListElement>(null);
    const inputRef = useRef<HTMLInputElement>(null);
    const pendingFocus = useRef<{ index: number; action: string } | null>(null);
    useEffect(() => {
        const want = pendingFocus.current;
        if (!want) return;
        pendingFocus.current = null;
        const items = list.current?.querySelectorAll<HTMLElement>(':scope > li');
        if (!items || items.length === 0) {
            inputRef.current?.focus();
            return;
        }
        const item = items[Math.min(want.index, items.length - 1)];
        const button = item.querySelector<HTMLButtonElement>(`[data-action="${want.action}"]:not(:disabled)`) ?? item.querySelector<HTMLButtonElement>('button:not(:disabled)');
        button?.focus();
    });

    const move = (from: number, to: number, action: string) => {
        if (to < 0 || to >= ids.length) return;
        const next = [...ids];
        const [item] = next.splice(from, 1);
        next.splice(to, 0, item);
        pendingFocus.current = { index: to, action };
        onChange(next);
    };
    const remove = (index: number) => {
        pendingFocus.current = { index, action: 'remove' };
        onChange(ids.filter((_, i) => i !== index));
    };
    const add = (option: EntryOption) => {
        if (ids.includes(option.id) || full) return;
        setKnown((prev) => ({ ...prev, [option.id]: option }));
        if (max !== undefined && ids.length + 1 >= max) {
            // The search goes away: keep focus in the field.
            pendingFocus.current = { index: ids.length, action: 'remove' };
        }
        onChange([...ids, option.id]);
    };

    // The user may not search any of the field's collections: show the
    // links as they are stored, and say why they can't be changed.
    if (searchable.length === 0) {
        return <ReadOnlyLinks id={id} ids={ids} targets={targets} label={label} />;
    }

    return (
        <div id={full ? id : undefined} tabIndex={full ? -1 : undefined} className="space-y-2 focus:outline-none">
            {ids.length > 0 && (
                <ul ref={list} className="divide-y divide-line overflow-hidden rounded-md border border-line" aria-label={`Selected ${label}`}>
                    {ids.map((entryId, i) => (
                        <LinkedEntry
                            key={`${entryId}#${i}`}
                            entryId={entryId}
                            option={known[entryId]}
                            lookupFailed={lookupFailed}
                            index={i}
                            count={ids.length}
                            onMove={move}
                            onRemove={remove}
                        />
                    ))}
                </ul>
            )}

            {full ? (
                <p className="text-xs text-subtle">
                    The maximum of {max} {max === 1 ? 'entry is' : 'entries are'} selected. Remove one to choose another.
                </p>
            ) : (
                <>
                    {searchable.length > 1 && (
                        <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label={`${label}: collection to search`}>
                            <span className="text-xs text-muted">Search in</span>
                            {searchable.map((t, i) => (
                                <button
                                    key={t.handle}
                                    type="button"
                                    aria-pressed={t === target}
                                    onClick={() => setTargetIndex(i)}
                                    className={`rounded-full px-2.5 py-0.5 text-xs font-medium ring-1 ring-inset ${
                                        t === target ? 'bg-accent-soft text-accent ring-accent/40' : 'text-muted ring-line hover:text-ink'
                                    }`}
                                >
                                    {t.title || t.handle}
                                </button>
                            ))}
                        </div>
                    )}
                    <EntrySearch
                        key={target.handle}
                        id={id}
                        inputRef={inputRef}
                        label={label}
                        target={target}
                        search={(q, signal) => api.search(target.handle, { q, limit: searchLimit, exclude: page.entry?.id }, signal)}
                        taken={ids}
                        onPick={add}
                        error={error}
                        describedBy={describedBy}
                    />
                </>
            )}
        </div>
    );
}

/** One linked entry in the selected list. */
function LinkedEntry({
    entryId,
    option,
    lookupFailed,
    index,
    count,
    onMove,
    onRemove,
}: {
    entryId: string;
    option: EntryOption | null | undefined;
    lookupFailed: boolean;
    index: number;
    count: number;
    onMove: (from: number, to: number, action: string) => void;
    onRemove: (index: number) => void;
}) {
    const missing = option === null;
    const name = option ? option.title : missing ? `missing entry ${entryId}` : `entry ${entryId}`;
    const position = `${index + 1} of ${count}`;

    return (
        <li className={`flex items-center gap-2 px-3 py-1.5 ${missing ? 'bg-danger-soft/50' : 'bg-surface'}`}>
            {missing ? (
                <Icon name="alert" className="size-3.5 shrink-0 text-danger" />
            ) : option ? (
                <Icon name="link" className="size-3.5 shrink-0 text-subtle" />
            ) : lookupFailed ? (
                <Icon name="link" className="size-3.5 shrink-0 text-subtle" />
            ) : (
                <Spinner className="size-3.5 shrink-0 text-subtle" />
            )}
            {/* w-0 with flex-1: the row takes its width from the field, and a
                long title truncates rather than widening the page. */}
            <span className="flex w-0 min-w-0 flex-1 items-center gap-2">
                {option ? (
                    <>
                        <span className="truncate text-sm text-ink">{option.title}</span>
                        <StateBadge option={option} />
                        <span className="hidden truncate font-mono text-[0.6875rem] text-subtle sm:inline">{option.slug}</span>
                    </>
                ) : missing ? (
                    <>
                        <span className="shrink-0 rounded-full bg-danger-soft px-2 py-0.5 text-xs font-medium text-danger ring-1 ring-danger/30 ring-inset">
                            No longer exists
                        </span>
                        <span className="truncate font-mono text-xs text-muted" title="The linked entry was deleted. Remove the link, or save to keep it.">
                            {entryId}
                        </span>
                    </>
                ) : (
                    <span className="truncate font-mono text-xs text-muted">{entryId}</span>
                )}
            </span>
            <div className={`flex ${count < 2 ? 'hidden' : ''}`}>
                <button
                    type="button"
                    data-action="earlier"
                    className="sk-btn sk-btn-ghost p-1"
                    disabled={index === 0}
                    aria-label={`Move ${name} up (${position})`}
                    title="Move up"
                    onClick={() => onMove(index, index - 1, 'earlier')}
                >
                    <Icon name="chevronDown" className="size-3.5 rotate-180" />
                </button>
                <button
                    type="button"
                    data-action="later"
                    className="sk-btn sk-btn-ghost p-1"
                    disabled={index === count - 1}
                    aria-label={`Move ${name} down (${position})`}
                    title="Move down"
                    onClick={() => onMove(index, index + 1, 'later')}
                >
                    <Icon name="chevronDown" className="size-3.5" />
                </button>
            </div>
            <button
                type="button"
                data-action="remove"
                onClick={() => onRemove(index)}
                className="sk-btn sk-btn-ghost -mr-1.5 p-1 hover:text-danger"
                aria-label={`Remove ${name}`}
                title="Remove"
            >
                <Icon name="close" className="size-3.5" />
            </button>
        </li>
    );
}

/** Draft or Scheduled, so editors know what they link to; nothing for a live entry. */
function StateBadge({ option }: { option: EntryOption }) {
    if (option.status === 'draft') {
        return <span className="shrink-0 rounded-full bg-sunken px-1.5 py-px text-[0.6875rem] font-medium text-muted ring-1 ring-line ring-inset">Draft</span>;
    }
    if (option.scheduled) {
        return (
            <span
                className="shrink-0 rounded-full bg-accent-soft px-1.5 py-px text-[0.6875rem] font-medium text-accent"
                title={option.date ? `Shown on the site from ${new Date(option.date).toLocaleString()}` : undefined}
            >
                Scheduled
            </span>
        );
    }

    return null;
}

type EntrySearchProps = {
    id: string;
    inputRef: RefObject<HTMLInputElement | null>;
    label: string;
    target: EntriesTarget;
    search: (q: string, signal: AbortSignal) => Promise<EntrySearchResult>;
    /** IDs the field already links to; offered, but not pickable again. */
    taken: string[];
    onPick: (option: EntryOption) => void;
    error?: string;
    describedBy?: string;
};

/** The combobox: type to search the target collection, pick with the keyboard or the mouse. */
function EntrySearch({ id, inputRef, label, target, search, taken, onPick, error, describedBy }: EntrySearchProps) {
    const [query, setQuery] = useState('');
    const [open, setOpen] = useState(false);
    const [result, setResult] = useState<{ q: string; data: EntrySearchResult } | null>(null);
    const [loading, setLoading] = useState(false);
    const [failure, setFailure] = useState<string | null>(null);
    const [active, setActive] = useState(-1);
    const [retry, setRetry] = useState(0);
    const listId = useId();
    const statusId = useId();
    const searchRef = useRef(search);
    searchRef.current = search;

    const q = query.trim();
    const options = result?.data.entries ?? [];
    const pickable = (i: number) => i >= 0 && i < options.length && !taken.includes(options[i].id);
    const firstPickable = (list: EntryOption[]) => list.findIndex((o) => !taken.includes(o.id));

    // Search while the list is open: at once when it opens, then once
    // typing pauses. A newer search cancels the one in flight.
    useEffect(() => {
        if (!open) return;
        const abort = new AbortController();
        setLoading(true);
        const timer = window.setTimeout(
            () => {
                searchRef.current(q, abort.signal).then(
                    (data) => {
                        setResult({ q, data });
                        setFailure(null);
                        setLoading(false);
                        setActive(firstPickable(data.entries));
                    },
                    (err) => {
                        if (err instanceof DOMException && err.name === 'AbortError') return;
                        setLoading(false);
                        setFailure(err instanceof ApiError ? err.message : 'The search failed.');
                    },
                );
            },
            result === null ? 0 : debounceMs,
        );

        return () => {
            window.clearTimeout(timer);
            abort.abort();
        };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [open, q, retry]);

    const step = (from: number, by: 1 | -1) => {
        for (let i = from + by; i >= 0 && i < options.length; i += by) {
            if (pickable(i)) return i;
        }

        return from;
    };
    const pick = (i: number) => {
        if (!pickable(i)) return;
        onPick(options[i]);
        setQuery('');
        // The picked entry is now taken: move to the next one that isn't.
        setActive(options.findIndex((o, j) => j !== i && !taken.includes(o.id)));
        inputRef.current?.focus();
    };

    const showList = open && result !== null && failure === null;
    const stale = loading || (result !== null && result.q !== q);
    const placeholder = `Search ${target.title || target.handle} to add an entry…`;
    const announcement = !open
        ? ''
        : failure
          ? failure
          : stale || result === null
            ? ''
            : options.length === 0
              ? 'No entries match.'
              : `${options.length}${result.data.has_more ? ' or more' : ''} ${options.length === 1 ? 'entry' : 'entries'} found.`;

    return (
        <div className="relative">
            <Icon name="search" className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-subtle" />
            <input
                ref={inputRef}
                id={id}
                type="text"
                role="combobox"
                aria-autocomplete="list"
                aria-expanded={showList}
                aria-controls={listId}
                aria-activedescendant={showList && pickable(active) ? `${listId}-${active}` : undefined}
                aria-invalid={error ? true : undefined}
                aria-describedby={describedBy}
                autoComplete="off"
                spellCheck={false}
                className="sk-input pr-9 pl-9"
                placeholder={placeholder}
                value={query}
                onChange={(event) => {
                    setQuery(event.target.value);
                    setOpen(true);
                }}
                onFocus={() => setOpen(true)}
                onClick={() => setOpen(true)}
                onBlur={() => setOpen(false)}
                onKeyDown={(event) => {
                    if (event.key === 'ArrowDown') {
                        event.preventDefault();
                        if (!open) setOpen(true);
                        else setActive(active < 0 ? firstPickable(options) : step(active, 1));
                    } else if (event.key === 'ArrowUp') {
                        event.preventDefault();
                        if (!open) setOpen(true);
                        else setActive(step(active, -1));
                    } else if (event.key === 'Enter') {
                        // Enter never submits the entry's form from here.
                        event.preventDefault();
                        if (showList && !stale) pick(active);
                    } else if (event.key === 'Escape') {
                        if (open) {
                            event.preventDefault();
                            setOpen(false);
                        } else if (query !== '') {
                            event.preventDefault();
                            setQuery('');
                        }
                    }
                }}
            />
            {open && loading && <Spinner className="pointer-events-none absolute top-1/2 right-3 size-4 -translate-y-1/2 text-subtle" />}
            <p id={statusId} aria-live="polite" className="sr-only">
                {announcement}
            </p>

            {open && (result !== null || failure !== null) && (
                <div className="absolute z-10 mt-1 w-full overflow-hidden rounded-md border border-line bg-surface shadow-lg shadow-black/10" onMouseDown={(event) => event.preventDefault()}>
                    {failure ? (
                        <div role="alert" className="flex items-center gap-2 px-3 py-2 text-sm text-danger">
                            <Icon name="alert" className="size-4 shrink-0" />
                            <span className="flex-1">{failure}</span>
                            <button type="button" className="sk-btn sk-btn-ghost px-2 py-1 text-xs" onClick={() => setRetry((n) => n + 1)}>
                                Try again
                            </button>
                        </div>
                    ) : (
                        <>
                            <ul id={listId} role="listbox" aria-label={`${label} options`} className={`max-h-64 overflow-y-auto py-1 ${stale ? 'opacity-60' : ''}`}>
                                {options.map((option, i) => {
                                    const added = taken.includes(option.id);

                                    return (
                                        <li
                                            key={option.id}
                                            id={`${listId}-${i}`}
                                            role="option"
                                            aria-selected={i === active}
                                            aria-disabled={added || undefined}
                                            onClick={() => pick(i)}
                                            onMouseMove={() => {
                                                if (!added && i !== active) setActive(i);
                                            }}
                                            ref={(el) => {
                                                if (el && i === active) el.scrollIntoView({ block: 'nearest' });
                                            }}
                                            className={`flex items-center gap-2 px-3 py-1.5 text-sm ${
                                                added ? 'cursor-default text-subtle' : i === active ? 'cursor-pointer bg-accent-soft text-ink' : 'cursor-pointer text-ink'
                                            }`}
                                        >
                                            <span className="truncate">{option.title}</span>
                                            <StateBadge option={option} />
                                            <span className="ml-auto hidden shrink-0 truncate font-mono text-[0.6875rem] text-subtle sm:inline">{option.slug}</span>
                                            {added && (
                                                <span className="flex shrink-0 items-center gap-1 text-xs text-subtle">
                                                    <Icon name="check" className="size-3.5" />
                                                    Added
                                                </span>
                                            )}
                                        </li>
                                    );
                                })}
                            </ul>
                            {options.length === 0 && !stale && (
                                <p className="px-3 pb-2 text-sm text-subtle">
                                    {result?.q ? `No ${target.title || target.handle} entries match “${result.q}”.` : `There are no ${target.title || target.handle} entries yet.`}
                                </p>
                            )}
                            {options.length === 0 && stale && <p className="px-3 pb-2 text-sm text-subtle">Searching…</p>}
                            {result?.data.has_more && (
                                <p className="border-t border-line bg-sunken px-3 py-1.5 text-xs text-muted">
                                    {result.q ? `Showing the first ${options.length} matches. Type more to narrow them.` : `Showing ${options.length} entries. Type to search them all.`}
                                </p>
                            )}
                        </>
                    )}
                </div>
            )}
        </div>
    );
}

/** The stored links of a field whose collections the user can't search, as IDs that can't be changed. */
function ReadOnlyLinks({ id, ids, targets, label }: { id: string; ids: string[]; targets: EntriesTarget[]; label: string }) {
    const forbidden = targets.find((t) => t.access === 'forbidden');
    const reason = forbidden
        ? `Seeing and changing these links needs the “${entryPermission('view', forbidden.handle)}” permission, so they’re shown as entry IDs.`
        : `This field links to the “${targets[0]?.handle ?? ''}” collection, which doesn’t exist, so its links can’t be shown or changed. Check the blueprint’s collection setting.`;

    return (
        <div id={id} tabIndex={-1} className="space-y-2 focus:outline-none">
            {ids.length > 0 ? (
                <ul className="flex flex-wrap gap-1.5" aria-label={`${label} (read-only)`}>
                    {ids.map((entryId, i) => (
                        <li key={`${entryId}#${i}`} className="inline-flex items-center gap-1.5 rounded-full bg-sunken px-2.5 py-0.5 font-mono text-xs text-muted ring-1 ring-line ring-inset">
                            <Icon name="lock" className="size-3" />
                            {entryId}
                        </li>
                    ))}
                </ul>
            ) : (
                <p className="text-sm text-subtle">No linked entries.</p>
            )}
            <p className="text-xs text-muted">{reason}</p>
        </div>
    );
}
