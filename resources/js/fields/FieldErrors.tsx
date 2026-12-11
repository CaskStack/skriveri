import { createContext, useCallback, useContext, useMemo, useRef, type ReactNode } from 'react';
import type { KeptSet } from '../types';

type FieldErrorsValue = {
    /** The page's validation errors, keyed as the server keys them (`data.blocks.1.caption`). */
    errors: Record<string, string>;
    /** Forgets the errors at and under a value path, such as when its rows were reordered. */
    clear: (path: string) => void;
    /** The page's `kept_sets`: replicator sets whose type left the blueprint. */
    keptSets: KeptSet[];
    /** Names what the page edits ("entry:<id>"), which keys what the panel remembers per page; null for a page not yet saved. */
    scope: string | null;
};

const none: KeptSet[] = [];
const empty: FieldErrorsValue = { errors: {}, clear: () => {}, keptSets: none, scope: null };

const FieldErrorsContext = createContext<FieldErrorsValue>(empty);

/**
 * Gives the fields of a page its validation errors, so a field nested
 * inside others finds its own without every level passing them down. The
 * errors of a list are keyed by position, so a list asks for them to be
 * cleared when its rows move, rather than show them on the wrong row.
 * It also carries what else the nested fields need from the page: the
 * `kept_sets` and the scope that keys what the panel remembers per page.
 */
export function FieldErrorsProvider({
    errors,
    clearErrors,
    keptSets = none,
    scope = null,
    children,
}: {
    errors: Record<string, string>;
    clearErrors: (...keys: string[]) => void;
    keptSets?: KeptSet[];
    scope?: string | null;
    children: ReactNode;
}) {
    const latest = useRef({ errors, clearErrors });
    latest.current = { errors, clearErrors };
    const clear = useCallback((path: string) => {
        const own = `data.${path}`;
        const keys = Object.keys(latest.current.errors).filter((key) => {
            const bare = key.startsWith('label.') ? key.slice('label.'.length) : key;

            return bare === own || bare.startsWith(`${own}.`);
        });
        if (keys.length > 0) latest.current.clearErrors(...keys);
    }, []);
    const value = useMemo(() => ({ errors, clear, keptSets, scope }), [errors, clear, keptSets, scope]);

    return <FieldErrorsContext.Provider value={value}>{children}</FieldErrorsContext.Provider>;
}

/** The page's validation errors. */
export function useFieldErrors(): Record<string, string> {
    return useContext(FieldErrorsContext).errors;
}

/** The page's kept sets. */
export function useKeptSets(): KeptSet[] {
    return useContext(FieldErrorsContext).keptSets;
}

/** What the page edits, for keying what the panel remembers; null for an unsaved page. */
export function useScope(): string | null {
    return useContext(FieldErrorsContext).scope;
}

/** Forgets the errors at and under a value path. */
export function useClearFieldErrors(): (path: string) => void {
    return useContext(FieldErrorsContext).clear;
}

/** Whether any error is at or under a value path. */
export function hasErrorsUnder(errors: Record<string, string>, path: string): boolean {
    const own = `data.${path}`;

    return Object.keys(errors).some((key) => key === own || key.startsWith(`${own}.`));
}
