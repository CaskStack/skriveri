import { usePage } from '@inertiajs/react';
import type { AssetAbilities, CollectionAbilities, GlobalAbilities, SharedProps, TaxonomyAbilities } from '../types';

// What the signed-in user may do, from the shared prop can. Without it the
// application doesn't describe its users, and everyone may do everything.
// The backend checks every request itself: this only hides what would be
// refused.

const everything: CollectionAbilities = { view: true, create: true, edit: true, delete: true, publish: true };
const nothing: CollectionAbilities = { view: false, create: false, edit: false, delete: false, publish: false };
const allAssets: AssetAbilities = { view: true, upload: true, delete: true, folders: true };
const allTerms: TaxonomyAbilities = { view: true, edit: true, delete: true };
const noTerms: TaxonomyAbilities = { view: false, edit: false, delete: false };
const allGlobals: GlobalAbilities = { view: true, edit: true };
const noGlobals: GlobalAbilities = { view: false, edit: false };

export type Can = {
    /** Whether the user's abilities are limited at all. */
    restricted: boolean;
    collection: (handle: string) => CollectionAbilities;
    global: (handle: string) => GlobalAbilities;
    assets: AssetAbilities;
    problems: boolean;
    taxonomy: (handle: string) => TaxonomyAbilities;
    forms: { /** May create forms. */ create: boolean };
};

export function useCan(): Can {
    const { can } = usePage<SharedProps>().props;
    if (!can) {
        return { restricted: false, collection: () => everything, global: () => allGlobals, assets: allAssets, problems: true, taxonomy: () => allTerms, forms: { create: true } };
    }

    return {
        restricted: true,
        collection: (handle) => can.collections?.[handle] ?? nothing,
        // A backend that predates globals sends none: its panel has no globals pages.
        global: (handle) => can.globals?.[handle] ?? noGlobals,
        assets: { ...allAssets, ...can.assets },
        problems: can.problems ?? false,
        // A backend that predates taxonomies sends none; it has no term pages either.
        taxonomy: (handle) => can.taxonomies?.[handle] ?? noTerms,
        forms: { create: can.forms?.create ?? false },
    };
}

/** The permission a term action on a taxonomy needs, as the Go side's Ability.String() words it. */
export function termPermission(action: keyof TaxonomyAbilities, taxonomy: string): string {
    return `${action} ${taxonomy} terms`;
}

/** The permission an entry action on a collection needs, as the Go side's Ability.String() words it. */
export function entryPermission(action: keyof CollectionAbilities, collection: string): string {
    return `${action} ${collection} entries`;
}

/** The permission a globals action on a set needs, as the Go side's Ability.String() words it. */
export function globalPermission(action: keyof GlobalAbilities, set: string): string {
    return `${action} ${set} globals`;
}
