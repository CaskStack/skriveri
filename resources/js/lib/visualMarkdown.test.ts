import { expect, it } from 'vitest';
import { parseVisual, safeLink, schema, serialize } from './visualMarkdown';

it.each([
    '', 'Hello, café 🍇', '## Harvest\n\nMeet **Ana** and *Joe*.\n\n> Bring boots.',
    '- First\n- Second\n\n1. North\n2. South', '[Map](/visit#hours) or [Book](https://example.org)',
    '***Both***', '**Wine & food**', '\\<b\\>Text\\</b\\>', '\\# Plain text',
])('keeps supported Markdown byte for byte: %s', source => {
    const doc = parseVisual(source)!;
    expect(doc).toBeTruthy();
    expect(serialize(doc)).toBe(source);
});

it.each(['![Alt](/x.jpg)', '<script>alert(1)</script>', '~~~go\ncode\n~~~', 'A\nB', '  code', '1. A\n4. B',
    'Title\n===', '[Danger](javascript:alert)', '[[unknown]]', 'That  ', 'A\n\n\n\nB',
])('keeps unsupported syntax in the source editor: %s', text => {
    expect(parseVisual(text)).toBeNull();
});

it.each(['javascript:alert(1)', 'data:text/html,abc', '//other.example', '/\\other', '/a\nb', 'https://user@host', 'file:///tmp/a'])('refuses %s', url => {
    expect(safeLink(url)).toBe(false);
});

it('escapes pasted text instead of creating markup', () => {
    const doc = schema.node('doc', null, schema.node('paragraph', null, schema.text('<img> [click](evil) **not bold**')));
    const source = serialize(doc);
    expect(source).not.toContain('<img>');
    expect(parseVisual(source)?.eq(doc)).toBe(true);
});

it.each(['**Note:**text', '**日本語。**次', '*“Quote”*word'])('leaves emphasis the site renders literally in the source editor: %s', source => {
    expect(parseVisual(source)).toBeNull();
});

it.each(['**Note:** text', '(**Note**)', '**日本語。** 次', '*“Quote”* word', 'a **b** c'])('still parses emphasis the site renders: %s', source => {
    expect(serialize(parseVisual(source)!)).toBe(source);
});
