import { FieldError } from '../fields/FieldShell';

/**
 * The optional "What changed?" message saved with a change, which the
 * history shows next to it. Shown when the collection or global set records
 * revisions.
 */
export function ChangeMessage({ value, onChange, error }: { value: string; onChange: (value: string) => void; error?: string }) {
    return (
        <div className="sk-card p-5">
            <label htmlFor="change-message" className="mb-1.5 block text-sm font-medium text-ink">
                What changed? <span className="font-normal text-muted">(optional)</span>
            </label>
            <input
                id="change-message"
                className="sk-input"
                value={value}
                maxLength={500}
                onChange={(event) => onChange(event.target.value)}
                placeholder="Fixed the launch date"
                aria-describedby={error ? 'change-message-hint change-message-error' : 'change-message-hint'}
                aria-invalid={error ? true : undefined}
            />
            <p id="change-message-hint" className="mt-1 text-xs text-muted">
                Saved in the history with this change.
            </p>
            {error && <FieldError id="change-message-error" message={error} />}
        </div>
    );
}
