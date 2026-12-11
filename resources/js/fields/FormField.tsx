import { usePage } from '@inertiajs/react';
import { formUrls } from '../lib/forms';
import type { SharedProps } from '../types';
import type { FieldProps } from './types';
import { asString } from './util';

/**
 * A form field: a select of the forms the user may view, titled with the
 * handle beside it. The value is the form's handle; empty shows no form.
 * The page sends the choices (options.forms), so the field asks for
 * nothing. A form that is gone, or that the user may not view, stays in the
 * list as the stored handle, so saving never drops it silently. When the
 * user may configure the chosen form, a link opens its builder in a new
 * tab, so changes to this page aren't lost.
 */
export function FormField({ field, id, definitionPath, value, onChange, formOptions, error, describedBy }: FieldProps) {
    const base = usePage<SharedProps>().props.skriveri.path;
    const options = formOptions?.[definitionPath];
    const choices = options?.choices ?? [];
    const current = asString(value);
    // A field in a grid or a set has no single selection: its rows may hold
    // different forms, so the options describe each one by handle.
    const selected = (options?.known ? options.known[current] : options?.selected) ?? null;
    const listed = choices.some((c) => c.handle === current);
    const notice =
        current === ''
            ? null
            : selected?.access === 'missing'
              ? `The form “${current}” no longer exists, so the page shows no form. Choose another form, or create it again.`
              : selected?.access === 'forbidden'
                ? `You don’t have permission to see the form “${current}”. It stays as it is unless you choose another.`
                : null;
    const noticeId = `${id}-notice`;
    const describedIds = [describedBy, notice ? noticeId : ''].filter(Boolean).join(' ') || undefined;
    const buildUrl = selected?.access === 'ok' && selected.configure && selected.handle === current ? formUrls(base, current).build : null;

    return (
        <div className="space-y-2">
            <div className="relative">
                <select
                    id={id}
                    className="sk-input appearance-none pr-9"
                    value={current}
                    onChange={(event) => onChange(event.target.value)}
                    required={field.required}
                    aria-invalid={error || notice ? true : undefined}
                    aria-describedby={describedIds}
                >
                    <option value="">{field.required ? 'Choose a form…' : 'No form'}</option>
                    {!listed && current !== '' && (
                        <option value={current}>
                            {current} {selected?.access === 'missing' ? '(missing)' : '(not available to you)'}
                        </option>
                    )}
                    {choices.map((choice) => (
                        <option key={choice.handle} value={choice.handle}>
                            {choice.title} ({choice.handle})
                        </option>
                    ))}
                </select>
                <svg aria-hidden="true" viewBox="0 0 24 24" className="pointer-events-none absolute top-1/2 right-3 size-4 -translate-y-1/2 text-subtle" fill="none" stroke="currentColor" strokeWidth={1.75}>
                    <path d="m6 9 6 6 6-6" strokeLinecap="round" strokeLinejoin="round" />
                </svg>
            </div>
            {choices.length === 0 && current === '' && <p className="text-xs text-subtle">There are no forms you can choose yet.</p>}
            {notice && (
                <p id={noticeId} className="text-xs text-muted">
                    {notice}
                </p>
            )}
            {buildUrl && (
                <p className="text-xs">
                    <a href={buildUrl} target="_blank" rel="noopener" className="text-accent underline underline-offset-2 hover:no-underline">
                        Edit this form’s fields<span className="sr-only"> (opens in a new tab)</span>
                    </a>
                </p>
            )}
        </div>
    );
}
