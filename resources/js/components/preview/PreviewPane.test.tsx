import { act, fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { slowLoadMs } from './PreviewFrames';
import { PreviewPane, type PreviewProblem } from './PreviewPane';
import { maxSplit, minSplit, type PreviewWidth } from './remembered';
import type { PreviewState } from './usePreview';

const ready: PreviewState = { held: null, url: '/about?skriveri_preview=tok', token: 'tok', version: 1, updating: false, problems: {}, error: null, refresh: vi.fn(), reload: vi.fn(), retry: vi.fn() };

function Host({ state = ready, problems = [], onProblem = () => {}, initialSplit = 0.5, onClose = () => {} }: { state?: PreviewState; problems?: PreviewProblem[]; onProblem?: (key: string) => void; initialSplit?: number; onClose?: () => void }) {
    const [width, setWidth] = useState<PreviewWidth>('full');
    const [split, setSplit] = useState(initialSplit);

    return <PreviewPane state={state} title="Preview of About" width={width} onWidth={setWidth} split={split} onSplit={setSplit} covered onBack={() => {}} onClose={onClose} problems={problems} onProblem={onProblem} />;
}

describe('PreviewPane toolbar', () => {
    it('names every control', () => {
        render(<Host />);
        for (const name of ['Phone (390 px wide)', 'Tablet (768 px wide)', 'Full width', 'Reload preview', 'Close preview', 'Back to form']) {
            expect(screen.getByRole('button', { name })).toBeInTheDocument();
        }
        expect(screen.getByRole('link', { name: 'Open preview in a new tab' })).toBeInTheDocument();
        expect(screen.getByRole('group', { name: 'Preview width' })).toBeInTheDocument();
    });

    it('opens the same URL in a new tab', () => {
        render(<Host />);
        const link = screen.getByRole('link', { name: 'Open preview in a new tab' });
        expect(link).toHaveAttribute('href', '/about?skriveri_preview=tok');
        expect(link).toHaveAttribute('target', '_blank');
        expect(link).toHaveAttribute('rel', expect.stringContaining('noopener'));
    });

    it('switches the width and marks the chosen one', async () => {
        render(<Host />);
        const frame = screen.getByTestId('preview-frame');
        expect(frame).toHaveAttribute('data-width', 'full');
        await userEvent.click(screen.getByRole('button', { name: /Phone/ }));
        expect(frame).toHaveAttribute('data-width', 'phone');
        expect(frame).toHaveStyle({ width: '390px' });
        expect(screen.getByRole('button', { name: /Phone/ })).toHaveAttribute('aria-pressed', 'true');
        expect(screen.getByRole('button', { name: 'Full width' })).toHaveAttribute('aria-pressed', 'false');
    });

    it('reloads and closes', async () => {
        const reload = vi.fn();
        const onClose = vi.fn();
        render(<Host state={{ ...ready, reload }} onClose={onClose} />);
        await userEvent.click(screen.getByRole('button', { name: 'Reload preview' }));
        await userEvent.click(screen.getByRole('button', { name: 'Close preview' }));
        expect(reload).toHaveBeenCalledTimes(1);
        expect(onClose).toHaveBeenCalledTimes(1);
    });

    it('titles the frame and puts no sandbox on it', () => {
        render(<Host />);
        const frames = document.querySelectorAll('iframe');
        expect(frames).toHaveLength(2);
        for (const frame of frames) {
            expect(frame.getAttribute('title')).toMatch(/^Preview of About/);
            expect(frame).not.toHaveAttribute('sandbox');
            expect(frame).toHaveAttribute('loading', 'eager');
        }
    });

    it('loads the page into one frame and keeps the other for the next update', () => {
        const { rerender } = render(<Host />);
        const [a, b] = Array.from(document.querySelectorAll('iframe'));
        expect(a.getAttribute('src')).toBe('/about?skriveri_preview=tok');
        expect(b.getAttribute('src')).toBeNull();
        // The first page has loaded: it is shown.
        fireEvent.load(a);
        expect(a).not.toHaveAttribute('aria-hidden');
        rerender(<Host state={{ ...ready, version: 2 }} />);
        expect(b.getAttribute('src')).toBe('/about?skriveri_preview=tok');
        // Until the new page has loaded the old one stays shown.
        expect(a).not.toHaveAttribute('aria-hidden');
        expect(b).toHaveAttribute('aria-hidden', 'true');
        fireEvent.load(b);
        expect(b).not.toHaveAttribute('aria-hidden');
        expect(a).toHaveAttribute('aria-hidden', 'true');
    });

    it('shows the old page\'s place on the new one, and tolerates a frame it may not read', () => {
        const { rerender } = render(<Host />);
        const [a, b] = Array.from(document.querySelectorAll('iframe'));
        fireEvent.load(a);
        const scrollTo = vi.fn();
        Object.defineProperty(a, 'contentWindow', { configurable: true, value: { scrollX: 0, scrollY: 420 } });
        Object.defineProperty(b, 'contentWindow', { configurable: true, value: { scrollTo } });
        rerender(<Host state={{ ...ready, version: 2 }} />);
        fireEvent.load(b);
        expect(scrollTo).toHaveBeenCalledWith(0, 420);

        // Another origin throws on every read: the update still goes through.
        const denied = {
            get scrollY(): number {
                throw new DOMException('Blocked a frame', 'SecurityError');
            },
            get scrollX(): number {
                throw new DOMException('Blocked a frame', 'SecurityError');
            },
            scrollTo() {
                throw new DOMException('Blocked a frame', 'SecurityError');
            },
        };
        Object.defineProperty(a, 'contentWindow', { configurable: true, value: denied });
        Object.defineProperty(b, 'contentWindow', { configurable: true, value: denied });
        rerender(<Host state={{ ...ready, version: 3 }} />);
        expect(() => fireEvent.load(a)).not.toThrow();
        expect(a).not.toHaveAttribute('aria-hidden');
    });

    it('shows a message and a way to try again when there is no page', async () => {
        const retry = vi.fn();
        render(<Host state={{ ...ready, url: null, error: { message: 'You may not publish.', code: 'forbidden' }, retry }} />);
        expect(screen.getByText('You may not publish.')).toBeInTheDocument();
        await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
        expect(retry).toHaveBeenCalled();
    });

    it('says what is missing, without an error, before there is anything to show', () => {
        render(<Host state={{ ...ready, url: null, held: 'Add a title or a slug to see a preview of this entry.' }} />);
        expect(screen.getByText('Add a title or a slug to see a preview of this entry.')).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument();
    });

    it('keeps the page and shows the message above it when an update was refused', () => {
        render(<Host state={{ ...ready, error: { message: 'Enter a valid date.', code: '422' } }} />);
        expect(screen.getByText('Enter a valid date.')).toBeInTheDocument();
        expect(document.querySelectorAll('iframe')[0].getAttribute('src')).toBe(ready.url);
    });
});

describe('problems note', () => {
    const problems: PreviewProblem[] = [
        { key: 'data.rating', label: 'Rating', message: 'Enter a number.' },
        { key: 'data.blocks.3.rank', label: 'Blocks › 4th set (Image) › Rank', message: 'Enter a whole number.' },
    ];

    it('is absent when nothing was left out', () => {
        render(<Host />);
        expect(screen.queryByText(/aren’t shown|isn’t shown/)).not.toBeInTheDocument();
    });

    it('counts the values quietly, and lists them with their labels when asked', async () => {
        const onProblem = vi.fn();
        render(<Host problems={problems} onProblem={onProblem} />);
        const toggle = screen.getByRole('button', { name: '2 values aren’t shown' });
        expect(toggle).toHaveAttribute('aria-expanded', 'false');
        expect(screen.queryByText('Rating')).not.toBeInTheDocument();
        await userEvent.click(toggle);
        expect(toggle).toHaveAttribute('aria-expanded', 'true');
        const list = screen.getByRole('list');
        expect(within(list).getByRole('button', { name: 'Rating' })).toBeInTheDocument();
        await userEvent.click(within(list).getByRole('button', { name: 'Blocks › 4th set (Image) › Rank' }));
        expect(onProblem).toHaveBeenCalledWith('data.blocks.3.rank');
    });

    it('is never an alert and marks nothing as invalid', async () => {
        render(<Host problems={problems} />);
        await userEvent.click(screen.getByRole('button', { name: '2 values aren’t shown' }));
        expect(screen.queryByRole('alert')).not.toBeInTheDocument();
        expect(document.querySelector('[aria-invalid="true"]')).toBeNull();
    });

    it('says "1 value" for one', () => {
        render(<Host problems={problems.slice(0, 1)} />);
        expect(screen.getByRole('button', { name: '1 value isn’t shown' })).toBeInTheDocument();
    });
});

describe('divider', () => {
    const divider = () => screen.getByRole('separator', { name: 'Resize preview' });

    it('is a focusable vertical separator with its value', () => {
        render(<Host initialSplit={0.5} />);
        expect(divider()).toHaveAttribute('aria-orientation', 'vertical');
        expect(divider()).toHaveAttribute('tabindex', '0');
        expect(divider()).toHaveAttribute('aria-valuenow', '50');
        expect(divider()).toHaveAttribute('aria-valuemin', String(minSplit * 100));
        expect(divider()).toHaveAttribute('aria-valuemax', String(maxSplit * 100));
    });

    it('makes the preview wider with Left and narrower with Right', async () => {
        render(<Host />);
        divider().focus();
        await userEvent.keyboard('{ArrowLeft}');
        expect(divider()).toHaveAttribute('aria-valuenow', '52');
        await userEvent.keyboard('{ArrowRight}{ArrowRight}');
        expect(divider()).toHaveAttribute('aria-valuenow', '48');
        await userEvent.keyboard('{Shift>}{ArrowLeft}{/Shift}');
        expect(divider()).toHaveAttribute('aria-valuenow', '58');
    });

    it('stops at the ends, and Home and End go to them', async () => {
        render(<Host initialSplit={0.74} />);
        divider().focus();
        await userEvent.keyboard('{ArrowLeft}{ArrowLeft}{ArrowLeft}');
        expect(divider()).toHaveAttribute('aria-valuenow', '75');
        await userEvent.keyboard('{End}');
        expect(divider()).toHaveAttribute('aria-valuenow', '25');
        await userEvent.keyboard('{ArrowRight}');
        expect(divider()).toHaveAttribute('aria-valuenow', '25');
        await userEvent.keyboard('{Home}');
        expect(divider()).toHaveAttribute('aria-valuenow', '75');
    });

    it('follows the pointer while dragged', () => {
        render(<Host />);
        Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1256 });
        fireEvent.pointerDown(divider(), { pointerId: 1, clientX: 628 });
        // 1256 - 256 = 1000 wide beside the sidebar; the pointer at 756 leaves 500 for the preview.
        fireEvent.pointerMove(divider(), { pointerId: 1, clientX: 756 });
        expect(divider()).toHaveAttribute('aria-valuenow', '50');
        fireEvent.pointerMove(divider(), { pointerId: 1, clientX: 556 });
        expect(divider()).toHaveAttribute('aria-valuenow', '70');
        fireEvent.pointerUp(divider(), { pointerId: 1 });
        fireEvent.pointerMove(divider(), { pointerId: 1, clientX: 1000 });
        expect(divider()).toHaveAttribute('aria-valuenow', '70');
    });
});

