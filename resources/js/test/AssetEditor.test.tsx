import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AssetEditor } from '../components/AssetEditor';
import { AssetThumb } from '../components/AssetThumb';
import { ApiError } from '../lib/api';
import type { Asset } from '../types';

const permissions = vi.hoisted(() => ({ upload: true, delete: true, folders: true }));
vi.mock('../lib/can', () => ({ useCan: () => ({ assets: permissions }) }));
vi.mock('../components/Flash', () => ({ showFlash: vi.fn() }));

const file: Asset = {
    path: 'lake.png', name: 'lake.png', dir: '', kind: 'image', mime: 'image/png',
    size: 2048, url: '/storage/lake.png', modified_at: '2026-12-15T00:00:00Z',
    alt: 'Mountain lake', caption: 'June',
};

function editor() {
    const api = {
        metadata: vi.fn().mockResolvedValue({ ...file, caption: '' }),
        move: vi.fn().mockResolvedValue({ ...file, path: 'snow.png' }),
    };
    const onChange = vi.fn();
    render(<AssetEditor asset={file} api={api} onChange={onChange} onBusy={vi.fn()} />);
    return { api, onChange, user: userEvent.setup() };
}

beforeEach(() => { Object.assign(permissions, { upload: true, delete: true, folders: true }); });
afterEach(() => vi.unstubAllGlobals());

describe('Asset details', () => {
    it('saves both fields together and keeps the path unchanged until details are saved', async () => {
        const { user, api, onChange } = editor();
        const save = screen.getByRole('button', { name: 'Save details' });
        expect(save).toBeDisabled();
        await user.clear(screen.getByLabelText('Caption'));
        await user.type(screen.getByLabelText('New path'), 'x');
        expect(screen.getByRole('button', { name: 'Move file' })).toBeDisabled();
        await user.click(save);
        expect(api.metadata).toHaveBeenCalledWith('lake.png', 'Mountain lake', '');
        expect(onChange).toHaveBeenCalledWith({ ...file, caption: '' });
    });

    it('keeps the requested name after a rejected move and accepts a correction', async () => {
        const { user, api, onChange } = editor();
        api.move.mockRejectedValueOnce(new ApiError(422, 'File exists.'));
        const path = screen.getByLabelText('New path');
        const move = screen.getByRole('button', { name: 'Move file' });
        await user.clear(path);
        await user.type(path, 'taken.png');
        await user.click(move);
        expect(await screen.findByRole('alert')).toHaveTextContent('File exists.');
        expect(path).toHaveValue('taken.png');
        expect(onChange).not.toHaveBeenCalled();
        await user.clear(path);
        await user.type(path, 'snow.png');
        await user.click(move);
        expect(api.move).toHaveBeenLastCalledWith('lake.png', 'snow.png');
        expect(onChange).toHaveBeenCalledWith({ ...file, path: 'snow.png' });
    });

    it('allows renames but blocks a change of folder without folder permission', async () => {
        permissions.folders = false;
        const { user } = editor();
        const path = screen.getByLabelText('New path');
        const move = screen.getByRole('button', { name: 'Move file' });
        await user.clear(path);
        await user.type(path, 'images/snow.png');
        expect(move).toBeDisabled();
        await user.clear(path);
        await user.type(path, 'snow.png');
        expect(move).toBeEnabled();
    });

    it('shows saved text without editing controls to viewers', () => {
        permissions.upload = false;
        editor();
        expect(screen.getByText('Mountain lake')).toBeVisible();
        expect(screen.getByText('June')).toBeVisible();
        expect(screen.queryByRole('textbox')).toBeNull();
        expect(screen.queryByRole('button')).toBeNull();
    });

    it('defers thumbnails until visible and falls back to the original on image failure', async () => {
        let visible: () => void = () => {};
        vi.stubGlobal('IntersectionObserver', class {
            constructor(cb: (entries: { isIntersecting: boolean }[]) => void) {
                visible = () => cb([{ isIntersecting: true }]);
            }
            observe() {}
            disconnect() {}
        });
        const thumbnail = vi.fn().mockResolvedValue('/thumb.png');
        const view = render(<AssetThumb asset={file} api={{ thumbnail }} />);
        expect(thumbnail).not.toHaveBeenCalled();
        visible();
        await waitFor(() => expect(view.container.querySelector('img')).toHaveAttribute('src', '/thumb.png'));
        fireEvent.error(view.container.querySelector('img')!);
        expect(view.container.querySelector('img')).toHaveAttribute('src', file.url);
    });
});
