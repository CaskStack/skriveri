import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { PreviewWidth } from './remembered';

/** The widths of the devices the toolbar offers; `full` is the pane's own. */
export const deviceWidths: Record<Exclude<PreviewWidth, 'full'>, number> = { phone: 390, tablet: 768 };

/** How long a new page may take to load before it is shown anyway. */
const loadTimeoutMs = 10000;

/** How long a page may go without its `load` event before the pane hints that the site may forbid framing. */
export const slowLoadMs = 5000;

type Scroll = { x: number; y: number };

/** Where the frame's page is scrolled; zero for a page this one may not read (another origin). */
function readScroll(frame: HTMLIFrameElement | null): Scroll {
    try {
        const w = frame?.contentWindow;

        return w ? { x: w.scrollX, y: w.scrollY } : { x: 0, y: 0 };
    } catch {
        return { x: 0, y: 0 };
    }
}

function writeScroll(frame: HTMLIFrameElement, scroll: Scroll) {
    try {
        frame.contentWindow?.scrollTo(scroll.x, scroll.y);
    } catch {
        // Another origin: the page keeps its own position.
    }
}

/**
 * The preview's page. Two frames take turns: a new page loads in the hidden
 * one, and when it has loaded (and been scrolled to where the old page was)
 * it is shown and the old one hidden, so the page never blanks between
 * updates. `version` changes whenever the page should load again, with the
 * same address or another.
 */
export function PreviewFrames({
    url,
    version,
    title,
    width,
    onBusy,
    onSlow,
    inert = false,
}: {
    url: string | null;
    version: number;
    title: string;
    width: PreviewWidth;
    /** Whether a page is loading in the background. */
    onBusy?: (busy: boolean) => void;
    /** Whether the page's `load` has been missing for a while (a blocked frame may never fire it). */
    onSlow?: (slow: boolean) => void;
    /** Frames ignore the pointer, such as while the divider is dragged over them. */
    inert?: boolean;
}) {
    const frames = [useRef<HTMLIFrameElement>(null), useRef<HTMLIFrameElement>(null)];
    const [front, setFront] = useState<0 | 1 | null>(null);
    const frontRef = useRef<0 | 1 | null>(null);
    const slowTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
    const loading = useRef<{ index: 0 | 1; scroll: Scroll; timer: ReturnType<typeof setTimeout> } | null>(null);

    const show = useCallback(
        (index: 0 | 1, loaded = false) => {
            const pending = loading.current;
            if (!pending || pending.index !== index) return;
            clearTimeout(pending.timer);
            loading.current = null;
            if (loaded) {
                if (slowTimer.current) clearTimeout(slowTimer.current);
                slowTimer.current = null;
                onSlow?.(false);
            }
            const frame = frames[index].current;
            if (frame) {
                // The page's height may still change as images arrive: place it now and once more after layout.
                writeScroll(frame, pending.scroll);
                window.requestAnimationFrame(() => writeScroll(frame, pending.scroll));
            }
            frontRef.current = index;
            setFront(index);
            onBusy?.(false);
        },
        // eslint-disable-next-line react-hooks/exhaustive-deps
        [onBusy, onSlow],
    );

    useEffect(() => {
        if (!url) return;
        const current = frontRef.current;
        const back: 0 | 1 = current === null ? 0 : current === 0 ? 1 : 0;
        const frame = frames[back].current;
        if (!frame) return;
        if (loading.current) clearTimeout(loading.current.timer);
        loading.current = {
            index: back,
            scroll: current === null ? { x: 0, y: 0 } : readScroll(frames[current].current),
            timer: setTimeout(() => show(back), loadTimeoutMs),
        };
        onBusy?.(true);
        if (slowTimer.current) clearTimeout(slowTimer.current);
        slowTimer.current = setTimeout(() => onSlow?.(true), slowLoadMs);
        // Assigning the same address again loads it again.
        frame.src = url;
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [url, version]);

    useEffect(
        () => () => {
            if (loading.current) clearTimeout(loading.current.timer);
            if (slowTimer.current) clearTimeout(slowTimer.current);
        },
        [],
    );

    // Size: a device is drawn at its own width and scaled down when the pane is narrower.
    const stage = useRef<HTMLDivElement>(null);
    const [size, setSize] = useState({ w: 0, h: 0 });
    useLayoutEffect(() => {
        const el = stage.current;
        if (!el) return;
        const measure = () => setSize({ w: el.clientWidth, h: el.clientHeight });
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(el);

        return () => observer.disconnect();
    }, []);

    const device = width === 'full' ? null : deviceWidths[width];
    const available = Math.max(0, size.w - 32);
    const scale = device && available > 0 ? Math.min(1, available / device) : 1;
    const frameStyle =
        device === null
            ? { width: '100%', height: '100%' }
            : {
                  width: device,
                  height: size.h > 0 ? (size.h - 32) / scale : '100%',
                  transform: `scale(${scale})`,
                  transformOrigin: 'top left',
                  marginLeft: Math.max(16, (size.w - device * scale) / 2),
                  marginTop: 16,
              };

    return (
        <div ref={stage} className="absolute inset-0 overflow-hidden">
            <div
                data-testid="preview-frame"
                data-width={width}
                style={frameStyle}
                className={`relative bg-white ${device === null ? '' : 'rounded-md shadow-md ring-1 ring-line-strong'} ${inert ? 'pointer-events-none' : ''}`}
            >
                {([0, 1] as const).map((index) => (
                    <iframe
                        key={index}
                        ref={frames[index]}
                        title={`${title}${front === index ? '' : ' (loading)'}`}
                        loading="eager"
                        // No sandbox: the page is the site's own, on the panel's origin, and its scripts and forms must work as they do for visitors.
                        onLoad={(event) => {
                            // A frame without an address has only its blank page.
                            if (event.currentTarget.getAttribute('src')) show(index, true);
                        }}
                        aria-hidden={front === index ? undefined : true}
                        className={`absolute inset-0 size-full border-0 bg-white ${front === index ? 'z-10' : 'invisible z-0'}`}
                    />
                ))}
            </div>
        </div>
    );
}
