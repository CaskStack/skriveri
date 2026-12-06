// Dates arrive as RFC 3339 strings in UTC and are shown in the browser's
// locale. An entry date at midnight UTC is a calendar date without a time
// of day: it is shown and edited as that date in every time zone, never
// converted through local time.

const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' });
const utcDateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeZone: 'UTC' });
const dateTimeFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });
const relativeFormat = new Intl.RelativeTimeFormat(undefined, { numeric: 'auto' });

function parse(value: string | null | undefined): Date | null {
    if (!value) {
        return null;
    }
    const date = new Date(value);

    return Number.isNaN(date.getTime()) ? null : date;
}

/** Whether value is midnight UTC: a date without a time of day. */
export function isDateOnly(value: string | null | undefined): boolean {
    const date = parse(value);

    return date !== null && date.getUTCHours() === 0 && date.getUTCMinutes() === 0 && date.getUTCSeconds() === 0 && date.getUTCMilliseconds() === 0;
}

/** The date of value: its calendar date when it has no time of day, else its local date. */
export function formatDate(value: string | null | undefined): string {
    const date = parse(value);
    if (!date) {
        return '';
    }

    return isDateOnly(value) ? utcDateFormat.format(date) : dateFormat.format(date);
}

export function formatDateTime(value: string | null | undefined): string {
    const date = parse(value);

    return date ? dateTimeFormat.format(date) : '';
}

/** An entry date: the calendar date alone, or the local date and time. */
export function formatEntryDate(value: string | null | undefined): string {
    return isDateOnly(value) ? formatDate(value) : formatDateTime(value);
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

/** The value for an <input type="date"> showing value's calendar date in UTC. */
export function toDateInput(value: string | null | undefined): string {
    const date = parse(value);
    if (!date) {
        return '';
    }

    return `${date.getUTCFullYear()}-${pad(date.getUTCMonth() + 1)}-${pad(date.getUTCDate())}`;
}

/** The date of an <input type="date"> value at midnight UTC, as RFC 3339. */
export function fromDateInput(value: string): string | null {
    return /^\d{4}-\d{2}-\d{2}$/.test(value) ? `${value}T00:00:00Z` : null;
}

/**
 * Today's date at midnight UTC: the browser's local date, or the date in
 * UTC when that is earlier. A date-only entry date is midnight UTC, so the
 * local date east of UTC, before midnight UTC, would still be in the future
 * and a new published entry would be scheduled rather than shown.
 */
export function today(now = new Date()): string {
    const local = `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
    const utc = `${now.getUTCFullYear()}-${pad(now.getUTCMonth() + 1)}-${pad(now.getUTCDate())}`;

    return `${local < utc ? local : utc}T00:00:00Z`;
}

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

/** The browser's time zone, such as "America/New_York (GMT-4)", to label times with. */
export function timeZoneLabel(at = new Date()): string {
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    const offset = new Intl.DateTimeFormat('en-US', { timeZone: zone, timeZoneName: 'shortOffset' })
        .formatToParts(at)
        .find((part) => part.type === 'timeZoneName')?.value;

    return offset && zone ? `${zone} (${offset})` : (zone ?? offset ?? 'local time');
}
