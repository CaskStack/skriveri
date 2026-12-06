import type { SelectOption } from '../types';

export function asString(value: unknown): string {
    return typeof value === 'string' ? value : value === null || value === undefined ? '' : String(value);
}

export function asStrings(value: unknown): string[] {
    return Array.isArray(value) ? value.filter((v): v is string => typeof v === 'string') : [];
}

export function configString(config: Record<string, unknown>, key: string): string | undefined {
    const value = config[key];

    return typeof value === 'string' ? value : undefined;
}

export function configNumber(config: Record<string, unknown>, key: string): number | undefined {
    const value = config[key];

    return typeof value === 'number' && Number.isFinite(value) ? value : undefined;
}

/** config.options as a list, accepting {value,label} objects or plain strings. */
export function selectOptions(config: Record<string, unknown>): SelectOption[] {
    const raw = config.options;
    if (!Array.isArray(raw)) {
        return [];
    }

    return raw.flatMap((option): SelectOption[] => {
        if (typeof option === 'string') {
            return [{ value: option, label: option }];
        }
        if (option && typeof option === 'object' && 'value' in option) {
            const value = String((option as { value: unknown }).value);
            const label = (option as { label?: unknown }).label;

            return [{ value, label: typeof label === 'string' && label !== '' ? label : value }];
        }

        return [];
    });
}
