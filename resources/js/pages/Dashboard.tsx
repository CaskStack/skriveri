import { usePage } from '@inertiajs/react';

type SharedProps = {
    skriveri: { version: string; path: string };
};

export default function Dashboard() {
    const { skriveri } = usePage<SharedProps>().props;

    return (
        <main className="sk-shell">
            <header className="sk-header">
                <span className="sk-logo">Skriveri</span>
                <span className="sk-version">v{skriveri.version}</span>
            </header>
            <section className="sk-card">
                <h1>Control panel</h1>
                <p>
                    Skriveri is installed and its control panel is running at <code>{skriveri.path}</code>.
                    Collections, blueprints, and entries arrive next.
                </p>
            </section>
        </main>
    );
}
