import { Link, usePage } from '@inertiajs/react';
import { EmptyState } from '../components/EmptyState';
import { Icon } from '../components/Icon';
import { Layout } from '../components/Layout';
import { useCan } from '../lib/can';
import { formatRelative, formatDateTime } from '../lib/dates';
import type { DashboardForm } from '../lib/forms';
import { cpUrl } from '../lib/paths';
import type { DashboardProps, ProblemKind } from '../types';

export default function Dashboard() {
    const { skriveri, collections = [], problems = [], forms = [] } = usePage<DashboardProps & { forms?: DashboardForm[] }>().props;
    const base = skriveri.path;
    const can = useCan();
    // Warnings are not problems: nothing is lost or broken. They come after the errors, counted apart.
    const errors = problems.filter((problem) => problem.kind !== 'warning');
    const warnings = problems.filter((problem) => problem.kind === 'warning');

    return (
        <Layout title="Dashboard" breadcrumbs={[{ label: 'Dashboard' }]}>
            {can.problems && errors.length > 0 && (
                <section aria-labelledby="problems-title" className="mb-8 rounded-xl border border-warning/30 bg-warning-soft p-4 sm:p-5">
                    <div className="flex items-start gap-3">
                        <Icon name="alert" className="mt-0.5 size-5 text-warning" />
                        <div className="min-w-0 flex-1">
                            <h2 id="problems-title" className="font-semibold text-ink">
                                Content problems <span className="font-normal text-muted tabular-nums">({errors.length})</span>
                            </h2>
                            <p className="mt-0.5 text-sm text-muted">Fix these files, then reload the page.</p>
                            <ul className="mt-3 divide-y divide-warning/20 overflow-hidden rounded-lg border border-warning/25 bg-surface">
                                {errors.map((problem, i) => (
                                    <li key={i} className="px-3 py-2.5">
                                        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                                            <ProblemKindBadge kind={problem.kind} />
                                            <code className="font-mono text-xs break-all text-ink">{problem.path}</code>
                                        </div>
                                        <p className="mt-1 text-sm text-muted">{problem.message}</p>
                                    </li>
                                ))}
                            </ul>
                        </div>
                    </div>
                </section>
            )}

            {can.problems && warnings.length > 0 && (
                <section aria-labelledby="warnings-title" className="mb-8 rounded-xl border border-line bg-sunken/50 p-4 sm:p-5">
                    <div className="flex items-start gap-3">
                        <Icon name="info" className="mt-0.5 size-5 text-muted" />
                        <div className="min-w-0 flex-1">
                            <h2 id="warnings-title" className="font-semibold text-ink">
                                Content warnings <span className="font-normal text-muted tabular-nums">({warnings.length})</span>
                            </h2>
                            <p className="mt-0.5 text-sm text-muted">Nothing is lost or broken. A developer should look at these when convenient.</p>
                            <ul className="mt-3 divide-y divide-line overflow-hidden rounded-lg border border-line bg-surface">
                                {warnings.map((problem, i) => (
                                    <li key={i} className="px-3 py-2.5">
                                        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                                            <ProblemKindBadge kind={problem.kind} />
                                            <code className="font-mono text-xs break-all text-ink">{problem.path}</code>
                                        </div>
                                        <p className="mt-1 text-sm text-muted">{problem.message}</p>
                                    </li>
                                ))}
                            </ul>
                        </div>
                    </div>
                </section>
            )}

            {collections.length === 0 && !can.problems ? (
                <div className="sk-card">
                    <EmptyState icon="folder" title="No collections to show">
                        <p>Your roles don't let you view any collection. Ask an administrator if you need access.</p>
                    </EmptyState>
                </div>
            ) : collections.length === 0 ? (
                <div className="sk-card">
                    <EmptyState icon="folder" title="No collections yet">
                        <p>
                            A collection is a group of entries, like blog posts or pages. Create one by adding a file named{' '}
                            <code className="rounded bg-sunken px-1 py-0.5 font-mono text-xs text-ink">content/collections/&lt;handle&gt;.yaml</code> to
                            your application, for example:
                        </p>
                        <pre className="mt-4 overflow-x-auto rounded-lg border border-line bg-sunken p-3 text-left font-mono text-xs leading-relaxed text-ink">
                            {'# content/collections/blog.yaml\ntitle: Blog\nblueprint: article\ndated: true\nroute: /blog/{slug}'}
                        </pre>
                        <p className="mt-4">Then reload this page.</p>
                    </EmptyState>
                </div>
            ) : (
                <section aria-labelledby="collections-title">
                    <h2 id="collections-title" className="mb-3 text-sm font-medium text-muted">
                        Collections
                    </h2>
                    <ul className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
                        {collections.map((collection) => {
                            const href = cpUrl(base, 'collections', collection.handle);

                            return (
                                <li key={collection.handle} className="sk-card group relative flex flex-col p-5 transition-shadow hover:shadow-md hover:shadow-black/5 has-[h3_a:focus-visible]:outline-2 has-[h3_a:focus-visible]:outline-offset-2 has-[h3_a:focus-visible]:outline-accent">
                                    <div className="flex items-start justify-between gap-3">
                                        <div className="min-w-0">
                                            <h3 className="truncate font-semibold text-ink">
                                                <Link href={href} className="rounded after:absolute after:inset-0 after:rounded-xl focus-visible:outline-none">
                                                    {collection.title}
                                                </Link>
                                            </h3>
                                            <p className="mt-0.5 truncate font-mono text-xs text-subtle">{collection.handle}</p>
                                        </div>
                                        <span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-accent-soft text-accent">
                                            <Icon name="folder" />
                                        </span>
                                    </div>
                                    <p className="mt-5 text-3xl font-semibold tracking-tight text-ink tabular-nums">{collection.count}</p>
                                    <p className="text-sm text-muted">{collection.count === 1 ? 'entry' : 'entries'}</p>
                                    <div className="mt-5 flex items-center justify-between border-t border-line pt-3 text-xs text-muted">
                                        <span>
                                            {collection.dated ? 'Dated' : 'Undated'} · {collection.blueprint}
                                        </span>
                                        {can.collection(collection.handle).create && (
                                            <Link
                                                href={cpUrl(base, 'collections', collection.handle, 'create')}
                                                className="relative z-10 inline-flex items-center gap-1 rounded font-medium text-accent hover:text-accent-hover"
                                            >
                                                <Icon name="plus" className="size-3.5" />
                                                New entry
                                            </Link>
                                        )}
                                    </div>
                                </li>
                            );
                        })}
                    </ul>
                </section>
            )}

            {forms.length > 0 && (
                <section aria-labelledby="forms-title" className="mt-8">
                    <div className="mb-3 flex items-center justify-between gap-3">
                        <h2 id="forms-title" className="text-sm font-medium text-muted">
                            Forms
                        </h2>
                        <Link href={cpUrl(base, 'forms')} className="rounded text-sm font-medium text-accent hover:text-accent-hover">
                            All forms
                        </Link>
                    </div>
                    <ul className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
                        {forms.map((form) => (
                            <li key={form.handle} className="sk-card group relative flex flex-col p-5 transition-shadow hover:shadow-md hover:shadow-black/5 has-[h3_a:focus-visible]:outline-2 has-[h3_a:focus-visible]:outline-offset-2 has-[h3_a:focus-visible]:outline-accent">
                                <div className="flex items-start justify-between gap-3">
                                    <div className="min-w-0">
                                        <h3 className="truncate font-semibold text-ink">
                                            <Link href={cpUrl(base, 'forms', form.handle)} className="rounded after:absolute after:inset-0 after:rounded-xl focus-visible:outline-none">
                                                {form.title}
                                            </Link>
                                        </h3>
                                        <p className="mt-0.5 truncate font-mono text-xs text-subtle">{form.handle}</p>
                                    </div>
                                    <span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-accent-soft text-accent">
                                        <Icon name="mail" />
                                    </span>
                                </div>
                                <p className="mt-5 text-3xl font-semibold tracking-tight text-ink tabular-nums">{form.count}</p>
                                <p className="text-sm text-muted">{form.count === 1 ? 'submission' : 'submissions'}</p>
                                <p className="mt-5 border-t border-line pt-3 text-xs text-muted">
                                    {form.latest ? (
                                        <>
                                            Latest{' '}
                                            <time dateTime={form.latest} title={formatDateTime(form.latest)}>
                                                {formatRelative(form.latest)}
                                            </time>
                                        </>
                                    ) : (
                                        'No submissions yet'
                                    )}
                                </p>
                            </li>
                        ))}
                    </ul>
                </section>
            )}
        </Layout>
    );
}

