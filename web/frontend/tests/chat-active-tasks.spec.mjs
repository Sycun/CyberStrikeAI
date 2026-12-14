import {
    test, expect, visit, ready, screenshot, label, conversationListFixture,
    UI_PERMISSIONS, CONVERSATION
} from './fixtures.mjs';

const SECOND_CONVERSATION = {
    ...CONVERSATION,
    id: 'fixture-conversation-ssh',
    title: 'ssh 巡检测试环境',
    messages: [
        { id: 'fixture-ssh-user', role: 'user', content: 'ssh 检查 localhost 示例容器状态', createdAt: '2026-11-01T14:44:10Z' }
    ]
};

const RUNNING_TASKS = [
    {
        runId: 'fixture-active-1',
        conversationId: CONVERSATION.id,
        title: '查看示例域名归属情况',
        status: 'running',
        startedAt: '2026-11-01T14:43:46Z'
    },
    {
        runId: 'fixture-active-2',
        conversationId: SECOND_CONVERSATION.id,
        title: SECOND_CONVERSATION.title,
        status: 'running',
        startedAt: '2026-11-01T14:44:12Z'
    }
];

function mockTwoConversations(mockApi) {
    mockApi.respond('GET', '/api/conversations', (_, url) => ({
        json: conversationListFixture([CONVERSATION, SECOND_CONVERSATION], url)
    }));
    mockApi.respond('GET', `/api/conversations/${SECOND_CONVERSATION.id}`, { json: SECOND_CONVERSATION });
    mockApi.respond('GET', `/api/conversations/${SECOND_CONVERSATION.id}/plan-tasks`, {
        json: { tasks: [], total: 0, completed: 0, running: false }
    });
}

test('chat: top active tasks bar shows running tasks, jumps to conversation and hides when empty', async ({ page, mockApi }, testInfo) => {
    mockTwoConversations(mockApi);
    let tasks = RUNNING_TASKS;
    mockApi.respond('GET', '/api/agent-loop/tasks', () => ({ json: { tasks } }));

    for (const width of [1440, 390]) {
        await page.setViewportSize({ width, height: 900 });
        const main = await visit(page, 'chat');
        const bar = main.locator('.chat-active-tasks');
        const items = bar.locator('.chat-active-task');
        await expect(bar).toBeVisible();
        await expect(items).toHaveCount(2);
        await expect(items.nth(0)).toContainText(label('tasks.statusRunning', '执行中'));
        await expect(items.nth(0)).toContainText('查看示例域名归属情况');
        await expect(items.nth(0).locator('.chat-active-task-time')).toHaveText('22:43:46');
        await expect(items.nth(0).getByRole('button', { name: label('tasks.stopTask', '停止任务') })).toBeDisabled();
        await expect(items.nth(1)).toContainText(SECOND_CONVERSATION.title);

        // 落地视图（项目/会话列表）没有消息区，几何关系只在会话视图校验
        const messagesArea = main.locator('.chat-messages');
        if (await messagesArea.count()) {
            const [barBox, messagesBox] = await Promise.all([bar.boundingBox(), messagesArea.boundingBox()]);
            expect(barBox.y + barBox.height).toBeLessThanOrEqual(messagesBox.y + 1);
        }

        const overflow = await page.evaluate(() => {
            const root = document.documentElement;
            const content = document.querySelector('#main-content');
            return Math.max(
                root.scrollWidth - root.clientWidth,
                content ? content.scrollWidth - content.clientWidth : 0
            );
        });
        expect(overflow).toBeLessThanOrEqual(1);
        await screenshot(page, testInfo, `chat-active-tasks-${width}`);
    }

    await page.setViewportSize({ width: 1440, height: 900 });
    const main = await visit(page, 'chat');
    const secondCard = main.locator('.chat-active-task').nth(1);
    await secondCard.locator('.chat-active-task-main').click();
    await expect(page).toHaveURL(new RegExp(`#/chat\\?conversation=${SECOND_CONVERSATION.id}$`));
    await expect(main.locator('.chat-header-title')).toHaveText(SECOND_CONVERSATION.title);
    await expect(main.locator(`.chat-active-task[data-conversation-id="${SECOND_CONVERSATION.id}"]`)).toHaveClass(/is-current/);

    tasks = [];
    await main.locator('.chat-header').getByRole('button', { name: label('chat.refreshConversation', '刷新对话') }).click();
    await expect(main.locator('.chat-active-tasks')).toHaveCount(0);
    expect(mockApi.writes()).toEqual([]);
});

test.describe('chat active tasks bar stop action', () => {
    test.use({ appPermissions: [...UI_PERMISSIONS, 'tasks:write'] });

    test('stopping a background task from the top bar cancels only that conversation', async ({ page, mockApi }, testInfo) => {
        mockTwoConversations(mockApi);
        const idleConversation = { ...CONVERSATION, id: 'fixture-conversation-idle', title: '当前草稿会话' };
        mockApi.respond('GET', '/api/conversations', (_, url) => ({
            json: conversationListFixture([idleConversation, CONVERSATION, SECOND_CONVERSATION], url)
        }));
        mockApi.respond('GET', `/api/conversations/${idleConversation.id}`, { json: idleConversation });
        mockApi.respond('GET', `/api/conversations/${idleConversation.id}/plan-tasks`, {
            json: { tasks: [], total: 0, completed: 0, running: false }
        });

        let active = [...RUNNING_TASKS];
        mockApi.respond('GET', '/api/agent-loop/tasks', () => ({ json: { tasks: active } }));
        mockApi.respond('POST', '/api/agent-loop/cancel', ({ body }) => {
            active = active.filter(item => item.conversationId !== body?.conversationId);
            return { json: { status: 'cancelling', conversationId: body?.conversationId } };
        });

        const main = await visit(page, `chat?conversation=${idleConversation.id}`);
        const composer = main.getByRole('textbox', { name: label('chat.composerLabel', '对话内容') });
        await composer.fill('保留当前会话的草稿内容');

        const targetItem = main.locator(`.chat-active-task[data-conversation-id="${SECOND_CONVERSATION.id}"]`);
        await expect(targetItem).toBeVisible();
        await expect(targetItem.getByRole('button', { name: label('tasks.stopTask', '停止任务') })).toBeEnabled();
        await screenshot(page, testInfo, 'chat-active-tasks-stoppable');
        await targetItem.getByRole('button', { name: label('tasks.stopTask', '停止任务') }).click();

        await expect(targetItem).toHaveCount(0);
        await expect(main.locator(`.chat-active-task[data-conversation-id="${CONVERSATION.id}"]`)).toBeVisible();
        await expect(composer).toHaveValue('保留当前会话的草稿内容');
        expect(mockApi.calls('POST', '/api/agent-loop/cancel').map(call => call.body)).toEqual([
            { conversationId: SECOND_CONVERSATION.id }
        ]);
    });
});
