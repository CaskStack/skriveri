// The builder's working copy of a form's definition: the same tree as the
// YAML's JSON, with a stable key on every section and field (so React keeps
// their state when they move) and a few flags the builder needs. Everything
// the builder does not edit travels unchanged in `def`.

import { cloneJSON, newKey, suggestHandle, uniqueHandle, type Candidate, type Conditions, type FormDefinition, type FormFieldDef, type FormSection } from './formBuilder';

export type FieldNode = {
    key: string;
    def: FormFieldDef;
    /** A group's fields; present only for a group. */
    children?: FieldNode[];
    /** The handle still follows the label, until it is edited by hand. */
    auto: boolean;
    /** The handle the field had when the page loaded; "" for a field added here. */
    origin: string;
};
export type SectionNode = { key: string; def: FormSection; fields: FieldNode[] };
export type Doc = { submitLabel: string; sections: SectionNode[] };

/** Where a list of fields is: a section's, or (with g) the group at that index of the section's. */
export type Container = { s: number; g?: number };
export type Location = Container & { i: number };

function fieldNode(def: FormFieldDef, loaded: boolean): FieldNode {
    return {
        key: newKey('f'),
        def,
        children: Array.isArray(def.fields) ? def.fields.map((child) => fieldNode(child, loaded)) : undefined,
        auto: !loaded,
        origin: loaded ? def.handle : '',
    };
}

export function toDoc(definition: FormDefinition): Doc {
    return {
        submitLabel: definition.submit_label ?? '',
        sections: (definition.sections ?? []).map((section) => ({
            key: newKey('s'),
            def: section,
            fields: (section.fields ?? []).map((field) => fieldNode(field, true)),
        })),
    };
}

function fieldDef(node: FieldNode): FormFieldDef {
    // The def keeps its `fields` key, so it stays where the file had it.
    return node.children ? { ...node.def, fields: node.children.map(fieldDef) } : { ...node.def };
}

export function fromDoc(doc: Doc): FormDefinition {
    return {
        submit_label: doc.submitLabel,
        sections: doc.sections.map((section) => ({ ...section.def, fields: section.fields.map(fieldDef) })),
    };
}

/** A new, empty field node of a type. */
export function newFieldNode(type: string, defaults: { display: string; config: Record<string, unknown> }, taken: Iterable<string>): FieldNode {
    const handle = uniqueHandle(suggestHandle(defaults.display) || suggestHandle(type) || 'field', taken);
    const def: FormFieldDef = { handle, type };
    if (defaults.display) def.display = defaults.display;
    if (Object.keys(defaults.config ?? {}).length > 0) def.config = cloneJSON(defaults.config);
    if (type === 'group') def.fields = [];

    return { key: newKey('f'), def, children: type === 'group' ? [] : undefined, auto: true, origin: '' };
}

/** Every field in document order, a group's before its own fields. */
export function allNodes(doc: Doc): FieldNode[] {
    const out: FieldNode[] = [];
    for (const section of doc.sections) {
        for (const field of section.fields) {
            out.push(field);
            field.children?.forEach((child) => out.push(child));
        }
    }

    return out;
}

export function listAt(doc: Doc, c: Container): FieldNode[] {
    const section = doc.sections[c.s];
    if (!section) return [];

    return c.g === undefined ? section.fields : (section.fields[c.g]?.children ?? []);
}

export function setList(doc: Doc, c: Container, list: FieldNode[]): Doc {
    return {
        ...doc,
        sections: doc.sections.map((section, s) => {
            if (s !== c.s) return section;
            if (c.g === undefined) return { ...section, fields: list };

            return { ...section, fields: section.fields.map((field, g) => (g === c.g ? { ...field, children: list } : field)) };
        }),
    };
}

export function locate(doc: Doc, key: string): Location | null {
    for (let s = 0; s < doc.sections.length; s++) {
        const fields = doc.sections[s].fields;
        for (let i = 0; i < fields.length; i++) {
            if (fields[i].key === key) return { s, i };
            const children = fields[i].children;
            if (children) {
                const j = children.findIndex((child) => child.key === key);
                if (j >= 0) return { s, g: i, i: j };
            }
        }
    }

    return null;
}

