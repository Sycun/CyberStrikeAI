import { test, expect, ready, UI_PERMISSIONS } from './fixtures.mjs';

const mask = '********';
async function openSettings(page, mockApi) {
    const channels = {
        primary: { name: '主通道', model: 'model-a', provider: 'openai', base_url: 'https://opencode.ai/inference/go/v1', api_key: mask, headers: { 'X-Tenant': mask } },
        other: { name: '第二通道', model: 'model-b', provider: 'openai_compatible', api_key: mask }
    };
    mockApi.respond('GET', '/api/config', () => ({ json: { ai: { default_channel: 'primary', channels }, tools: [] } }));
    mockApi.respond('PUT', '/api/config', ({ body }) => {
        const { channel_id, headers } = body.ai_channel;
        channels[channel_id].headers = Object.fromEntries(Object.keys(headers).map(key => [key, mask]));
        return { json: {} };
    });
    mockApi.respond('POST', '/api/config/apply', { json: {} });
    for (const action of ['list-models', 'test-openai', 'detect-context']) {
        mockApi.respond('POST', '/api/config/' + action, { json: { success: true, model: 'model-a', models: ['model-a'] } });
    }
    await page.goto('/static/app/#/settings?section=models');
    const panel = (await ready(page)).locator('.settings-channel-panel');
    await expect(panel.locator('.settings-channel-headers')).toBeVisible();
    return panel;
}

test.describe('model request headers', () => {
    test.use({ appPermissions: [...UI_PERMISSIONS, 'config:write'] });

    test('drafts stay with their channel, all probes use edits and clearing persists', async ({ page, mockApi }) => {
        const panel = await openSettings(page, mockApi);
        const rows = panel.locator('.settings-header-row');
        const save = panel.getByRole('button', { name: '保存通道', exact: true });
        const picker = panel.getByRole('combobox', { name: '通道', exact: true });
        const lastValue = rows.last().locator('.settings-header-value input');
        await expect(lastValue).toHaveAttribute('type', 'password');
        await expect(lastValue).toHaveValue(mask);
        await panel.locator('.settings-header-add').click();
        await expect(save).toBeDisabled();
        await rows.last().locator('.settings-header-name input').fill('X-Trace');
        await lastValue.fill('ui-%session_id%');
        await expect(save).toBeEnabled();
        await picker.click();
        await page.getByRole('option', { name: '第二通道' }).click();
        await expect(rows).toHaveCount(0);
        await picker.click();
        await page.getByRole('option', { name: '主通道' }).click();
        await expect(lastValue).toHaveValue('ui-%session_id%');
        const headers = { 'X-Tenant': mask, 'X-Trace': 'ui-%session_id%' };
        for (const [name, path] of [['获取模型列表', 'list-models'], ['测试连接', 'test-openai'], ['自动检测', 'detect-context']]) {
            const button = panel.getByRole('button', { name, exact: true });
            await button.click();
            const calls = () => mockApi.calls('POST', '/api/config/' + path);
            await expect.poll(() => calls().length).toBe(1);
            expect(calls()[0].body.headers).toEqual(headers);
            await expect(button).toBeEnabled();
        }
        await save.click();
        await expect(lastValue).toHaveValue(mask);
        expect(mockApi.calls('PUT', '/api/config')[0].body.ai_channel).toEqual({ channel_id: 'primary', make_default: false, headers });
        await rows.last().locator('.settings-header-remove').click();
        await rows.first().locator('.settings-header-remove').click();
        await panel.getByRole('button', { name: '获取模型列表' }).click();
        await expect.poll(() => mockApi.calls('POST', '/api/config/list-models').length).toBe(2);
        expect(mockApi.calls('POST', '/api/config/list-models')[1].body.headers).toEqual({});
        await save.click();
        await expect.poll(() => mockApi.calls('POST', '/api/config/apply').length).toBe(2);
        expect(mockApi.calls('PUT', '/api/config')[1].body.ai_channel.headers).toEqual({});
        await page.reload();
        await expect(panel.locator('.settings-channel-headers')).toBeVisible();
        await expect(rows).toHaveCount(0);
    });

    test('blocks ambiguous names, masked renames and moving a saved value to another URL', async ({ page, mockApi }) => {
        const panel = await openSettings(page, mockApi);
        const rows = panel.locator('.settings-header-row');
        const save = panel.getByRole('button', { name: '保存通道', exact: true });
        const probe = panel.getByRole('button', { name: '测试连接', exact: true });
        await panel.locator('.settings-header-add').click();
        const name = rows.last().locator('.settings-header-name input');
        await name.fill('x-tenant');
        await rows.last().locator('.settings-header-value input').fill('draft');
        await expect(panel.locator('.settings-header-error')).toContainText('重复');
        await expect(probe).toBeDisabled();
        await name.fill('Invalid Name');
        await expect(panel.locator('.settings-header-error')).toContainText('空格');
        await rows.last().locator('.settings-header-remove').click();
        await name.fill('X-Renamed');
        await expect(panel.locator('.settings-header-error')).toContainText('改名');
        await name.fill('X-Tenant');
        await panel.locator('.settings-probe-form').getByLabel('API 地址').fill('https://other.example.test');
        await expect(panel.locator('.settings-header-error')).toContainText('已变更');
        await expect(save).toBeDisabled();
        await expect(probe).toBeDisabled();
        await rows.first().locator('.settings-header-value input').fill('fresh');
        await expect(save).toBeEnabled();
        expect(mockApi.writes()).toEqual([]);
    });
});

test('read-only channel values stay masked and cannot be edited', async ({ page, mockApi }) => {
    const panel = await openSettings(page, mockApi);
    await expect(panel.locator('.settings-header-value input')).toHaveValue(mask);
    await expect(panel.locator('.settings-header-value input')).not.toBeEditable();
    await expect(panel.locator('.settings-header-name input')).not.toBeEditable();
    await expect(panel.locator('.settings-header-add, .settings-header-remove')).toHaveCount(0);
});
