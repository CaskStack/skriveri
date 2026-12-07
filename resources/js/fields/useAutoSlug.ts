import { useEffect, useRef, useState } from 'react';
import { slugify } from '../lib/slugify';

/**
 * Keeps a slug in step with its source text until the user edits the slug
 * by hand. A slug that already differs from its source, or that the
 * caller says is settled, starts out manual, so opening an entry never
 * changes its slug on its own.
 */
export function useAutoSlug(source: string, value: string, setValue: (slug: string) => void, settled = false) {
    const [manual, setManual] = useState(() => settled || (value !== '' && value !== slugify(source)));
    const previous = useRef(source);

    useEffect(() => {
        if (previous.current === source) {
            return;
        }
        previous.current = source;
        if (!manual) {
            const next = slugify(source);
            if (next !== value) {
                setValue(next);
            }
        }
    }, [source, manual, value, setValue]);

    return {
        manual,
        /** Records a hand edit; an emptied slug follows the source again. */
        edit(next: string) {
            setManual(next !== '');
            setValue(next);
        },
        /** Generates the slug from the source again and follows it from now on. */
        regenerate() {
            setManual(false);
            setValue(slugify(source));
        },
    };
}
