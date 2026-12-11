import { useRef, useState, type KeyboardEvent, type PointerEvent } from 'react';
import { Icon, type IconName } from '../Icon';
import { Spinner } from '../Spinner';
import { useFramingBlocked } from './framing';
import { PreviewFrames, deviceWidths } from './PreviewFrames';
import { clampSplit, maxSplit, minSplit, type PreviewWidth } from './remembered';
import type { PreviewState } from './usePreview';

/** A value the preview left out, worded for the note. */
export type PreviewProblem = { key: string; label: string; message: string };

const widths: { value: PreviewWidth; label: string; icon: IconName }[] = [
    { value: 'phone', label: `Phone (${deviceWidths.phone} px wide)`, icon: 'phone' },
    { value: 'tablet', label: `Tablet (${deviceWidths.tablet} px wide)`, icon: 'tablet' },
    { value: 'full', label: 'Full width', icon: 'desktop' },
];

/** The sidebar's width, which the preview's share is measured from (see Layout). */
const sidebarPx = 256;

/**
 * The live preview beside the form (wide screens) or over the page (narrow
 * ones): a toolbar, a note on values left out, and the page itself.
 */
export function PreviewPane({
    state,
    title,
    width,
    onWidth,
    split,
    onSplit,
    covered,
    onBack,
    onClose,
    problems,
    onProblem,
}: {
    state: PreviewState;
    /** The iframe's title: names the entry. */
    title: string;
    width: PreviewWidth;
    onWidth: (width: PreviewWidth) => void;
    /** The share of the space beside the sidebar. */
    split: number;
    onSplit: (split: number) => void;
    /** On narrow screens, whether the pane covers the form. */
    covered: boolean;
    onBack: () => void;
    onClose: () => void;
    problems: PreviewProblem[];
    /** A listed value was chosen: move to its field. */
    onProblem: (key: string) => void;
}) {
    const [frameBusy, setFrameBusy] = useState(false);
    const [dragging, setDragging] = useState(false);
    const [listed, setListed] = useState(false);
    const [slow, setSlow] = useState(false);
    const busy = state.updating || frameBusy;
    const { url, error } = state;
    const blocked = useFramingBlocked(url, state.token);
    const tooLarge = error?.code === 'preview_too_large';

    return (
        <section
            aria-label="Live preview"
            className={`fixed inset-0 z-40 flex flex-col bg-canvas xl:inset-auto xl:top-14 xl:right-0 xl:bottom-0 xl:z-10 xl:w-[var(--sk-split-w)] xl:border-l xl:border-line ${covered ? '' : 'max-xl:hidden'}`}
        >
            <Divider split={split} onSplit={onSplit} onDragging={setDragging} />

            <div className="flex h-12 shrink-0 items-center gap-1 border-b border-line bg-surface px-2 sm:px-3">
                <button type="button" className="sk-btn sk-btn-ghost px-2 py-1.5 xl:hidden" onClick={onBack}>
                    <Icon name="arrowLeft" />
                    Back to form
                </button>
                <h2 className="ml-1 flex min-w-0 items-center gap-2 text-sm font-semibold text-ink max-xl:hidden">
                    Preview
                </h2>
                <span role="status" aria-live="polite" className="flex min-w-0 items-center gap-1.5 text-xs text-muted">
                    {busy && (
                        <>
                            <Spinner className="size-3" />
                            <span className="max-sm:sr-only">Updating…</span>
                        </>
                    )}
                </span>
                <span className="flex-1" />
                <div role="group" aria-label="Preview width" className="flex items-center rounded-md border border-line-strong bg-canvas p-0.5">
                    {widths.map((w) => (
                        <button
                            key={w.value}
                            type="button"
                            aria-label={w.label}
                            title={w.label}
                            aria-pressed={width === w.value}
                            onClick={() => onWidth(w.value)}
                            className={`rounded p-1.5 transition-colors ${width === w.value ? 'bg-surface text-ink shadow-xs ring-1 ring-line' : 'text-muted hover:text-ink'}`}
                        >
                            <Icon name={w.icon} />
                        </button>
                    ))}
                </div>
                <button type="button" className="sk-btn sk-btn-ghost p-1.5" aria-label="Reload preview" title="Reload preview" onClick={state.reload} disabled={!url}>
                    <Icon name="refresh" />
                </button>
                {url ? (
                    <a className="sk-btn sk-btn-ghost p-1.5" href={url} target="_blank" rel="noopener noreferrer" aria-label="Open preview in a new tab" title="Open preview in a new tab">
                        <Icon name="arrowUpRight" />
                    </a>
                ) : (
                    <button type="button" className="sk-btn sk-btn-ghost p-1.5" aria-label="Open preview in a new tab" disabled>
                        <Icon name="arrowUpRight" />
                    </button>
                )}
                <button type="button" className="sk-btn sk-btn-ghost p-1.5" aria-label="Close preview" title="Close preview" onClick={onClose}>
                    <Icon name="close" />
                </button>
            </div>

            {url && !error && state.held && (
                <div role="status" className="flex shrink-0 items-start gap-2 border-b border-line bg-sunken px-3 py-2 text-xs text-muted">
                    <Icon name="alert" className="mt-0.5 size-3.5" />
                    <p className="min-w-0 flex-1">{state.held} The page shows the last values that could be previewed.</p>
                </div>
            )}

            {error && url && tooLarge && (
                <div role="status" className="flex shrink-0 items-start gap-2 border-b border-line bg-sunken px-3 py-2 text-xs text-muted">
                    <Icon name="alert" className="mt-0.5 size-3.5" />
                    <p className="min-w-0 flex-1">{error.message} The page shows the last values that could be previewed.</p>
                </div>
            )}

            {error && url && !tooLarge && (
                <div role="status" className="flex shrink-0 items-start gap-2 border-b border-line bg-warning-soft px-3 py-2 text-xs text-warning">
                    <Icon name="alert" className="mt-0.5 size-3.5" />
                    <p className="min-w-0 flex-1">{error.message}</p>
                    <button type="button" className="font-medium underline underline-offset-2" onClick={state.retry}>
                        Try again
                    </button>
                </div>
            )}

            {problems.length > 0 && (
                <div className="shrink-0 border-b border-line bg-sunken px-3 py-1.5 text-xs text-muted">
                    <button
                        type="button"
                        className="inline-flex items-center gap-1 rounded hover:text-ink"
                        aria-expanded={listed}
                        aria-controls="preview-problems"
                        onClick={() => setListed((v) => !v)}
                    >
                        <Icon name="chevronDown" className={`size-3 transition-transform ${listed ? '' : '-rotate-90'}`} />
                        {problems.length === 1 ? '1 value isn’t shown' : `${problems.length} values aren’t shown`}
                    </button>
                    {listed && (
                        <div id="preview-problems" className="mt-1.5 pb-1">
                            <p>Left out of the preview, because the field doesn’t accept them yet:</p>
                            <ul className="mt-1 space-y-0.5">
                                {problems.map((p) => (
                                    <li key={p.key}>
                                        <button type="button" className="text-left text-ink underline decoration-line-strong underline-offset-2 hover:decoration-ink" onClick={() => onProblem(p.key)}>
                                            {p.label}
                                        </button>
                                        {p.message && <span className="text-subtle"> · {p.message}</span>}
                                    </li>
                                ))}
                            </ul>
                        </div>
                    )}
                </div>
            )}

            {url && slow && !blocked && (
                <div role="status" className="flex shrink-0 items-start gap-2 border-b border-line bg-sunken px-3 py-2 text-xs text-muted">
                    <Icon name="alert" className="mt-0.5 size-3.5" />
                    <p className="min-w-0 flex-1">
                        The preview didn’t load. If your site forbids framing,{' '}
                        <a className="font-medium text-ink underline underline-offset-2" href={url} target="_blank" rel="noopener">
                            open it in a new tab
                        </a>
                        .
                    </p>
                </div>
            )}

            <div className="relative min-h-0 flex-1 bg-sunken" aria-busy={busy}>
                {busy && url && <div aria-hidden="true" className="absolute inset-x-0 top-0 z-20 h-0.5 animate-pulse bg-accent" />}
                <PreviewFrames url={url} version={state.version} title={title} width={width} onBusy={setFrameBusy} onSlow={setSlow} inert={dragging} />
                {url && blocked && (
                    <div data-testid="preview-blocked" className="absolute inset-0 z-20 flex items-center justify-center bg-sunken p-6 text-center">
                        <div className="sk-card max-w-sm space-y-3 p-5 text-sm">
                            <p className="text-ink">Your site doesn’t allow its pages to be shown inside another page, so the preview can’t appear beside the form. Open the preview in a new tab instead.</p>
                            <a className="sk-btn sk-btn-secondary" href={url} target="_blank" rel="noopener">
                                Open in a new tab
                            </a>
                        </div>
                    </div>
                )}
                {!url && (
                    <div className="absolute inset-0 z-20 flex items-center justify-center p-6 text-center">
                        {error ? (
                            <div className="sk-card max-w-sm space-y-3 p-5 text-sm">
                                <p className="text-ink">{error.message}</p>
                                <button type="button" className="sk-btn sk-btn-secondary" onClick={state.retry}>
                                    Try again
                                </button>
                            </div>
                        ) : state.held ? (
                            <p className="max-w-xs text-sm text-muted">{state.held}</p>
                        ) : (
                            <p className="flex items-center gap-2 text-sm text-muted">
                                <Spinner />
                                Starting the preview…
                            </p>
                        )}
                    </div>
                )}
            </div>
        </section>
    );
}

