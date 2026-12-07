/** Turns a title into a URL slug: "Hello, Wörld!" becomes "hello-world". */
export function slugify(value: string): string {
    return value
        .normalize('NFKD')
        .replace(/[̀-ͯ]/g, '')
        .replace(/æ/gi, 'ae')
        .replace(/ø/gi, 'o')
        .replace(/å/gi, 'a')
        .replace(/ß/g, 'ss')
        .toLowerCase()
        .replace(/['’]/g, '')
        .replace(/[^a-z0-9]+/g, '-')
        .replace(/^-+|-+$/g, '');
}
