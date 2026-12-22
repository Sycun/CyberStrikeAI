import { test, expect, visit, label, UI_PERMISSIONS } from './fixtures.mjs';

const meta = '/api/storage/meta';
const current = {
    auto_clean: false, interval_minutes: 60, active_grace_hours: 24, orphan_grace_days: 1,
    categories: [{ key: 'chat_uploads', enabled: true, retention_days: 10 }]
};

async function fixture(page, mockApi) {
    mockApi.respond('GET', meta, { json: current });
    mockApi.respond('GET', '/api/storage/status', { json: { categories: [] } });
    const main = await visit(page, 'settings?section=storage');
    const interval = main.locator('.settings-policy-grid input[type="text"]').first();
    const save = main.getByRole('button', { name: label('settingsStorage.save'), exact: true });
    await expect(interval).toHaveValue('60');
    return { interval, save, main };
}

test('storage policy needs config write permission', async ({ page, mockApi }) => {
    const { interval, save } = await fixture(page, mockApi);
    await expect(interval).toBeDisabled();
    await expect(save).toBeDisabled();
    expect(mockApi.writes()).toEqual([]);
});

test.describe('storage policy save', () => {
    test.use({ appPermissions: [...UI_PERMISSIONS, 'config:write'] });

    test('only changed values are sent and checked on readback', async ({ page, mockApi }) => {
        const { interval, save, main } = await fixture(page, mockApi);
        await interval.fill('3');
        const days = main.getByRole('row').filter({ hasText: label('settingsStorage.cat.chat_uploads') }).getByRole('textbox');
        await days.fill('0');
        mockApi.respond('PUT', '/api/config', () => {
            mockApi.respond('GET', meta, { json: {
                ...current, interval_minutes: 5, active_grace_hours: 12,
                categories: [{ ...current.categories[0], retention_days: 0 }]
            } });
            return { json: {} };
        });
        const sent = page.waitForRequest(req => req.method() === 'PUT' && req.url().endsWith('/api/config'));
        await save.click();
        const request = await sent;
        expect(JSON.parse(request.headers()['x-storage-base'])).toEqual({
            interval_minutes: 60, categories: { chat_uploads: { retention_days: 10 } }
        });
        expect(request.postDataJSON()).toEqual({
            storage: { interval_minutes: 5, categories: { chat_uploads: { retention_days: 0 } } }
        });
        await expect(page.getByText(label('settingsStorage.saved'))).toBeVisible();
        await expect(interval).toHaveValue('5');
        await expect(days).toHaveValue('0');
        expect(mockApi.writes()).toHaveLength(1);
    });

    test('file error leaves the draft and does not show success', async ({ page, mockApi }) => {
        const { interval, save, main } = await fixture(page, mockApi);
        mockApi.fail('PUT', '/api/config', 'Cannot save file');
        await interval.fill('8');
        await save.click();
        await expect(main.getByText('Cannot save file')).toBeVisible();
        await expect(page.getByText(label('settingsStorage.saved'))).toHaveCount(0);
        await expect(interval).toHaveValue('8');
        expect(mockApi.writes()).toHaveLength(1);
    });

    for (const stale of [true, false]) {
        test(`unverified readback only retries GET (stale=${stale})`, async ({ page, mockApi }) => {
            const { interval, save, main } = await fixture(page, mockApi);
            mockApi.respond('PUT', '/api/config', () => {
                if (!stale) mockApi.fail('GET', meta);
                return { json: {} };
            });
            await interval.fill('8');
            await save.click();
            const banner = main.locator('.cs-error-banner').filter({ hasText: label('settingsStorage.unverified') });
            await expect(banner).toBeVisible();
            await expect(page.getByText(label('settingsStorage.saved'))).toHaveCount(0);
            await expect(save).toBeDisabled();
            mockApi.respond('GET', meta, { json: { ...current, interval_minutes: 8 } });
            await banner.getByRole('button').click();
            await expect(banner).toHaveCount(0);
            await expect(interval).toHaveValue('8');
            expect(mockApi.writes()).toHaveLength(1);
        });
    }
});
