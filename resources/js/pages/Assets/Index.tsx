import { Link, router, usePage } from '@inertiajs/react';
import { useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react';
import { AssetDetails, CopyButton } from '../../components/AssetDetails';
import { AssetEditor } from '../../components/AssetEditor';
import { AssetThumb } from '../../components/AssetThumb';
import { Dialog } from '../../components/Dialog';
import { EmptyState } from '../../components/EmptyState';
import { showFlash } from '../../components/Flash';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { Spinner } from '../../components/Spinner';
import { UploadList } from '../../components/UploadList';
import { ApiError } from '../../lib/api';
import { absoluteUrl, acceptFor, assetsApi, assetsPageUrl, formatBytes, type AssetsApi } from '../../lib/assets';
import { useCan } from '../../lib/can';
import { formatDateTime, formatRelative } from '../../lib/dates';
import { cpUrl } from '../../lib/paths';
import { useFileDrop } from '../../lib/useFileDrop';
import { useUploads } from '../../lib/useUploads';
import type { Asset, AssetFolder, AssetReference, AssetsIndexProps } from '../../types';

type View = 'grid' | 'list';
const viewKey = 'skriveri.assets.view';

function storedView(): View {
    try {
        return window.localStorage.getItem(viewKey) === 'list' ? 'list' : 'grid';
    } catch {
        return 'grid';
    }
}

/** Takes fresh props for the current folder after a change. */
function reload() {
    router.reload({ preserveScroll: true } as Parameters<typeof router.reload>[0]);
}

export default function AssetsIndex() {
    const props = usePage<AssetsIndexProps>().props;
    const { skriveri, dir, breadcrumbs, folders, assets, upload, available, problem } = props;
    const base = skriveri.path;
    const api = useMemo(() => assetsApi(base), [base]);
    const can = useCan();

    const [view, setView] = useState<View>(storedView);
    const [detail, setDetail] = useState<Asset | null>(null);
    const [deleting, setDeleting] = useState<Asset | null>(null);
    const [deletingFolder, setDeletingFolder] = useState<AssetFolder | null>(null);
    const [creatingFolder, setCreatingFolder] = useState(false);
    const fileInput = useRef<HTMLInputElement>(null);

    const uploads = useUploads(api, (stored) => {
        if (stored.length > 0) {
            showFlash('success', stored.length === 1 ? `Uploaded ${stored[0].name}.` : `Uploaded ${stored.length} files.`);
        }
        reload();
    });
    const dirRef = useRef(dir);
    dirRef.current = dir;
    const dragging = useFileDrop(null, (files) => uploads.add(files, dirRef.current, upload), available && can.assets.upload);

    const changeView = (next: View) => {
        setView(next);
        try {
            window.localStorage.setItem(viewKey, next);
        } catch {
            // Private mode: the choice lasts for this page only.
        }
    };

    const crumbs = [
        { label: 'Dashboard', href: cpUrl(base) },
        ...(breadcrumbs.length > 0 ? breadcrumbs : [{ name: 'Assets', dir: '' }]).map((c, i, list) => ({
            label: c.name,
            href: i < list.length - 1 ? assetsPageUrl(base, c.dir) : undefined,
        })),
    ];
    const title = breadcrumbs.length > 1 ? breadcrumbs[breadcrumbs.length - 1].name : 'Assets';
    const parentDir = breadcrumbs.length > 1 ? breadcrumbs[breadcrumbs.length - 2].dir : '';
    const empty = folders.length === 0 && assets.length === 0;
    const here = dir === '' ? 'the assets folder' : `“${title}”`;

    const pickFiles = () => fileInput.current?.click();

    return (
        <Layout
            title={title}
            breadcrumbs={crumbs}
            actions={
                available && (
                    <>
                        {can.assets.folders && (
                            <button type="button" className="sk-btn sk-btn-secondary" onClick={() => setCreatingFolder(true)}>
                                <Icon name="folderPlus" />
                                New folder
                            </button>
                        )}
                        {can.assets.upload && (
                            <button type="button" className="sk-btn sk-btn-primary" onClick={pickFiles}>
                                <Icon name="upload" />
                                Upload
                            </button>
                        )}
                        <input
                            ref={fileInput}
                            type="file"
                            multiple
                            accept={acceptFor(upload)}
                            className="sr-only"
                            tabIndex={-1}
                            aria-hidden="true"
                            onChange={(event) => {
                                uploads.add(Array.from(event.target.files ?? []), dir, upload);
                                event.target.value = '';
                            }}
                        />
                    </>
                )
            }
        >
            {!available ? (
                <div role="alert" className="sk-card flex items-start gap-3 p-5">
                    <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-warning-soft text-warning">
                        <Icon name="alert" />
                    </span>
                    <div>
                        <h2 className="text-base font-semibold text-ink">Assets aren’t available</h2>
                        <p className="mt-1 text-sm text-muted">{problem || 'The assets disk can’t be used. Check the application’s storage settings.'}</p>
                    </div>
                </div>
            ) : (
                <div className="space-y-4">
                    <UploadList items={uploads.items} onDismiss={uploads.dismiss} onClear={uploads.clearFinished} />

                    <div className="sk-card overflow-hidden">
                        <div className="flex items-center justify-between gap-3 border-b border-line px-3 py-2">
                            <p className="truncate text-xs text-muted">
                                {folders.length > 0 && `${folders.length} ${folders.length === 1 ? 'folder' : 'folders'}`}
                                {folders.length > 0 && assets.length > 0 && ' · '}
                                {assets.length > 0 && `${assets.length} ${assets.length === 1 ? 'file' : 'files'}`}
                                {empty && 'Empty'}
                                {can.assets.upload && <span className="hidden sm:inline"> · Drop files anywhere to upload them here.</span>}
                            </p>
                            <div role="group" aria-label="View" className="inline-flex shrink-0 rounded-lg bg-sunken p-0.5 ring-1 ring-line ring-inset">
                                {(['grid', 'list'] as const).map((v) => (
                                    <button
                                        key={v}
                                        type="button"
                                        aria-pressed={view === v}
                                        aria-label={v === 'grid' ? 'Show as grid' : 'Show as list'}
                                        title={v === 'grid' ? 'Grid' : 'List'}
                                        onClick={() => changeView(v)}
                                        className={`rounded-md p-1.5 transition-colors ${view === v ? 'bg-surface text-ink shadow-xs ring-1 ring-line' : 'text-muted hover:text-ink'}`}
                                    >
                                        <Icon name={v} className="size-4" />
                                    </button>
                                ))}
                            </div>
                        </div>

                        {empty ? (
                            <EmptyState icon={dir === '' ? 'image' : 'folder'} title={dir === '' ? 'No assets yet' : 'This folder is empty'}>
                                {can.assets.upload ? (
                                    <p>Upload images, documents and other files to use them in entries. You can also drop files onto this page.</p>
                                ) : (
                                    <p>Files appear here once someone uploads them.</p>
                                )}
                                <div className="mt-4 flex flex-wrap justify-center gap-2">
                                    {can.assets.upload && (
                                        <button type="button" className="sk-btn sk-btn-primary" onClick={pickFiles}>
                                            <Icon name="upload" />
                                            Upload files
                                        </button>
                                    )}
                                    {dir !== '' && can.assets.folders && (
                                        <button
                                            type="button"
                                            className="sk-btn sk-btn-danger"
                                            onClick={() => setDeletingFolder({ name: title, path: dir })}
                                        >
                                            <Icon name="trash" />
                                            Delete this folder
                                        </button>
                                    )}
                                </div>
                            </EmptyState>
                        ) : view === 'grid' ? (
                            <ul className="grid grid-cols-2 gap-3 p-3 sm:grid-cols-3 sm:gap-4 sm:p-4 md:grid-cols-4 xl:grid-cols-5" aria-label={`Contents of ${title}`}>
                                {folders.map((folder) => (
                                    <li key={`d:${folder.path}`} className="group relative">
                                        <Link
                                            href={assetsPageUrl(base, folder.path)}
                                            className="flex h-full flex-col overflow-hidden rounded-lg border border-line bg-surface transition-colors hover:border-line-strong hover:bg-sunken/60"
                                        >
                                            <div className="flex aspect-square items-center justify-center bg-accent-soft/60 text-accent">
                                                <Icon name="folder" className="size-10" />
                                            </div>
                                            <span className="truncate px-2.5 py-2 text-sm font-medium text-ink" title={folder.name}>
                                                {folder.name}
                                            </span>
                                        </Link>
                                        {can.assets.folders && (
                                            <button
                                                type="button"
                                                className="sk-btn absolute top-1.5 right-1.5 bg-surface/90 p-1.5 text-muted opacity-0 shadow-xs ring-1 ring-line group-focus-within:opacity-100 group-hover:opacity-100 hover:text-danger focus-visible:opacity-100 pointer-coarse:opacity-100"
                                                aria-label={`Delete folder ${folder.name}`}
                                                onClick={() => setDeletingFolder(folder)}
                                            >
                                                <Icon name="trash" className="size-3.5" />
                                            </button>
                                        )}
                                    </li>
                                ))}
                                {assets.map((asset) => (
                                    <li key={`f:${asset.path}`}>
                                        <button
                                            type="button"
                                            onClick={() => setDetail(asset)}
                                            className="group flex w-full flex-col overflow-hidden rounded-lg border border-line bg-surface text-left transition-colors hover:border-line-strong"
                                            aria-label={`${asset.name}, ${formatBytes(asset.size)}. Show details`}
                                        >
                                            <AssetThumb asset={asset} api={api} className="aspect-square w-full" />
                                            <span className="block w-full px-2.5 pt-2 pb-0.5">
                                                <span className="block truncate text-sm font-medium text-ink group-hover:text-accent" title={asset.name}>
                                                    {asset.name}
                                                </span>
                                            </span>
                                            <span className="block w-full truncate px-2.5 pb-2 text-xs text-subtle tabular-nums">
                                                {formatBytes(asset.size)}
                                                {asset.width && asset.height ? ` · ${asset.width}×${asset.height}` : ''}
                                            </span>
                                        </button>
                                    </li>
                                ))}
                            </ul>
                        ) : (
                            <div className="overflow-x-auto">
                                <table className="w-full text-left text-sm">
                                    <thead className="border-b border-line bg-sunken/60 text-xs font-medium text-muted">
                                        <tr>
                                            <th scope="col" className="px-4 py-2.5 font-medium">
                                                Name
                                            </th>
                                            <th scope="col" className="hidden px-4 py-2.5 text-right font-medium sm:table-cell">
                                                Size
                                            </th>
                                            <th scope="col" className="hidden px-4 py-2.5 text-right font-medium md:table-cell">
                                                Modified
                                            </th>
                                            <th scope="col" className="w-px px-4 py-2.5">
                                                <span className="sr-only">Actions</span>
                                            </th>
                                        </tr>
                                    </thead>
                                    <tbody className="divide-y divide-line">
                                        {folders.map((folder) => (
                                            <tr key={`d:${folder.path}`} className="group relative transition-colors hover:bg-sunken/60">
                                                <td className="w-full max-w-0 px-4 py-2">
                                                    <Link
                                                        href={assetsPageUrl(base, folder.path)}
                                                        className="flex items-center gap-3 rounded font-medium text-ink after:absolute after:inset-0 group-hover:text-accent focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:-outline-offset-2 focus-visible:after:outline-accent"
                                                    >
                                                        <span className="flex size-10 shrink-0 items-center justify-center rounded-md bg-accent-soft/60 text-accent">
                                                            <Icon name="folder" className="size-5" />
                                                        </span>
                                                        <span className="truncate">{folder.name}</span>
                                                    </Link>
                                                </td>
                                                <td className="hidden px-4 py-2 text-right text-subtle sm:table-cell">—</td>
                                                <td className="hidden px-4 py-2 text-right text-subtle md:table-cell">—</td>
                                                <td className="relative z-10 px-4 py-2 text-right">
                                                    {can.assets.folders && (
                                                        <button
                                                            type="button"
                                                            className="sk-btn sk-btn-ghost p-1.5 hover:text-danger"
                                                            aria-label={`Delete folder ${folder.name}`}
                                                            onClick={() => setDeletingFolder(folder)}
                                                        >
                                                            <Icon name="trash" />
                                                        </button>
                                                    )}
                                                </td>
                                            </tr>
                                        ))}
                                        {assets.map((asset) => (
                                            <tr key={`f:${asset.path}`} className="group relative transition-colors hover:bg-sunken/60">
                                                <td className="w-full max-w-0 px-4 py-2">
                                                    <button
                                                        type="button"
                                                        onClick={() => setDetail(asset)}
                                                        className="flex w-full items-center gap-3 rounded text-left after:absolute after:inset-0 focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:-outline-offset-2 focus-visible:after:outline-accent"
                                                    >
                                                        <AssetThumb asset={asset} api={api} className="size-10 shrink-0 rounded-md ring-1 ring-line" iconClass="size-4" />
                                                        <span className="min-w-0">
                                                            <span className="block truncate font-medium text-ink group-hover:text-accent">{asset.name}</span>
                                                            <span className="block truncate text-xs text-subtle sm:hidden">{formatBytes(asset.size)}</span>
                                                        </span>
                                                    </button>
                                                </td>
                                                <td className="hidden px-4 py-2 text-right whitespace-nowrap text-muted tabular-nums sm:table-cell">{formatBytes(asset.size)}</td>
                                                <td className="hidden px-4 py-2 text-right whitespace-nowrap text-muted md:table-cell">
                                                    <time dateTime={asset.modified_at} title={formatDateTime(asset.modified_at)}>
                                                        {formatRelative(asset.modified_at)}
                                                    </time>
                                                </td>
                                                <td className="relative z-10 px-4 py-2 text-right whitespace-nowrap">
                                                    <CopyButton text={absoluteUrl(asset.url)} what="URL" className="sk-btn sk-btn-ghost p-1.5">
                                                        <span className="sr-only">Copy the URL of {asset.name}</span>
                                                    </CopyButton>
                                                    {can.assets.delete && (
                                                        <button
                                                            type="button"
                                                            className="sk-btn sk-btn-ghost p-1.5 hover:text-danger"
                                                            aria-label={`Delete ${asset.name}`}
                                                            onClick={() => setDeleting(asset)}
                                                        >
                                                            <Icon name="trash" />
                                                        </button>
                                                    )}
                                                </td>
                                            </tr>
                                        ))}
                                    </tbody>
                                </table>
                            </div>
                        )}
                    </div>
                </div>
            )}

            {dragging && (
                <div className="pointer-events-none fixed inset-0 z-50 flex items-center justify-center bg-accent/10 p-6 backdrop-blur-[1px]" aria-hidden="true">
                    <div className="flex flex-col items-center gap-3 rounded-2xl border-2 border-dashed border-accent bg-surface/95 px-10 py-8 text-center shadow-xl">
                        <Icon name="upload" className="size-8 text-accent" />
                        <p className="text-base font-semibold text-ink">Drop to upload</p>
                        <p className="text-sm text-muted">Files go into {here}.</p>
                    </div>
                </div>
            )}

            <DetailDialog
                asset={detail}
                api={api}
                onChange={(asset) => {
                    setDetail((current) => current === detail ? asset : current);
                    reload();
                }}
                onClose={() => setDetail(null)}
                onDelete={
                    can.assets.delete
                        ? (asset) => {
                              setDetail(null);
                              setDeleting(asset);
                          }
                        : undefined
                }
            />
            <DeleteAssetDialog api={api} asset={deleting} onClose={() => setDeleting(null)} />
            <DeleteFolderDialog
                api={api}
                folder={deletingFolder}
                onClose={() => setDeletingFolder(null)}
                onDeleted={(folder) => {
                    showFlash('success', `Deleted the folder ${folder.name}.`);
                    if (folder.path === dir) {
                        router.visit(assetsPageUrl(base, parentDir));
                    } else {
                        reload();
                    }
                }}
            />
            <NewFolderDialog api={api} dir={dir} where={here} open={creatingFolder} onClose={() => setCreatingFolder(false)} />
        </Layout>
    );
}

function DetailDialog({ asset: shown, api, onClose, onDelete, onChange }: {
    asset: Asset | null;
    api: AssetsApi;
    onClose: () => void;
    onDelete?: (asset: Asset) => void;
    onChange: (asset: Asset) => void;
}) {
    const [saving, setSaving] = useState(false);

    return (
        <Dialog open={shown !== null} onClose={onClose} labelledBy="asset-detail-title" size="lg">
            {shown && (
                <>
                    <div className="flex items-start justify-between gap-3 border-b border-line px-5 py-3">
                        <h2 id="asset-detail-title" className="min-w-0 truncate pt-1 text-base font-semibold" title={shown.name}>
                            {shown.name}
                        </h2>
                        <button type="button" className="sk-btn sk-btn-ghost -mr-2 p-1.5" aria-label="Close" onClick={onClose}>
                            <Icon name="close" className="size-5" />
                        </button>
                    </div>
                    <div className="p-5">
                        <AssetDetails asset={shown} />
                        <AssetEditor key={shown.path} asset={shown} api={api} onChange={onChange} onBusy={setSaving} />
                    </div>
                    <div className="flex flex-wrap items-center justify-between gap-2 rounded-b-xl border-t border-line bg-sunken px-5 py-3">
                        {onDelete ? (
                            <button type="button" className="sk-btn sk-btn-danger" disabled={saving} onClick={() => onDelete(shown)}>
                                <Icon name="trash" />
                                Delete
                            </button>
                        ) : (
                            <span />
                        )}
                        <div className="flex flex-wrap gap-2">
                            <CopyButton text={shown.path} what="path" />
                            <CopyButton text={absoluteUrl(shown.url)} what="URL" />
                            <a href={shown.url} target="_blank" rel="noopener noreferrer" className="sk-btn sk-btn-secondary">
                                <Icon name="arrowUpRight" />
                                Open
                                <span className="sr-only"> in a new tab</span>
                            </a>
                        </div>
                    </div>
                </>
            )}
        </Dialog>
    );
}

type RefState = { loading: true } | { loading: false; references: AssetReference[]; error?: string };

function DeleteAssetDialog({ api, asset, onClose }: { api: AssetsApi; asset: Asset | null; onClose: () => void }) {
    const [refs, setRefs] = useState<RefState>({ loading: true });
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);

    // Find what uses the asset before offering to delete it.
    useEffect(() => {
        if (!asset) return;
        let cancelled = false;
        setRefs({ loading: true });
        setError(null);
        api.references(asset.path).then(
            (references) => !cancelled && setRefs({ loading: false, references }),
            (err) =>
                !cancelled &&
                setRefs({ loading: false, references: [], error: err instanceof ApiError ? err.message : 'What uses this file couldn’t be checked.' }),
        );

        return () => {
            cancelled = true;
        };
    }, [asset, api]);

    const confirm = async () => {
        if (!asset) return;
        setBusy(true);
        setError(null);
        try {
            await api.deleteAsset(asset.path);
            showFlash('success', `Deleted ${asset.name}.`);
            onClose();
            reload();
        } catch (err) {
            if (err instanceof ApiError && err.code === 'asset_not_found') {
                onClose();
                reload();
                showFlash('error', `${asset.name} was already gone.`);
            } else {
                setError(err instanceof ApiError ? err.message : 'The file couldn’t be deleted.');
            }
        } finally {
            setBusy(false);
        }
    };

    const references = refs.loading ? [] : refs.references;

    return (
        <Dialog open={asset !== null} onClose={onClose} labelledBy="delete-asset-title" describedBy="delete-asset-description">
            {asset && (
                <>
                    <div className="p-5">
                        <div className="flex items-start gap-3">
                            <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-danger-soft text-danger">
                                <Icon name="trash" />
                            </span>
                            <div className="min-w-0 flex-1">
                                <h2 id="delete-asset-title" className="text-base font-semibold">
                                    Delete this file?
                                </h2>
                                <p id="delete-asset-description" className="mt-1 text-sm break-words text-muted">
                                    “{asset.name}” will be deleted permanently. This can’t be undone.
                                </p>
                                <div className="mt-3" aria-live="polite">
                                    {refs.loading ? (
                                        <p className="flex items-center gap-2 text-sm text-muted">
                                            <Spinner />
                                            Checking what uses it…
                                        </p>
                                    ) : refs.error ? (
                                        <p className="rounded-md bg-warning-soft px-3 py-2 text-sm text-warning">{refs.error}</p>
                                    ) : references.length === 0 ? (
                                        <p className="text-sm text-muted">No entries, global sets, or terms use this file.</p>
                                    ) : (
                                        <div className="rounded-md border border-warning/40 bg-warning-soft/60 p-3">
                                            <p className="text-sm font-medium text-ink">
                                                {references.length === 1
                                                    ? '1 item uses this file. It will show a missing file until you change it:'
                                                    : `${references.length} items use this file. They will show a missing file until you change them:`}
                                            </p>
                                            <ul className="mt-2 max-h-48 space-y-1 overflow-y-auto text-sm">
                                                {references.map((r) => (
                                                    <li key={`${r.kind ?? 'entry'}/${r.site ?? ''}/${r.collection}/${r.id}/${r.field}`} className="flex min-w-0 items-baseline gap-1.5">
                                                        <Link href={r.edit_url} className="truncate text-accent underline-offset-2 hover:underline">
                                                            {r.title || r.slug}
                                                        </Link>
                                                        <span className="shrink-0 text-xs text-muted">
                                                            {r.collection_title} · {r.field_display || r.field}
                                                        </span>
                                                    </li>
                                                ))}
                                            </ul>
                                        </div>
                                    )}
                                </div>
                                {error && (
                                    <p role="alert" className="mt-3 text-sm font-medium text-danger">
                                        {error}
                                    </p>
                                )}
                            </div>
                        </div>
                    </div>
                    <div className="flex justify-end gap-2 rounded-b-xl border-t border-line bg-sunken px-5 py-3">
                        <button type="button" className="sk-btn sk-btn-secondary" onClick={onClose} autoFocus>
                            Cancel
                        </button>
                        <button type="button" className="sk-btn bg-danger text-white shadow-xs hover:opacity-90" onClick={confirm} disabled={busy || refs.loading}>
                            {busy ? 'Deleting…' : references.length > 0 ? 'Delete anyway' : 'Delete file'}
                        </button>
                    </div>
                </>
            )}
        </Dialog>
    );
}

