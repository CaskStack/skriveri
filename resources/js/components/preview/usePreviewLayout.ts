import { useCallback, useRef, useState, useSyncExternalStore } from 'react';
import { clampSplit, loadRemembered, saveRemembered, type PreviewWidth, type Remembered } from './remembered';

/** Where the page splits: from this width the preview sits beside the form, below it covers the page. */
const wideQuery = '(min-width: 1280px)';

function subscribe(onChange: () => void) {
    if (typeof window.matchMedia !== 'function') return () => {};
    const list = window.matchMedia(wideQuery);
    list.addEventListener('change', onChange);

    return () => list.removeEventListener('change', onChange);
}

const isWide = () => typeof window.matchMedia === 'function' && window.matchMedia(wideQuery).matches;

/**
 * Whether the preview is open, how wide, and where the divider is, with the
 * choices kept in the browser. On a narrow screen an open preview covers the
 * page; "back" uncovers the form without ending the preview.
 */
export function usePreviewLayout(available: boolean) {
    const wide = useSyncExternalStore(subscribe, isWide, () => false);
    const remembered = useRef<Remembered | null>(null);
    if (remembered.current === null) remembered.current = loadRemembered();
    const [state, setState] = useState(() => ({ ...remembered.current! }));
    // A remembered open preview opens again only where it fits beside the form.
    const [openRequested, setOpenRequested] = useState(() => state.open && isWide());
    const [covered, setCovered] = useState(true);

    const remember = useCallback((patch: Partial<Remembered>) => {
        remembered.current = { ...remembered.current!, ...patch };
        saveRemembered(remembered.current);
        setState({ ...remembered.current });
    }, []);

    const open = available && openRequested;
    const visible = open && (wide || covered);

    return {
        open,
        /** Whether the pane can be seen: on a narrow screen it may be open and uncovered. */
        visible,
        wide,
        covered,
        width: state.width,
        split: state.split,
        /** The Preview button: shows the preview, or closes it when it shows. */
        toggle: () => {
            if (visible) {
                setOpenRequested(false);
                remember({ open: false });
            } else {
                setOpenRequested(true);
                setCovered(true);
                remember({ open: true });
            }
        },
        close: () => {
            setOpenRequested(false);
            remember({ open: false });
        },
        /** Narrow screens: show the form again, keeping the preview. */
        back: () => setCovered(false),
        setWidth: (width: PreviewWidth) => remember({ width }),
        setSplit: (split: number) => remember({ split: clampSplit(split) }),
    };
}
