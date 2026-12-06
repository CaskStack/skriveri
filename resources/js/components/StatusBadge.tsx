import type { Status } from '../types';

export function StatusBadge({ status }: { status: Status }) {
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
