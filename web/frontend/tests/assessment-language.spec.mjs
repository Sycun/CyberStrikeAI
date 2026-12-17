import { ASSESSMENT, expect, ready, test } from './fixtures.mjs';

const path = '/api/deep-assessments/' + ASSESSMENT.id;
const route = '/static/app/#/deep-assessments?id=' + ASSESSMENT.id + '&tab=graph';

async function openExample(page, mockApi, lang) {
    const task = {
        ...ASSESSMENT, revision: 1, status: 'running', language: lang,
        name: 'Example', objective: 'Example text', summary: 'Sample'
    };
    const node = { id: 'goal', kind: 'goal', title: task.name, state: 'running', body: task.objective };
    mockApi.respond('GET', path, () => ({ json: { task } }));
    mockApi.respond('GET', path + '/events', { json: { events: [] } });
    mockApi.respond('GET', path + '/progress-questions', { json: { questions: [] } });
    mockApi.respond('GET', path + '/graph', { json: { nodes: [node], edges: [] } });
    mockApi.respond('GET', path + '/graph/node', { json: { node } });
    await page.addInitScript(locale => localStorage.setItem('csai_lang', locale), lang);
    await page.goto(route);
    await ready(page);
    await page.locator('.lineage-reader [data-node-id="goal"]').click();
    await expect(page.locator('.assessment-node-content')).toHaveText(task.objective);
    return task;
}

for (const [lang, kind, state] of [
    ['zh-CN', '目标', '处理中'],
    ['en-US', 'Goal', 'Running'],
    ['ru-RU', 'Цель', 'Выполняется'],
    ['ar-SA', 'هدف', 'قيد التنفيذ']
]) {
    test('graph node details use the interface locale ' + lang, async ({ page, mockApi }) => {
        await openExample(page, mockApi, lang);
        await expect(page.locator('.assessment-node-head .semi-tag')).toHaveText([kind, state]);
        if (lang !== 'zh-CN') {
            await expect(page.locator('.lineage-reader')).not.toContainText(/\p{Script=Han}/u);
            await expect(page.locator('.assessment-node-panel')).not.toContainText(/\p{Script=Han}/u);
        }
    });
}

test('new draft submits the selected language even before the menu finishes closing', async ({ page, mockApi }) => {
    await page.addInitScript(() => localStorage.setItem('csai_lang', 'en-US'));
    mockApi.respond('POST', '/api/deep-assessments', { json: {} });
    await page.goto('/static/app/#/deep-assessments');
    await ready(page);
    await page.getByText('New assessment', { exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'New assessment' });
    await dialog.locator('form textarea').first().fill('Read the sample');
    const field = dialog.getByRole('combobox', { name: 'Output language' });
    await expect(field).toContainText('English');
    await field.click();
    await page.getByRole('option', { name: 'العربية' }).click();
    await dialog.getByRole('button', { name: 'Save', exact: true }).click();
    await expect.poll(() => mockApi.writes()[0]?.body?.language).toBe('ar-SA');
});

for (const concurrentChange of [false, true]) {
    test('runtime language survives polling with ' + (concurrentChange ? 'a conflicting edit' : 'new progress'), async ({ page, mockApi }) => {
        await page.clock.install();
        const task = await openExample(page, mockApi, 'en-US');
        const savePath = path + '/control/runtime-config';
        mockApi.respond('POST', savePath, ({ body }) => {
            task.language = body.language;
            return { json: { task } };
        });
        await page.getByRole('button', { name: 'Runtime settings' }).click();
        const field = page.locator('.semi-form-field').filter({ hasText: 'Output language' });
        await field.locator('.semi-select').click();
        await page.locator('.semi-select-option').filter({ hasText: 'Русский' }).click();
        await expect(field).toContainText('Русский');
        const optionsCalls = mockApi.calls('GET', '/api/deep-assessments/options').length;
        task.revision++;
        task.name = 'Updated example';
        if (concurrentChange) task.language = 'ar-SA';
        await page.clock.fastForward(10000);
        await expect(page.locator('#main-content .cs-page-title')).toHaveText(task.name);
        await expect(field).toContainText('Русский');
        expect(mockApi.calls('GET', '/api/deep-assessments/options')).toHaveLength(optionsCalls);
        await page.getByRole('button', { name: 'Save and apply' }).click();
        if (concurrentChange) {
            await expect(page.getByText(/Runtime settings have changed/)).toBeVisible();
            expect(mockApi.writes()).toHaveLength(0);
            await page.keyboard.press('Escape');
            await expect(field).toHaveCount(0);
            await page.getByRole('button', { name: 'Runtime settings' }).click();
            await expect(field).toContainText('العربية');
        } else {
            await expect.poll(() => mockApi.calls('POST', savePath).length).toBe(1);
            expect(mockApi.calls('POST', savePath)[0].body).toMatchObject({ language: 'ru-RU', revision: 2 });
        }
    });
}
