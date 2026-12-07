import { useEffect, useRef, type ReactNode } from 'react';

type DialogProps = {
    open: boolean;
    onClose: () => void;
    /** The id of the dialog's heading. */
    labelledBy: string;
    describedBy?: string;
    /** Width classes; a confirm dialog by default. */
    size?: 'sm' | 'lg';
    className?: string;
    children: ReactNode;
};

/**
 * A modal on the native <dialog> element, like the entry page's delete
 * dialog: the browser keeps focus inside it and closes it on Escape. Focus
 * returns to whatever had it when the dialog opened.
 */
export function Dialog({ open, onClose, labelledBy, describedBy, size = 'sm', className = '', children }: DialogProps) {
    const ref = useRef<HTMLDialogElement>(null);
    const returnTo = useRef<HTMLElement | null>(null);
    const close = useRef(onClose);
    close.current = onClose;

    useEffect(() => {
        const dialog = ref.current;
        if (!dialog) {
            return;
        }
        if (open && !dialog.open) {
            returnTo.current = document.activeElement as HTMLElement | null;
            dialog.showModal();
        } else if (!open && dialog.open) {
            dialog.close();
        }
    }, [open]);

    // Escape (the cancel event) and form method="dialog" close the element
    // themselves; tell the owner so its state follows, and put focus back.
    useEffect(() => {
        const dialog = ref.current;
        if (!dialog) {
            return;
        }
        const onCloseEvent = () => {
            const target = returnTo.current;
            returnTo.current = null;
            if (target && target.isConnected) {
                target.focus({ preventScroll: true });
            }
            close.current();
        };
        dialog.addEventListener('close', onCloseEvent);

        return () => dialog.removeEventListener('close', onCloseEvent);
    }, []);

    const width = size === 'lg' ? 'max-w-4xl' : 'max-w-md';

    return (
        <dialog
            ref={ref}
            aria-labelledby={labelledBy}
            aria-describedby={describedBy}
            // Close on a click on the backdrop, outside the dialog's box.
            onClick={(event) => {
                if (event.target === ref.current) {
                    const box = ref.current.getBoundingClientRect();
                    const { clientX: x, clientY: y } = event;
                    if (x < box.left || x > box.right || y < box.top || y > box.bottom) {
                        ref.current.close();
                    }
                }
            }}
            className={`m-auto w-[calc(100%-2rem)] ${width} rounded-xl border border-line bg-surface p-0 text-ink shadow-2xl backdrop:bg-black/40 backdrop:backdrop-blur-[1px] ${className}`}
        >
            {open && children}
        </dialog>
    );
}