export function findNode(doc: Doc, key: string): FieldNode | null {
    return allNodes(doc).find((n) => n.key === key) ?? null;
}

/** Replaces the node with key by fn(node). */
export function updateNode(doc: Doc, key: string, fn: (node: FieldNode) => FieldNode): Doc {
    const visit = (nodes: FieldNode[]): FieldNode[] =>
        nodes.map((node) => {
            if (node.key === key) return fn(node);

            return node.children ? { ...node, children: visit(node.children) } : node;
        });

    return { ...doc, sections: doc.sections.map((section) => ({ ...section, fields: visit(section.fields) })) };
}

export function removeNode(doc: Doc, key: string): Doc {
    const loc = locate(doc, key);
    if (!loc) return doc;

    return setList(doc, loc, listAt(doc, loc).filter((_, i) => i !== loc.i));
}

/** Inserts node into the container at index (the end when index is omitted). */
export function insertNode(doc: Doc, c: Container, node: FieldNode, index?: number): Doc {
    const list = listAt(doc, c).slice();
    list.splice(index ?? list.length, 0, node);

    return setList(doc, c, list);
}

export function handlesOf(doc: Doc, except?: string): string[] {
    return allNodes(doc)
        .filter((n) => n.key !== except)
        .map((n) => n.def.handle);
}

/** Copies a node (a group's fields too) under new keys and unused handles. */
export function cloneNode(node: FieldNode, taken: Set<string>): FieldNode {
    const handle = uniqueHandle(node.def.handle === '' ? 'field' : `${node.def.handle}_copy`.slice(0, 64), taken);
    taken.add(handle);
    const def = cloneJSON(node.def);
    def.handle = handle;
    if (def.display) def.display = `${def.display} (copy)`;
    const children = node.children?.map((child) => cloneNode(child, taken));

    return { key: newKey('f'), def, children, auto: false, origin: '' };
}

/** Points every rule that names a field at its new handle. */
export function renameInConditions(doc: Doc, from: string, to: string): Doc {
    if (from === '' || from === to) return doc;
    const fix = (cond: Conditions | undefined): Conditions | undefined =>
        cond && cond.rules.some((r) => r.field === from) ? { ...cond, rules: cond.rules.map((r) => (r.field === from ? { ...r, field: to } : r)) } : cond;
    const field = (node: FieldNode): FieldNode => {
        const next = fix(node.def.if);
        const def = next === node.def.if ? node.def : { ...node.def, if: next };

        return { ...node, def, children: node.children?.map(field) };
    };

    return {
        ...doc,
        sections: doc.sections.map((section) => {
            const next = fix(section.def.if);

            return { ...section, def: next === section.def.if ? section.def : { ...section.def, if: next }, fields: section.fields.map(field) };
        }),
    };
}

/** Whether a rule anywhere names the handle. */
export function isNamedInConditions(doc: Doc, handle: string): boolean {
    const names = (cond?: Conditions) => cond?.rules.some((r) => r.field === handle) ?? false;

    return doc.sections.some((s) => names(s.def.if)) || allNodes(doc).some((n) => names(n.def.if));
}

/**
 * The input fields a condition may name: those above it, in document
 * order. For a field, above is before it; for a section (index s), the
 * fields of earlier sections.
 */
export function candidatesFor(doc: Doc, target: { field: string } | { section: number }, isInput: (type: string) => boolean, optionsOf: (node: FieldNode) => Candidate['options']): Candidate[] {
    const out: Candidate[] = [];
    const add = (node: FieldNode) => {
        if (node.def.handle !== '' && isInput(node.def.type)) {
            out.push({ handle: node.def.handle, label: node.def.display || node.def.handle, type: node.def.type, options: optionsOf(node) });
        }
    };
    for (let s = 0; s < doc.sections.length; s++) {
        if ('section' in target && s >= target.section) return out;
        for (const field of doc.sections[s].fields) {
            if ('field' in target && field.key === target.field) return out;
            add(field);
            for (const child of field.children ?? []) {
                if ('field' in target && child.key === target.field) return out;
                add(child);
            }
        }
    }

    return out;
}