/** A HEAD answer with the given headers. */
const headAnswer = (headers: Record<string, string>) => Promise.resolve(new Response(null, { status: 200, headers }));

describe('when the page cannot be framed', () => {
    let head: ReturnType<typeof vi.fn>;
    beforeEach(() => {
        head = vi.fn(() => headAnswer({}));
        vi.stubGlobal('fetch', head);
    });
    afterEach(() => vi.unstubAllGlobals());

    const settle = () => act(async () => void (await Promise.resolve()));
    const note = /doesn’t allow its pages to be shown inside another page/;

    it('asks for the headers once, with a HEAD request that does not use the cache', async () => {
        const { rerender } = render(<Host />);
        await settle();
        expect(head).toHaveBeenCalledTimes(1);
        expect(head).toHaveBeenCalledWith('/about?skriveri_preview=tok', { method: 'HEAD', credentials: 'same-origin', cache: 'no-store' });
        // Updates of the same preview don't ask again, even when the address changes.
        rerender(<Host state={{ ...ready, version: 2, url: '/about-us?skriveri_preview=tok' }} />);
        await settle();
        expect(head).toHaveBeenCalledTimes(1);
        // Another token is another preview.
        rerender(<Host state={{ ...ready, token: 'tok2', url: '/about?skriveri_preview=tok2' }} />);
        await settle();
        expect(head).toHaveBeenCalledTimes(2);
    });

    it.each([
        ['the Skriveri header', { 'X-Skriveri-Preview-Frame': 'blocked' }],
        ['X-Frame-Options DENY', { 'X-Frame-Options': 'DENY' }],
        ['X-Frame-Options in lower case', { 'x-frame-options': 'deny' }],
        ['frame-ancestors none', { 'Content-Security-Policy': "default-src 'self'; frame-ancestors 'none'" }],
        ['frame-ancestors another site', { 'Content-Security-Policy': 'frame-ancestors https://example.com' }],
    ])('shows a note with a link in place of the pane for %s', async (_name, headers) => {
        head.mockImplementation(() => headAnswer(headers));
        render(<Host />);
        await settle();
        expect(screen.getByText(note)).toBeInTheDocument();
        const link = within(screen.getByTestId('preview-blocked')).getByRole('link');
        expect(link).toHaveAttribute('href', '/about?skriveri_preview=tok');
        expect(link).toHaveAttribute('target', '_blank');
        expect(link).toHaveAttribute('rel', expect.stringContaining('noopener'));
        expect(screen.getByTestId('preview-blocked').textContent).not.toMatch(/X-Frame|frame-ancestors|header/i);
    });

    it('keeps loading updates into the frames behind the note', async () => {
        head.mockImplementation(() => headAnswer({ 'X-Frame-Options': 'DENY' }));
        const { rerender } = render(<Host />);
        await settle();
        const [a] = Array.from(document.querySelectorAll('iframe'));
        rerender(<Host state={{ ...ready, version: 2 }} />);
        expect(document.querySelectorAll('iframe')).toHaveLength(2);
        expect(a.getAttribute('src')).toBe('/about?skriveri_preview=tok');
        expect(screen.getByText(note)).toBeInTheDocument();
    });

    it.each([
        ['SAMEORIGIN', { 'X-Frame-Options': 'SAMEORIGIN' }],
        ['no headers', {}],
        ["frame-ancestors 'self'", { 'Content-Security-Policy': "frame-ancestors 'self'" }],
        ['the own origin listed', { 'Content-Security-Policy': `frame-ancestors https://example.com ${window.location.origin}` }],
        ['a star', { 'Content-Security-Policy': 'frame-ancestors *' }],
        ['a policy without frame-ancestors', { 'Content-Security-Policy': "default-src 'self'" }],
    ])('shows nothing for %s', async (_name, headers) => {
        head.mockImplementation(() => headAnswer(headers));
        render(<Host />);
        await settle();
        expect(head).toHaveBeenCalled();
        expect(screen.queryByText(note)).not.toBeInTheDocument();
        expect(screen.queryByTestId('preview-blocked')).not.toBeInTheDocument();
    });

    it('shows nothing when the request fails', async () => {
        head.mockImplementation(() => Promise.reject(new TypeError('Failed to fetch')));
        render(<Host />);
        await settle();
        expect(screen.queryByText(note)).not.toBeInTheDocument();
    });

    it('does not ask about a page on another origin', async () => {
        render(<Host state={{ ...ready, url: 'https://elsewhere.example/about?skriveri_preview=tok' }} />);
        await settle();
        expect(head).not.toHaveBeenCalled();
        expect(screen.queryByText(note)).not.toBeInTheDocument();
    });
});

