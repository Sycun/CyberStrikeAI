import { readFileSync } from 'node:fs';
import {
    test, expect, label, visit, PROJECT, CONVERSATION, READ_PERMISSIONS, conversationListFixture
} from './fixtures.mjs';

const rows = [
    { ...CONVERSATION, title: 'Meeting notes', projectId: '', archived: false },
    { ...CONVERSATION, id: 'second-note', title: 'Weekly minutes', projectId: '', archived: false }
];
const projectPath = `/api/projects/${PROJECT.id}/conversations`;
const batchPath = '/api/conversations/batch-archive';
const singlePath = `/api/conversations/${CONVERSATION.id}/archive`;

async function openHistory(page, mockApi, project, empty = false) {
    mockApi.respond('GET', '/api/agent-loop/tasks', { json: { tasks: [] } });
    const items = empty ? [] : rows;
    if (project) {
        mockApi.respond('GET', projectPath, {
            json: { conversations: items.map(item => ({ ...item, projectId: PROJECT.id })),
                total: items.length, active_total: items.length, archived_total: 0 }
        });
        return visit(page, `projects?id=${PROJECT.id}&tab=conversations`);
    }
    mockApi.respond('GET', '/api/conversations', (_, url) => ({ json: conversationListFixture(items, url) }));
    mockApi.respond('GET', `/api/conversations/${CONVERSATION.id}`, { json: rows[0] });
    return visit(page, empty ? 'chat' : `chat?conversation=${CONVERSATION.id}`);
}

function archiveButton(main, project) {
    const owner = project
        ? main.getByRole('row').filter({ hasText: rows[0].title })
        : main.locator('.chat-header-actions');
    return owner.getByRole('button', { name: label(project ? 'projects.archiveConversation' : 'chat.archiveConversation'), exact: true });
}

async function selectBatch(main, project, page) {
    if (project) {
        await main.locator('thead .semi-checkbox').first().click();
        return main.getByRole('button', { name: label('chat.batchArchive') });
    }
    const sidebar = page.locator('.chat-sidebar-inner:visible');
    await sidebar.getByRole('button', { name: label('chat.batchManage') }).click();
    const bar = sidebar.locator('.chat-batch-bar');
    await bar.getByText(label('chat.selectPage'), { exact: true }).click();
    return bar.getByRole('button', { name: label('chat.batchArchive'), exact: true });
}

for (const project of [true, false]) {
    test.describe(project ? 'Project history' : 'Chat history', () => {
        test('empty list', async ({ page, mockApi }) => {
            const main = await openHistory(page, mockApi, project, true);
            await expect(main.getByText(label(project ? 'projects.noBoundConversations' : 'chat.noHistoryConversations'))).toBeVisible();
            expect(mockApi.writes()).toEqual([]);
        });

        test.describe('read only', () => {
            test.use({ appPermissions: READ_PERMISSIONS });
            test('no write action', async ({ page, mockApi }) => {
                const main = await openHistory(page, mockApi, project);
                await expect(main.getByText(rows[0].title).first()).toBeVisible();
                if (project) await expect(archiveButton(main, true)).toBeDisabled();
                else await expect(archiveButton(main, false)).toHaveCount(0);
                expect(mockApi.writes()).toEqual([]);
            });
        });

        test('busy record and rapid clicks leave the row in place', async ({ page, mockApi }) => {
            let release;
            const pending = new Promise(resolve => { release = resolve; });
            mockApi.respond('PUT', singlePath, async () => {
                await pending;
                return { status: 409, json: { error: 'Record is busy' } };
            });
            const main = await openHistory(page, mockApi, project);
            const button = archiveButton(main, project);
            await button.focus();
            await expect(button).toBeFocused();
            await button.evaluate(element => { element.click(); element.click(); });
            try {
                await expect.poll(() => mockApi.calls('PUT', singlePath).length).toBe(1);
                await expect(button).toBeDisabled();
            } finally {
                release();
            }
            await expect(page.getByText('Record is busy')).toBeVisible();
            await expect(button).toBeEnabled();
            expect(mockApi.writes()).toHaveLength(1);
        });

        test('partial result refreshes the list once and clears selection', async ({ page, mockApi }) => {
            mockApi.respond('POST', batchPath, { json: {
                succeeded: [rows[0].id], failed: [{ id: rows[1].id, error: 'busy' }], archived: true
            } });
            const main = await openHistory(page, mockApi, project);
            const button = await selectBatch(main, project, page);
            const path = project ? projectPath : '/api/conversations';
            const before = mockApi.calls('GET', path).length;
            await button.click();
            const partial = label('chat.batchArchivePartial').replace('{{succeeded}}', '1').replace('{{failed}}', '1');
            await expect(page.getByText(partial)).toBeVisible();
            await expect(button).toBeHidden();
            await expect.poll(() => mockApi.calls('GET', path).length).toBe(before + 1);
            const writes = mockApi.writes();
            expect(writes).toHaveLength(1);
            expect(writes[0].body).toMatchObject({ ids: rows.map(row => row.id), archived: true, summarize: false });
            if (project) expect(writes[0].body.projectId).toBe(PROJECT.id);
        });

        test('network failure retains selection without retrying', async ({ page, mockApi }) => {
            let attempts = 0;
            await page.route('**' + batchPath, route => {
                attempts++;
                return route.abort('failed');
            });
            const main = await openHistory(page, mockApi, project);
            const button = await selectBatch(main, project, page);
            await button.click();
            await expect(page.getByText(label('common.networkFailure'))).toBeVisible();
            await expect(button).toBeEnabled();
            expect(attempts).toBe(1);
            expect(mockApi.writes()).toEqual([]);
        });
    });
}

