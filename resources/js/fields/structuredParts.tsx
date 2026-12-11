import { useEffect, useId, useLayoutEffect, useRef, useState, type DragEvent, type ReactNode, type RefObject } from 'react';
import { Dialog } from '../components/Dialog';
import { Icon, type IconName } from '../components/Icon';
import type { FieldSet } from '../types';

/** An icon-only button with a name for screen readers; data-action says which one it is. */
export function IconButton({
    label,
    icon,
    onClick,
    disabled,
    action,
    danger,
    expanded,
}: {
    label: string;
    icon: IconName;
    onClick: () => void;
    disabled?: boolean;
    action: string;
    danger?: boolean;
    expanded?: boolean;
}) {
    return (
        <button
            type="button"
            title={label}
            aria-label={label}
            aria-expanded={expanded}
            data-action={action}
            disabled={disabled}
            onClick={onClick}
            className={`inline-flex size-8 items-center justify-center rounded-md text-muted transition-colors hover:bg-sunken disabled:cursor-not-allowed disabled:opacity-40 disabled:hover:bg-transparent ${
                danger ? 'hover:text-danger' : 'hover:text-ink'
            }`}
        >
            <Icon name={icon} />
        </button>
    );
}

/** The part of a card or row that is dragged to reorder it. Moving with the buttons does the same. */
export function DragGrip({ onDragStart, onDragEnd, label }: { onDragStart: (event: DragEvent<HTMLElement>) => void; onDragEnd: () => void; label: string }) {
    return (
        <span
            draggable
            onDragStart={onDragStart}
            onDragEnd={onDragEnd}
            title={`Drag to reorder ${label}`}
            aria-hidden="true"
            className="inline-flex size-8 shrink-0 cursor-grab items-center justify-center rounded-md text-subtle hover:bg-sunken hover:text-ink active:cursor-grabbing"
        >
            <Icon name="grip" className="size-5" />
        </span>
    );
}

/** A line that shows where a dragged item would land. */
export function DropMark({ edge }: { edge: 'before' | 'after' | null }) {
    if (!edge) return null;

    return <span aria-hidden="true" className={`pointer-events-none absolute inset-x-0 z-10 h-0.5 rounded-full bg-accent ${edge === 'before' ? '-top-1.5' : '-bottom-1.5'}`} />;
}

/** A quiet label for a block that is kept as it is. */
export function KeptBadge() {
    return (
        <span className="inline-flex shrink-0 items-center gap-1 rounded-full bg-sunken px-2 py-0.5 text-xs font-medium text-muted ring-1 ring-line ring-inset">
            <Icon name="lock" className="size-3" />
            Kept, not on the site
        </span>
    );
}

/** "N problems" on a card that holds errors. */
export function ErrorBadge() {
    return (
        <span className="inline-flex shrink-0 items-center gap-1 rounded-full bg-danger-soft px-2 py-0.5 text-xs font-medium text-danger">
            <Icon name="alert" className="size-3" />
            Needs attention
        </span>
    );
}

/** Asks before something that holds content is removed. */
export function ConfirmRemove({
    name,
    onConfirm,
    onCancel,
}: {
    name: string | null;
    onConfirm: () => void;
    onCancel: () => void;
}) {
    const titleId = useId();
    const descriptionId = useId();

    return (
        <Dialog open={name !== null} onClose={onCancel} labelledBy={titleId} describedBy={descriptionId}>
            <div className="p-5">
                <div className="flex items-start gap-3">
                    <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-danger-soft text-danger">
                        <Icon name="trash" />
                    </span>
                    <div>
                        <h2 id={titleId} className="text-base font-semibold">
                            Remove {name}?
                        </h2>
                        <p id={descriptionId} className="mt-1 text-sm text-muted">
                            Its content is removed from the page. Nothing is saved until you save, and leaving the page without saving undoes it.
                        </p>
                    </div>
                </div>
            </div>
            <div className="flex justify-end gap-2 rounded-b-xl border-t border-line bg-sunken px-5 py-3">
                <button type="button" className="sk-btn sk-btn-secondary" onClick={onCancel} autoFocus>
                    Cancel
                </button>
                <button type="button" className="sk-btn bg-danger text-white shadow-xs hover:opacity-90" onClick={onConfirm}>
                    Remove
                </button>
            </div>
        </Dialog>
    );
}

/** A block or row from the panel clipboard that the menu can paste. */
export type PasteOffer = {
    /** What it is, for the menu item: "Text block". */
    name: string;
    onPaste: () => void;
};

/**
 * The button that adds a block: with several kinds of block, a menu of them
 * (display name and instructions); with one, the button adds it. When the
 * clipboard holds a block the field accepts, the menu ends with Paste, so a
 * single kind of block gets a menu too.
 */
