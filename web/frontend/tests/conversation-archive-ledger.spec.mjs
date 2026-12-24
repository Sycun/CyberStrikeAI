import {
    test, expect, visit, label, conversationListFixture,
    CONVERSATION, PROJECT, ASSESSMENT
} from './fixtures.mjs';

test('chat: summarize to project ledger, archive conversation, view archived list, and restore', async ({ page, mockApi }) => {
    let state = {
        ...CONVERSATION,
        projectId: PROJECT.id,
        archived: false
    };

    mockApi.respond('GET', '/api/conversations', (_, url) => ({
        json: conversationListFixture([state], url)
    }));
    mockApi.respond('GET', `/api/conversations/${state.id}`, () => ({ json: state }));
    mockApi.respond('GET', `/api/conversations/${state.id}/plan-tasks`, {
        json: { tasks: [], total: 0, completed: 0, running: false }
    });
    mockApi.respond('POST', `/api/conversations/${state.id}/archive-ledger/preview`, {
        json: {
            conversation_id: state.id,
            conversation_title: state.title,
            project_id: PROJECT.id,
            digest: '已完成 API 网关指纹识别并排除匿名 GraphQL 内省接口。',
            items: [
                {
                    fact_key: 'test/api-graphql-introspection',
                    category: 'note',
                    summary: 'api.example.com /graphql 匿名条件下内省已关闭(403)',
                    body: '## 已测条件\n匿名 POST /graphql\n\n## 结论与边界\n返回 403',
                    asset_ids: ['asset-1'],
                    execution_ids: ['exec-1'],
                    merge_mode: 'create'
                }
            ]
        }
    });
    mockApi.respond('POST', `/api/conversations/${state.id}/archive-ledger/commit`, entry => {
        state = { ...state, archived: true, archivedAt: '2026-12-21T02:00:00Z' };
        return {
            json: {
                conversation_id: state.id,
                project_id: PROJECT.id,
                archived: Boolean(entry.body?.archive),
                facts_created: 1,
                facts_updated: 0,
                fact_keys: ['test/api-graphql-introspection'],
                conversation: state
            }
        };
    });
    mockApi.respond('PUT', `/api/conversations/${state.id}/archive`, entry => {
        state = { ...state, archived: Boolean(entry.body?.archived), archivedAt: entry.body?.archived ? '2026-12-21T02:00:00Z' : undefined };
        return { json: { archived: state.archived, conversation: state } };
    });

    const main = await visit(page, `chat?conversation=${state.id}`);
    await expect(main.locator('.chat-header-title')).toHaveText(state.title);

    // Open Summarize & Archive drawer from header
    await main.locator('.chat-header-actions').getByRole('button', { name: label('chat.summarizeAndArchive') }).click();
    const dialog = page.getByRole('dialog', { name: label('projects.ledgerDrawerTitle') });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByText('已完成 API 网关指纹识别并排除匿名 GraphQL 内省接口。')).toBeVisible();
    await expect(dialog.locator('input[value="test/api-graphql-introspection"]')).toBeVisible();

    // Commit to project ledger and archive
    await dialog.getByRole('button', { name: label('projects.ledgerCommitAndArchive') }).click();
    await expect(dialog).toBeHidden();

    // Conversation shows archived read-only banner in composer
    await expect(main.getByText(label('chat.archivedReadOnlyBanner'))).toBeVisible();

    // Switch sidebar to Archived view and verify conversation is listed there
    const sidebar = page.locator('.chat-sidebar');
    await sidebar.getByRole('button', { name: label('chat.archiveViewArchived'), exact: true }).click();
    await expect(sidebar.locator('.chat-conv-item').filter({ hasText: state.title })).toBeVisible();

    // Restore directly from read-only banner
    await main.locator('.chat-composer-banner').getByRole('button', { name: label('chat.restoreConversation') }).click();
    await expect(main.getByText(label('chat.archivedReadOnlyBanner'))).toBeHidden();
});