test('Archiving an unrelated row does not reload the open conversation', async ({ page, mockApi }) => {
    const detail = `/api/conversations/${rows[0].id}`;
    mockApi.respond('POST', batchPath, { json: { succeeded: [rows[1].id], failed: [], archived: true } });
    const main = await openHistory(page, mockApi, false);
    await expect(main.locator('.chat-header-title')).toHaveText(rows[0].title);
    const sidebar = page.locator('.chat-sidebar-inner:visible');
    await sidebar.getByRole('button', { name: label('chat.batchManage') }).click();
    const before = mockApi.calls('GET', detail).length;
    await sidebar.locator('.chat-conv-item').filter({ hasText: rows[1].title }).locator('.chat-conv-check').click();
    await sidebar.getByRole('button', { name: label('chat.batchArchive'), exact: true }).click();
    await expect(sidebar.locator('.chat-batch-bar')).toBeHidden();
    expect(mockApi.writes().map(entry => entry.body.ids)).toEqual([[rows[1].id]]);
    expect(mockApi.calls('GET', detail)).toHaveLength(before);
});

for (const lang of ['zh-CN', 'en-US', 'ru-RU', 'ar-SA']) {
    const strings = JSON.parse(readFileSync(new URL(`../../static/i18n/${lang}.json`, import.meta.url), 'utf8'));
    for (const project of [true, false]) {
        test(`Archive feedback ${lang} on ${project ? 'project' : 'chat'}`, async ({ page, mockApi }) => {
            await page.addInitScript(value => localStorage.setItem('csai_lang', value), lang);
            const main = await openHistory(page, mockApi, project);
            mockApi.respond('POST', batchPath, { json: {
                succeeded: [rows[0].id], failed: [{ id: rows[1].id, error: 'busy' }], archived: true
            } });
            await expect(page.locator('html')).toHaveAttribute('dir', lang === 'ar-SA' ? 'rtl' : 'ltr');
            const owner = project ? main : page.locator('.chat-sidebar-inner:visible');
            if (project) {
                await main.locator('thead .semi-checkbox').first().click();
            } else {
                await owner.getByRole('button', { name: strings.chat.batchManage }).click();
                await owner.getByText(strings.chat.selectPage, { exact: true }).click();
            }
            const name = strings.chat.batchArchive + (project ? ' (2)' : '');
            const button = owner.getByRole('button', { name, exact: true });
            await button.focus();
            await expect(button).toBeFocused();
            await expect(button).toBeInViewport();
            await page.keyboard.press('Enter');
            const message = strings.chat.batchArchivePartial.replace('{{succeeded}}', '1').replace('{{failed}}', '1');
            await expect(page.getByText(message, { exact: true })).toBeInViewport();
            expect(mockApi.writes()).toHaveLength(1);
        });
    }
}

test('Project switch drops previous selection and keeps long titles readable', async ({ page, mockApi }) => {
    const other = { ...PROJECT, id: 'second-project', name: 'Second project' };
    const note = { ...rows[1], id: 'other-id', title: 'Weekly notes '.repeat(22).trim(), projectId: other.id };
    const base = `/api/projects/${other.id}`;
    mockApi.respond('GET', '/api/projects', { json: { projects: [PROJECT, other], total: 2 } });
    mockApi.respond('GET', base, { json: other });
    mockApi.respond('GET', base + '/stats', { json: { conversation_count: 1 } });
    mockApi.respond('GET', base + '/conversations', { json: { conversations: [note], total: 1, active_total: 1 } });
    mockApi.respond('POST', batchPath, { json: { succeeded: [note.id], failed: [] } });
    const main = await openHistory(page, mockApi, true);
    await main.locator('thead .semi-checkbox').first().click();
    const button = main.getByRole('button', { name: label('chat.batchArchive') });
    await expect(button).toBeVisible();
    await page.goto(`/static/app/#/projects?id=${other.id}&tab=conversations`);
    await expect(main.getByTitle(note.title, { exact: true })).toBeVisible();
    await expect(button).toHaveCount(0);
    await main.locator('thead .semi-checkbox').first().click();
    await button.click();
    await expect(button).toHaveCount(0);
    expect(mockApi.writes().map(entry => entry.body)).toEqual([
        { ids: [note.id], projectId: other.id, archived: true, summarize: false }
    ]);
});