function DeleteFolderDialog({
    api,
    folder,
    onClose,
    onDeleted,
}: {
    api: AssetsApi;
    folder: AssetFolder | null;
    onClose: () => void;
    onDeleted: (folder: AssetFolder) => void;
}) {
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);
    useEffect(() => setError(null), [folder]);

    const confirm = async () => {
        if (!folder) return;
        setBusy(true);
        setError(null);
        try {
            await api.deleteFolder(folder.path);
            onClose();
            onDeleted(folder);
        } catch (err) {
            setError(
                err instanceof ApiError
                    ? err.code === 'folder_not_empty' && !err.message
                        ? 'This folder isn’t empty. Delete or move what’s in it first.'
                        : err.message
                    : 'The folder couldn’t be deleted.',
            );
        } finally {
            setBusy(false);
        }
    };

    return (
        <Dialog open={folder !== null} onClose={onClose} labelledBy="delete-folder-title" describedBy="delete-folder-description">
            {folder && (
                <>
                    <div className="p-5">
                        <div className="flex items-start gap-3">
                            <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-danger-soft text-danger">
                                <Icon name="trash" />
                            </span>
                            <div className="min-w-0">
                                <h2 id="delete-folder-title" className="text-base font-semibold">
                                    Delete this folder?
                                </h2>
                                <p id="delete-folder-description" className="mt-1 text-sm break-words text-muted">
                                    The folder “{folder.name}” will be deleted. Only an empty folder can be deleted.
                                </p>
                                {error && (
                                    <p role="alert" className="mt-3 rounded-md bg-danger-soft px-3 py-2 text-sm text-danger">
                                        {error}
                                    </p>
                                )}
                            </div>
                        </div>
                    </div>
                    <div className="flex justify-end gap-2 rounded-b-xl border-t border-line bg-sunken px-5 py-3">
                        <button type="button" className="sk-btn sk-btn-secondary" onClick={onClose} autoFocus>
                            Cancel
                        </button>
                        <button type="button" className="sk-btn bg-danger text-white shadow-xs hover:opacity-90" onClick={confirm} disabled={busy}>
                            {busy ? 'Deleting…' : 'Delete folder'}
                        </button>
                    </div>
                </>
            )}
        </Dialog>
    );
}