for (const linked of [true, false]) {
    test(`history: archived chat and ledger counts with project=${linked}`, async ({ page, mockApi }) => {
        const completedTask = {
            ...ASSESSMENT,
            status: 'completed',
            revision: 4,
            project_id: linked ? PROJECT.id : '',
            steps: [
                { id: 'step-1', title: '历史记录', status: 'completed', conversation_id: 'step-conv-1', summary: '已完成' }
            ]
        };
        mockApi.respond('GET', `/api/deep-assessments/${completedTask.id}`, { json: { task: completedTask } });
        mockApi.respond('GET', `/api/deep-assessments/${completedTask.id}/events`, { json: { events: [] } });
        mockApi.respond('POST', `/api/deep-assessments/${completedTask.id}/sync-ledger`, {
            json: {
                project_id: linked ? PROJECT.id : '',
                facts_created: linked ? 2 : 0,
                facts_updated: linked ? 3 : 0,
                fact_keys: linked ? ['note/one', 'note/two'] : [],
                conversations_archived: 1,
                conversations_skipped: 0
            }
        });

        const main = await visit(page, `deep-assessments?id=${completedTask.id}`);
        const syncBtn = main.getByRole('button', { name: label('deepAssessments.syncLedgerBtn') });
        await expect(syncBtn).toBeVisible();
        await syncBtn.click();

        const modal = page.getByRole('dialog');
        await expect(modal).toBeVisible();
        await modal.getByRole('button', { name: label('deepAssessments.syncLedgerBtn') }).click();

        await expect.poll(() => mockApi.calls('POST', `/api/deep-assessments/${completedTask.id}/sync-ledger`).length).toBe(1);
        const text = label('deepAssessments.syncLedgerSuccess')
            .replace('{{archived}}', '1')
            .replace('{{created}}', linked ? '2' : '0')
            .replace('{{updated}}', linked ? '3' : '0');
        await expect(page.getByText(text, { exact: true })).toBeVisible();
        expect(mockApi.writes()).toHaveLength(1);
    });
}

test('projects: bound conversations panel filters active/archived and batch archives with ledger summary', async ({ page, mockApi }) => {
    let rows = [
        { id: 'proj-conv-1', title: '子域与证书透明度枚举', projectId: PROJECT.id, archived: false, updatedAt: '2026-12-21T01:00:00Z' },
        { id: 'proj-conv-2', title: '内网网关接口鉴权探测', projectId: PROJECT.id, archived: false, updatedAt: '2026-12-21T01:30:00Z' }
    ];
    mockApi.respond('GET', `/api/projects/${PROJECT.id}/conversations`, (_, url) => {
        const archived = url.searchParams.get('archived');
        const list = archived === 'true'
            ? rows.filter(r => r.archived)
            : archived === 'all' ? rows : rows.filter(r => !r.archived);
        return {
            json: {
                conversations: list,
                total: list.length,
                active_total: rows.filter(r => !r.archived).length,
                archived_total: rows.filter(r => r.archived).length
            }
        };
    });
    mockApi.respond('PUT', '/api/conversations/proj-conv-1/archive', entry => {
        rows = rows.map(r => (r.id === 'proj-conv-1' ? { ...r, archived: Boolean(entry.body?.archived) } : r));
        return { json: { archived: Boolean(entry.body?.archived) } };
    });

    const main = await visit(page, `projects?id=${PROJECT.id}&tab=conversations`);
    await expect(main.getByText('子域与证书透明度枚举')).toBeVisible();
    await expect(main.getByText('内网网关接口鉴权探测')).toBeVisible();

    const firstRow = main.locator('tr').filter({ hasText: '子域与证书透明度枚举' });
    await firstRow.getByRole('button', { name: label('projects.archiveConversation'), exact: true }).click();

    await expect(main.getByText('子域与证书透明度枚举')).toBeHidden();
    await expect(main.getByText('内网网关接口鉴权探测')).toBeVisible();
});