export function AddSetMenu({
    sets,
    onPick,
    disabled,
    label,
    variant = 'button',
    describedBy,
    paste,
}: {
    sets: FieldSet[];
    onPick: (set: FieldSet) => void;
    disabled?: boolean;
    /** The accessible name, which says where the block goes. */
    label: string;
    /** "between" is the small affordance between two blocks. */
    variant?: 'button' | 'between';
    describedBy?: string;
    paste?: PasteOffer | null;
}) {
    const [open, setOpen] = useState(false);
    const root = useRef<HTMLDivElement>(null);
    const trigger = useRef<HTMLButtonElement>(null);
    const menuId = useId();
    const single = sets.length === 1 && !paste;

    // Close on a click elsewhere.
    useEffect(() => {
        if (!open) return;
        const onDown = (event: PointerEvent) => {
            if (root.current && !root.current.contains(event.target as Node)) setOpen(false);
        };
        document.addEventListener('pointerdown', onDown);

        return () => document.removeEventListener('pointerdown', onDown);
    }, [open]);

    // Focus goes to the first choice when the menu opens.
    useLayoutEffect(() => {
        if (open) root.current?.querySelector<HTMLElement>('[role="menuitem"]')?.focus();
    }, [open]);

    const close = (refocus: boolean) => {
        setOpen(false);
        if (refocus) trigger.current?.focus();
    };

    const onMenuKey = (event: React.KeyboardEvent) => {
        const items = Array.from(root.current?.querySelectorAll<HTMLElement>('[role="menuitem"]') ?? []);
        const at = items.indexOf(document.activeElement as HTMLElement);
        if (event.key === 'Escape') {
            event.preventDefault();
            event.stopPropagation();
            close(true);
        } else if (event.key === 'ArrowDown') {
            event.preventDefault();
            items[(at + 1) % items.length]?.focus();
        } else if (event.key === 'ArrowUp') {
            event.preventDefault();
            items[(at - 1 + items.length) % items.length]?.focus();
        } else if (event.key === 'Home') {
            event.preventDefault();
            items[0]?.focus();
        } else if (event.key === 'End') {
            event.preventDefault();
            items[items.length - 1]?.focus();
        } else if (event.key === 'Tab') {
            setOpen(false);
        }
    };

    const between = variant === 'between';
    const buttonClass = between
        ? 'inline-flex size-6 items-center justify-center rounded-full border border-line-strong bg-surface text-muted shadow-xs transition-colors hover:border-accent hover:text-accent disabled:cursor-not-allowed disabled:opacity-40'
        : 'sk-btn sk-btn-secondary';
    const text = single ? `Add ${sets[0].display || sets[0].handle}` : 'Add block';

    return (
        <div ref={root} className={`relative ${between ? 'flex items-center justify-center' : 'inline-block'}`}>
            <button
                ref={trigger}
                type="button"
                data-add-button={between ? undefined : ''}
                className={buttonClass}
                disabled={disabled}
                aria-label={between ? label : undefined}
                title={between ? label : undefined}
                aria-haspopup={single ? undefined : 'menu'}
                aria-expanded={single ? undefined : open}
                aria-controls={single || !open ? undefined : menuId}
                aria-describedby={describedBy}
                onClick={() => (single ? onPick(sets[0]) : setOpen((o) => !o))}
            >
                <Icon name="plus" className={between ? 'size-3.5' : 'size-4'} />
                {!between && text}
            </button>
            {open && (
                <div
                    id={menuId}
                    role="menu"
                    aria-label={label}
                    onKeyDown={onMenuKey}
                    className="absolute top-full left-0 z-30 mt-1 w-72 max-w-[calc(100vw-3rem)] rounded-lg border border-line bg-surface p-1 text-left shadow-lg"
                    style={between ? { left: '50%', transform: 'translateX(-50%)' } : undefined}
                >
                    {sets.map((set) => (
                        <button
                            key={set.handle}
                            type="button"
                            role="menuitem"
                            tabIndex={-1}
                            className="block w-full rounded-md px-3 py-2 text-left hover:bg-sunken focus:bg-sunken focus:outline-none"
                            onClick={() => {
                                close(false);
                                onPick(set);
                            }}
                        >
                            <span className="block text-sm font-medium text-ink">{set.display || set.handle}</span>
                            {set.instructions && <span className="mt-0.5 block text-xs text-muted">{set.instructions}</span>}
                        </button>
                    ))}
                    {paste && (
                        <button
                            type="button"
                            role="menuitem"
                            tabIndex={-1}
                            data-action="paste"
                            aria-label={`Paste ${paste.name}`}
                            className="mt-1 flex w-full items-center gap-2 rounded-md border-t border-line px-3 py-2 text-left hover:bg-sunken focus:bg-sunken focus:outline-none"
                            onClick={() => {
                                close(false);
                                paste.onPaste();
                            }}
                        >
                            <Icon name="clipboard" className="size-4 text-muted" />
                            <span>
                                <span className="block text-sm font-medium text-ink">Paste</span>
                                <span className="mt-0.5 block text-xs text-muted">{paste.name} from the clipboard</span>
                            </span>
                        </button>
                    )}
                </div>
            )}
        </div>
    );
}

/** The width of an element, measured before it first paints and as it resizes; 0 until then. */
export function useElementWidth(ref: RefObject<HTMLElement | null>): number {
    const [width, setWidth] = useState(0);
    useLayoutEffect(() => {
        const el = ref.current;
        if (!el) return;
        setWidth(el.clientWidth);
        const observer = new ResizeObserver(() => setWidth(el.clientWidth));
        observer.observe(el);

        return () => observer.disconnect();
    }, [ref]);

    return width;
}

/** A small muted line of text under a list. */
export function Note({ id, children }: { id?: string; children: ReactNode }) {
    return (
        <p id={id} className="text-xs text-muted">
            {children}
        </p>
    );
}
