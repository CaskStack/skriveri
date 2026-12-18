export type MenuItem = {
    label?: string;
    entry?: string;
    url?: string;
    data?: Record<string, unknown>;
    children?: MenuItem[];
};

// A preorder list keeps focus and field state on the same React element
// when an item changes parents. The server only sees the nested tree.
export type MenuRow = {
    id: number;
    depth: number;
    label: string;
    entry: string;
    url: string;
    target: 'entry' | 'url';
    extra: string;
};

export const maxItems = 500;

export function rowsFrom(items: MenuItem[]): MenuRow[] {
    const rows: MenuRow[] = [];
    function visit(items: MenuItem[], depth: number) {
        for (const item of items) {
            rows.push({
                id: rows.length, depth,
                label: item.label ?? '', entry: item.entry ?? '', url: item.url ?? '',
                target: item.entry ? 'entry' : 'url',
                extra: item.data ? JSON.stringify(item.data, null, 2) : '',
            });
            if (item.children) visit(item.children, depth + 1);
        }
    }
    visit(items, 1);
    return rows;
}

// lenient keeps extra fields that are not valid JSON as their text, for
// showing a draft; a save sends only valid rows.
export function itemsFrom(rows: MenuRow[], lenient = false): MenuItem[] {
    const roots: MenuItem[] = [];
    const ancestors: MenuItem[] = [];
    for (const row of rows) {
        const item: MenuItem = row.target === 'entry' ? { entry: row.entry } : { url: row.url.trim() };
        if (row.label.trim()) item.label = row.label.trim();
        if (row.extra.trim()) item.data = lenient ? parseOrText(row.extra) : JSON.parse(row.extra);
        const siblings = row.depth === 1 ? roots : (ancestors[row.depth - 2].children ??= []);
        siblings.push(item);
        ancestors[row.depth - 1] = item;
    }
    return roots;
}

function parseOrText(text: string) {
    try {
        return JSON.parse(text);
    } catch {
        return text;
    }
}

export function problem(row: MenuRow): string | undefined {
    if (row.target === 'url' && (!row.label.trim() || !row.url.trim())) return 'Enter both a label and a URL.';
    if (row.target === 'entry' && !row.entry) return 'Choose an entry.';
    if (!row.extra.trim()) return;
    try {
        const value = JSON.parse(row.extra, (_, value) => {
            if (typeof value === 'number' && (!Number.isFinite(value) || (Number.isInteger(value) && !Number.isSafeInteger(value)))) {
                throw new RangeError();
            }
            return value;
        });
        if (value && typeof value === 'object' && !Array.isArray(value)) return;
    } catch (error) {
        if (error instanceof RangeError) return 'Use quotes around numbers too large to store exactly.';
    }
    return 'Enter a JSON object for extra fields or leave them empty.';
}
