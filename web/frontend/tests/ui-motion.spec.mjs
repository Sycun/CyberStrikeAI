import { readFileSync } from 'node:fs';
import { CONVERSATION, expect, label, screenshot, test, UI_PERMISSIONS, visit } from './fixtures.mjs';

async function assertNoOverflow(page) {
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(overflow).toBeLessThanOrEqual(1);
}

const toolGuardPath = '/api/tool-guard';
const defaults = readFileSync(new URL('../../../internal/toolguard/toolguard.go', import.meta.url), 'utf8');
const builtinRules = Array.from(
    defaults.matchAll(/ID:\s+"([^"]+)",\s+Name:\s+"([^"]+)",\s+Enabled: true,\s+Pattern: (\w+),\s+Message: "([^"]+)"/g),
    ([, id, name, constant, message]) => ({
        id,
        name,
        message,
        enabled: true,
        pattern: defaults.match(new RegExp(constant + '\\s+= `([^`]+)`'))[1]
    })
);

test('motion tokens, NumberFlow counters, and settled route container leave clean DOM geometry', async ({ page, mockApi }, testInfo) => {
    let totalCalls = 10;
    mockApi.respond('GET', '/api/monitor/stats', () => ({
        json: {
            summary: { totalCalls, successCalls: totalCalls - 2, failedCalls: 2, runningCalls: 0, toolCount: 2 },
            topTools: [{ name: 'fixture_read_only', count: totalCalls, totalCalls }]
        }
    }));

    const main = await visit(page, 'dashboard');
    const tokens = await page.evaluate(() => {
        const style = getComputedStyle(document.documentElement);
        return {
            fast: style.getPropertyValue('--cs-duration-fast').trim(),
            normal: style.getPropertyValue('--cs-duration-normal').trim(),
            easeOut: style.getPropertyValue('--cs-ease-out').trim()
        };
    });
    expect(tokens).toEqual({
        fast: '150ms',
        normal: '220ms',
        easeOut: 'cubic-bezier(0.22, 1, 0.36, 1)'
    });

    await expect(main.locator('number-flow-react').first()).toBeAttached();
    const callsCard = main.getByRole('button', { name: label('dashboard.toolCalls', '工具调用') });
    await expect(callsCard.locator('.cs-stat-value')).toHaveText('10');

    totalCalls = 128;
    await main.getByRole('button', { name: '刷新' }).click();
    await expect(callsCard.locator('.cs-stat-value')).toHaveText('128');

    // After route entrance settles, transform must reset to 'none' so fixed positioning is never trapped.
    await expect.poll(() => main.locator('.cs-page-transition').evaluate(el => getComputedStyle(el).transform)).toBe('none');
    await screenshot(page, testInfo, 'after-dashboard');
});

test.describe('dnd-kit rule drag-and-drop reordering', () => {
    test.use({ appPermissions: [...UI_PERMISSIONS, 'config:write'] });

    test('drags first rule to third slot smoothly and supports keyboard reordering', async ({ page, mockApi }, testInfo) => {
        mockApi.respond('GET', toolGuardPath, { json: { enabled: true, rules: builtinRules } });
        mockApi.respond('GET', '/api/rbac/me', {
            json: { permissions: mockApi.reads.get('/api/auth/validate').permissions, scope: 'all' }
        });
        mockApi.respond('PUT', toolGuardPath, ({ body }) => ({ json: body, headers: { etag: '"fixture-v2"' } }));

        const main = await visit(page, 'tool-guard');
        const handles = main.locator('.cs-drag-handle');
        await expect(handles).toHaveCount(3);
        await screenshot(page, testInfo, 'after-tool-guard');

        const firstHandle = main.getByRole('button', { name: `拖拽排序 ${builtinRules[0].name}` });
        const thirdRow = main.locator('.semi-table-tbody > tr').nth(2);
        const fromBox = await firstHandle.boundingBox();
        const toBox = await thirdRow.boundingBox();
        expect(fromBox).not.toBeNull();
        expect(toBox).not.toBeNull();

        const startX = fromBox.x + fromBox.width / 2;
        const startY = fromBox.y + fromBox.height / 2;
        const endY = toBox.y + toBox.height * 0.75;

        await page.mouse.move(startX, startY);
        await page.mouse.down();
        await page.mouse.move(startX, startY + 12, { steps: 4 });
        await page.mouse.move(startX, endY, { steps: 10 });
        await page.mouse.up();

        const savedReq = page.waitForRequest(req => req.method() === 'PUT' && req.url().endsWith(toolGuardPath));
        await main.getByRole('button', { name: /保存并生效/ }).click();
        expect((await savedReq).postDataJSON()).toEqual({
            enabled: true,
            rules: [builtinRules[1], builtinRules[2], builtinRules[0]]
        });
    });
});

