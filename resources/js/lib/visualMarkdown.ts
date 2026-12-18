import { Schema, type Node as DocNode, type Mark } from 'prosemirror-model';

// Deliberately small editing vocabulary. Markdown is still the storage format.
// Both boundaries require an exact round trip. No HTML parser or HTML export.
export const schema = new Schema({
    nodes: {
        doc: { content: 'block+' },
        paragraph: { group: 'block', content: 'text*', toDOM: () => ['p', 0], parseDOM: [{ tag: 'p' }] },
        heading: {
            group: 'block', content: 'text*', attrs: { level: { default: 2 } },
            toDOM: n => ['h' + n.attrs.level, 0],
            parseDOM: [1, 2, 3, 4, 5, 6].map(level => ({ tag: 'h' + level, attrs: { level } })),
        },
        quote: { group: 'block', content: 'text*', toDOM: () => ['blockquote', 0], parseDOM: [{ tag: 'blockquote' }] },
        bullet: { group: 'block', content: 'item+', toDOM: () => ['ul', 0], parseDOM: [{ tag: 'ul' }] },
        ordered: { group: 'block', content: 'item+', toDOM: () => ['ol', 0], parseDOM: [{ tag: 'ol' }] },
        item: { content: 'paragraph', toDOM: () => ['li', 0], parseDOM: [{ tag: 'li' }] },
        text: { group: 'inline' },
    },
    marks: {
        strong: { toDOM: () => ['strong', 0], parseDOM: [{ tag: 'strong' }, { tag: 'b' }] },
        em: { toDOM: () => ['em', 0], parseDOM: [{ tag: 'em' }, { tag: 'i' }] },
        link: {
            attrs: { href: {} }, inclusive: false,
            toDOM: m => ['a', { href: m.attrs.href }, 0],
            parseDOM: [{ tag: 'a[href]', getAttrs: el => {
                const href = el.getAttribute('href') ?? '';
                return safeLink(href) ? { href } : false;
            } }],
        },
    },
});

export function safeLink(url: string): boolean {
    if (!url || /[\s\u0000-\u001f\u007f\\()<>"'`\[\]]/.test(url)) return false;
    if (/^(?:\/(?!\/)|#.)/.test(url)) return true;
    if (!/^https?:\/\/[^/]/i.test(url)) return false;
    try {
        const parsed = new URL(url);
        return !parsed.username && !parsed.password;
    } catch {
        return false;
    }
}

function escapeText(text: string): string {
    return text.replace(/[\\*_\[\]<>`~]|&(?=#?\w+;)/g, '\\$&');
}

function inline(node: DocNode): string {
    let out = '';
    node.forEach(child => {
        let text = escapeText(child.text ?? '');
        for (const mark of child.marks) {
            if (mark.type === schema.marks.link) text = '[' + text + '](' + mark.attrs.href + ')';
            if (mark.type === schema.marks.em) text = '*' + text + '*';
            if (mark.type === schema.marks.strong) text = '**' + text + '**';
        }
        out += text;
    });
    // Avoid creating a list, quote, rule or heading by typing ordinary text.
    return out.replace(/^([#+-])(?=\s|#|--|$)/, '\\$1').replace(/^(\d{1,9})([.)])(?=\s|$)/, '$1\\$2');
}

export function serialize(doc: DocNode): string {
    const blocks: string[] = [];
    doc.forEach(node => {
        if (node.type === schema.nodes.bullet || node.type === schema.nodes.ordered) {
            const items: string[] = [];
            node.forEach((item, _, i) => items.push((node.type === schema.nodes.bullet ? '- ' : (i + 1) + '. ') + inline(item.firstChild!)));
            blocks.push(items.join('\n'));
        } else {
            const prefix = node.type === schema.nodes.heading ? '#'.repeat(node.attrs.level) + ' ' :
                node.type === schema.nodes.quote ? '> ' : '';
            blocks.push(prefix + inline(node));
        }
    });
    return blocks.join('\n\n');
}

function spans(line: string): DocNode[] {
    const result: DocNode[] = [];
    let plain = '';
    function flush() {
        if (plain) result.push(schema.text(plain));
        plain = '';
    }
    // CommonMark flanking rules: a delimiter run next to punctuation only opens or closes
    // emphasis when the other side is whitespace or punctuation, as the site's renderer applies them.
    const punct = /[\p{P}\p{S}]/u;
    const blank = /^$|\s/u;
    const edge = (text: string, at: number) => (at < 0 || at >= text.length ? '' : String.fromCodePoint(text.codePointAt(at)!));
    const flanks = (match: RegExpMatchArray) => {
        const start = match.index!;
        const end = start + match[0].length;
        const before = Array.from(line.slice(0, start)).pop() ?? '';
        const after = edge(line, end);
        const [first] = match[5];
        const last = Array.from(match[5]).pop()!;
        const opens = !punct.test(first) || blank.test(before) || punct.test(before);
        const closes = !punct.test(last) || blank.test(after) || punct.test(after);
        return opens && closes;
    };
    const token = /\\([\\*_\[\]<>`~&#+.)-])|(?<!!)\[([^\[\]\\]+)\]\(([^()\s]+)\)|(\*{1,3})((?:[^*\\]|\\.)+)\4|[\s\S]/gy;
    for (const match of line.matchAll(token)) {
        if (match[2] && safeLink(match[3])) {
            flush();
            result.push(schema.text(match[2], [schema.mark('link', { href: match[3] })]));
        } else if (match[4] && match[5].trim() === match[5] && flanks(match)) {
            flush();
            const marks: Mark[] = [];
            if (match[4].length >= 2) marks.push(schema.mark('strong'));
            if (match[4].length !== 2) marks.push(schema.mark('em'));
            result.push(schema.text(match[5].replace(/\\(.)/g, '$1'), marks));
        } else {
            plain += match[1] ?? match[0];
        }
    }
    flush();
    return result;
}

export function parseVisual(source: string): DocNode | null {
    const blocks: DocNode[] = [];
    for (const chunk of source.split('\n\n')) {
        if (/^(?:- |\d+\. )/.test(chunk)) {
            const items: DocNode[] = [];
            const bullet = chunk.startsWith('- ');
            for (const line of chunk.split('\n')) {
                const marker = bullet ? '- ' : (items.length + 1) + '. ';
                if (!line.startsWith(marker) || !line.slice(marker.length).trim()) return null;
                items.push(schema.node('item', null, schema.node('paragraph', null, spans(line.slice(marker.length)))));
            }
            blocks.push(schema.node(bullet ? 'bullet' : 'ordered', null, items));
            continue;
        }
        if (chunk.includes('\n') || chunk !== chunk.trim() || (!chunk && source)) return null;
        const heading = /^(#{1,6}) (.+)$/.exec(chunk);
        if (heading) blocks.push(schema.node('heading', { level: heading[1].length }, spans(heading[2])));
        else if (chunk.startsWith('> ')) blocks.push(schema.node('quote', null, spans(chunk.slice(2))));
        else blocks.push(schema.node('paragraph', null, spans(chunk)));
    }
    const doc = schema.node('doc', null, blocks);
    return serialize(doc) === source ? doc : null;
}
