import { useEffect, useRef, useState, type RefObject } from 'react';

function hasFiles(event: DragEvent): boolean {
    return Array.from(event.dataTransfer?.types ?? []).includes('Files');
}

/**
 * Accepts files dropped on target (the whole window when target is null)
 * and reports whether files are being dragged over it, for an overlay.
 */
export function useFileDrop(target: RefObject<HTMLElement | null> | null, onDrop: (files: File[]) => void, enabled = true): boolean {
    const [over, setOver] = useState(false);
    const drop = useRef(onDrop);
    drop.current = onDrop;

    useEffect(() => {
        const element: HTMLElement | Window | null = target ? target.current : window;
        if (!element || !enabled) {
            setOver(false);

            return;
        }
        let depth = 0;
        const enter = (event: Event) => {
            const e = event as DragEvent;
            if (!hasFiles(e)) return;
            e.preventDefault();
            depth++;
            setOver(true);
        };
        const overHandler = (event: Event) => {
            const e = event as DragEvent;
            if (!hasFiles(e)) return;
            e.preventDefault();
            if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy';
        };
        const leave = (event: Event) => {
            if (!hasFiles(event as DragEvent)) return;
            depth = Math.max(0, depth - 1);
            if (depth === 0) setOver(false);
        };
        const dropHandler = (event: Event) => {
            const e = event as DragEvent;
            if (!hasFiles(e)) return;
            e.preventDefault();
            e.stopPropagation();
            depth = 0;
            setOver(false);
            const files = Array.from(e.dataTransfer?.files ?? []);
            if (files.length > 0) drop.current(files);
        };
        element.addEventListener('dragenter', enter);
        element.addEventListener('dragover', overHandler);
        element.addEventListener('dragleave', leave);
        element.addEventListener('drop', dropHandler);

        return () => {
            element.removeEventListener('dragenter', enter);
            element.removeEventListener('dragover', overHandler);
            element.removeEventListener('dragleave', leave);
            element.removeEventListener('drop', dropHandler);
        };
    }, [target, enabled]);

    return over;
}
