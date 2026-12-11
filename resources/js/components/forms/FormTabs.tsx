// A minimal stand-in so the builder pages type-check on their own; the
// real tab bar comes from the submissions work and replaces this file.
import { Link, usePage } from '@inertiajs/react';
import { cpUrl } from '../../lib/paths';
import type { SharedProps } from '../../types';

type Props = {
    form: { handle: string; title: string };
    permissions: { view: boolean; edit: boolean; delete: boolean; configure: boolean };
    current: 'submissions' | 'build' | 'connect' | 'settings';
};

export default function FormTabs({ form, permissions, current }: Props) {
    const base = usePage<SharedProps>().props.skriveri.path;
    const tabs = [
        { key: 'submissions', label: 'Submissions', href: cpUrl(base, 'forms', form.handle), show: permissions.view },
        { key: 'build', label: 'Build', href: cpUrl(base, 'forms', form.handle, 'build'), show: permissions.configure },
        { key: 'connect', label: 'Connect', href: cpUrl(base, 'forms', form.handle, 'connect'), show: permissions.configure },
        { key: 'settings', label: 'Settings', href: cpUrl(base, 'forms', form.handle, 'settings'), show: permissions.configure },
    ] as const;

    return (
        <nav aria-label={`${form.title} sections`} className="mb-6 flex gap-1 border-b border-line">
            {tabs
                .filter((t) => t.show)
                .map((t) => (
                    <Link key={t.key} href={t.href} aria-current={t.key === current ? 'page' : undefined} className={`-mb-px border-b-2 px-3 py-2 text-sm font-medium ${t.key === current ? 'border-accent text-ink' : 'border-transparent text-muted hover:text-ink'}`}>
                        {t.label}
                    </Link>
                ))}
        </nav>
    );
}
