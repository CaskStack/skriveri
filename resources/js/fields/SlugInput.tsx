import { Icon } from '../components/Icon';
import { useAutoSlug } from './useAutoSlug';

type SlugInputProps = {
    id: string;
    value: string;
    onChange: (slug: string) => void;
    /** The text the slug is generated from. */
    source: string;
    /** The source field's label, for the regenerate button. */
    sourceLabel: string;
    /** True when the slug must not follow the source until regenerated. */
    settled?: boolean;
    required?: boolean;
    error?: string;
    describedBy?: string;
};

/** A slug input that follows its source until edited by hand. */
export function SlugInput({ id, value, onChange, source, sourceLabel, settled, required, error, describedBy }: SlugInputProps) {
    const slug = useAutoSlug(source, value, onChange, settled);

    return (
        <div className="flex items-stretch gap-1.5">
            <input
                id={id}
                type="text"
                className="sk-input font-mono text-[0.8125rem]"
                value={value}
                onChange={(event) => slug.edit(event.target.value)}
                required={required}
                spellCheck={false}
                autoCapitalize="off"
                autoComplete="off"
                aria-invalid={error ? true : undefined}
                aria-describedby={describedBy}
            />
            <button
                type="button"
                className="sk-btn sk-btn-secondary shrink-0 px-2.5"
                onClick={slug.regenerate}
                disabled={source.trim() === '' || (!slug.manual && value !== '')}
                title={`Generate from ${sourceLabel}`}
                aria-label={`Generate slug from ${sourceLabel}`}
            >
                <Icon name="refresh" />
            </button>
        </div>
    );
}
