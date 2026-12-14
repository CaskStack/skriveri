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

export const maxDepth = 8;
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

export function itemsFrom(rows: MenuRow[]): MenuItem[] {
    const roots: MenuItem[] = [];
    const ancestors: MenuItem[] = [];
    for (const row of rows) {
        const item: MenuItem = row.target === 'entry' ? { entry: row.entry } : { url: row.url.trim() };
        if (row.label.trim()) item.label = row.label.trim();
        if (row.extra.trim()) item.data = JSON.parse(row.extra);
        const siblings = row.depth === 1 ? roots : (ancestors[row.depth - 2].children ??= []);
        siblings.push(item);
        ancestors[row.depth - 1] = item;
    }
    return roots;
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

export function afterBranch(rows: MenuRow[], index: number) {
    let end = index + 1;
    while (end < rows.length && rows[end].depth > rows[index].depth) end++;
    return end;
}

export type Move = 'up' | 'down' | 'indent' | 'outdent' | { at: number; after: boolean };

/** Move the whole branch. A drop before or after a row adopts its level. */
function placement(rows: MenuRow[], index: number, action: Move) {
    const row = rows[index];
    const end = afterBranch(rows, index);
    let destination = index;
    let depth = row.depth;
    if (typeof action === 'object') {
        if (action.at >= index && action.at < end) return null;
        destination = action.after ? afterBranch(rows, action.at) : action.at;
        depth = rows[action.at].depth;
    } else if (action === 'up' || action === 'indent') {
        let previous = index - 1;
        while (previous >= 0 && rows[previous].depth > depth) previous--;
        if (previous < 0 || rows[previous].depth !== depth) return null;
        if (action === 'up') destination = previous;
        else depth++;
    } else if (action === 'down') {
        if (rows[end]?.depth !== depth) return null;
        destination = afterBranch(rows, end);
    } else {
        if (depth === 1) return null;
        depth--;
        destination = end;
        while (destination < rows.length && rows[destination].depth > depth) destination++;
    }
    const delta = depth - row.depth;
    for (let i = index; i < end; i++) {
        if (rows[i].depth + delta > maxDepth) return null;
    }
    return { end, destination, delta };
}

export function canMove(rows: MenuRow[], index: number, action: Move) {
    return placement(rows, index, action) !== null;
}

export function move(rows: MenuRow[], index: number, action: Move): MenuRow[] {
    const plan = placement(rows, index, action);
    if (!plan) return rows;
    const { end, delta } = plan;
    let destination = plan.destination;
    const branch = rows.slice(index, end);
    const next = rows.slice();
    next.splice(index, branch.length);
    if (destination >= end) destination -= branch.length;
    next.splice(destination, 0, ...branch.map((child) => ({ ...child, depth: child.depth + delta })));
    return next;
}
