import { usePage } from '@inertiajs/react';
import { useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react';
import { AssetThumb } from '../components/AssetThumb';
import { Dialog } from '../components/Dialog';
import { Icon } from '../components/Icon';
import { Spinner } from '../components/Spinner';
import { UploadList } from '../components/UploadList';
import { ApiError } from '../lib/api';
import { useCan } from '../lib/can';
import { acceptFor, assetsApi, formatBytes, type AssetsApi } from '../lib/assets';
import { useFileDrop } from '../lib/useFileDrop';
import { useUploads } from '../lib/useUploads';
import type { Asset, AssetListing, SharedProps } from '../types';
import type { FieldProps } from './types';
import { asStrings, configNumber } from './util';

/** What a lookup found for a path: the asset, null when it's missing, undefined while unknown. */
type Known = Record<string, Asset | null>;

/** "/images//cover.jpg " → "images/cover.jpg". */
function normalizePath(input: string): string {
    return input
        .trim()
        .replace(/\\/g, '/')
        .split('/')
        .filter((s) => s !== '' && s !== '.')
        .join('/');
}

/**
 * The selected assets as tiles, in order, with buttons to reorder and remove
 * them, and an asset browser to add more. The value stays a list of paths.
 */
export function AssetsField({ field, id, value, onChange, error }: FieldProps) {
    const { skriveri } = usePage<SharedProps>().props;
    const api = useMemo(() => assetsApi(skriveri.path), [skriveri.path]);
    const paths = asStrings(value);
    const label = field.display || field.handle;
    const max = configNumber(field.config, 'max_items');
    const full = max !== undefined && paths.length >= max;
    // Browsing and previews need view assets; uploads need upload assets.
    const can = useCan().assets;

    const [known, setKnown] = useState<Known>({});
    const [lookupFailed, setLookupFailed] = useState(false);
    const [picking, setPicking] = useState(false);
    const [typing, setTyping] = useState(false);
    const lastDir = useRef('');
    const list = useRef<HTMLUListElement>(null);
    const addRef = useRef<HTMLButtonElement>(null);
    const pendingFocus = useRef<{ index: number; action: string } | null>(null);

    // Look up the paths not seen yet, so tiles can show previews and missing files.
    const unknown = paths.filter((p) => !(p in known));
    const unknownKey = unknown.join('\n');
    useEffect(() => {
        if (unknown.length === 0 || lookupFailed || !can.view) return;
        const abort = new AbortController();
        api.lookup(unknown, abort.signal).then(
            (found) =>
                setKnown((prev) => {
                    const next = { ...prev };
                    for (const p of unknown) next[p] = found[p] ?? null;
                    return next;
                }),
            (err) => {
                if (!(err instanceof DOMException)) setLookupFailed(true);
            },
        );

        return () => abort.abort();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [unknownKey, api, lookupFailed, can.view]);

    // Keep focus on the control that moved, or the next one after a removal.
    useEffect(() => {
        const want = pendingFocus.current;
        if (!want) return;
        pendingFocus.current = null;
        const items = list.current?.querySelectorAll<HTMLElement>(':scope > li');
        if (!items || items.length === 0) {
            addRef.current?.focus();
            return;
        }
        const item = items[Math.min(want.index, items.length - 1)];
        const button = item.querySelector<HTMLButtonElement>(`[data-action="${want.action}"]:not(:disabled)`) ?? item.querySelector<HTMLButtonElement>('button:not(:disabled)');
        button?.focus();
    });

    const move = (from: number, to: number, action: string) => {
        if (to < 0 || to >= paths.length) return;
        const next = [...paths];
        const [item] = next.splice(from, 1);
        next.splice(to, 0, item);
        pendingFocus.current = { index: to, action };
        onChange(next);
    };
    const remove = (index: number) => {
        pendingFocus.current = { index, action: 'remove' };
        onChange(paths.filter((_, i) => i !== index));
    };
    const addAssets = (assets: Asset[]) => {
        setKnown((prev) => {
            const next = { ...prev };
            for (const a of assets) next[a.path] = a;
            return next;
        });
        const fresh = assets.map((a) => a.path).filter((p) => !paths.includes(p));
        onChange(max === undefined ? [...paths, ...fresh] : [...paths, ...fresh].slice(0, max));
    };

    const nameOf = (path: string) => known[path]?.name ?? path.split('/').pop() ?? path;

    return (
        <div id={id} tabIndex={-1} className="space-y-2 focus:outline-none">
            {paths.length > 0 && (
                <ul ref={list} className="grid grid-cols-2 gap-2 sm:grid-cols-3 xl:grid-cols-4" aria-label={`Selected ${label}`}>
                    {paths.map((path, i) => {
                        const asset = known[path];
                        const missing = asset === null;
                        const name = nameOf(path);
                        const position = `${i + 1} of ${paths.length}`;

                        return (
                            <li
                                key={`${path}#${i}`}
                                className={`flex flex-col overflow-hidden rounded-lg border bg-surface ${missing ? 'border-dashed border-danger/60' : 'border-line'}`}
                            >
                                {missing ? (
                                    <div className="flex aspect-[4/3] flex-col items-center justify-center gap-1 bg-danger-soft/60 px-2 text-center text-danger">
                                        <Icon name="alert" className="size-6" />
                                        <span className="text-xs font-medium">Missing file</span>
                                    </div>
                                ) : asset ? (
                                    <AssetThumb asset={asset} api={api} className="aspect-[4/3] w-full" iconClass="size-6" />
                                ) : (
                                    <div className="flex aspect-[4/3] items-center justify-center bg-sunken text-subtle">
                                        {lookupFailed ? <Icon name="file" className="size-6" /> : <Spinner className="size-5" />}
                                    </div>
                                )}
                                <div className="min-w-0 px-2 pt-1.5">
                                    <p className="truncate text-xs font-medium text-ink" title={name}>
                                        {name}
                                    </p>
                                    <p className={`truncate font-mono text-[0.6875rem] ${missing ? 'text-danger' : 'text-subtle'}`} title={path}>
                                        {missing ? <span className="sr-only">Missing: </span> : null}
                                        {path}
                                    </p>
                                </div>
                                <div className="mt-auto flex items-center justify-between gap-1 px-1 pt-1 pb-1">
                                    <div className={`flex ${paths.length < 2 ? 'invisible' : ''}`}>
                                        <button
                                            type="button"
                                            data-action="earlier"
                                            className="sk-btn sk-btn-ghost p-1.5"
                                            disabled={i === 0}
                                            aria-label={`Move ${name} earlier (${position})`}
                                            title="Move earlier"
                                            onClick={() => move(i, i - 1, 'earlier')}
                                        >
                                            <Icon name="arrowLeft" className="size-3.5" />
                                        </button>
                                        <button
                                            type="button"
                                            data-action="later"
                                            className="sk-btn sk-btn-ghost p-1.5"
                                            disabled={i === paths.length - 1}
                                            aria-label={`Move ${name} later (${position})`}
                                            title="Move later"
                                            onClick={() => move(i, i + 1, 'later')}
                                        >
                                            <Icon name="arrowRight" className="size-3.5" />
                                        </button>
                                    </div>
                                    <button
                                        type="button"
                                        data-action="remove"
                                        className="sk-btn sk-btn-ghost p-1.5 hover:text-danger"
                                        aria-label={`Remove ${name}`}
                                        title="Remove"
                                        onClick={() => remove(i)}
                                    >
                                        <Icon name="close" className="size-3.5" />
                                    </button>
                                </div>
                            </li>
                        );
                    })}
                </ul>
            )}

            {lookupFailed && paths.length > 0 && <p className="text-xs text-muted">Previews aren’t available: the files couldn’t be looked up.</p>}
            {!can.view && <p className="text-xs text-muted">Browsing assets needs the “view assets” permission, so enter paths by hand.</p>}

            {full ? (
                <p className="text-xs text-subtle">
                    The maximum of {max} {max === 1 ? 'file is' : 'files are'} selected. Remove one to choose another.
                </p>
            ) : (
                <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
                    {can.view && (
                        <button
                            ref={addRef}
                            type="button"
                            className="sk-btn sk-btn-secondary"
                            onClick={() => setPicking(true)}
                            aria-invalid={error ? true : undefined}
                        >
                            <Icon name="plus" />
                            {paths.length === 0 ? `Choose ${max === 1 ? 'a file' : 'files'}` : 'Add'}
                        </button>
                    )}
                    {!typing && (
                        <button type="button" className="rounded text-xs font-medium text-muted hover:text-ink disabled:hidden" onClick={() => setTyping(true)}>
                            Enter a path by hand
                        </button>
                    )}
                </div>
            )}

            {typing && !full && (
                <PathInput
                    label={label}
                    onAdd={(path) => {
                        if (!paths.includes(path)) onChange([...paths, path]);
                    }}
                    onDone={() => {
                        setTyping(false);
                        window.requestAnimationFrame(() => addRef.current?.focus());
                    }}
                />
            )}

            <Dialog open={picking} onClose={() => setPicking(false)} labelledBy={`${id}-picker-title`} size="lg">
                <Picker
                    api={api}
                    titleId={`${id}-picker-title`}
                    label={label}
                    startDir={lastDir.current}
                    onDir={(dir) => (lastDir.current = dir)}
                    taken={paths}
                    canUpload={can.upload}
                    remaining={max === undefined ? Infinity : Math.max(0, max - paths.length)}
                    onCancel={() => setPicking(false)}
                    onChoose={(assets) => {
                        addAssets(assets);
                        setPicking(false);
                    }}
                />
            </Dialog>
        </div>
    );
}

/** A path typed by hand, for files that arrive through Git. */
function PathInput({ label, onAdd, onDone }: { label: string; onAdd: (path: string) => void; onDone: () => void }) {
    const [text, setText] = useState('');
    const [problem, setProblem] = useState<string | null>(null);
    const inputId = useId();

    const submit = (event?: FormEvent) => {
        event?.preventDefault();
        const path = normalizePath(text);
        if (path === '') {
            setProblem('Enter a path, like images/cover.jpg.');
            return;
        }
        if (path.split('/').some((s) => s === '..' || s.startsWith('.'))) {
            setProblem('A path can’t contain “..” or parts that start with a dot.');
            return;
        }
        onAdd(path);
        setText('');
        setProblem(null);
    };

    // Not a <form>: this sits inside the entry's form.
    return (
        <div className="rounded-lg border border-line bg-sunken/60 p-3">
            <label htmlFor={inputId} className="mb-1.5 block text-xs font-medium text-ink">
                Path of a file in the assets folder
            </label>
            <div className="flex gap-2">
                <input
                    id={inputId}
                    type="text"
                    className="sk-input font-mono text-[0.8125rem]"
                    placeholder="images/photo.jpg"
                    value={text}
                    autoFocus
                    autoComplete="off"
                    spellCheck={false}
                    aria-label={`${label}: path of a file`}
                    aria-invalid={problem ? true : undefined}
                    aria-describedby={problem ? `${inputId}-error` : undefined}
                    onChange={(event) => {
                        setText(event.target.value);
                        setProblem(null);
                    }}
                    onKeyDown={(event) => {
                        if (event.key === 'Enter') {
                            event.preventDefault();
                            submit();
                        } else if (event.key === 'Escape') {
                            event.preventDefault();
                            onDone();
                        }
                    }}
                />
                <button type="button" className="sk-btn sk-btn-secondary" onClick={() => submit()}>
                    Add
                </button>
                <button type="button" className="sk-btn sk-btn-ghost px-2" onClick={onDone} aria-label="Close path entry">
                    <Icon name="close" />
                </button>
            </div>
            {problem && (
                <p id={`${inputId}-error`} className="mt-1.5 text-xs font-medium text-danger">
                    {problem}
                </p>
            )}
        </div>
    );
}

type PickerProps = {
    api: AssetsApi;
    titleId: string;
    label: string;
    startDir: string;
    onDir: (dir: string) => void;
    /** Paths the field already has. */
    taken: string[];
    /** Whether the user may upload (the "upload assets" permission). */
    canUpload: boolean;
    /** How many more the field takes. */
    remaining: number;
    onCancel: () => void;
    onChoose: (assets: Asset[]) => void;
};

/** The asset browser: folders to open, files to select, and uploads into the open folder. */
function Picker({ api, titleId, label, startDir, onDir, taken, canUpload, remaining, onCancel, onChoose }: PickerProps) {
    const [dir, setDir] = useState(startDir);
    const [listing, setListing] = useState<AssetListing | null>(null);
    const [loading, setLoading] = useState(true);
    const [failure, setFailure] = useState<string | null>(null);
    const [chosen, setChosen] = useState<Asset[]>([]);
    const [reloadKey, setReloadKey] = useState(0);
    const body = useRef<HTMLDivElement>(null);
    const fileInput = useRef<HTMLInputElement>(null);
    const statusId = useId();

    useEffect(() => {
        const abort = new AbortController();
        setLoading(true);
        api.browse(dir, abort.signal).then(
            (result) => {
                setListing(result);
                setFailure(null);
                setLoading(false);
                onDir(result.dir);
            },
            (err) => {
                if (err instanceof DOMException) return;
                setLoading(false);
                if (err instanceof ApiError && err.status === 404 && dir !== '') {
                    // The folder is gone: start again from the top.
                    setDir('');
                    return;
                }
                setFailure(err instanceof ApiError ? err.message : 'The assets couldn’t be loaded.');
            },
        );

        return () => abort.abort();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [api, dir, reloadKey]);

    const select = (asset: Asset) => {
        setChosen((current) => {
            if (current.some((a) => a.path === asset.path)) {
                return current.filter((a) => a.path !== asset.path);
            }
            if (remaining === 1) {
                return [asset];
            }

            return current.length >= remaining ? current : [...current, asset];
        });
    };

    const uploads = useUploads(api, (stored) => {
        // Newly uploaded files start selected, as far as the field has room.
        setChosen((current) => {
            const fresh = stored.filter((a) => !taken.includes(a.path) && !current.some((c) => c.path === a.path));
            if (remaining === 1 && fresh.length > 0) return [fresh[fresh.length - 1]];
            return [...current, ...fresh].slice(0, remaining === Infinity ? undefined : remaining);
        });
        setReloadKey((k) => k + 1);
    });
    const rules = listing?.upload;
    const available = listing?.available ?? false;
    const dirRef = useRef(dir);
    dirRef.current = listing?.dir ?? dir;
    const dragging = useFileDrop(body, (files) => uploads.add(files, dirRef.current, rules), available && canUpload);

    const atLimit = remaining !== Infinity && remaining !== 1 && chosen.length >= remaining;
    const crumbs = listing?.breadcrumbs?.length ? listing.breadcrumbs : [{ name: 'Assets', dir: '' }];
    const empty = listing !== null && listing.folders.length === 0 && listing.assets.length === 0;

    return (
        <div className="flex h-[min(46rem,calc(100dvh-2rem))] flex-col">
            <div className="flex items-start justify-between gap-3 border-b border-line px-4 py-3 sm:px-5">
                <div className="min-w-0">
                    <h2 id={titleId} className="text-base font-semibold">
                        Choose {label}
                    </h2>
                    <nav aria-label="Folder" className="mt-1">
                        <ol className="flex min-w-0 flex-wrap items-center gap-1 text-sm text-muted">
                            {crumbs.map((crumb, i) => (
                                <li key={crumb.dir || 'root'} className="flex min-w-0 items-center gap-1">
                                    {i > 0 && <Icon name="chevronRight" className="size-3.5 text-subtle" />}
                                    {i < crumbs.length - 1 ? (
                                        <button type="button" className="truncate rounded hover:text-ink" onClick={() => setDir(crumb.dir)}>
                                            {crumb.name}
                                        </button>
                                    ) : (
                                        <span className="truncate text-ink" aria-current="location">
                                            {crumb.name}
                                        </span>
                                    )}
                                </li>
                            ))}
                        </ol>
                    </nav>
                </div>
                <div className="flex shrink-0 items-center gap-1">
                    {available && canUpload && (
                        <>
                            <button type="button" className="sk-btn sk-btn-secondary" onClick={() => fileInput.current?.click()}>
                                <Icon name="upload" />
                                <span className="hidden sm:inline">Upload</span>
                                <span className="sr-only sm:hidden">Upload files</span>
                            </button>
                            <input
                                ref={fileInput}
                                type="file"
                                multiple
                                accept={acceptFor(rules)}
                                className="sr-only"
                                tabIndex={-1}
                                aria-hidden="true"
                                onChange={(event) => {
                                    uploads.add(Array.from(event.target.files ?? []), dirRef.current, rules);
                                    event.target.value = '';
                                }}
                            />
                        </>
                    )}
                    <button type="button" className="sk-btn sk-btn-ghost -mr-2 p-1.5" aria-label="Close" onClick={onCancel}>
                        <Icon name="close" className="size-5" />
                    </button>
                </div>
            </div>

            <div ref={body} className="relative min-h-0 flex-1 overflow-y-auto p-3 sm:p-4">
                {uploads.items.length > 0 && (
                    <div className="mb-3">
                        <UploadList items={uploads.items} onDismiss={uploads.dismiss} onClear={uploads.clearFinished} />
                    </div>
                )}
                {failure ? (
                    <div role="alert" className="m-auto flex max-w-md flex-col items-center gap-3 py-12 text-center">
                        <Icon name="alert" className="size-6 text-danger" />
                        <p className="text-sm text-ink">{failure}</p>
                        <button type="button" className="sk-btn sk-btn-secondary" onClick={() => setReloadKey((k) => k + 1)}>
                            <Icon name="refresh" />
                            Try again
                        </button>
                        <p className="text-xs text-muted">You can still close this and enter a path by hand.</p>
                    </div>
                ) : listing === null ? (
                    <div className="flex justify-center py-16 text-muted">
                        <Spinner className="size-6" />
                        <span className="sr-only">Loading</span>
                    </div>
                ) : !listing.available ? (
                    <div role="alert" className="m-auto flex max-w-md flex-col items-center gap-2 py-12 text-center">
                        <Icon name="alert" className="size-6 text-warning" />
                        <p className="text-sm font-medium text-ink">Assets aren’t available</p>
                        <p className="text-sm text-muted">{listing.problem || 'The assets disk can’t be used.'}</p>
                    </div>
                ) : empty ? (
                    <div className="flex flex-col items-center gap-3 py-14 text-center">
                        <Icon name="image" className="size-7 text-subtle" />
                        {canUpload ? (
                            <>
                                <p className="text-sm text-muted">This folder is empty. Upload files, or drop them here.</p>
                                <button type="button" className="sk-btn sk-btn-primary" onClick={() => fileInput.current?.click()}>
                                    <Icon name="upload" />
                                    Upload files
                                </button>
                            </>
                        ) : (
                            <p className="text-sm text-muted">This folder is empty.</p>
                        )}
                    </div>
                ) : (
                    <ul className={`grid grid-cols-2 gap-2.5 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 ${loading ? 'opacity-60' : ''}`} aria-busy={loading}>
                        {listing.folders.map((folder) => (
                            <li key={`d:${folder.path}`}>
                                <button
                                    type="button"
                                    onClick={() => setDir(folder.path)}
                                    className="flex w-full flex-col overflow-hidden rounded-lg border border-line bg-surface text-left transition-colors hover:border-line-strong hover:bg-sunken/60"
                                    aria-label={`Open folder ${folder.name}`}
                                >
                                    <span className="flex aspect-[4/3] w-full items-center justify-center bg-accent-soft/60 text-accent">
                                        <Icon name="folder" className="size-8" />
                                    </span>
                                    <span className="block w-full truncate px-2 py-1.5 text-xs font-medium text-ink">{folder.name}</span>
                                </button>
                            </li>
                        ))}
                        {listing.assets.map((asset) => {
                            const already = taken.includes(asset.path);
                            const selected = chosen.some((c) => c.path === asset.path);
                            const blocked = !selected && (already || atLimit || remaining === 0);

                            return (
                                <li key={`f:${asset.path}`}>
                                    <button
                                        type="button"
                                        aria-pressed={selected}
                                        disabled={blocked}
                                        onClick={() => select(asset)}
                                        onDoubleClick={() => {
                                            if (remaining === 1) onChoose([asset]);
                                        }}
                                        title={already ? 'Already added' : atLimit && !selected ? `You can choose up to ${remaining}` : asset.name}
                                        className={`relative flex w-full flex-col overflow-hidden rounded-lg border bg-surface text-left transition-colors disabled:cursor-not-allowed ${
                                            selected ? 'border-accent ring-2 ring-accent' : 'border-line hover:border-line-strong'
                                        } ${blocked ? 'opacity-50' : ''}`}
                                    >
                                        <AssetThumb asset={asset} api={api} className="aspect-[4/3] w-full" iconClass="size-6" />
                                        <span className="block w-full px-2 pt-1.5">
                                            <span className="block truncate text-xs font-medium text-ink">{asset.name}</span>
                                        </span>
                                        <span className="block w-full truncate px-2 pb-1.5 text-[0.6875rem] text-subtle tabular-nums">
                                            {already ? 'Already added' : formatBytes(asset.size)}
                                        </span>
                                        <span
                                            aria-hidden="true"
                                            className={`absolute top-1.5 right-1.5 flex size-5 items-center justify-center rounded-full ring-1 ${
                                                selected ? 'bg-accent text-accent-ink ring-accent' : 'bg-surface/90 text-transparent ring-line-strong'
                                            }`}
                                        >
                                            <Icon name="check" className="size-3.5" strokeWidth={2.5} />
                                        </span>
                                    </button>
                                </li>
                            );
                        })}
                    </ul>
                )}

                {dragging && (
                    <div className="pointer-events-none absolute inset-2 z-10 flex items-center justify-center rounded-xl border-2 border-dashed border-accent bg-surface/90" aria-hidden="true">
                        <p className="flex items-center gap-2 text-sm font-semibold text-ink">
                            <Icon name="upload" className="size-5 text-accent" />
                            Drop to upload into {crumbs[crumbs.length - 1].name}
                        </p>
                    </div>
                )}
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2 rounded-b-xl border-t border-line bg-sunken px-4 py-3 sm:px-5">
                <p id={statusId} aria-live="polite" className="text-xs text-muted">
                    {chosen.length === 0
                        ? remaining === Infinity
                            ? 'Select one or more files.'
                            : remaining === 1
                              ? 'Select a file.'
                              : `Select up to ${remaining} files.`
                        : `${chosen.length} selected${remaining !== Infinity && remaining > 1 ? ` of up to ${remaining}` : ''}.`}
                </p>
                <div className="flex gap-2">
                    <button type="button" className="sk-btn sk-btn-secondary" onClick={onCancel}>
                        Cancel
                    </button>
                    <button
                        type="button"
                        className="sk-btn sk-btn-primary"
                        disabled={chosen.length === 0 || uploads.busy}
                        aria-describedby={statusId}
                        onClick={() => onChoose(chosen)}
                    >
                        {chosen.length > 1 ? `Add ${chosen.length} files` : 'Add file'}
                    </button>
                </div>
            </div>
        </div>
    );
}
