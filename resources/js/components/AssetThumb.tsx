import { useState } from 'react';
import { extensionOf } from '../lib/assets';
import type { Asset, AssetKind } from '../types';
import { Icon, type IconName } from './Icon';

const kindIcons: Record<AssetKind, IconName> = {
    image: 'image',
    video: 'film',
    audio: 'music',
    document: 'file',
    other: 'file',
};

export function kindIcon(kind: AssetKind | undefined): IconName {
    return (kind && kindIcons[kind]) || 'file';
}

/**
 * An asset's preview in a box of fixed shape, so nothing moves while the
 * image loads: the original image scaled down (there are no server-side
 * thumbnails), or an icon and the file's extension.
 */
export function AssetThumb({
    asset,
    fit = 'cover',
    className = 'aspect-square',
    iconClass = 'size-7',
}: {
    asset: Pick<Asset, 'kind' | 'name' | 'url'>;
    fit?: 'cover' | 'contain';
    className?: string;
    iconClass?: string;
}) {
    const [failed, setFailed] = useState(false);
    const ext = extensionOf(asset.name).toUpperCase();
    const image = asset.kind === 'image' && !failed;

    return (
        <div className={`relative overflow-hidden bg-sunken ${className}`}>
            {image ? (
                <img
                    src={asset.url}
                    alt=""
                    loading="lazy"
                    decoding="async"
                    draggable={false}
                    onError={() => setFailed(true)}
                    className={`absolute inset-0 size-full ${fit === 'cover' ? 'object-cover' : 'object-contain'}`}
                />
            ) : (
                <div className="absolute inset-0 flex flex-col items-center justify-center gap-1.5 text-subtle">
                    <Icon name={kindIcon(asset.kind)} className={iconClass} />
                    {ext && <span className="max-w-[90%] truncate rounded bg-surface px-1.5 py-px font-mono text-[0.625rem] font-medium tracking-wide text-muted ring-1 ring-line">{ext}</span>}
                </div>
            )}
        </div>
    );
}
