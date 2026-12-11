import { Link, router, useForm, usePage } from '@inertiajs/react';
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { ConditionsEditor } from '../../components/forms/ConditionsEditor';
import { ConfigFields } from '../../components/forms/ConfigFields';
import { FormTabs } from '../../components/forms/FormTabs';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { ToggleField } from '../../fields/ToggleField';
import { FieldError } from '../../fields/FieldShell';
import { asString } from '../../fields/util';
import { isEmptySetting, moveItem, newKey, type Candidate, type ConnectorProps, type Conditions } from '../../lib/formBuilder';
import { cpUrl } from '../../lib/paths';
import type { Field } from '../../types';

/** One connector's connections for this form: add, edit, switch off, reorder, remove. */
export default function FormsConnector() {
    const { connections } = usePage<ConnectorProps>().props;

    // Fresh state for what a save brings back, such as the ids of new connections.
    return <Connector key={JSON.stringify(connections)} />;
}

type Item = { key: string; id: string | null; enabled: boolean; if: Conditions | null; settings: Record<string, unknown> };

const enabledField: Field = { handle: 'enabled', type: 'toggle', display: 'Enabled', instructions: '', required: false, config: {} };

/** A connection as the PUT body wants it: its own keys beside the settings, flat. */
function payloadOf(items: Item[]) {
    return {
        connections: items.map((item) => {
            const out: Record<string, unknown> = {};
            if (item.id) out.id = item.id;
            out.enabled = item.enabled;
            if (item.if) out.if = item.if;
            for (const [key, value] of Object.entries(item.settings)) {
                if (!isEmptySetting(value)) out[key] = value;
            }

            return out;
        }),
    };
}

