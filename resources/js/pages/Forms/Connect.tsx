import { Link, usePage } from '@inertiajs/react';
import { FormTabs } from '../../components/forms/FormTabs';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import type { ConnectProps } from '../../lib/formBuilder';
import { cpUrl } from '../../lib/paths';

/** What a form's submissions are sent on to: one card per connector, with how many connections the form has. */
export default function FormsConnect() {
    const { skriveri, form, permissions, connectors, orphans } = usePage<ConnectProps>().props;
    const base = skriveri.path;

    return (
        <Layout
            title={`Connect ${form.title}`}
            breadcrumbs={[
                { label: 'Dashboard', href: cpUrl(base) },
                { label: 'Forms', href: cpUrl(base, 'forms') },
                { label: form.title, href: cpUrl(base, 'forms', form.handle) },
                { label: 'Connect' },
            ]}
        >
            <FormTabs form={form} permissions={permissions} current="connect" />

            <p className="mb-5 max-w-2xl text-sm text-muted">
                A connection sends each submission on, such as in an email or to a web address. Choose a connector to add or change this form’s connections with it.
            </p>

            {connectors.length === 0 ? (
                <div className="sk-card p-6 text-sm text-muted">No connectors are installed.</div>
            ) : (
                <ul className="grid gap-4 sm:grid-cols-2">
                    {connectors.map((connector) => {
                        const href = cpUrl(base, 'forms', form.handle, 'connect', connector.handle);
                        const titleId = `connector-${connector.handle}-title`;
                        return (
                            <li key={connector.handle} className="sk-card flex flex-col p-5">
                                <div className="flex items-start justify-between gap-3">
                                    <h2 id={titleId} className="text-base font-semibold text-ink">
                                        {connector.title}
                                    </h2>
                                    <span
                                        className={`inline-flex shrink-0 items-center rounded-full px-2 py-0.5 text-xs font-medium ${connector.count > 0 ? 'bg-success-soft text-success' : 'bg-sunken text-muted'}`}
                                    >
                                        {connector.count === 0 ? 'No connections yet' : connector.count === 1 ? '1 connection' : `${connector.count} connections`}
                                    </span>
                                </div>
                                {connector.description && <p className="mt-1.5 text-sm text-muted">{connector.description}</p>}
                                {!connector.configured && (
                                    <div className="mt-3 flex items-start gap-2 rounded-md bg-warning-soft px-3 py-2 text-sm text-warning">
                                        <Icon name="alert" className="mt-0.5 shrink-0" />
                                        <p>
                                            <span className="font-medium">Not set up yet.</span>{' '}
                                            {connector.hint ?? 'This connector isn’t ready, so it won’t send anything yet.'} You can still add connections; they start sending once it is set up.
                                        </p>
                                    </div>
                                )}
                                <div className="mt-4 pt-1">
                                    <Link href={href} className="sk-btn sk-btn-secondary" aria-describedby={titleId}>
                                        {connector.count > 0 ? 'Edit connections' : 'Add a connection'}
                                        <span className="sr-only"> with {connector.title}</span>
                                    </Link>
                                </div>
                            </li>
                        );
                    })}
                </ul>
            )}

            {orphans.length > 0 && (
                <section aria-labelledby="orphans-title" className="mt-8">
                    <h2 id="orphans-title" className="text-sm font-semibold text-ink">
                        Connections to connectors that are gone
                    </h2>
                    <p className="mt-1 max-w-2xl text-sm text-muted">
                        These connections belong to a connector that isn’t installed any more, such as a removed package. They’re kept in the form’s file and do nothing. Install the connector again to use them, or remove them from the file.
                    </p>
                    <ul className="sk-card mt-3 divide-y divide-line">
                        {orphans.map((orphan) => (
                            <li key={orphan.handle} className="flex items-center justify-between gap-3 px-4 py-3 text-sm">
                                <code className="font-mono text-xs text-ink">{orphan.handle}</code>
                                <span className="text-muted">{orphan.count === 1 ? '1 connection' : `${orphan.count} connections`}</span>
                            </li>
                        ))}
                    </ul>
                </section>
            )}
        </Layout>
    );
}