/** Says what a problem did: the file was skipped, or it is still in use. */
function ProblemKindBadge({ kind }: { kind: ProblemKind }) {
    if (kind === 'warning') {
        return (
            <span
                className="inline-flex shrink-0 items-center rounded-full bg-sunken px-2 py-0.5 text-xs font-medium text-muted ring-1 ring-line-strong ring-inset"
                title="Nothing is lost or broken: the content is kept and shown as it is."
            >
                Warning · nothing lost
            </span>
        );
    }

    if (kind === 'invalid') {
        return (
            <span
                className="inline-flex shrink-0 items-center rounded-full bg-warning-soft px-2 py-0.5 text-xs font-medium text-warning ring-1 ring-warning/25 ring-inset"
                title="Still shown on the site, but some of its values break its blueprint."
            >
                Invalid values · still live
            </span>
        );
    }

    if (kind === 'missing') {
        return (
            <span
                className="inline-flex shrink-0 items-center rounded-full bg-danger-soft px-2 py-0.5 text-xs font-medium text-danger ring-1 ring-danger/25 ring-inset"
                title="The content directory wasn't found, so the site has no content."
            >
                Missing · no content
            </span>
        );
    }

    return (
        <span
            className="inline-flex shrink-0 items-center rounded-full bg-danger-soft px-2 py-0.5 text-xs font-medium text-danger ring-1 ring-danger/25 ring-inset"
            title="Skipped: not on the site until it can be read."
        >
            Unreadable · not on the site
        </span>
    );
}
