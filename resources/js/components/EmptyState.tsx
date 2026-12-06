import type { ReactNode } from 'react';
import { Icon, type IconName } from './Icon';

export function EmptyState({ icon, title, children }: { icon: IconName; title: string; children?: ReactNode }) {
    return (
        <div className="flex flex-col items-center px-6 py-14 text-center">
            <div className="mb-4 flex size-11 items-center justify-center rounded-full bg-accent-soft text-accent">
                <Icon name={icon} className="size-5" />
            </div>
            <h2 className="text-base font-semibold text-ink">{title}</h2>
            <div className="mt-1.5 max-w-md text-sm text-muted">{children}</div>
        </div>
    );
}