/**
 * The bar between the form and the preview (wide screens only). Drag it,
 * or focus it and use the arrow keys: Left makes the preview wider, Right
 * narrower, Home and End go to the extremes.
 */
function Divider({ split, onSplit, onDragging }: { split: number; onSplit: (split: number) => void; onDragging: (dragging: boolean) => void }) {
    const drag = useRef(false);
    const percent = Math.round(split * 100);

    const move = (event: PointerEvent<HTMLDivElement>) => {
        if (!drag.current) return;
        const share = (window.innerWidth - event.clientX) / Math.max(1, window.innerWidth - sidebarPx);
        onSplit(clampSplit(share));
    };
    const key = (event: KeyboardEvent<HTMLDivElement>) => {
        const step = event.shiftKey ? 0.1 : 0.02;
        const next =
            event.key === 'ArrowLeft' || event.key === 'ArrowUp'
                ? split + step
                : event.key === 'ArrowRight' || event.key === 'ArrowDown'
                  ? split - step
                  : event.key === 'Home'
                    ? maxSplit
                    : event.key === 'End'
                      ? minSplit
                      : null;
        if (next === null) return;
        event.preventDefault();
        // Rounded to a whole percent, so repeated steps don't drift.
        onSplit(clampSplit(Math.round(next * 100) / 100));
    };

    return (
        <div
            role="separator"
            aria-orientation="vertical"
            aria-label="Resize preview"
            aria-valuemin={Math.round(minSplit * 100)}
            aria-valuemax={Math.round(maxSplit * 100)}
            aria-valuenow={percent}
            aria-valuetext={`Preview takes ${percent}% of the width`}
            tabIndex={0}
            onKeyDown={key}
            onPointerDown={(event) => {
                drag.current = true;
                onDragging(true);
                event.currentTarget.setPointerCapture?.(event.pointerId);
                event.preventDefault();
            }}
            onPointerMove={move}
            onPointerUp={(event) => {
                drag.current = false;
                onDragging(false);
                event.currentTarget.releasePointerCapture?.(event.pointerId);
            }}
            onPointerCancel={() => {
                drag.current = false;
                onDragging(false);
            }}
            className="group absolute inset-y-0 -left-1.5 z-30 hidden w-3 cursor-col-resize touch-none items-stretch justify-center focus:outline-none xl:flex"
        >
            <span className="w-px bg-transparent transition-colors group-hover:w-0.5 group-hover:bg-accent group-focus-visible:w-0.5 group-focus-visible:bg-accent group-active:w-0.5 group-active:bg-accent" />
        </div>
    );
}
