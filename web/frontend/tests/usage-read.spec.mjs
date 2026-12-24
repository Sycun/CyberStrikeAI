import { test, expect, visit, label } from './fixtures.mjs';

test('usage counters distinguish missing data, zero and a later denial', async ({ page, mockApi }) => {
    let denied = false;
    mockApi.respond('GET', '/api/usage/tokens', () => denied
        ? { status: 403, json: { error: 'Read access revoked' } }
        : { json: {
            summary: { totalTokens: 321, promptTokens: 0, completionTokens: null, cachedTokens: null },
            recent: [], byModel: [], byDay: []
        } });
    const main = await visit(page, 'settings?section=token-usage');
    const grid = main.locator('.cs-stat-grid .cs-stat-value');
    await expect(grid.nth(0)).toHaveText('321');
    await expect(grid.nth(1)).toHaveText('0');
    await expect(grid.nth(2)).toHaveText('—');
    await expect(grid.nth(3)).toHaveText('—');
    denied = true;
    await main.getByRole('button', { name: label('common.refresh') }).click();
    await expect(main.getByText('Read access revoked', { exact: true })).toBeVisible();
    await expect(grid).toHaveCount(0);
    await expect(main).not.toContainText('321');
    expect(mockApi.writes()).toEqual([]);
});
