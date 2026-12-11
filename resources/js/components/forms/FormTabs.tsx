import { Link, usePage } from '@inertiajs/react';
import { formUrls, type FormPermissions } from '../../lib/forms';
import type { SharedProps } from '../../types';

export type FormTab = 'submissions' | 'build' | 'connect' | 'settings';

type FormTabsProps = {
    form: { handle: string; title: string };
    permissions: FormPermissions;
    current: FormTab;
};

/**
 * The tab bar every form page shares: Submissions, Build, Connect, and
 * Settings, each shown only when the user may use it. The form's title is
 * the bar's accessible name (the page's own heading shows it too).
 */
export function FormTabs({ form, permissions, current }: FormTabsProps) {
    const { skriveri } = usePage<SharedProps>().props;
    const urls = formUrls(skriveri.path, form.handle);
    const tabs: { key: FormTab; label: string; href: string; shown: boolean }[] = [
        { key: 'submissions', label: 'Submissions', href: urls.submissions, shown: permissions.view },
        { key: 'build', label: 'Build', href: urls.build, shown: permissions.configure },
        { key: 'connect', label: 'Connect', href: urls.connect, shown: permissions.configure },
        { key: 'settings', label: 'Settings', href: urls.settings, shown: permissions.configure },
    ];
    const shown = tabs.filter((tab) => tab.shown);

    return (
        <nav aria-label={`${form.title} form`} className="mb-6 border-b border-line">
            <ul className="-mb-px flex gap-1 overflow-x-auto">
                {shown.map((tab) => {
                    const active = tab.key === current;

                    return (
                        <li key={tab.key}>
                            <Link
                                href={tab.href}
                                aria-current={active ? 'page' : undefined}
                                className={`block rounded-t-md border-b-2 px-3 py-2.5 text-sm whitespace-nowrap transition-colors ${
                                    active ? 'border-accent font-medium text-ink' : 'border-transparent text-muted hover:border-line-strong hover:text-ink'
                                }`}
                            >
                                {tab.label}
                            </Link>
                        </li>
                    );
                })}
            </ul>
        </nav>
    );
}
