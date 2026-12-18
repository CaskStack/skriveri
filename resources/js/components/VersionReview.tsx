import { useEffect, useRef, useState } from 'react';

export type Snapshot = {
    data: Record<string, unknown>;
    title?: string;
    slug?: string;
    status?: string;
    date?: string | null;
    overrides?: string[];
};

type Props<T extends Snapshot> = {
    original: T;
    current: T;
    mine: T;
    onApply: (merged: T) => void;
    /** What to call a compared value, by its name (data.<handle>, title, slug, ...); the name itself by default. */
    labels?: Record<string, string>;
};

// Compare whole fields. Rows can move and have no stable IDs, so an
// automatic row-by-index merge could attach an edit to the wrong row.
function differences(original: Snapshot, current: Snapshot, mine: Snapshot) {
    const handles = new Set([...Object.keys(original.data), ...Object.keys(current.data), ...Object.keys(mine.data)]);
    const fields = Array.from(handles, (handle) => ({
        name: 'data.' + handle,
        read: (s: Snapshot) => s.overrides
            ? { value: s.data[handle], overridden: s.overrides.includes(handle) }
            : s.data[handle],
        copy: (s: Snapshot) => {
            if (Object.hasOwn(mine.data, handle)) s.data[handle] = mine.data[handle];
            else delete s.data[handle];
            if (s.overrides && mine.overrides) {
                s.overrides = s.overrides.filter((key) => key !== handle);
                if (mine.overrides.includes(handle)) s.overrides.push(handle);
            }
        },
    }));
    for (const key of ['title', 'slug', 'status', 'date'] as const) {
        if (key in mine) fields.push({
            name: key,
            read: (s) => s[key],
            copy: (s) => Object.assign(s, { [key]: mine[key] }),
        });
    }
    return fields.map(({ name, read, copy }) => {
        const before = JSON.stringify(read(original), null, 2);
        const saved = JSON.stringify(read(current), null, 2);
        const draft = JSON.stringify(read(mine), null, 2);
        return { name, copy, saved, draft, changedHere: draft !== before, changedThere: saved !== before };
    }).filter(({ saved, draft }) => saved !== draft);
}

export function VersionReview<T extends Snapshot>({ original, current, mine, onApply, labels = {} }: Props<T>) {
    const [choices, setChoices] = useState<Record<string, string>>({});
    const heading = useRef<HTMLHeadingElement>(null);
    useEffect(() => { heading.current?.focus(); }, []);
    const changes = differences(original, current, mine);
    const conflicts = changes.filter((c) => c.changedHere && c.changedThere);
    const apply = () => {
        const merged = { ...current, data: { ...current.data } };
        for (const c of changes) {
            if (c.changedHere && (!c.changedThere || choices[c.name] === 'mine')) c.copy(merged);
        }
        onApply(merged);
    };
    return (
        <section className="sk-card mb-5 space-y-3 p-4 text-sm" aria-labelledby="version-review">
            <h2 id="version-review" ref={heading} tabIndex={-1} className="font-semibold">Review newer changes</h2>
            <p>Your edits are still here. Changes to separate fields can be combined. Choose which version to keep for each field edited in both copies. Lists are compared as a whole.</p>
            {changes.map((c) => (
                <fieldset className="min-w-0 space-y-2 border-t border-line py-2" key={c.name}>
                    <legend className="font-medium">{labels[c.name] ?? c.name}</legend>
                    <div className="grid gap-2 sm:grid-cols-2">
                        {(['saved', 'mine'] as const).map((side) => (
                            <label className="min-w-0 rounded bg-sunken p-3" key={side}>
                                {c.changedHere && c.changedThere && (
                                    <input type="radio" className="mr-2" name={'review-' + c.name} checked={choices[c.name] === side}
                                        onChange={() => setChoices({ ...choices, [c.name]: side })} />
                                )}
                                {side === 'saved' ? 'Currently saved' : 'Your edits'}
                                <pre className="mt-1 max-h-48 overflow-auto whitespace-pre-wrap break-words text-xs">
                                    {(side === 'saved' ? c.saved : c.draft) ?? '(empty)'}
                                </pre>
                            </label>
                        ))}
                    </div>
                    {(!c.changedHere || !c.changedThere) && <p>{c.changedHere ? 'Keeping your edit.' : 'Keeping the saved change.'}</p>}
                </fieldset>
            ))}
            <p>Apply the changes to this form, then check the result and save.</p>
            <button type="button" className="sk-btn sk-btn-primary" disabled={conflicts.some((c) => !choices[c.name])} onClick={apply}>
                Apply changes to form
            </button>
        </section>
    );
}
