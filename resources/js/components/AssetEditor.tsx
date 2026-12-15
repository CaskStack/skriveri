import { useState, type FormEvent } from 'react';
import { ApiError } from '../lib/api';
import type { AssetsApi } from '../lib/assets';
import { useCan } from '../lib/can';
import type { Asset } from '../types';
import { showFlash } from './Flash';

type Props = {
    asset: Asset;
    api: Pick<AssetsApi, 'metadata' | 'move'>;
    onChange: (asset: Asset) => void;
    onBusy: (busy: boolean) => void;
};

/** Edit the shared description separately from moving the underlying file. */
export function AssetEditor({ asset, api, onChange, onBusy }: Props) {
    const can = useCan().assets;
    const [alt, setAlt] = useState(asset.alt ?? '');
    const [caption, setCaption] = useState(asset.caption ?? '');
    const [destination, setDestination] = useState(asset.path);
    const [saving, setSaving] = useState<'metadata' | 'move' | null>(null);
    const [error, setError] = useState('');
    const dirty = alt !== (asset.alt ?? '') || caption !== (asset.caption ?? '');
    const targetDir = destination.split('/').slice(0, -1).join('/');
    const crossing = targetDir !== asset.dir && !can.folders;

    if (!can.upload) {
        return (
            <dl className="mt-4 space-y-2 text-sm break-words">
                {asset.alt && <div><dt className="font-medium">Alt text</dt><dd>{asset.alt}</dd></div>}
                {asset.caption && <div><dt className="font-medium">Caption</dt><dd>{asset.caption}</dd></div>}
            </dl>
        );
    }

    async function submit(event: FormEvent, action: 'metadata' | 'move') {
        event.preventDefault();
        if (saving || (action === 'move' && (dirty || crossing || !destination || destination === asset.path))) return;
        setError('');
        setSaving(action);
        onBusy(true);
        try {
            const updated = action === 'metadata'
                ? await api.metadata(asset.path, alt, caption)
                : await api.move(asset.path, destination);
            setAlt(updated.alt ?? '');
            setCaption(updated.caption ?? '');
            onChange(updated);
            showFlash('success', action === 'metadata' ? 'Asset details saved.' : 'Moved to ' + updated.path + '.');
        } catch (reason) {
            setError(reason instanceof ApiError ? reason.message : 'Couldn’t save this change. Check your connection and try again.');
        } finally {
            setSaving(null);
            onBusy(false);
        }
    }

    return (
        <div className="mt-5 space-y-4 border-t border-line pt-4 text-sm">
            <form onSubmit={(event) => submit(event, 'metadata')} className="space-y-3">
                <div className="grid gap-3 sm:grid-cols-2">
                    <label className="block font-medium">
                        Alt text
                        <textarea className="sk-input mt-1.5 w-full font-normal" rows={2} value={alt} disabled={!!saving}
                            onChange={(event) => setAlt(event.target.value)} aria-describedby="asset-alt-hint" />
                    </label>
                    <label className="block font-medium">
                        Caption
                        <textarea className="sk-input mt-1.5 w-full font-normal" rows={2} value={caption} disabled={!!saving}
                            onChange={(event) => setCaption(event.target.value)} />
                    </label>
                </div>
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <p id="asset-alt-hint" className="max-w-md text-xs text-muted">
                        Describe the image for people who can’t see it. Leave alt text empty for decorative images.
                    </p>
                    <button type="submit" className="sk-btn sk-btn-primary" disabled={!dirty || !!saving}>
                        {saving === 'metadata' ? 'Saving…' : 'Save details'}
                    </button>
                </div>
            </form>
            {can.delete && (
                <form onSubmit={(event) => submit(event, 'move')} className="space-y-1.5 border-t border-line pt-4">
                    <label htmlFor="asset-path" className="font-medium">New path</label>
                    <div className="flex flex-wrap gap-2">
                        <input id="asset-path" className="sk-input min-w-0 flex-1 basis-52 font-mono text-sm" required
                            value={destination} onChange={(event) => setDestination(event.target.value)}
                            disabled={!!saving} aria-describedby="asset-path-hint" aria-invalid={crossing} />
                        <button type="submit" className="sk-btn sk-btn-secondary"
                            disabled={!!saving || dirty || crossing || !destination || destination === asset.path}>
                            {saving === 'move' ? 'Moving…' : 'Move file'}
                        </button>
                    </div>
                    <p id="asset-path-hint" className="text-xs text-muted">
                        {crossing ? 'Changing folders requires permission to manage asset folders.'
                            : dirty ? 'Save your details before moving this file.'
                            : 'Use a lowercase filename with the same extension. Check hard-coded links after moving.'}
                    </p>
                </form>
            )}
            {error && <p role="alert" className="text-sm text-danger">{error}</p>}
        </div>
    );
}
