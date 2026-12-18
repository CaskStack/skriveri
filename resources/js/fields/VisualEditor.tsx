import { useEffect, useLayoutEffect, useId, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { baseKeymap, chainCommands, setBlockType, toggleMark } from 'prosemirror-commands';
import { history, redo, undo } from 'prosemirror-history';
import { keymap } from 'prosemirror-keymap';
import { liftListItem, splitListItem, wrapInList } from 'prosemirror-schema-list';
import { EditorState, type Command } from 'prosemirror-state';
import { EditorView } from 'prosemirror-view';
import 'prosemirror-view/style/prosemirror.css';
import { parseVisual, safeLink, schema, serialize } from '../lib/visualMarkdown';

const { nodes, marks } = schema;
const bold = toggleMark(marks.strong);
const italic = toggleMark(marks.em);
const liftItem = liftListItem(nodes.item);
const toParagraph = setBlockType(nodes.paragraph);
// Enter on an empty heading or quote leaves it; elsewhere it splits the block.
export const exitEmptyBlock: Command = (state, dispatch, view) =>
    state.selection.empty && state.selection.$from.parent.content.size === 0 && toParagraph(state, dispatch, view);
export const enter = chainCommands(splitListItem(nodes.item), liftItem, exitEmptyBlock);
const tools: [string, Command][] = [
    ['Bold', bold], ['Italic', italic],
    ['Paragraph', chainCommands(liftItem, setBlockType(nodes.paragraph))],
    ['Heading 2', setBlockType(nodes.heading, { level: 2 })],
    ['Heading 3', setBlockType(nodes.heading, { level: 3 })],
    ['Quote', setBlockType(nodes.quote)],
    ['Bullets', wrapInList(nodes.bullet)], ['Numbered list', wrapInList(nodes.ordered)],
    ['Undo', undo], ['Redo', redo],
];
const button = 'aria-pressed:bg-accent-soft aria-pressed:text-accent rounded-md px-2.5 py-1.5 text-sm font-medium hover:bg-sunken focus-visible:outline-2 focus-visible:outline-accent disabled:opacity-45';
type Props = {
    label: string;
    value: string;
    limit?: number;
    onApply: (source: string) => void;
    onClose: () => void;
};

export function VisualEditor({ label, value, limit, onApply, onClose }: Props) {
    const title = useId();
    const dialog = useRef<HTMLDialogElement>(null);
    const host = useRef<HTMLDivElement>(null);
    const editor = useRef<EditorView | null>(null);
    const [initial] = useState(value);
    const [doc] = useState(() => parseVisual(initial));
    const [draft, setDraft] = useState(initial);
    const [valid, setValid] = useState(true);
    const [destination, setDestination] = useState<string | null>(null);
    const [discard, setDiscard] = useState(false);
    const [, refresh] = useState(0);
    const dirty = draft !== initial;
    const problem = value !== initial ? 'The field changed outside this window. Copy your changes before closing.' :
        !valid ? 'This formatting cannot be saved exactly. Check for blank lines, trailing spaces or overlapping styles. Undo or simplify the affected text.' :
        limit && Array.from(draft).length > limit ? 'Shorten the Markdown to ' + limit + ' characters or fewer.' : '';

    useLayoutEffect(() => {
        const modal = dialog.current!;
        modal.showModal();
        if (doc && host.current) {
            const view: EditorView = new EditorView(host.current, {
                state: EditorState.create({ doc, plugins: [
                    history(),
                    keymap({ 'Mod-b': bold, 'Mod-i': italic, 'Mod-z': undo, 'Mod-y': redo, 'Shift-Mod-z': redo,
                        Enter: enter }),
                    keymap(baseKeymap),
                ] }),
                attributes: { role: 'textbox', 'aria-multiline': 'true', 'aria-label': label,
                    class: 'sk-prose min-h-48 p-4 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent' },
                handleDOMEvents: {
                    paste(view, event) {
                        event.preventDefault();
                        const text = event.clipboardData?.getData('text/plain');
                        if (text) view.pasteText(text.replace(/\r\n?/g, '\n').replace(/\n+$/, ''));
                        return true;
                    },
                    drop(_, event) { event.preventDefault(); return true; },
                    click(_, event) {
                        if ((event.target as Element).closest('a')) event.preventDefault();
                        return false;
                    },
                },
                dispatchTransaction(tr) {
                    const next = view.state.apply(tr);
                    view.updateState(next);
                    if (tr.docChanged) {
                        setDiscard(false);
                        const source = serialize(next.doc);
                        setDraft(source);
                        setValid(parseVisual(source)?.eq(next.doc) ?? false);
                    }
                    refresh(n => n + 1);
                },
            });
            editor.current = view;
            view.focus();
            refresh(n => n + 1);
        }
        return () => {
            editor.current?.destroy();
            editor.current = null;
            modal.close();
        };
    }, [doc, label]);

    useEffect(() => {
        if (!dirty) return;
        const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = true; };
        window.addEventListener('beforeunload', warn);
        return () => window.removeEventListener('beforeunload', warn);
    }, [dirty]);

    const view = editor.current;
    const run = (cmd: Command) => {
        if (!view) return;
        cmd(view.state, view.dispatch, view);
        view.focus();
    };
    const close = () => {
        if (destination !== null) { setDestination(null); view?.focus(); }
        else if (dirty) setDiscard(true);
        else onClose();
    };
    const link = () => {
        if (!view || !destination || !safeLink(destination)) return;
        const { from, to } = view.state.selection;
        view.dispatch(view.state.tr.addMark(from, to, marks.link.create({ href: destination })));
        setDestination(null);
        view.focus();
    };

    return createPortal(
        <dialog ref={dialog} aria-labelledby={title} onCancel={event => { event.preventDefault(); close(); }}
            onKeyDownCapture={event => {
                if (event.key === 'Escape' && !event.nativeEvent.isComposing) {
                    event.preventDefault();
                    event.stopPropagation();
                    close();
                }
            }}
            onKeyDown={event => {
                if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's') event.preventDefault();
                event.stopPropagation();
            }}
            className="m-auto max-h-[90dvh] w-[calc(100%-2rem)] max-w-3xl overflow-auto rounded-xl border border-line bg-surface p-0 text-ink shadow-2xl backdrop:bg-black/40">
            <h2 id={title} className="px-4 pt-4 text-lg font-semibold">Edit {label} visually</h2>
            {!doc ? <p className="p-4">This field uses Markdown outside the visual editor’s supported formats. Continue in Write to preserve the original source.</p> : <>
                <p className="px-4 py-2 text-sm text-muted">Select text to add a link. Pasting keeps plain text only. Apply changes before saving the entry.</p>
                <div role="group" aria-label="Formatting" className="flex flex-wrap gap-1 border-y border-line p-2">
                    {tools.map(([name, command]) => (
                        <button key={name} type="button" className={button} disabled={!view || !command(view.state)}
                            aria-pressed={view && (name === 'Bold' || name === 'Italic') ?
                                (view.state.selection.empty
                                    ? Boolean((name === 'Bold' ? marks.strong : marks.em).isInSet(view.state.storedMarks ?? view.state.selection.$from.marks()))
                                    : view.state.doc.rangeHasMark(view.state.selection.from, view.state.selection.to, name === 'Bold' ? marks.strong : marks.em))
                                : undefined}
                            onMouseDown={event => event.preventDefault()} onClick={() => run(command)}>{name}</button>
                    ))}
                    <button type="button" className={button} disabled={!view || view.state.selection.empty}
                        onClick={() => setDestination('')}>Link</button>
                    <button type="button" className={button} disabled={!view || view.state.selection.empty}
                        onClick={() => run((state, dispatch) => {
                            dispatch?.(state.tr.removeMark(state.selection.from, state.selection.to, marks.link));
                            return true;
                        })}>Unlink</button>
                </div>
                {destination !== null && <div className="flex flex-wrap items-center gap-2 bg-sunken p-3">
                    <label className="grow text-sm">Link address
                        <input autoFocus className="block w-full rounded border border-line bg-surface p-2" value={destination}
                            placeholder="/about or https://example.com" onChange={e => setDestination(e.target.value)}
                            onKeyDown={event => { if (event.key === 'Enter') { event.preventDefault(); link(); } }} />
                    </label>
                    <button type="button" className={button} disabled={!safeLink(destination)} onClick={link}>Set link</button>
                    <button type="button" className={button} onClick={close}>Cancel link</button>
                    {destination && !safeLink(destination) && <p role="alert" className="w-full text-sm text-danger">Use an HTTP or HTTPS address, /path or #section.</p>}
                </div>}
                <div ref={host} />
                <details className="border-t border-line p-3 text-sm">
                    <summary className="cursor-pointer font-medium">Review Markdown</summary>
                    <pre className="mt-2 whitespace-pre-wrap break-words">{draft}</pre>
                </details>
                {problem && <p role="status" className="px-4 pb-2 text-sm text-danger">{problem}</p>}
            </>}
            <div className="flex flex-wrap items-center justify-end gap-2 border-t border-line p-3">
                {discard && dirty ? <>
                    <span role="alert">Discard visual changes?</span>
                    <button type="button" className={button} onClick={() => { setDiscard(false); view?.focus(); }}>Keep editing</button>
                    <button type="button" className={button} onClick={onClose}>Discard changes</button>
                </> : <>
                    <button type="button" className={button} onClick={close}>{doc ? 'Cancel' : 'Back to Write'}</button>
                    {doc && <button type="button" className="sk-btn sk-btn-primary"
                        disabled={Boolean(problem) || !dirty || destination !== null}
                        onClick={() => { onApply(draft); onClose(); }}>Apply changes</button>}
                </>}
            </div>
        </dialog>, document.body,
    );
}
