import { afterEach, describe, expect, it, vi } from 'vitest';

import { ApiError, requestJson } from './api';

afterEach(() => {
    vi.unstubAllGlobals();
});

function respond(status: number, body: string, headers: Record<string, string> = {}) {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(body, { status, headers })));
}

async function refusal(): Promise<ApiError> {
    try {
        await requestJson('/cp/assets');
    } catch (error) {
        if (error instanceof ApiError) {
            return error;
        }
        throw error;
    }
    throw new Error('the request succeeded');
}

describe('requestJson', () => {
    it('tells the editor to reload when the CSRF token no longer matches', async () => {
        respond(403, JSON.stringify({ message: 'CSRF token mismatch.' }), { 'X-CSRF-Error': 'token-mismatch' });
        const error = await refusal();
        expect(error.status).toBe(403);
        expect(error.message).toBe('The page has expired. Reload it and try again.');
    });

    it('keeps the message of any other refusal', async () => {
        respond(403, JSON.stringify({ message: 'Editors only.' }));
        expect((await refusal()).message).toBe('Editors only.');
        respond(403, '<html>Forbidden</html>');
        expect((await refusal()).message).toBe('You don’t have permission to do that.');
    });
});
