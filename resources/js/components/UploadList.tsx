import { formatBytes } from '../lib/assets';
import type { UploadItem } from '../lib/useUploads';
import { Icon } from './Icon';

/** The files of the current uploads, each with its progress or its error. */
export function UploadList({ items, onDismiss, onClear }: { items: UploadItem[]; onDismiss: (id: number) => void; onClear: () => void }) {
    if (items.length === 0) {
        return null;
    }
    const failed = items.filter((i) => i.status === 'error').length;
    const active = items.filter((i) => i.status === 'queued' || i.status === 'uploading').length;
    const finished = items.length - active;

    return (
        <section aria-label="Uploads" className="overflow-hidden rounded-lg border border-line bg-surface">
            <div className="flex items-center justify-between gap-3 border-b border-line bg-sunken/60 px-3 py-2 text-xs text-muted">
                <p aria-live="polite">
                    {active > 0
                        ? `Uploading ${active} ${active === 1 ? 'file' : 'files'}…`
                        : failed > 0
                          ? `${failed} ${failed === 1 ? 'file wasn’t' : 'files weren’t'} uploaded.`
                          : 'Uploads finished.'}
                </p>
                {finished > 0 && (
                    <button type="button" className="rounded font-medium text-accent hover:text-accent-hover" onClick={onClear}>
                        Clear
                    </button>
                )}
            </div>
            <ul className="max-h-80 divide-y divide-line overflow-y-auto">
                {items.map((item) => (
                    <li key={item.id} className="flex items-start gap-3 px-3 py-2">
                        <span
                            className={`mt-0.5 flex size-5 shrink-0 items-center justify-center rounded-full ${
                                item.status === 'error'
                                    ? 'bg-danger-soft text-danger'
                                    : item.status === 'done'
                                      ? 'bg-success-soft text-success'
                                      : 'bg-accent-soft text-accent'
                            }`}
                        >
                            <Icon name={item.status === 'error' ? 'alert' : item.status === 'done' ? 'check' : 'upload'} className="size-3" />
                        </span>
                        <div className="min-w-0 flex-1">
                            <div className="flex items-baseline justify-between gap-3">
                                <p className="truncate text-sm text-ink" title={item.name}>
                                    {item.name}
                                </p>
                                <span className="shrink-0 text-xs text-subtle tabular-nums">
                                    {item.status === 'uploading' ? `${Math.round(item.progress * 100)}%` : item.status === 'queued' ? 'Waiting' : formatBytes(item.size)}
                                </span>
                            </div>
                            {(item.status === 'uploading' || item.status === 'queued') && (
                                <div
                                    role="progressbar"
                                    aria-label={`Uploading ${item.name}`}
                                    aria-valuemin={0}
                                    aria-valuemax={100}
                                    aria-valuenow={Math.round(item.progress * 100)}
                                    className="mt-1.5 h-1 overflow-hidden rounded-full bg-sunken"
                                >
                                    <div className="h-full rounded-full bg-accent transition-[width] duration-150" style={{ width: `${Math.max(2, item.progress * 100)}%` }} />
                                </div>
                            )}
                            {item.status === 'error' && <p className="mt-0.5 text-xs text-danger">{item.error}</p>}
                            {item.status === 'done' && item.asset && item.asset.name !== item.name && (
                                <p className="mt-0.5 text-xs text-muted">
                                    Saved as <span className="font-mono">{item.asset.name}</span>
                                </p>
                            )}
                        </div>
                        {item.status !== 'queued' && item.status !== 'uploading' && (
                            <button type="button" className="sk-btn sk-btn-ghost -mr-1 p-1" aria-label={`Dismiss ${item.name}`} onClick={() => onDismiss(item.id)}>
                                <Icon name="close" className="size-3.5" />
                            </button>
                        )}
                    </li>
                ))}
            </ul>
        </section>
    );
}
