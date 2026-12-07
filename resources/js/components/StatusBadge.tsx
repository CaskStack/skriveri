import type { Status } from '../types';

/**
 * An entry's status. A published entry dated in the future is scheduled:
 * the site shows it once its date passes.
 */
export function StatusBadge({ status, scheduled = false, date }: { status: Status; scheduled?: boolean; date?: string | null }) {
    if (status === 'published' && scheduled) {
        return (
            <span
                className="inline-flex items-center gap-1.5 rounded-full bg-accent-soft px-2 py-0.5 text-xs font-medium text-accent"
                title={date ? `Published, and shown on the site from ${new Date(date).toLocaleString()}` : undefined}
            >
                <span aria-hidden="true" className="size-1.5 rounded-full bg-accent" />
                Scheduled
            </span>
        );
    }
    const published = status === 'published';

    return (
        <span
            className={`inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium ${
                published ? 'bg-success-soft text-success' : 'bg-sunken text-muted ring-1 ring-line ring-inset'
            }`}
        >
            <span aria-hidden="true" className={`size-1.5 rounded-full ${published ? 'bg-success' : 'bg-subtle'}`} />
            {published ? 'Published' : 'Draft'}
        </span>
    );
}
