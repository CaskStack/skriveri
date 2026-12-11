import { usePage } from '@inertiajs/react';
import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { Icon } from '../components/Icon';
import { Spinner } from '../components/Spinner';
import { ApiError } from '../lib/api';
import { termPermission } from '../lib/can';
import { termSlug, termTitle, termsApi } from '../lib/terms';
import type { SharedProps, TermOption, TermSearchResult } from '../types';
import type { FieldProps } from './types';
import { asStrings, configNumber, configString } from './util';

/** How many suggestions one search shows. */
const searchLimit = 10;
/** How long typing must pause before the field searches. */
const debounceMs = 200;

/** One row of the suggestion list: an existing term, or the typed text as a new one. */
type Choice = { kind: 'term'; term: TermOption } | { kind: 'create'; slug: string; title: string };

/**
 * A terms field: the terms as chips, and a tag combobox (the WAI-ARIA
 * pattern, with a list popup) that suggests the taxonomy's terms, the most
 * used first, and adds whatever is typed as a new term. The value stays a
 * list of term slugs; the chips show titles.
 */
export function TermsField({ field, id, definitionPath, value, onChange, termOptions, error, describedBy }: FieldProps) {
    const page = usePage<SharedProps>().props;
    const api = useMemo(() => termsApi(page.skriveri.path), [page.skriveri.path]);
    const label = field.display || field.handle;
    const slugs = asStrings(value);
    const max = configNumber(field.config, 'max_items');
    const full = max !== undefined && slugs.length >= max;
    const options = termOptions?.[definitionPath];
    const taxonomy = options?.taxonomy ?? { handle: configString(field.config, 'taxonomy') ?? '', title: '', access: 'ok' as const };
    const searchable = taxonomy.access === 'ok' && taxonomy.handle !== '';
    const taxonomyName = taxonomy.title || termTitle(taxonomy.handle);

    // Titles of the terms the field holds: what the page sent, what was
    // picked, and what was typed.
    const [titles, setTitles] = useState<Record<string, string>>(() => titlesOf(options?.selected));
    const sent = options?.selected;
    useEffect(() => {
        if (sent) setTitles((prev) => ({ ...prev, ...titlesOf(sent) }));
    }, [sent]);
    const titleOf = (slug: string) => titles[slug] ?? termTitle(slug);

    const [query, setQuery] = useState('');
    const [open, setOpen] = useState(false);
    const [result, setResult] = useState<{ q: string; data: TermSearchResult } | null>(null);
    const [loading, setLoading] = useState(false);
    const [failure, setFailure] = useState<string | null>(null);
    const [active, setActive] = useState(0);
    const [retry, setRetry] = useState(0);
    const inputRef = useRef<HTMLInputElement>(null);
    const chipsRef = useRef<HTMLUListElement>(null);
    const listId = useId();
    const statusId = useId();
    const [announcement, setAnnouncement] = useState('');

    const q = query.trim();
    const typed = termSlug(q);

    // Search while the list is open: at once when it opens, then once
    // typing pauses. A newer search cancels the one in flight.
    useEffect(() => {
        if (!open || !searchable || full) return;
        const abort = new AbortController();
        setLoading(true);
        const timer = window.setTimeout(
            () => {
                api.search(taxonomy.handle, { q, limit: searchLimit }, abort.signal).then(
                    (data) => {
                        setResult({ q, data });
                        setFailure(null);
                        setLoading(false);
                    },
                    (err) => {
                        if (err instanceof DOMException && err.name === 'AbortError') return;
                        setLoading(false);
                        setFailure(err instanceof ApiError ? err.message : 'The suggestions couldn’t be loaded.');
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
    }, [open, q, retry, searchable, full, taxonomy.handle, api]);

    // The rows: suggestions not yet added, then the typed text as a new term
    // unless it names one of them or one already added. Existing terms come
    // first, so Enter reuses one rather than adding a near-duplicate.
    const suggestions = (result && result.q === q ? result.data.terms : (result?.data.terms ?? [])).filter((t) => !slugs.includes(t.slug));
    const exists = typed !== '' && (suggestions.some((t) => t.slug === typed) || slugs.includes(typed));
    const choices: Choice[] = [
        ...suggestions.map((term) => ({ kind: 'term' as const, term })),
        ...(typed !== '' && !exists ? [{ kind: 'create' as const, slug: typed, title: q }] : []),
    ];
    const activeIndex = Math.min(active, choices.length - 1);
    useEffect(() => setActive(0), [q]);

    const add = (slug: string, title: string) => {
        if (full) return;
        if (slugs.includes(slug)) {
            setAnnouncement(`${titleOf(slug)} is already added.`);
            setQuery('');
            return;
        }
        setTitles((prev) => ({ ...prev, [slug]: prev[slug] ?? title }));
        onChange([...slugs, slug]);
        setAnnouncement(`${title} added.`);
        setQuery('');
        setActive(0);
    };
    const pick = (choice: Choice | undefined) => {
        if (!choice) return;
        if (choice.kind === 'create') {
            add(choice.slug, choice.title);
        } else {
            add(choice.term.slug, choice.term.title);
        }
    };
    const commitTyped = () => {
        if (typed === '') return;
        const known = suggestions.find((t) => t.slug === typed);
        add(typed, known ? known.title : q);
    };
    const remove = (index: number, focusInput = false) => {
        const slug = slugs[index];
        onChange(slugs.filter((_, i) => i !== index));
        setAnnouncement(`${titleOf(slug)} removed.`);
        window.requestAnimationFrame(() => {
            const buttons = chipsRef.current?.querySelectorAll<HTMLButtonElement>('button');
            if (!focusInput && buttons && buttons.length > 0) {
                buttons[Math.min(index, buttons.length - 1)].focus();
            } else {
                inputRef.current?.focus();
            }
        });
    };

    const showList = open && !full && (choices.length > 0 || (searchable && (failure !== null || (result !== null && q === ''))));
    const stale = loading || (result !== null && result.q !== q);
    const hint =
        taxonomy.access === 'forbidden'
            ? `Suggestions need the “${termPermission('view', taxonomy.handle)}” permission. You can still type terms to add them.`
            : taxonomy.access === 'missing'
              ? `This field holds terms of the “${taxonomy.handle}” taxonomy, which doesn’t exist. Terms you type are still saved; create the taxonomy to manage them.`
              : null;
    const hintId = `${id}-terms-hint`;
    const described = [describedBy, hint ? hintId : ''].filter(Boolean).join(' ') || undefined;

    return (
        <div className="space-y-1.5">
            <div
                className={`sk-input flex min-h-10 cursor-text flex-wrap items-center gap-1.5 py-1.5 has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-accent ${
                    error ? 'border-danger' : ''
                }`}
                onMouseDown={(event) => {
                    // A click on the box, not on a chip, goes to the input.
                    if (event.target === event.currentTarget) {
                        event.preventDefault();
                        inputRef.current?.focus();
                    }
                }}
            >
                {slugs.length > 0 && (
                    <ul ref={chipsRef} className="contents" aria-label={`${label}: added terms`}>
                        {slugs.map((slug, i) => (
                            <li
                                key={slug}
                                className="inline-flex max-w-full items-center gap-1 rounded-full bg-accent-soft py-0.5 pr-1 pl-2.5 text-sm text-ink ring-1 ring-accent/25 ring-inset"
                                title={slug}
                            >
                                <span className="truncate">{titleOf(slug)}</span>
                                <button
                                    type="button"
                                    className="rounded-full p-0.5 text-muted hover:bg-surface hover:text-danger focus-visible:outline-2 focus-visible:outline-accent"
                                    aria-label={`Remove ${titleOf(slug)}`}
                                    onClick={() => remove(i)}
                                    onKeyDown={(event) => {
                                        if (event.key === 'Backspace' || event.key === 'Delete') {
                                            event.preventDefault();
                                            remove(i);
                                        }
                                    }}
                                >
                                    <Icon name="close" className="size-3" />
                                </button>
                            </li>
                        ))}
                    </ul>
                )}
                {full ? (
                    <span id={id} tabIndex={-1} className="text-xs text-subtle focus:outline-none">
                        The maximum of {max} {max === 1 ? 'term is' : 'terms are'} added. Remove one to add another.
                    </span>
                ) : (
                    <input
                        ref={inputRef}
                        id={id}
                        type="text"
                        role="combobox"
                        aria-autocomplete="list"
                        aria-expanded={showList}
                        aria-controls={listId}
                        aria-activedescendant={showList && activeIndex >= 0 ? `${listId}-${activeIndex}` : undefined}
                        aria-invalid={error ? true : undefined}
                        aria-describedby={described}
                        autoComplete="off"
                        spellCheck={false}
                        className="min-w-32 flex-1 border-0 bg-transparent p-0.5 text-sm text-ink outline-none placeholder:text-subtle focus:ring-0"
                        placeholder={slugs.length === 0 ? `Add ${taxonomyName.toLowerCase()}…` : 'Add another…'}
                        value={query}
                        onChange={(event) => {
                            const text = event.target.value;
                            // A comma ends a term, as in most tag inputs.
                            if (text.includes(',')) {
                                const [first, ...rest] = text.split(',');
                                const slug = termSlug(first);
                                if (slug !== '') add(slug, first.trim());
                                setQuery(rest.join(',').trimStart());
                            } else {
                                setQuery(text);
                            }
                            setOpen(true);
                        }}
                        onFocus={() => setOpen(true)}
                        onClick={() => setOpen(true)}
                        onBlur={() => setOpen(false)}
                        onKeyDown={(event) => {
                            if (event.key === 'ArrowDown') {
                                event.preventDefault();
                                if (!open) setOpen(true);
                                else setActive(Math.min(activeIndex + 1, choices.length - 1));
                            } else if (event.key === 'ArrowUp') {
                                event.preventDefault();
                                if (!open) setOpen(true);
                                else setActive(Math.max(activeIndex - 1, 0));
                            } else if (event.key === 'Enter') {
                                // Enter never submits the form from here.
                                event.preventDefault();
                                if (showList && activeIndex >= 0 && !(stale && choices[activeIndex]?.kind === 'term')) pick(choices[activeIndex]);
                                else commitTyped();
                            } else if (event.key === 'Escape') {
                                if (open && showList) {
                                    event.preventDefault();
                                    setOpen(false);
                                } else if (query !== '') {
                                    event.preventDefault();
                                    setQuery('');
                                }
                            } else if (event.key === 'Backspace' && query === '' && slugs.length > 0) {
                                event.preventDefault();
                                remove(slugs.length - 1, true);
                            }
                        }}
                    />
                )}
                {open && loading && !full && <Spinner className="size-4 text-subtle" />}
            </div>
            <p id={statusId} aria-live="polite" className="sr-only">
                {announcement}
                {open && !stale && result && choices.length > 0 ? ` ${choices.length} ${choices.length === 1 ? 'suggestion' : 'suggestions'}.` : ''}
            </p>

            <div className="relative">
                {showList && (
                    <div
                        className="absolute z-10 -mt-0.5 w-full overflow-hidden rounded-md border border-line bg-surface shadow-lg shadow-black/10"
                        onMouseDown={(event) => event.preventDefault()}
                    >
                        <ul id={listId} role="listbox" aria-label={`${label} suggestions`} className={`max-h-64 overflow-y-auto py-1 ${stale ? 'opacity-70' : ''}`}>
                            {choices.map((choice, i) => (
                                <li
                                    key={choice.kind === 'create' ? `create:${choice.slug}` : choice.term.slug}
                                    id={`${listId}-${i}`}
                                    role="option"
                                    aria-selected={i === activeIndex}
                                    onClick={() => pick(choice)}
                                    onMouseMove={() => i !== activeIndex && setActive(i)}
                                    ref={(el) => {
                                        if (el && i === activeIndex) el.scrollIntoView({ block: 'nearest' });
                                    }}
                                    className={`flex cursor-pointer items-center gap-2 px-3 py-1.5 text-sm text-ink ${i === activeIndex ? 'bg-accent-soft' : ''}`}
                                >
                                    {choice.kind === 'create' ? (
                                        <>
                                            <Icon name="plus" className="size-3.5 text-accent" />
                                            <span className="truncate">
                                                Add new term “<span className="font-medium">{choice.title}</span>”
                                            </span>
                                            <span className="ml-auto hidden shrink-0 font-mono text-[0.6875rem] text-subtle sm:inline">{choice.slug}</span>
                                        </>
                                    ) : (
                                        <>
                                            <Icon name="tag" className="size-3.5 text-subtle" />
                                            <span className="truncate">{choice.term.title}</span>
                                            <span className="ml-auto shrink-0 text-xs text-subtle tabular-nums">
                                                {choice.term.count === 1 ? '1 entry' : `${choice.term.count ?? 0} entries`}
                                            </span>
                                        </>
                                    )}
                                </li>
                            ))}
                        </ul>
                        {failure && (
                            <div role="alert" className="flex items-center gap-2 border-t border-line px-3 py-2 text-sm text-danger">
                                <Icon name="alert" className="size-4 shrink-0" />
                                <span className="flex-1">{failure}</span>
                                <button type="button" className="sk-btn sk-btn-ghost px-2 py-1 text-xs" onClick={() => setRetry((n) => n + 1)}>
                                    Try again
                                </button>
                            </div>
                        )}
                        {!failure && choices.length === 0 && result !== null && (
                            <p className="px-3 py-2 text-sm text-subtle">
                                {slugs.length > 0 ? `Every ${taxonomyName.toLowerCase()} term is added. Type to add a new one.` : `There are no ${taxonomyName.toLowerCase()} yet. Type to add one.`}
                            </p>
                        )}
                        {result?.data.has_more && !failure && (
                            <p className="border-t border-line bg-sunken px-3 py-1.5 text-xs text-muted">Showing the most used. Type to find others.</p>
                        )}
                    </div>
                )}
            </div>
            {hint && (
                <p id={hintId} className="text-xs text-muted">
                    {hint}
                </p>
            )}
        </div>
    );
}

function titlesOf(selected: Record<string, TermOption> | undefined): Record<string, string> {
    const out: Record<string, string> = {};
    for (const [slug, term] of Object.entries(selected ?? {})) {
        if (term && typeof term.title === 'string') out[slug] = term.title;
    }

    return out;
}
