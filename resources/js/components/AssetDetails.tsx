import { useState, type ReactNode } from 'react';
import { absoluteUrl, copyText, formatBytes, kindLabel } from '../lib/assets';
import { formatDateTime } from '../lib/dates';
import type { Asset } from '../types';
import { AssetThumb } from './AssetThumb';
import { showFlash } from './Flash';
import { Icon } from './Icon';

/** Copies the asset's URL or path, and says so. */
export function CopyButton({ text, what, className = 'sk-btn sk-btn-secondary', children }: { text: string; what: string; className?: string; children?: ReactNode }) {
    const [copied, setCopied] = useState(false);

    return (
        <button
            type="button"
            className={className}
            onClick={async () => {
                if (await copyText(text)) {
                    setCopied(true);
                    window.setTimeout(() => setCopied(false), 1500);
                    showFlash('success', `Copied the ${what}.`);
                } else {
                    showFlash('error', `The ${what} couldn’t be copied. Select it and copy it by hand.`);
                }
            }}
        >
            <Icon name={copied ? 'check' : 'copy'} />
            {children ?? `Copy ${what}`}
        </button>
    );
}

/** One asset: a large preview and its details. */
export function AssetDetails({ asset }: { asset: Asset }) {
    const url = absoluteUrl(asset.url);
    const rows: [string, ReactNode][] = [
        ['Path', <span className="font-mono text-xs break-all">{asset.path}</span>],
        ['Type', `${kindLabel(asset)}${asset.mime ? ` · ${asset.mime}` : ''}`],
        ['Size', `${formatBytes(asset.size)}`],
    ];
    if (asset.width && asset.height) {
        rows.push(['Dimensions', `${asset.width} × ${asset.height} pixels`]);
    }
    rows.push(['Modified', <time dateTime={asset.modified_at}>{formatDateTime(asset.modified_at)}</time>]);
    rows.push([
        'URL',
        <a href={asset.url} target="_blank" rel="noopener noreferrer" className="font-mono text-xs break-all text-accent hover:text-accent-hover">
            {url}
        </a>,
    ]);

    return (
        <div className="grid gap-5 md:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
            <div className="overflow-hidden rounded-lg ring-1 ring-line">
                {asset.kind === 'video' ? (
                    <video src={asset.url} controls preload="metadata" className="aspect-video w-full bg-black" />
                ) : asset.kind === 'audio' ? (
                    <div className="flex aspect-video flex-col items-center justify-center gap-4 bg-sunken p-4">
                        <Icon name="music" className="size-10 text-subtle" />
                        <audio src={asset.url} controls preload="none" className="w-full max-w-sm" />
                    </div>
                ) : (
                    <AssetThumb asset={asset} fit="contain" className="aspect-[4/3] max-h-[50dvh] w-full" iconClass="size-12" />
                )}
            </div>
            <dl className="min-w-0 space-y-3 text-sm">
                {rows.map(([label, value]) => (
                    <div key={label}>
                        <dt className="text-xs font-medium text-muted">{label}</dt>
                        <dd className="mt-0.5 text-ink">{value}</dd>
                    </div>
                ))}
            </dl>
        </div>
    );
}
