// Types and helpers for the form builder, Connect, and Settings pages. They
// mirror the "Forms" section of docs/control-panel-contract.md; change both
// together.

import type { Field, SharedProps } from '../types';
import { slugify } from './slugify';

export type FormSummary = { handle: string; title: string; stores: boolean };
export type FormCan = { view: boolean; edit: boolean; delete: boolean; configure: boolean };

export type Operator = { value: string; label: string; takes_value: boolean; takes_list: boolean };
export type ConditionRule = { field: string; is: string; value?: unknown };
export type Conditions = { match?: 'all' | 'any'; rules: ConditionRule[] };
export type ChoiceOption = { value: string; label: string };
/** A form's input field, as a condition or a setting names it. */
export type FormFieldInfo = { handle: string; label: string; type: string; email: boolean; options?: ChoiceOption[] };

/** What a condition's rules may name: an input field above the condition. */
export type Candidate = { handle: string; label: string; type: string; options?: ChoiceOption[] };

export type FormFieldDef = {
    handle: string;
    type: string;
    display?: string;
    instructions?: string;
    required?: boolean;
    config?: Record<string, unknown>;
    if?: Conditions;
    fields?: FormFieldDef[];
    // Keys the builder doesn't edit travel unchanged.
    [key: string]: unknown;
};
export type FormSection = { display?: string; instructions?: string; if?: Conditions; fields: FormFieldDef[]; [key: string]: unknown };
export type FormDefinition = { submit_label: string; sections: FormSection[] };

export type BuilderFieldType = {
    name: string;
    label: string;
    description: string;
    group: string;
    input: boolean;
    config_fields: Field[];
    defaults: { display: string; config: Record<string, unknown> };
};

export type ConnectorInfo = { handle: string; title: string; description: string; configured: boolean; hint: string | null };
export type Connection = { id: string; enabled: boolean; if: Conditions | null; settings: Record<string, unknown> };

export type FormPageProps = SharedProps & { form: FormSummary; permissions: FormCan };

export type BuilderProps = FormPageProps & {
    definition: FormDefinition;
    types: BuilderFieldType[];
    groups: string[];
    operators: Operator[];
    dictionaries: string[];
    reserved_handles: string[];
    submission_count: number;
};

export type ConnectProps = FormPageProps & {
    connectors: (ConnectorInfo & { count: number })[];
    orphans: { handle: string; count: number }[];
};

export type ConnectorProps = FormPageProps & {
    connector: ConnectorInfo;
    fields: Field[];
    connections: Connection[];
    form_fields: FormFieldInfo[];
    operators: Operator[];
};

export type FormSettingsValues = {
    title: string;
    submit_label: string;
    store: boolean;
    retention_days: number;
    success: string;
    redirect: string;
    honeypot: string;
    honeypot_behavior: 'ignore' | 'spam';
    access: {
        close_at: string | null;
        limit: number;
        limit_period: 'total' | 'day' | 'week' | 'month';
        require_login: boolean;
        closed_message: string;
        login_message: string;
    };
};

export type SettingsProps = FormPageProps & {
    settings: FormSettingsValues;
    defaults: { submit_label: string; success: string; honeypot: string; honeypot_behavior: 'ignore'; limit_period: 'total' };
    sections: { display: string; fields: Field[] }[];
    config: Record<string, unknown>;
    submission_count: number;
    delete_url: string;
};

// --- handles ---

/** A field handle suggested from its label: "Your name" is "your_name". */
export function suggestHandle(label: string): string {
    return slugify(label).replace(/-/g, '_').slice(0, 64).replace(/^[_-]+|[_-]+$/g, '');
}

/** suggestHandle, made different from every handle in taken. */
export function uniqueHandle(base: string, taken: Iterable<string>): string {
    const used = new Set(taken);
    if (base === '' || !used.has(base)) {
        return base;
    }
    for (let n = 2; ; n++) {
        const suffix = `_${n}`;
        const candidate = base.slice(0, 64 - suffix.length) + suffix;
        if (!used.has(candidate)) {
            return candidate;
        }
    }
}

// --- conditions ---

export function cloneJSON<T>(value: T): T {
    return value === undefined ? value : (JSON.parse(JSON.stringify(value)) as T);
}

/** Whether a rule says enough to be sent: a field, an operator, and the value the operator takes. */
export function ruleIsComplete(rule: ConditionRule, operators: Operator[]): boolean {
    const op = operators.find((o) => o.value === rule.is);
    if (rule.field === '' || !op) {
        return false;
    }
    if (!op.takes_value) {
        return true;
    }
    if (op.takes_list) {
        return Array.isArray(rule.value) && rule.value.length > 0;
    }

    return rule.value !== undefined && rule.value !== null && rule.value !== '';
}

// --- empty values ---

/** A setting that is left out rather than written as "", null, or []. */
export function isEmptySetting(value: unknown): boolean {
    return value === undefined || value === null || value === '' || (Array.isArray(value) && value.length === 0);
}

/** config with key set to value, or without key when the value is empty. */
export function withSetting(config: Record<string, unknown> | undefined, key: string, value: unknown): Record<string, unknown> {
    const next = { ...(config ?? {}) };
    if (isEmptySetting(value)) {
        delete next[key];
    } else {
        next[key] = value;
    }

    return next;
}

/** A client-side id for list items, so React keeps their state when they move. */
let counter = 0;
export function newKey(prefix = 'k'): string {
    counter += 1;

    return `${prefix}${counter}`;
}

/** Moves the item at from to to; the same list when either is out of range. */
export function moveItem<T>(list: T[], from: number, to: number): T[] {
    if (from === to || from < 0 || to < 0 || from >= list.length || to >= list.length) {
        return list;
    }
    const next = list.slice();
    const [item] = next.splice(from, 1);
    next.splice(to, 0, item);

    return next;
}

/** The first message of the errors under key (the key itself, then `${key}.…`). */
export function firstError(errors: Record<string, string>, key: string): string | undefined {
    if (errors[key]) {
        return errors[key];
    }
    const nested = Object.keys(errors).find((k) => k.startsWith(`${key}.`));

    return nested ? errors[nested] : undefined;
}
