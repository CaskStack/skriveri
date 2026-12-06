// Dates arrive as RFC 3339 strings and are shown in the browser's locale.

const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' });
const dateTimeFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });
const relativeFormat = new Intl.RelativeTimeFormat(undefined, { numeric: 'auto' });

function parse(value: string | null | undefined): Date | null {
    if (!value) {
        return null;
    }
    const date = new Date(value);

    return Number.isNaN(date.getTime()) ? null : date;
}

export function formatDate(value: string | null | undefined): string {
    const date = parse(value);

    return date ? dateFormat.format(date) : '';
}

export function formatDateTime(value: string | null | undefined): string {
    const date = parse(value);

    return date ? dateTimeFormat.format(date) : '';
}

/** "3 hours ago", "yesterday"; falls back to the date after a month. */
export function formatRelative(value: string | null | undefined, now = new Date()): string {
    const date = parse(value);
    if (!date) {
        return '';
    }
    const seconds = Math.round((date.getTime() - now.getTime()) / 1000);
    const abs = Math.abs(seconds);
    if (abs < 45) {
        return 'just now';
    }
    if (abs < 3600) {
        return relativeFormat.format(Math.round(seconds / 60), 'minute');
    }
    if (abs < 86400) {
        return relativeFormat.format(Math.round(seconds / 3600), 'hour');
    }
    if (abs < 86400 * 30) {
        return relativeFormat.format(Math.round(seconds / 86400), 'day');
    }

    return dateFormat.format(date);
}

const pad = (n: number) => String(n).padStart(2, '0');

/** The value for an <input type="datetime-local"> showing value in local time. */
export function toLocalInput(value: string | null | undefined): string {
    const date = parse(value);
    if (!date) {
        return '';
    }

    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

/** An RFC 3339 string with the local offset for a datetime-local value. */
export function fromLocalInput(value: string): string | null {
    if (value === '') {
        return null;
    }
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) {
        return null;
    }
    const offset = -date.getTimezoneOffset();
    const sign = offset >= 0 ? '+' : '-';
    const zone = `${sign}${pad(Math.floor(Math.abs(offset) / 60))}:${pad(Math.abs(offset) % 60)}`;

    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}${zone}`;
}
