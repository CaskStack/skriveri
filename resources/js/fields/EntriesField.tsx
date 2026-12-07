import { useId, useMemo, useRef, useState } from 'react';
import { Icon } from '../components/Icon';
import type { EntryOption } from '../types';
import type { FieldProps } from './types';
import { asStrings, configNumber, configString } from './util';

// A multi-select picker over options.entries[field.handle]: the chosen
// entries as a list, and a filterable combobox to add more.
export function EntriesField({ field, id, value, onChange, entryOptions, error, describedBy }: FieldProps) {
    const options = entryOptions[field.handle] ?? [];
    const selected = asStrings(value);
    const max = configNumber(field.config, 'max_items');
    const full = max !== undefined && selected.length >= max;
    const byId = useMemo(() => new Map(options.map((o) => [o.id, o])), [options]);

    const [query, setQuery] = useState('');
    const [open, setOpen] = useState(false);
    const [active, setActive] = useState(0);
    const listId = useId();
    const inputRef = useRef<HTMLInputElement>(null);

    const q = query.trim().toLowerCase();
    const matches = options.filter((o) => !selected.includes(o.id) && (q === '' || o.title.toLowerCase().includes(q))).slice(0, 50);
    const activeIndex = Math.min(active, Math.max(0, matches.length - 1));

    const add = (option: EntryOption) => {
        onChange([...selected, option.id]);
        setQuery('');
        setActive(0);
        if (max !== undefined && selected.length + 1 >= max) {
            setOpen(false);
        }
        inputRef.current?.focus();
    };
    const remove = (entryId: string) => onChange(selected.filter((v) => v !== entryId));

    const collection = configString(field.config, 'collection');

    return (
        <div className="space-y-2">
            {selected.length > 0 && (
                <ul className="divide-y divide-line overflow-hidden rounded-md border border-line" aria-label={`Selected ${field.display || field.handle}`}>
                    {selected.map((entryId) => {
                        const option = byId.get(entryId);

                        return (
                            <li key={entryId} className="flex items-center gap-2 bg-surface px-3 py-1.5">
                                <Icon name="link" className="size-3.5 text-subtle" />
                                <span className={`min-w-0 flex-1 truncate text-sm ${option ? 'text-ink' : 'font-mono text-xs text-muted'}`}>
                                    {option ? option.title : `Missing entry ${entryId}`}
                                </span>
                                <button
                                    type="button"
                                    onClick={() => remove(entryId)}
                                    className="sk-btn sk-btn-ghost -mr-1.5 p-1"
                                    aria-label={`Remove ${option ? option.title : entryId}`}
                                >
                                    <Icon name="close" className="size-3.5" />
                                </button>
                            </li>
                        );
                    })}
                </ul>
            )}

            {full ? (
                <p className="text-xs text-subtle">
                    The maximum of {max} {max === 1 ? 'entry is' : 'entries are'} selected.
                </p>
            ) : (
                <div className="relative">
                    <Icon name="search" className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-subtle" />
                    <input
                        ref={inputRef}
                        id={id}
                        type="text"
                        role="combobox"
                        aria-autocomplete="list"
                        aria-expanded={open}
                        aria-controls={listId}
                        aria-activedescendant={open && matches.length > 0 ? `${listId}-${activeIndex}` : undefined}
                        aria-invalid={error ? true : undefined}
                        aria-describedby={describedBy}
                        autoComplete="off"
                        className="sk-input pl-9"
                        placeholder={options.length === 0 ? `No ${collection ?? ''} entries to choose from`.replace('  ', ' ') : 'Search to add an entry…'}
                        disabled={options.length === 0}
                        value={query}
                        onChange={(event) => {
                            setQuery(event.target.value);
                            setActive(0);
                            setOpen(true);
                        }}
                        onFocus={() => setOpen(true)}
                        onClick={() => setOpen(true)}
                        onBlur={() => setOpen(false)}
                        onKeyDown={(event) => {
                            if (event.key === 'ArrowDown') {
                                event.preventDefault();
                                setOpen(true);
                                setActive(Math.min(activeIndex + 1, matches.length - 1));
                            } else if (event.key === 'ArrowUp') {
                                event.preventDefault();
                                setActive(Math.max(activeIndex - 1, 0));
                            } else if (event.key === 'Enter') {
                                if (open && matches[activeIndex]) {
                                    event.preventDefault();
                                    add(matches[activeIndex]);
                                }
                            } else if (event.key === 'Escape' && open) {
                                event.preventDefault();
                                setOpen(false);
                            }
                        }}
                    />
                    {open && (
                        <ul
                            id={listId}
                            role="listbox"
                            aria-label={`${field.display || field.handle} options`}
                            className="absolute z-10 mt-1 max-h-60 w-full overflow-y-auto rounded-md border border-line bg-surface py-1 shadow-lg shadow-black/10"
                        >
                            {matches.length === 0 ? (
                                <li className="px-3 py-2 text-sm text-subtle">{q === '' ? 'Every entry is already selected.' : 'No entries match.'}</li>
                            ) : (
                                matches.map((option, i) => (
                                    <li
                                        key={option.id}
                                        id={`${listId}-${i}`}
                                        role="option"
                                        aria-selected={i === activeIndex}
                                        onMouseDown={(event) => event.preventDefault()}
                                        onClick={() => add(option)}
                                        onMouseMove={() => setActive(i)}
                                        className={`cursor-pointer px-3 py-1.5 text-sm ${i === activeIndex ? 'bg-accent-soft text-ink' : 'text-ink'}`}
                                    >
                                        {option.title}
                                    </li>
                                ))
                            )}
                        </ul>
                    )}
                </div>
            )}
        </div>
    );
}
