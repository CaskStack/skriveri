import { VisualEditor } from './VisualEditor';
import { useLayoutEffect, useRef, useState } from 'react';
import { renderMarkdown } from '../lib/markdown';
import type { FieldProps } from './types';
import { asString, configNumber, configString } from './util';

export function MarkdownField({ field, id, value, onChange, error, describedBy }: FieldProps) {
    const [mode, setMode] = useState<'write' | 'preview'>('write');
    const [visual, setVisual] = useState(false);
    const trigger = useRef<HTMLButtonElement>(null);
    const wasOpen = useRef(false);
    useLayoutEffect(() => {
        if (wasOpen.current && !visual) trigger.current?.focus({ preventScroll: true });
        wasOpen.current = visual;
    }, [visual]);
    const text = asString(value);
    const tab = (name: 'write' | 'preview', label: string) => (
        <button
            type="button"
            role="tab"
            id={`${id}-tab-${name}`}
            aria-selected={mode === name}
            aria-controls={`${id}-panel-${name}`}
            tabIndex={mode === name ? 0 : -1}
            onClick={() => setMode(name)}
            onKeyDown={(event) => {
                if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
                    const next = mode === 'write' ? 'preview' : 'write';
                    setMode(next);
                    document.getElementById(`${id}-tab-${next}`)?.focus();
                }
            }}
            className={`rounded-md px-2.5 py-1 text-xs font-medium transition-colors ${
                mode === name ? 'bg-surface text-ink shadow-xs ring-1 ring-line' : 'text-muted hover:text-ink'
            }`}
        >
            {label}
        </button>
    );

    return (
        <div
            className={`overflow-hidden rounded-md border bg-surface shadow-xs ${
                error ? 'border-danger' : 'border-line-strong focus-within:border-accent focus-within:ring-3 focus-within:ring-accent/20'
            }`}
        >
            <div className="flex items-center justify-between border-b border-line bg-sunken px-1.5 py-1">
                <div role="tablist" aria-label={`${field.display || field.handle} editor`} className="flex gap-1">
                    {tab('write', 'Write')}
                    {tab('preview', 'Preview')}
                </div>
                {field.config.visual === true ? (
                    <button ref={trigger} aria-haspopup="dialog" type="button" className="rounded-md px-2 py-1 text-xs font-semibold text-accent hover:bg-surface"
                        onClick={() => setVisual(true)}>Visual editor</button>
                ) : <span className="pr-1.5 text-xs text-subtle">Markdown</span>}
            </div>
            {visual && <VisualEditor value={text} label={field.display || field.handle}
                limit={configNumber(field.config, 'max_length')} onApply={onChange} onClose={() => setVisual(false)} />}
            <div id={`${id}-panel-write`} role="tabpanel" aria-labelledby={`${id}-tab-write`} hidden={mode !== 'write'}>
                <textarea
                    id={id}
                    className="block min-h-48 w-full resize-y bg-transparent px-3 py-2.5 font-mono text-[0.8125rem] leading-relaxed text-ink placeholder:text-subtle focus:outline-none"
                    rows={configNumber(field.config, 'rows') ?? 12}
                    value={text}
                    onChange={(event) => onChange(event.target.value)}
                    placeholder={configString(field.config, 'placeholder')}
                    maxLength={configNumber(field.config, 'max_length')}
                    required={field.required}
                    spellCheck
                    aria-invalid={error ? true : undefined}
                    aria-describedby={describedBy}
                />
            </div>
            <div
                id={`${id}-panel-preview`}
                role="tabpanel"
                aria-labelledby={`${id}-tab-preview`}
                hidden={mode !== 'preview'}
                tabIndex={0}
                className="sk-prose min-h-48 px-4 py-3"
            >
                {text.trim() === '' ? <p className="text-subtle">Nothing to preview yet.</p> : renderMarkdown(text)}
            </div>
        </div>
    );
}