function NewFolderDialog({ api, dir, where, open, onClose }: { api: AssetsApi; dir: string; where: string; open: boolean; onClose: () => void }) {
    const [name, setName] = useState('');
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const inputId = useId();

    useEffect(() => {
        if (open) {
            setName('');
            setError(null);
        }
    }, [open]);

    const submit = async (event: FormEvent) => {
        event.preventDefault();
        if (name.trim() === '') {
            setError('Enter a name for the folder.');
            return;
        }
        setBusy(true);
        setError(null);
        try {
            const folder = await api.createFolder(dir, name.trim());
            showFlash('success', `Created the folder ${folder.name}.`);
            onClose();
            reload();
        } catch (err) {
            setError(err instanceof ApiError ? (err.first('name') ?? err.first('dir') ?? err.message) : 'The folder couldn’t be created.');
        } finally {
            setBusy(false);
        }
    };

    return (
        <Dialog open={open} onClose={onClose} labelledBy="new-folder-title">
            <form onSubmit={submit} noValidate>
                <div className="space-y-4 p-5">
                    <h2 id="new-folder-title" className="text-base font-semibold">
                        New folder
                    </h2>
                    <div>
                        <label htmlFor={inputId} className="mb-1.5 block text-sm font-medium text-ink">
                            Name
                        </label>
                        <input
                            id={inputId}
                            type="text"
                            className="sk-input"
                            value={name}
                            onChange={(event) => setName(event.target.value)}
                            autoFocus
                            autoComplete="off"
                            spellCheck={false}
                            placeholder="images"
                            aria-invalid={error ? true : undefined}
                            aria-describedby={`${inputId}-help${error ? ` ${inputId}-error` : ''}`}
                        />
                        <p id={`${inputId}-help`} className="mt-1.5 text-xs text-muted">
                            Created in {where}. Use lowercase letters, numbers and hyphens; spaces become hyphens.
                        </p>
                        {error && (
                            <p id={`${inputId}-error`} role="alert" className="mt-1.5 text-xs font-medium text-danger">
                                {error}
                            </p>
                        )}
                    </div>
                </div>
                <div className="flex justify-end gap-2 rounded-b-xl border-t border-line bg-sunken px-5 py-3">
                    <button type="button" className="sk-btn sk-btn-secondary" onClick={onClose}>
                        Cancel
                    </button>
                    <button type="submit" className="sk-btn sk-btn-primary" disabled={busy}>
                        {busy ? 'Creating…' : 'Create folder'}
                    </button>
                </div>
            </form>
        </Dialog>
    );
}
