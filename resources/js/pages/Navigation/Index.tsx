import { Link, usePage } from '@inertiajs/react';
import { EmptyState } from '../../components/EmptyState';
import { Icon } from '../../components/Icon';
import { Layout } from '../../components/Layout';
import { cpUrl } from '../../lib/paths';
import type { SharedProps } from '../../types';

type IndexProps = SharedProps & {
    menus: { handle: string; title: string; can_edit: boolean; can_delete: boolean }[];
    can_create: boolean;
};

export default function NavigationIndex() {
    const { skriveri, menus, can_create } = usePage<IndexProps>().props;
    const base = skriveri.path;

    return (
        <Layout
            title="Navigation"
            breadcrumbs={[{ label: 'Dashboard', href: cpUrl(base) }, { label: 'Navigation' }]}
            actions={can_create && (
                <Link href={cpUrl(base, 'navigation', 'create')} className="sk-btn sk-btn-primary">
                    <Icon name="plus" /> New menu
                </Link>
            )}
        >
            <div className="sk-card overflow-hidden">
                {menus.length === 0 ? (
                    <EmptyState icon="link" title="No menus yet">
                        {can_create ? 'Create a menu to arrange entries and links for your site.' : 'You don’t have any menus to view.'}
                    </EmptyState>
                ) : (
                    <ul className="divide-y divide-line">
                        {menus.map((menu) => (
                            <li key={menu.handle}>
                                <Link href={cpUrl(base, 'navigation', menu.handle, 'edit')} className="flex items-center justify-between gap-3 px-4 py-3 hover:bg-sunken">
                                    <span className="min-w-0">
                                        <span className="block truncate text-sm font-medium">{menu.title || menu.handle}</span>
                                        <span className="block truncate font-mono text-xs text-muted">{menu.handle}</span>
                                    </span>
                                    <span className="flex items-center gap-1 text-sm text-muted">
                                        {menu.can_edit ? 'Edit' : 'View'} <Icon name="chevronRight" />
                                    </span>
                                </Link>
                            </li>
                        ))}
                    </ul>
                )}
            </div>
        </Layout>
    );
}
