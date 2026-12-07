import { Link, usePage } from '@inertiajs/react';
import { Icon } from '../components/Icon';
import { Layout } from '../components/Layout';
import { cpUrl } from '../lib/paths';
import type { ForbiddenProps } from '../types';

/** A page or action the user's roles don't allow. The backend answers it with 403. */
export default function Forbidden() {
    const { skriveri, message, permission } = usePage<ForbiddenProps>().props;
    const home = cpUrl(skriveri.path);

    return (
        <Layout title="Not allowed" breadcrumbs={[{ label: 'Dashboard', href: home }, { label: 'Not allowed' }]}>
            <div className="sk-card mx-auto flex max-w-xl flex-col items-center gap-3 px-6 py-12 text-center">
                <span className="flex size-11 items-center justify-center rounded-full bg-sunken text-muted ring-1 ring-line">
                    <Icon name="lock" className="size-5" />
                </span>
                <h2 className="text-lg font-semibold text-ink">You can’t do that</h2>
                <p className="max-w-md text-sm text-muted">{message}</p>
                {permission && (
                    <p className="text-xs text-subtle">
                        Missing permission: <code className="rounded bg-sunken px-1.5 py-0.5 font-mono text-ink">{permission}</code>
                    </p>
                )}
                <div className="mt-3 flex flex-wrap justify-center gap-2">
                    <button type="button" className="sk-btn sk-btn-secondary" onClick={() => window.history.back()}>
                        <Icon name="arrowLeft" />
                        Go back
                    </button>
                    <Link href={home} className="sk-btn sk-btn-primary">
                        Dashboard
                    </Link>
                </div>
            </div>
        </Layout>
    );
}
