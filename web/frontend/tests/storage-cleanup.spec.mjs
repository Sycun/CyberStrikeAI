import { readFileSync } from 'node:fs';
import { test, expect, visit, label, UI_PERMISSIONS } from './fixtures.mjs';

const cleanup = '/api/storage/cleanup';
const status = '/api/storage/status';
const totals = { reclaimable_units: 47, reclaimable_bytes: 4700 };
const summary = {
    totals, categories: [
        { key: 'chat_uploads', enabled: true, reclaimable_units: 3, reclaimable_bytes: 300 },
        { key: 'workspace', enabled: false, reclaimable_units: 44, reclaimable_bytes: 4400 }
    ]
};
const finished = { dry_run: false, totals: { removed_units: 3, freed_bytes: 300, errors: 0 }, categories: [] };

async function open(page, mockApi, lang = 'zh-CN', failed = false) {
    const copy = JSON.parse(readFileSync(new URL(`../../static/i18n/${lang}.json`, import.meta.url), 'utf8'));
    await page.addInitScript(value => localStorage.setItem('csai_lang', value), lang);
    mockApi.respond('GET', '/api/storage/meta', { json: {
        auto_clean: false, interval_minutes: 60, active_grace_hours: 24, orphan_grace_days: 1,
        categories: summary.categories.map(item => ({ ...item, retention_days: 30 }))
    } });
    if (failed) mockApi.fail('GET', status, 'Status unavailable');
    else mockApi.respond('GET', status, { json: summary });
    const main = await visit(page, 'settings?section=storage');
    const clean = main.getByRole('button', { name: copy.settingsStorage.cleanNow, exact: true });
    const preview = main.getByRole('button', { name: copy.settingsStorage.preview, exact: true });
    const dialog = page.getByRole('dialog');
    const confirm = dialog.getByRole('button', { name: copy.settingsStorage.cleanNow, exact: true });
    await expect(clean).toBeVisible();
    return { main, clean, preview, dialog, confirm, copy };
}

test('storage cleanup is unavailable to a read-only user', async ({page, mockApi}) => {
    const { clean, preview } = await open(page, mockApi);
    await expect(clean).toBeDisabled();
    await expect(preview).toBeDisabled();
    expect(mockApi.writes()).toEqual([]);
});

test.describe('storage confirmation', () => {
    test.use({ appPermissions: [...UI_PERMISSIONS, 'storage:write'] });

    for (const lang of ['zh-CN', 'en-US', 'ru-RU', 'ar-SA']) {
        test(`cancel and Escape keep enabled-only estimate read-only in ${lang}`, async ({ page, mockApi }) => {
            const { clean, dialog, copy } = await open(page, mockApi, lang);
            await clean.click();
            await expect(dialog).toContainText('300 B');
            await expect(dialog).toContainText(/[（(][3٣]\s/);
            await expect(dialog).not.toContainText(/47|٤٧|[{}]/);
            await dialog.getByRole('button', { name: copy.common.cancel, exact: true }).click();
            await expect(dialog).toHaveCount(0);
            await clean.click();
            await page.keyboard.press('Escape');
            await expect(dialog).toHaveCount(0);
            expect(mockApi.writes()).toEqual([]);
        });
    }

    test('a missing estimate blocks confirmation until a successful refresh', async ({ page, mockApi }) => {
        const { main, clean } = await open(page, mockApi, 'zh-CN', true);
        await expect(clean).toBeDisabled();
        mockApi.respond('GET', status, { json: summary });
        await main.getByRole('button', { name: label('settingsStorage.refresh') }).click();
        await expect(clean).toBeEnabled();
        await expect(main.getByText('Status unavailable')).toHaveCount(0);
        expect(mockApi.writes()).toEqual([]);
    });

    test('preview never sends a confirmation', async ({ page, mockApi }) => {
        const { main, preview } = await open(page, mockApi);
        mockApi.respond('POST', cleanup, { json: { dry_run: true, totals: { reclaimable_units: 3 } } });
        await preview.click();
        await expect(main.getByText(label('settingsStorage.previewTitle'), { exact: true })).toBeVisible();
        expect(mockApi.writes().map(call => call.body)).toEqual([{ dry_run: true }]);
    });

    test('a failed status refresh keeps the receipt and retries only the read', async ({ page, mockApi }) => {
        const { main, clean, dialog, confirm } = await open(page, mockApi);
        mockApi.respond('POST', cleanup, () => {
            mockApi.fail('GET', status, 'Status unavailable');
            return { json: finished };
        });
        await clean.click();
        await expect(dialog).toBeVisible();
        expect(mockApi.writes()).toEqual([]);
        await confirm.click();
        await expect(main.getByText(label('settingsStorage.rescanFailed'), { exact: true })).toBeVisible();
        await expect(main.getByText(label('settingsStorage.cleanDone'), { exact: true })).toBeVisible();
        await expect(clean).toBeDisabled();
        mockApi.respond('GET', status, { json: summary });
        await main.getByRole('button', { name: label('settingsStorage.refresh') }).click();
        await expect(main.getByText(label('settingsStorage.rescanFailed'), { exact: true })).toHaveCount(0);
        expect(mockApi.writes().map(call => call.body)).toEqual([{ dry_run: false, confirm: true }]);
    });

    test('a partial result is not displayed as complete success', async ({page, mockApi}) => {
        const { main, clean, confirm } = await open(page, mockApi);
        mockApi.respond('POST', cleanup, { json: { ...finished, totals: { removed_units: 1, errors: 1 } } });
        await clean.click();
        await confirm.click();
        await expect(main.getByText(label('settingsStorage.cleanupPartial'), { exact: true })).toBeVisible();
        await expect(page.getByText(label('settingsStorage.cleanDone'), { exact: true })).toHaveCount(0);
        expect(mockApi.writes()).toHaveLength(1);
    });

    test('a lost response leaves the outcome unknown without automatic replay', async ({page, mockApi}) => {
        const { main, clean, confirm } = await open(page, mockApi);
        let posts = 0;
        await page.route('**/api/storage/cleanup', route => {
            posts++;
            return route.abort('failed');
        });
        await clean.click();
        await confirm.click();
        await expect(main.getByText(label('settingsStorage.cleanupUnknown'), { exact: true })).toBeVisible();
        await expect(clean).toBeDisabled();
        await main.getByRole('button', { name: label('settingsStorage.refresh') }).click();
        expect(posts).toBe(1);
        await expect(clean).toBeEnabled();
        await expect(main.getByText(label('settingsStorage.cleanDone'), { exact: true })).toHaveCount(0);
    });
});
