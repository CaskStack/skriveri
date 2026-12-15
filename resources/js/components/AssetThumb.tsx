import { useEffect, useRef, useState } from 'react';
import { extensionOf, type AssetsApi } from '../lib/assets';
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

/** Resolve thumbnails near the viewport. Detail views use the original. */
export function AssetThumb({
    asset,
    api,
    fit = 'cover',
    className = 'aspect-square',
    iconClass = 'size-7',
}: {
    asset: Asset;
    api?: Pick<AssetsApi, 'thumbnail'>;
    fit?: 'cover' | 'contain';
    className?: string;
    iconClass?: string;
}) {
    const box = useRef<HTMLDivElement>(null);
    const [preview, setPreview] = useState<{ key: string; url: string }>();
    const ext = extensionOf(asset.name).toUpperCase();
    const key = JSON.stringify([asset.path, asset.modified_at, asset.size, asset.url]);
    const [failed, setFailed] = useState('');
    const image = asset.kind === 'image';
    const thumbnail = api && image && ['JPEG', 'JPG', 'PNG'].includes(ext) && typeof IntersectionObserver !== 'undefined';
    const src = thumbnail ? (preview?.key === key ? preview.url : '') : asset.url;

    useEffect(() => {
        if (!thumbnail || !api || !box.current) return;
        const controller = new AbortController();
        const observer = new IntersectionObserver((entries) => {
            if (!entries.some((entry) => entry.isIntersecting)) return;
            observer.disconnect();
            api.thumbnail(asset.path, controller.signal).then(
                (url) => { if (!controller.signal.aborted) setPreview({ key, url }); },
                () => { if (!controller.signal.aborted) setPreview({ key, url: asset.url }); },
            );
        }, { rootMargin: '100px' });
        observer.observe(box.current);
        return () => {
            observer.disconnect();
            controller.abort();
        };
    }, [api, asset.path, asset.url, key, thumbnail]);

    return (
        <div ref={box} className={`relative overflow-hidden bg-sunken ${className}`}>
            {image && src && failed !== key ? (
                <img
                    src={src}
                    alt=""
                    loading="lazy"
                    decoding="async"
                    draggable={false}
                    onError={() => {
                        if (src !== asset.url) setPreview({ key, url: asset.url });
                        else setFailed(key);
                    }}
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
