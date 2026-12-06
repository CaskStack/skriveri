import { Icon } from '../components/Icon';
import type { Field } from '../types';

/** Shown for a field whose type nothing has registered. */
export function UnsupportedField({ field, value }: { field: Field; value: unknown }) {
    return (
        <div className="flex items-start gap-2.5 rounded-md border border-dashed border-line-strong bg-sunken px-3 py-2.5 text-sm text-muted">
            <Icon name="alert" className="mt-0.5 text-warning" />
            <div className="min-w-0">
                <p>
                    Unsupported field type <code className="font-mono text-xs text-ink">{field.type}</code>. Its value is kept as it is when you save.
                </p>
                {value !== undefined && value !== null && value !== '' && (
                    <pre className="mt-1.5 overflow-x-auto font-mono text-xs text-subtle">{JSON.stringify(value)}</pre>
                )}
            </div>
        </div>
    );
}
