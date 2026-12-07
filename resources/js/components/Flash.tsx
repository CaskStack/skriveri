import { usePage } from '@inertiajs/react';
import { useEffect, useState } from 'react';
import type { SharedProps } from '../types';
import { Icon } from './Icon';

type Message = { kind: 'success' | 'error'; text: string; id: number };

let nextId = 1;

const flashEvent = 'skriveri:flash';

/**
 * Shows a message in the same toast as a flashed one, for changes made
 * with the JSON endpoints, whose responses carry no flash.
 */
export function showFlash(kind: 'success' | 'error', text: string): void {
    window.dispatchEvent(new CustomEvent(flashEvent, { detail: { kind, text } }));
}

function pick(source: unknown): { success?: string; error?: string } {
    if (source && typeof source === 'object') {
        const { success, error } = source as Record<string, unknown>;

        return {
            success: typeof success === 'string' && success !== '' ? success : undefined,
            error: typeof error === 'string' && error !== '' ? error : undefined,
        };
    }

    return {};
}

/**
 * Shows the flashed success or error message of the latest response as a
 * toast. Laravel's inertia.Flash delivers it in the page's flash field; a
 * shared flash prop works too.
 */
export function Flash() {
    const page = usePage<SharedProps>();
    const [message, setMessage] = useState<Message | null>(null);

    useEffect(() => {
        const fromPage = pick(page.flash);
        const fromProps = pick(page.props.flash);
        const error = fromPage.error ?? fromProps.error;
        const success = fromPage.success ?? fromProps.success;
        if (error) {
            setMessage({ kind: 'error', text: error, id: nextId++ });
        } else if (success) {
            setMessage({ kind: 'success', text: success, id: nextId++ });
        }
    }, [page.flash, page.props.flash]);

    useEffect(() => {
        const onFlash = (event: Event) => {
            const { kind, text } = (event as CustomEvent<{ kind: 'success' | 'error'; text: string }>).detail;
            setMessage({ kind, text, id: nextId++ });
        };
        window.addEventListener(flashEvent, onFlash);

        return () => window.removeEventListener(flashEvent, onFlash);
    }, []);

    useEffect(() => {
        if (!message || message.kind === 'error') {
            return;
        }
        const timer = window.setTimeout(() => setMessage(null), 5000);

        return () => window.clearTimeout(timer);
    }, [message]);

    return (
        <div aria-live="polite" className="pointer-events-none fixed inset-x-0 top-3 z-50 flex justify-center px-4 sm:top-4 sm:right-4 sm:left-auto sm:justify-end">
            {message && (
                <div
                    key={message.id}
                    role={message.kind === 'error' ? 'alert' : 'status'}
                    className="pointer-events-auto flex w-full max-w-sm items-start gap-3 rounded-lg border border-line bg-surface p-3 pr-2 shadow-lg shadow-black/5"
                >
                    <span
                        className={`mt-0.5 flex size-5 items-center justify-center rounded-full ${
                            message.kind === 'success' ? 'bg-success-soft text-success' : 'bg-danger-soft text-danger'
                        }`}
                    >
                        <Icon name={message.kind === 'success' ? 'check' : 'alert'} className="size-3.5" />
                    </span>
                    <p className="flex-1 pt-px text-sm text-ink">{message.text}</p>
                    <button
                        type="button"
                        onClick={() => setMessage(null)}
                        className="sk-btn sk-btn-ghost -my-1 p-1"
                        aria-label="Dismiss message"
                    >
                        <Icon name="close" />
                    </button>
                </div>
            )}
        </div>
    );
}
