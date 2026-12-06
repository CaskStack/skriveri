import { useEffect, useRef } from 'react';
import { Icon } from '../components/Icon';
import type { FieldProps } from './types';
import { asStrings } from './util';

// Asset paths as a list of inputs until there is an asset browser.
export function AssetsField({ field, id, value, onChange, error, describedBy }: FieldProps) {
    const paths = Array.isArray(value) ? value.map((v) => (typeof v === 'string' ? v : '')) : asStrings(value);
    const list = useRef<HTMLUListElement>(null);
    const label = field.display || field.handle;

    const focusNew = useRef(false);

    // Focus the new input once it has rendered.
    useEffect(() => {
        if (focusNew.current) {
            focusNew.current = false;
            const inputs = list.current?.querySelectorAll('input');
            inputs?.[inputs.length - 1]?.focus();
        }
    }, [paths.length]);

    const add = () => {
        focusNew.current = true;
        onChange([...paths, '']);
    };

    return (
        <div className="space-y-2" aria-describedby={describedBy}>
            {paths.length > 0 && (
                <ul ref={list} className="space-y-2">
                    {paths.map((path, i) => (
                        <li key={i} className="flex items-center gap-1.5">
                            <input
                                id={i === 0 ? id : undefined}
                                type="text"
                                className="sk-input font-mono text-[0.8125rem]"
                                value={path}
                                placeholder="images/photo.jpg"
                                aria-label={`${label} path ${i + 1}`}
                                aria-invalid={error ? true : undefined}
                                onChange={(event) => onChange(paths.map((p, j) => (j === i ? event.target.value : p)))}
                            />
                            <button
                                type="button"
                                className="sk-btn sk-btn-ghost shrink-0 p-2"
                                aria-label={`Remove ${label} path ${i + 1}`}
                                onClick={() => onChange(paths.filter((_, j) => j !== i))}
                            >
                                <Icon name="trash" />
                            </button>
                        </li>
                    ))}
                </ul>
            )}
            <button type="button" className="sk-btn sk-btn-secondary" onClick={add} id={paths.length === 0 ? id : undefined}>
                <Icon name="plus" />
                Add path
            </button>
        </div>
    );
}