describe('a page that does not load', () => {
    beforeEach(() => {
        vi.useFakeTimers();
        vi.stubGlobal('fetch', vi.fn(() => headAnswer({})));
    });
    afterEach(() => {
        vi.useRealTimers();
        vi.unstubAllGlobals();
    });

    const soft = /The preview didn’t load/;

    it('hints after a few seconds without a load event, and the hint goes away when the page loads', () => {
        render(<Host />);
        act(() => void vi.advanceTimersByTime(slowLoadMs - 1));
        expect(screen.queryByText(soft)).not.toBeInTheDocument();
        act(() => void vi.advanceTimersByTime(1));
        expect(screen.getByText(soft)).toBeInTheDocument();
        const link = screen.getByRole('link', { name: 'open it in a new tab' });
        expect(link).toHaveAttribute('href', '/about?skriveri_preview=tok');
        expect(link).toHaveAttribute('target', '_blank');
        expect(link).toHaveAttribute('rel', expect.stringContaining('noopener'));
        fireEvent.load(document.querySelectorAll('iframe')[0]);
        expect(screen.queryByText(soft)).not.toBeInTheDocument();
    });

    it('never shows when the page loads in time', () => {
        render(<Host />);
        fireEvent.load(document.querySelectorAll('iframe')[0]);
        act(() => void vi.advanceTimersByTime(slowLoadMs * 3));
        expect(screen.queryByText(soft)).not.toBeInTheDocument();
    });
});

describe('a preview that is too large', () => {
    const tooLarge = { code: 'preview_too_large', message: 'The page is too large to preview.' };

    it('shows the message as a note without a retry, and keeps the page', () => {
        render(<Host state={{ ...ready, error: tooLarge }} />);
        expect(screen.getByText(/The page is too large to preview\./)).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument();
        expect(document.querySelectorAll('iframe')[0].getAttribute('src')).toBe('/about?skriveri_preview=tok');
    });

    it('clears the note when the next update succeeds', () => {
        const { rerender } = render(<Host state={{ ...ready, error: tooLarge }} />);
        rerender(<Host state={{ ...ready, version: 2, error: null }} />);
        expect(screen.queryByText(/too large/)).not.toBeInTheDocument();
    });

    it('keeps the retry for other errors', () => {
        render(<Host state={{ ...ready, error: { code: 'network', message: 'Offline.' } }} />);
        expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
    });
});
