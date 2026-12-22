import { Fragment, type ReactNode } from 'react';

// A small Markdown renderer for the markdown field's preview. It builds
// React elements, never an HTML string, so nothing in the content can
// inject markup or script: raw HTML shows as text. It covers the common
// subset (headings, paragraphs, lists, quotes, code, rules, emphasis,
// links); the site's own renderer decides how the content finally looks.

const LINK_PROTOCOLS = new Set(['http:', 'https:', 'mailto:']);

// Any base with an allowed protocol will do: it only lets a relative link parse.
const LINK_BASE = 'https://relative.invalid/';

/**
 * The link to show, or undefined for one the preview shows as plain text.
 * The URL parser decides the protocol, as the browser will, and only the
 * protocols listed above pass. Browsers drop some control characters from
 * a URL, so a link that holds any is refused.
 */
function safeHref(url: string): string | undefined {
    const trimmed = url.trim();
    if (/[\u0000-\u001f\u007f-\u009f]/.test(trimmed)) {
        return undefined;
    }
    try {
        return LINK_PROTOCOLS.has(new URL(trimmed, LINK_BASE).protocol) ? trimmed : undefined;
    } catch {
        return undefined;
    }
}

// One alternation in priority order: code, image, link, strong, emphasis.
const INLINE = /(`+)([\s\S]*?[^`])\1(?!`)|!\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)|\[([^\]]+)\]\(([^)\s]+)(?:\s+"[^"]*")?\)|(\*\*|__)(?=\S)([\s\S]*?\S)\7|(\*|_)(?=\S)([\s\S]*?\S)\9/g;

function inline(text: string, key = 'i'): ReactNode[] {
    const out: ReactNode[] = [];
    let last = 0;
    let n = 0;
    for (const m of text.matchAll(INLINE)) {
        const index = m.index ?? 0;
        if (index > last) {
            out.push(text.slice(last, index));
        }
        const k = `${key}-${n++}`;
        if (m[1]) {
            out.push(<code key={k}>{m[2]}</code>);
        } else if (m[4] !== undefined) {
            out.push(
                <span key={k} className="text-muted">
                    [image: {m[3] || m[4]}]
                </span>,
            );
        } else if (m[6] !== undefined) {
            const href = safeHref(m[6]);
            out.push(
                href ? (
                    <a key={k} href={href} target="_blank" rel="noopener noreferrer nofollow">
                        {inline(m[5], k)}
                    </a>
                ) : (
                    <Fragment key={k}>{inline(m[5], k)}</Fragment>
                ),
            );
        } else if (m[7]) {
            out.push(<strong key={k}>{inline(m[8], k)}</strong>);
        } else if (m[9]) {
            out.push(<em key={k}>{inline(m[10], k)}</em>);
        }
        last = index + m[0].length;
    }
    if (last < text.length) {
        out.push(text.slice(last));
    }

    return out;
}

type ListItem = string[];

export function renderMarkdown(source: string): ReactNode {
    const lines = source.replace(/\r\n?/g, '\n').split('\n');
    const blocks: ReactNode[] = [];
    let i = 0;
    const key = () => `b${blocks.length}`;

    while (i < lines.length) {
        const line = lines[i];

        if (line.trim() === '') {
            i++;
            continue;
        }

        const fence = line.match(/^\s*(```|~~~)/);
        if (fence) {
            const code: string[] = [];
            i++;
            while (i < lines.length && !lines[i].trim().startsWith(fence[1])) {
                code.push(lines[i++]);
            }
            i++;
            blocks.push(
                <pre key={key()}>
                    <code>{code.join('\n')}</code>
                </pre>,
            );
            continue;
        }

        const heading = line.match(/^(#{1,6})\s+(.*?)\s*#*\s*$/);
        if (heading) {
            const Tag = `h${heading[1].length}` as 'h1';
            blocks.push(<Tag key={key()}>{inline(heading[2])}</Tag>);
            i++;
            continue;
        }

        if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(line)) {
            blocks.push(<hr key={key()} />);
            i++;
            continue;
        }

        if (/^\s*>/.test(line)) {
            const quote: string[] = [];
            while (i < lines.length && /^\s*>/.test(lines[i])) {
                quote.push(lines[i++].replace(/^\s*>\s?/, ''));
            }
            blocks.push(<blockquote key={key()}>{renderMarkdown(quote.join('\n'))}</blockquote>);
            continue;
        }

        const listMatch = line.match(/^\s*([-*+]|\d+[.)])\s+/);
        if (listMatch) {
            const ordered = /\d/.test(listMatch[1]);
            const marker = ordered ? /^\s*\d+[.)]\s+/ : /^\s*[-*+]\s+/;
            const items: ListItem[] = [];
            while (i < lines.length && lines[i].trim() !== '') {
                if (marker.test(lines[i])) {
                    items.push([lines[i].replace(marker, '')]);
                } else if (items.length > 0) {
                    items[items.length - 1].push(lines[i].trim());
                }
                i++;
            }
            const children = items.map((item, n) => <li key={n}>{inline(item.join(' '), `l${n}`)}</li>);
            blocks.push(ordered ? <ol key={key()}>{children}</ol> : <ul key={key()}>{children}</ul>);
            continue;
        }

        const paragraph: string[] = [];
        while (
            i < lines.length &&
            lines[i].trim() !== '' &&
            !/^\s*(#{1,6}\s|>|```|~~~|[-*+]\s|\d+[.)]\s)/.test(lines[i])
        ) {
            paragraph.push(lines[i++].trim());
        }
        if (paragraph.length === 0) {
            // A line no block rule took; show it as a paragraph.
            paragraph.push(lines[i++].trim());
        }
        blocks.push(<p key={key()}>{inline(paragraph.join(' '))}</p>);
    }

    return blocks;
}