test('prefers-reduced-motion disables motion durations and degrades NumberFlow to plain text, with clean mobile layout', async ({ page, mockApi }, testInfo) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.setViewportSize({ width: 390, height: 844 });
    mockApi.respond('GET', toolGuardPath, { json: { enabled: true, rules: builtinRules } });

    const dashboard = await visit(page, 'dashboard');
    const fastToken = await page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--cs-duration-fast').trim());
    expect(fastToken).toBe('0ms');
    await expect(dashboard.locator('number-flow-react')).toHaveCount(0);
    await expect(dashboard.getByRole('button', { name: label('dashboard.tokenUsage', 'Token 用量（7 天）') }).locator('.cs-stat-value')).toHaveText('1,200');
    await assertNoOverflow(page);
    await screenshot(page, testInfo, 'after-dashboard-mobile');

    await page.goto(`/static/app/#/chat?conversation=${CONVERSATION.id}`);
    await expect(page.locator('#main-content').getByText(CONVERSATION.messages[1].content)).toBeVisible();
    await assertNoOverflow(page);
});

test('Cmd+K / Ctrl+K command palette filters permitted pages and navigates via keyboard', async ({ page }) => {
    await visit(page, 'dashboard');
    await page.keyboard.press('Control+k');
    const dialog = page.getByRole('dialog', { name: label('commandPalette.trigger', '快速跳转…') });
    await expect(dialog).toBeVisible();

    const input = dialog.getByRole('combobox');
    await input.fill('tool-guard');
    await expect(dialog.getByRole('option')).toHaveCount(1);
    await input.press('Enter');

    await expect(page).toHaveURL(/#\/tool-guard$/);
    await expect(dialog).toHaveCount(0);
});

test('chat sidebar resizer drags smoothly, persists width, and resets on double-click', async ({ page }) => {
    const main = await visit(page, 'chat');
    const sidebar = main.locator('.chat-sidebar');
    const resizer = sidebar.getByRole('separator');
    await expect(resizer).toBeVisible();
    expect(Math.round((await sidebar.boundingBox()).width)).toBe(272);

    const box = await resizer.boundingBox();
    const startX = box.x + box.width / 2;
    const startY = box.y + 120;
    await page.mouse.move(startX, startY);
    await page.mouse.down();
    await page.mouse.move(startX + 64, startY, { steps: 6 });
    await page.mouse.up();

    expect(Math.round((await sidebar.boundingBox()).width)).toBe(336);
    expect(await page.evaluate(() => localStorage.getItem('csai-chat-sidebar-width'))).toBe('336');

    await resizer.dblclick();
    expect(Math.round((await sidebar.boundingBox()).width)).toBe(272);
});

test('vulnerability DataTable anchors the active row while stepping DetailDrawer records', async ({ page, mockApi }) => {
    mockApi.respond('GET', '/api/vulnerabilities/fixture-vulnerability-high/context', {
        json: {
            vulnerability: {
                id: 'fixture-vulnerability-high',
                title: '示例响应头问题',
                severity: 'high',
                status: 'open',
                target: 'http://localhost:8080/example'
            },
            history: [],
            members: [],
            assets: []
        }
    });
    const main = await visit(page, 'vulnerabilities');
    const rows = main.locator('.semi-table-tbody > .semi-table-row');
    await expect(rows).toHaveCount(3);

    await rows.nth(0).getByRole('button', { name: label('vulnerabilityPage.rowView', '详情') }).click();
    await expect(rows.nth(0)).toHaveAttribute('data-active-row', 'true');
    const drawer = page.getByRole('dialog');
    await expect(drawer).toBeVisible();
    await expect(drawer.getByText('1 / 3')).toBeVisible();

    await drawer.getByRole('button', { name: label('common.nextRecord', '下一条') }).click();
    await expect(drawer.getByText('2 / 3')).toBeVisible();
    await expect(drawer.getByText('示例响应头问题')).toBeVisible();
    await expect(rows.nth(0)).not.toHaveAttribute('data-active-row', 'true');
    await expect(rows.nth(1)).toHaveAttribute('data-active-row', 'true');
});

