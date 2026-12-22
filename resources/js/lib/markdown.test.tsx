import { render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import { renderMarkdown } from './markdown';

const show = (source: string) => render(<div data-testid="preview">{renderMarkdown(source)}</div>);

it.each([
    'https://example.org/a?b=c#d', 'http://example.org', 'HTTPS://example.org', 'mailto:ana@example.org',
    '/visit#hours', '#hours', './map', '../map', 'visit',
])('links to %s', (url) => {
    show(`[Go](${url})`);
    expect(screen.getByRole('link', { name: 'Go' })).toHaveAttribute('href', url);
});

it.each([
    'javascript:alert', 'JaVaScRiPt:alert', '\u0001javascript:alert', '\u001fjavascript:alert', 'java\u0000script:alert',
    '\u007fjavascript:alert', 'data:text/html,abc', 'vbscript:alert', 'file:///tmp/a', 'blob:https://example.org/a',
])('shows a link to %j as plain text', (url) => {
    const { container } = show(`[Go](${url})`);
    expect(container.querySelector('a')).toBeNull();
    expect(screen.getByTestId('preview')).toHaveTextContent('Go');
});

it('shows raw HTML as text', () => {
    const source = '<script>alert(1)</script> <img src=x onerror=alert(1)>';
    const { container } = show(source);
    expect(container.querySelector('script, img')).toBeNull();
    expect(screen.getByTestId('preview')).toHaveTextContent(source);
});

it('keeps a quote in a link inside its attribute', () => {
    const { container } = show('[Go](/a"onclick="alert)');
    const link = container.querySelector('a');
    expect(link).toHaveAttribute('href', '/a"onclick="alert');
    expect(link).not.toHaveAttribute('onclick');
});
