import type { FieldProps } from './types';

export function ToggleField({ id, value, onChange, error, describedBy }: FieldProps) {
    const on = value === true;

    return (
        <div className="flex items-center gap-3">
            <button
                id={id}
                type="button"
                role="switch"
                aria-checked={on}
                aria-invalid={error ? true : undefined}
                aria-describedby={describedBy}
                onClick={() => onChange(!on)}
                className={`relative inline-flex h-6 w-11 shrink-0 cursor-pointer items-center rounded-full transition-colors ${
                    on ? 'bg-accent' : 'bg-line-strong'
                }`}
            >
                <span
                    aria-hidden="true"
                    className={`inline-block size-5 rounded-full bg-white shadow-sm ring-1 ring-black/5 transition-transform ${
                        on ? 'translate-x-5.5' : 'translate-x-0.5'
                    }`}
                />
            </button>
            <span className="text-sm text-muted" aria-hidden="true">
                {on ? 'On' : 'Off'}
            </span>
        </div>
    );
}
