import { Head, Link, router, usePage } from '@inertiajs/react';
import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import { useCan } from '../lib/can';
import { cpUrl } from '../lib/paths';
import type { SharedProps, SwitcherOption } from '../types';
import { Flash } from './Flash';
import { Icon } from './Icon';

export type Crumb = { label: string; href?: string };

type LayoutProps = {
    title: string;
    breadcrumbs?: Crumb[];
    /** Buttons shown beside the page title. */
    actions?: ReactNode;
    /** Shown beside the title, like an unsaved-changes marker. */
    meta?: ReactNode;
    /** Drops the content's maximum width, so a page can use the whole window. */
    fluid?: boolean;
    /** Style for the page; a page sets `--sk-split-w` to leave room on the right on wide screens. */
    style?: CSSProperties;
    children: ReactNode;
};

export function Layout({ title, breadcrumbs = [], actions, meta, fluid = false, style, children }: LayoutProps) {
    const { props } = usePage<SharedProps>();
    const [menuOpen, setMenuOpen] = useState(false);

    // Close the small-screen menu when a visit starts or Escape is pressed.
    useEffect(() => router.on('start', () => setMenuOpen(false)), []);
    useEffect(() => {
        if (!menuOpen) {
            return;
        }
        const onKey = (event: KeyboardEvent) => event.key === 'Escape' && setMenuOpen(false);
        window.addEventListener('keydown', onKey);

        return () => window.removeEventListener('keydown', onKey);
    }, [menuOpen]);

    return (
        <div className="min-h-dvh" style={style}>
            <Head title={`${title} · Skriveri`} />
            <a
                href="#main"
                className="sr-only z-50 rounded-md bg-surface px-3 py-2 shadow focus:not-sr-only focus:fixed focus:top-3 focus:left-3"
            >
                Skip to content
            </a>

            {menuOpen && (
                <div className="fixed inset-0 z-30 bg-black/30 backdrop-blur-[1px] lg:hidden" aria-hidden="true" onClick={() => setMenuOpen(false)} />
            )}
            <Sidebar open={menuOpen} onClose={() => setMenuOpen(false)} />

            <div className="lg:pl-64">
                <header className="sticky top-0 z-20 border-b border-line bg-canvas/85 backdrop-blur supports-[backdrop-filter]:bg-canvas/75">
                    <div className="flex h-14 items-center gap-3 px-4 sm:px-6 lg:px-8">
                        <button
                            type="button"
                            className="sk-btn sk-btn-ghost -ml-1.5 p-1.5 lg:hidden"
                            onClick={() => setMenuOpen(true)}
                            aria-label="Open navigation"
                            aria-expanded={menuOpen}
                            aria-controls="sk-sidebar"
                        >
                            <Icon name="menu" className="size-5" />
                        </button>
                        <div className="min-w-0 flex-1 sm:hidden">
                            {breadcrumbs.length > 1 && breadcrumbs[breadcrumbs.length - 2].href && (
                                <Link
                                    href={breadcrumbs[breadcrumbs.length - 2].href!}
                                    className="inline-flex max-w-full items-center gap-1 rounded text-sm text-muted hover:text-ink"
                                >
                                    <Icon name="chevronLeft" className="size-3.5" />
                                    <span className="truncate">{breadcrumbs[breadcrumbs.length - 2].label}</span>
                                </Link>
                            )}
                        </div>
                        <nav aria-label="Breadcrumb" className="hidden min-w-0 flex-1 sm:block">
                            <ol className="flex min-w-0 items-center gap-1.5 text-sm text-muted">
                                {breadcrumbs.map((crumb, i) => (
                                    <li key={i} className="flex min-w-0 items-center gap-1.5">
                                        {i > 0 && <Icon name="chevronRight" className="size-3.5 text-subtle" />}
                                        {crumb.href ? (
                                            <Link href={crumb.href} className="truncate rounded hover:text-ink">
                                                {crumb.label}
                                            </Link>
                                        ) : (
                                            <span className="truncate text-ink" aria-current="page">
                                                {crumb.label}
                                            </span>
                                        )}
                                    </li>
                                ))}
                            </ol>
                        </nav>
                        {props.user && <CurrentUser user={props.user} />}
                    </div>
                </header>

                <main id="main" tabIndex={-1} className={`mx-auto px-4 py-6 focus:outline-none sm:px-6 sm:py-8 lg:px-8 xl:pr-[calc(var(--sk-split-w,0px)+2rem)] ${fluid ? '' : 'max-w-6xl'}`}>
                    <div className="mb-6 flex flex-wrap items-center justify-between gap-x-4 gap-y-3">
                        <div className="flex min-w-0 items-center gap-3">
                            <h1 className="truncate text-xl font-semibold tracking-tight text-ink sm:text-2xl">{title}</h1>
                            {meta}
                        </div>
                        {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
                    </div>
                    {children}
                </main>
            </div>

            <Flash />
        </div>
    );
}

/** Who is signed in: their name and email, or their ID when the application says no more. */
function CurrentUser({ user }: { user: NonNullable<SharedProps['user']> }) {
    const name = user.name?.trim() || user.email?.trim() || null;
    const email = user.name?.trim() && user.email?.trim() ? user.email.trim() : null;
    const label = name ?? `User ${user.id}`;
    const initial = name ? name.charAt(0).toUpperCase() : null;

    return (
        <div className="flex min-w-0 items-center gap-2.5 text-sm" title={email ? `Signed in as ${label} (${email})` : `Signed in as ${label}`}>
            <span
                aria-hidden="true"
                className="flex size-7 shrink-0 items-center justify-center rounded-full bg-accent-soft text-xs font-semibold text-accent ring-1 ring-line"
            >
                {initial ?? <Icon name="user" className="size-3.5" />}
            </span>
            <span className="hidden min-w-0 flex-col leading-tight sm:flex">
                <span className="sr-only">Signed in as </span>
                <span className="max-w-48 truncate font-medium text-ink">{label}</span>
                {email && <span className="max-w-48 truncate text-xs text-muted">{email}</span>}
            </span>
        </div>
    );
}

function Sidebar({ open, onClose }: { open: boolean; onClose: () => void }) {
    const { props, url } = usePage<SharedProps>();
    const base = props.skriveri.path;
    const home = cpUrl(base);
    const path = url.split('?')[0].replace(/\/+$/, '') || '/';
    const closeRef = useRef<HTMLButtonElement>(null);
    const desktop = useMediaQuery('(min-width: 64rem)');

    useEffect(() => {
        if (open) {
            closeRef.current?.focus();
        }
    }, [open]);

    const item = (active: boolean) =>
        `group flex items-center gap-2.5 rounded-md px-2.5 py-1.5 text-sm transition-colors ${
            active ? 'bg-accent-soft font-medium text-ink' : 'text-muted hover:bg-sunken hover:text-ink'
        }`;
    const iconClass = (active: boolean) => `size-4 ${active ? 'text-accent' : 'text-subtle group-hover:text-muted'}`;

    const collections = props.nav?.collections ?? [];
    // Absent from a backend that predates taxonomies.
    const taxonomies = props.nav?.taxonomies ?? [];
    const globals = props.nav?.globals ?? [];
    const can = useCan();
    // Absent from a backend that predates forms. Shown to a user who may view one, or may create the first.
    const forms = props.nav?.forms;
    const structureHref = cpUrl(base, 'structure');
    const navigationHref = cpUrl(base, 'navigation');
    const navigationActive = path === navigationHref || path.startsWith(navigationHref + '/');
    const formsHref = cpUrl(base, 'forms');
    const showForms = forms !== undefined && (forms.length > 0 || can.forms.create);
    // Absent from a backend that predates assets, and hidden from a user who may not view them.
    const assetsHref =
        can.assets.view && typeof props.nav?.assets?.url === 'string' && props.nav.assets.url !== '' ? props.nav.assets.url : null;
    const assetsPath = assetsHref ? new URL(assetsHref, window.location.href).pathname.replace(/\/+$/, '') : null;
    const assetsActive = assetsPath !== null && (path === assetsPath || path.startsWith(`${assetsPath}/`));

    return (
        <aside
            id="sk-sidebar"
            aria-label="Control panel"
            inert={!open && !desktop}
            className={`fixed inset-y-0 left-0 z-40 flex w-64 flex-col border-r border-line bg-surface transition-transform duration-200 lg:translate-x-0 ${
                open ? 'translate-x-0 shadow-xl' : '-translate-x-full'
            }`}
        >
            <div className="flex h-14 items-center justify-between px-5">
                <Link href={home} className="flex items-center gap-2 rounded-md text-ink">
                    <span aria-hidden="true" className="flex size-7 items-center justify-center rounded-md bg-accent text-[0.95rem] font-bold text-accent-ink">
                        S
                    </span>
                    <span className="text-[0.95rem] font-semibold tracking-tight">Skriveri</span>
                </Link>
                <button ref={closeRef} type="button" onClick={onClose} className="sk-btn sk-btn-ghost -mr-1.5 p-1.5 lg:hidden" aria-label="Close navigation">
                    <Icon name="close" className="size-5" />
                </button>
            </div>

            <Switcher />

            <nav aria-label="Main" className="flex-1 overflow-y-auto px-3 py-3">
                <ul className="space-y-0.5">
                    <li>
                        <Link href={home} className={item(path === home)} aria-current={path === home ? 'page' : undefined}>
                            <Icon name="home" className={iconClass(path === home)} />
                            Dashboard
                        </Link>
                    </li>
                    {props.nav?.navigation && (
                        <li>
                            <Link href={navigationHref} className={item(navigationActive)} aria-current={navigationActive ? 'page' : undefined}>
                                <Icon name="link" className={iconClass(navigationActive)} />
                                Navigation
                            </Link>
                        </li>
                    )}
                    {props.nav?.structure && (
                        <li>
                            <Link href={structureHref} className={item(path === structureHref)} aria-current={path === structureHref ? 'page' : undefined}>
                                <Icon name="grid" className={iconClass(path === structureHref)} />
                                Structure
                            </Link>
                        </li>
                    )}
                    {assetsHref && (
                        <li>
                            <Link href={assetsHref} className={item(assetsActive)} aria-current={assetsActive ? 'page' : undefined}>
                                <Icon name="image" className={iconClass(assetsActive)} />
                                Assets
                            </Link>
                        </li>
                    )}
                </ul>

                <h2 className="mt-6 mb-1.5 px-2.5 text-xs font-medium tracking-wide text-subtle uppercase">Collections</h2>
                {collections.length === 0 ? (
                    <p className="px-2.5 text-xs text-subtle">No collections yet.</p>
                ) : (
                    <ul className="space-y-0.5">
                        {collections.map((c) => {
                            const href = cpUrl(base, 'collections', c.handle);
                            const active = path === href || path.startsWith(`${href}/`);

                            return (
                                <li key={c.handle}>
                                    <Link href={href} className={item(active)} aria-current={active ? 'page' : undefined}>
                                        <Icon name="folder" className={iconClass(active)} />
                                        <span className="truncate">{c.title}</span>
                                    </Link>
                                </li>
                            );
                        })}
                    </ul>
                )}

                {taxonomies.length > 0 && (
                    <>
                        <h2 className="mt-6 mb-1.5 px-2.5 text-xs font-medium tracking-wide text-subtle uppercase">Taxonomies</h2>
                        <ul className="space-y-0.5">
                            {taxonomies.map((t) => {
                                const href = cpUrl(base, 'taxonomies', t.handle);
                                const active = path === href || path.startsWith(`${href}/`);

                                return (
                                    <li key={t.handle}>
                                        <Link href={href} className={item(active)} aria-current={active ? 'page' : undefined}>
                                            <Icon name="tag" className={iconClass(active)} />
                                            <span className="truncate">{t.title}</span>
                                        </Link>
                                    </li>
                                );
                            })}
                        </ul>
                    </>
                )}

                {globals.length > 0 && (
                    <>
                        <h2 className="mt-6 mb-1.5 px-2.5 text-xs font-medium tracking-wide text-subtle uppercase">Globals</h2>
                        <ul className="space-y-0.5">
                            {globals.map((g) => {
                                const href = cpUrl(base, 'globals', g.handle);
                                const active = path === href;

                                return (
                                    <li key={g.handle}>
                                        <Link href={href} className={item(active)} aria-current={active ? 'page' : undefined}>
                                            <Icon name="globe" className={iconClass(active)} />
                                            <span className="truncate">{g.title}</span>
                                        </Link>
                                    </li>
                                );
                            })}
                        </ul>
                    </>
                )}

                {showForms && (
                    <>
                        <h2 className="mt-6 mb-1.5 px-2.5 text-xs font-medium tracking-wide text-subtle uppercase">Forms</h2>
                        <ul className="space-y-0.5">
                            <li>
                                <Link href={formsHref} className={item(path === formsHref)} aria-current={path === formsHref ? 'page' : undefined}>
                                    <Icon name="list" className={iconClass(path === formsHref)} />
                                    All forms
                                </Link>
                            </li>
                            {forms.map((f) => {
                                const href = cpUrl(base, 'forms', f.handle);
                                const active = path === href || path.startsWith(`${href}/`);

                                return (
                                    <li key={f.handle}>
                                        <Link href={href} className={item(active)} aria-current={active ? 'page' : undefined}>
                                            <Icon name="mail" className={iconClass(active)} />
                                            <span className="truncate">{f.title}</span>
                                        </Link>
                                    </li>
                                );
                            })}
                        </ul>
                    </>
                )}
            </nav>

            <div className="border-t border-line px-5 py-3 text-xs text-subtle">
                Skriveri <span className="tabular-nums">v{props.skriveri.version}</span>
            </div>
        </aside>
    );
}

/**
 * The context the panel works in, such as a site or a language, and a
 * menu to switch to another, when an extension shares a switcher. Each
 * option carries the URL that switching to it visits.
 */
function Switcher() {
    const { props } = usePage<SharedProps>();
    const switcher = props.switcher;
    if (!switcher) {
        return null;
    }
    const current = switcher.options.find((o) => o.value === switcher.current);
    const label = (o: SwitcherOption) => (o.detail ? `${o.title} (${o.detail})` : o.title);

    return (
        <div className="border-y border-line bg-sunken/50 px-5 py-2.5">
            {switcher.options.length > 1 ? (
                <label className="flex items-center gap-2 text-sm">
                    <Icon name="globe" className="size-4 shrink-0 text-subtle" />
                    <span className="sr-only">{switcher.label}</span>
                    <select
                        className="sk-input h-8 min-w-0 flex-1 py-0 text-sm"
                        value={switcher.current}
                        onChange={(event) => {
                            const option = switcher.options.find((o) => o.value === event.target.value);
                            if (option) {
                                router.get(option.url);
                            }
                        }}
                        aria-label={switcher.label}
                    >
                        {switcher.options.map((o) => (
                            <option key={o.value} value={o.value}>
                                {label(o)}
                            </option>
                        ))}
                    </select>
                </label>
            ) : current ? (
                <p className="flex items-center gap-2 text-sm text-muted">
                    <Icon name="globe" className="size-4 shrink-0 text-subtle" />
                    <span className="truncate">
                        <span className="sr-only">{switcher.label}: </span>
                        {current.title} {current.detail && <span className="text-subtle">({current.detail})</span>}
                    </span>
                </p>
            ) : null}
        </div>
    );
}

function useMediaQuery(query: string): boolean {
    const [matches, setMatches] = useState(() => window.matchMedia(query).matches);
    useEffect(() => {
        const list = window.matchMedia(query);
        const onChange = () => setMatches(list.matches);
        onChange();
        list.addEventListener('change', onChange);

        return () => list.removeEventListener('change', onChange);
    }, [query]);

    return matches;
}
