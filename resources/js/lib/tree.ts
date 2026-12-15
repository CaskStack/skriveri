// Both editors move contiguous branches in preorder. Menus default to
// eight levels. The collection tree passes its own limit.
type TreeRow = { depth: number };

export const controls = [
    ['up', 'Move up', 'arrowUp'],
    ['down', 'Move down', 'arrowDown'],
    ['outdent', 'Outdent', 'arrowLeft'],
    ['indent', 'Indent', 'arrowRight'],
] as const;

export function afterBranch(rows: TreeRow[], index: number) {
    let end = index + 1;
    while (end < rows.length && rows[end].depth > rows[index].depth) end++;
    return end;
}

export type Move = 'up' | 'down' | 'indent' | 'outdent' | { at: number; after: boolean };

/** Move the whole branch. A drop before or after a row adopts its level. */
function placement(rows: TreeRow[], index: number, action: Move, maxDepth = 8) {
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

export function canMove(rows: TreeRow[], index: number, action: Move, maxDepth = 8) {
    return placement(rows, index, action, maxDepth) !== null;
}

export function move<T extends TreeRow>(rows: T[], index: number, action: Move, maxDepth = 8): T[] {
    const plan = placement(rows, index, action, maxDepth);
    if (!plan) return rows;
    const { end, delta } = plan;
    let destination = plan.destination;
    const branch = rows.slice(index, end);
    const next = rows.slice();
    next.splice(index, branch.length);
    if (destination >= end) destination -= branch.length;
    return next.slice(0, destination).concat(
        branch.map((child) => ({ ...child, depth: child.depth + delta })),
        next.slice(destination),
    );
}