function Connector() {
    const { skriveri, form: formInfo, permissions, connector, fields, connections, form_fields: formFields, operators } = usePage<ConnectorProps>().props;
    const base = skriveri.path;
    const listUrl = cpUrl(base, 'forms', formInfo.handle, 'connect');

    const [items, setItems] = useState<Item[]>(() => connections.map((c) => ({ key: newKey('c'), id: c.id, enabled: c.enabled, if: c.if ?? null, settings: { ...c.settings } })));
    const [baseline, setBaseline] = useState(() => JSON.stringify(payloadOf(items)));
    const [announcement, setAnnouncement] = useState({ text: '', n: 0 });
    const pendingFocus = useRef<string | null>(null);
    const summaryRef = useRef<HTMLDivElement>(null);
    const form = useForm({});
    const errors = form.errors as Record<string, string>;
    const announce = useCallback((text: string) => setAnnouncement((a) => ({ text, n: a.n + 1 })), []);

    useEffect(() => {
        if (pendingFocus.current) {
            const el = document.getElementById(pendingFocus.current);
            if (el) {
                pendingFocus.current = null;
                el.focus();
            }
        }
    });

    const dirty = JSON.stringify(payloadOf(items)) !== baseline;
    const candidates: Candidate[] = useMemo(() => formFields.map((f) => ({ handle: f.handle, label: f.label, type: f.type, options: f.options })), [formFields]);
    const settingHandles = useMemo(() => new Set(fields.map((f) => f.handle)), [fields]);

    const patch = (key: string, change: Partial<Item>) => setItems((list) => list.map((item) => (item.key === key ? { ...item, ...change } : item)));
    const setSetting = (key: string, handle: string, value: unknown) =>
        setItems((list) =>
            list.map((item) => {
                if (item.key !== key) return item;
                const settings = { ...item.settings };
                if (isEmptySetting(value)) delete settings[handle];
                else settings[handle] = value;

                return { ...item, settings };
            }),
        );

    const add = () => {
        const key = newKey('c');
        setItems((list) => [...list, { key, id: null, enabled: true, if: null, settings: {} }]);
        announce(`Added connection ${items.length + 1}.`);
        pendingFocus.current = `conn-${key}`;
    };
    const remove = (index: number) => {
        const next = items.filter((_, i) => i !== index);
        setItems(next);
        announce(`Removed connection ${index + 1}. ${next.length} ${next.length === 1 ? 'connection' : 'connections'} left.`);
        pendingFocus.current = next.length > 0 ? `conn-${next[Math.min(index, next.length - 1)].key}` : 'conn-add';
    };
    const move = (index: number, dir: -1 | 1) => {
        const to = index + dir;
        if (to < 0 || to >= items.length) return;
        setItems(moveItem(items, index, to));
        announce(`Moved connection ${index + 1} to position ${to + 1} of ${items.length}.`);
        const key = items[index].key;
        const atEdge = dir === -1 ? to === 0 : to === items.length - 1;
        pendingFocus.current = `conn-${key}-${atEdge ? (dir === -1 ? 'down' : 'up') : dir === -1 ? 'up' : 'down'}`;
    };

    const submit = (event?: FormEvent) => {
        event?.preventDefault();
        if (form.processing) return;
        const payload = payloadOf(items);
        form.transform(() => payload);
        form.put(cpUrl(base, 'forms', formInfo.handle, 'connect', connector.handle), {
            preserveScroll: true,
            preserveState: 'errors',
            onSuccess: () => setBaseline(JSON.stringify(payload)),
            onError: () => window.requestAnimationFrame(() => summaryRef.current?.focus()),
        });
    };
    const submitRef = useRef(submit);
    submitRef.current = submit;
    useEffect(() => {
        const onKey = (event: KeyboardEvent) => {
            if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's') {
                event.preventDefault();
                submitRef.current();
            }
        };
        window.addEventListener('keydown', onKey);

        return () => window.removeEventListener('keydown', onKey);
    }, []);
    useEffect(() => {
        if (!dirty) return;
        const onBeforeUnload = (event: BeforeUnloadEvent) => {
            event.preventDefault();
        };
        window.addEventListener('beforeunload', onBeforeUnload);
        const off = router.on('before', (event) => {
            if (event.detail.visit.method !== 'get') return;
            if (!window.confirm('You have unsaved changes. Leave this page and lose them?')) {
                event.preventDefault();
            }
        });

        return () => {
            window.removeEventListener('beforeunload', onBeforeUnload);
            off();
        };
    }, [dirty]);

    // Errors, by connection: "connections.<i>.<field>" belongs to the i-th connection.
    const errorsFor = (index: number) => {
        const prefix = `connections.${index}.`;
        const out: Record<string, string> = {};
        for (const [key, message] of Object.entries(errors)) {
            if (key.startsWith(prefix)) out[key.slice(prefix.length)] = message;
        }

        return out;
    };
    const summary = useMemo(() => {
        const labelOf = (handle: string) => fields.find((f) => f.handle === handle)?.display || handle;
        return Object.entries(errors).map(([key, message]) => {
            const m = /^connections\.(\d+)\.(.+)$/.exec(key);
            if (!m) return { key, label: key === 'form' ? 'The form' : key, message, target: null as string | null };
            const index = Number(m[1]);
            const what = m[2] === 'if' ? 'condition' : m[2] === 'form' ? '' : m[2] === 'id' ? 'id' : m[2] === 'enabled' ? 'on/off switch' : labelOf(m[2]);

            return { key, label: `Connection ${index + 1}${what ? `, ${what}` : ''}`, message, target: items[index] ? `conn-${items[index].key}` : null };
        });
    }, [errors, fields, items]);

    return (
        <Layout
            title={`${connector.title} connections`}
            breadcrumbs={[
                { label: 'Dashboard', href: cpUrl(base) },
                { label: 'Forms', href: cpUrl(base, 'forms') },
                { label: formInfo.title, href: cpUrl(base, 'forms', formInfo.handle) },
                { label: 'Connect', href: listUrl },
                { label: connector.title },
            ]}
            meta={
                dirty ? (
                    <span className="inline-flex shrink-0 items-center gap-1.5 rounded-full bg-warning-soft px-2 py-0.5 text-xs font-medium text-warning">
                        <span aria-hidden="true" className="size-1.5 rounded-full bg-warning" />
                        Unsaved changes
                    </span>
                ) : null
            }
            actions={
                <button type="submit" form="connector-form" className="sk-btn sk-btn-primary min-w-20" disabled={form.processing}>
                    {form.processing ? 'Saving…' : 'Save'}
                </button>
            }
        >
            <FormTabs form={formInfo} permissions={permissions} current="connect" />
            <div aria-live="polite" role="status" className="sr-only" key={announcement.n}>
                {announcement.text}
            </div>

            <form id="connector-form" onSubmit={submit} noValidate className="max-w-3xl space-y-5">
                <div>
                    <Link href={listUrl} className="inline-flex items-center gap-1 rounded text-sm text-muted hover:text-ink">
                        <Icon name="chevronLeft" className="size-3.5" />
                        All connectors
                    </Link>
                    <p className="mt-2 text-sm text-muted">{connector.description}</p>
                    {!connector.configured && (
                        <div className="mt-3 flex items-start gap-2 rounded-md bg-warning-soft px-3 py-2 text-sm text-warning">
                            <Icon name="alert" className="mt-0.5 shrink-0" />
                            <p>
                                <span className="font-medium">Not set up yet.</span> {connector.hint ?? 'This connector isn’t ready, so it won’t send anything yet.'} Connections you save start sending once it is set up.
                            </p>
                        </div>
                    )}
                </div>

                {summary.length > 0 && (
                    <div
                        ref={summaryRef}
                        tabIndex={-1}
                        role="alert"
                        aria-labelledby="error-summary-title"
                        className="rounded-xl border border-danger/30 bg-danger-soft p-4 focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40"
                    >
                        <h2 id="error-summary-title" className="flex items-center gap-2 font-semibold text-danger">
                            <Icon name="alert" />
                            {summary.length === 1 ? 'There is 1 problem with these connections' : `There are ${summary.length} problems with these connections`}
                        </h2>
                        <ul className="mt-2 space-y-1 pl-6 text-sm">
                            {summary.map((item) => (
                                <li key={item.key}>
                                    {item.target ? (
                                        <button type="button" className="text-left text-ink underline decoration-danger/40 underline-offset-2 hover:decoration-danger" onClick={() => document.getElementById(item.target!)?.focus()}>
                                            <span className="font-medium">{item.label}:</span> {item.message}
                                        </button>
                                    ) : (
                                        <span>
                                            <span className="font-medium">{item.label}:</span> {item.message}
                                        </span>
                                    )}
                                </li>
                            ))}
                        </ul>
                    </div>
                )}

                {items.length === 0 && (
                    <div className="sk-card p-6 text-sm text-muted">
                        <p>This form has no {connector.title} connections. Add one to send each submission on with it.</p>
                        {connections.length > 0 && <p className="mt-2">Saving with none removes the connections this form had.</p>}
                    </div>
                )}

                <ol className="space-y-5">
                    {items.map((item, index) => {
                        const own = errorsFor(index);
                        const headingId = `conn-${item.key}`;
                        const settingErrors: Record<string, string | undefined> = {};
                        for (const handle of settingHandles) settingErrors[handle] = own[handle];
                        const other = Object.entries(own).filter(([k]) => !settingHandles.has(k) && k !== 'if' && k !== 'enabled' && k !== 'id');
                        return (
                            <li key={item.key} className={`sk-card overflow-hidden ${item.enabled ? '' : 'opacity-90'}`}>
                                <div className="flex flex-wrap items-center gap-3 border-b border-line bg-sunken/60 px-4 py-2.5">
                                    <h2 id={headingId} tabIndex={-1} className="min-w-0 flex-1 truncate text-sm font-semibold text-ink focus:outline-none focus-visible:ring-2 focus-visible:ring-accent/40">
                                        Connection {index + 1}
                                        {!item.enabled && <span className="ml-2 rounded-full bg-sunken px-2 py-0.5 text-xs font-medium text-muted ring-1 ring-line ring-inset">Off</span>}
                                        {summaryOf(item, fields) && <span className="ml-2 font-normal text-muted">{summaryOf(item, fields)}</span>}
                                    </h2>
                                    <div className="flex items-center gap-0.5">
                                        <button id={`${headingId}-up`} type="button" className="sk-btn sk-btn-ghost p-1.5" disabled={index === 0} onClick={() => move(index, -1)}>
                                            <Icon name="chevronDown" className="size-4 rotate-180" />
                                            <span className="sr-only">Move connection {index + 1} up</span>
                                        </button>
                                        <button id={`${headingId}-down`} type="button" className="sk-btn sk-btn-ghost p-1.5" disabled={index === items.length - 1} onClick={() => move(index, 1)}>
                                            <Icon name="chevronDown" className="size-4" />
                                            <span className="sr-only">Move connection {index + 1} down</span>
                                        </button>
                                        <button type="button" className="sk-btn sk-btn-ghost p-1.5 hover:text-danger" onClick={() => remove(index)}>
                                            <Icon name="trash" className="size-4" />
                                            <span className="sr-only">Remove connection {index + 1}</span>
                                        </button>
                                    </div>
                                </div>
                                <div className="space-y-5 p-5">
                                    <div className="flex items-center justify-between gap-3">
                                        <label htmlFor={`${headingId}-enabled`} className="text-sm font-medium text-ink">
                                            Enabled
                                            <span className="block text-xs font-normal text-muted">A connection that is off is kept but sends nothing.</span>
                                        </label>
                                        <ToggleField field={enabledField} id={`${headingId}-enabled`} path="enabled" definitionPath="enabled" value={item.enabled} onChange={(on) => patch(item.key, { enabled: on === true })} values={{}} entryOptions={{}} error={own.enabled} />
                                    </div>
                                    {own.enabled && <FieldError id={`${headingId}-enabled-error`} message={own.enabled} />}
                                    {other.map(([key, message]) => (
                                        <FieldError key={key} id={`${headingId}-${key}-error`} message={message} />
                                    ))}
                                    {own.id && <FieldError id={`${headingId}-id-error`} message={own.id} />}

                                    {fields.length > 0 && (
                                        <ConfigFields
                                            fields={fields}
                                            values={item.settings}
                                            onChange={(handle, value) => setSetting(item.key, handle, value)}
                                            idPrefix={headingId}
                                            errors={settingErrors}
                                            formFields={formFields}
                                            announce={announce}
                                        />
                                    )}

                                    <div className="border-t border-line pt-4">
                                        <ConditionsEditor
                                            value={item.if}
                                            onChange={(next) => patch(item.key, { if: next })}
                                            candidates={candidates}
                                            operators={operators}
                                            idPrefix={`${headingId}-if`}
                                            noun="connection"
                                            verb="Run"
                                            error={own.if}
                                        />
                                    </div>
                                    {item.id && (
                                        <p className="text-xs text-subtle">
                                            Id <code className="font-mono">{item.id}</code>, as the log of deliveries names it.
                                        </p>
                                    )}
                                </div>
                            </li>
                        );
                    })}
                </ol>

                <div className="flex flex-wrap items-center gap-3">
                    <button id="conn-add" type="button" className="sk-btn sk-btn-secondary" onClick={add}>
                        <Icon name="plus" />
                        Add a connection
                    </button>
                    <button type="submit" className="sk-btn sk-btn-primary min-w-20 lg:hidden" disabled={form.processing}>
                        {form.processing ? 'Saving…' : 'Save'}
                    </button>
                </div>
            </form>
        </Layout>
    );
}

/** A few words that tell connections of one connector apart: its first filled-in text or list setting. */
function summaryOf(item: Item, fields: Field[]): string {
    for (const field of fields) {
        const value = item.settings[field.handle];
        if (Array.isArray(value) && value.length > 0 && typeof value[0] === 'string') {
            return value.length > 1 ? `${value[0]} and ${value.length - 1} more` : value[0];
        }
        if (typeof value === 'string' && value.trim() !== '' && ['text', 'form_template'].includes(field.type)) {
            return asString(value).slice(0, 60);
        }
    }

    return '';
}
