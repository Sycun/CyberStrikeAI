import { test, expect, visit, ready, label, UI_PERMISSIONS } from './fixtures.mjs';

test.use({
    appPermissions: [...UI_PERMISSIONS, 'c2:write', 'c2:delete', 'webshell:write', 'webshell:delete', 'terminal:execute']
});

test('c2 session detail renders interactive xterm shell, hero chips, file upload, and batch deletion', async ({ page, mockApi }) => {
    const activeSession = {
        id: 's_centos_01',
        listenerId: 'l_http_01',
        implantUuid: 'imp-centos-uuid',
        hostname: 'prod-centos',
        username: 'root',
        os: 'linux',
        arch: 'amd64',
        pid: 4120,
        processName: '/tmp/beacon',
        isAdmin: true,
        internalIp: '10.0.2.11',
        externalIp: '198.51.100.11',
        sleepSeconds: 5,
        jitterPercent: 0,
        status: 'active',
        firstSeenAt: '2026-12-16T10:00:00Z',
        lastCheckIn: '2026-12-16T10:05:00Z',
        note: '内网跳板机'
    };
    const curlSession = {
        ...activeSession,
        id: 's_curl_02',
        implantUuid: 'curl_10.0.2.22_deadbeef',
        hostname: 'curl_10.0.2.22',
        isAdmin: false,
        note: ''
    };

    let sessionList = [activeSession, curlSession];
    const tasks = new Map();
    let taskSeq = 0;
    let lsEntries = 'drwxr-xr-x 2 root root 4096 Dec 16 10:00 etc\n-rw-r--r-- 1 root root 128 Dec 16 10:00 flag.txt\n';

    mockApi.respond('GET', '/api/c2/sessions', () => ({ json: { sessions: sessionList } }));
    mockApi.respond('GET', `/api/c2/sessions/${activeSession.id}`, { json: { session: activeSession, tasks: [] } });
    mockApi.respond('GET', `/api/c2/sessions/${curlSession.id}`, { json: { session: curlSession, tasks: [] } });
    mockApi.respond('GET', '/api/c2/tasks', () => ({ json: { tasks: [...tasks.values()] } }));
    mockApi.respond('DELETE', '/api/c2/sessions', req => {
        const ids = req.body?.ids || [];
        sessionList = sessionList.filter(item => !ids.includes(item.id));
        return { json: { deleted: ids.length } };
    });
    mockApi.respond('POST', '/api/c2/files/upload', {
        json: { file_id: 'f_upload_01', size: 16, filename: 'agent.bin', remote_path: 'agent.bin' }
    });
    mockApi.respond('PUT', `/api/c2/sessions/${activeSession.id}/sleep`, {
        json: { ok: true }
    });

    const enqueueTask = (sessionId, body) => {
        taskSeq += 1;
        const id = `t_${taskSeq}`;
        let resultText = '';
        if (body.task_type === 'shell') {
            resultText = body.payload?.command === 'whoami' ? 'root\n' : `out:${body.payload?.command}`;
        } else if (body.task_type === 'ls') {
            resultText = lsEntries;
        } else if (body.task_type === 'upload') {
            lsEntries += '-rwxr-xr-x 1 root root 16 Dec 16 10:07 agent.bin\n';
            resultText = 'uploaded';
        }
        const task = {
            id,
            sessionId,
            taskType: body.task_type,
            payload: body.payload || {},
            status: 'success',
            resultText,
            durationMs: 42,
            createdAt: '2026-12-16T10:06:00Z'
        };
        tasks.set(id, task);
        mockApi.respond('GET', `/api/c2/tasks/${id}`, { json: { task } });
        return { json: { task } };
    };

    mockApi.respond('POST', `/api/c2/sessions/${activeSession.id}/tasks`, req => enqueueTask(activeSession.id, req.body));
    mockApi.respond('POST', '/api/c2/tasks', req => enqueueTask(req.body.session_id, req.body));

    const main = await visit(page, 'c2-sessions');

    // Auto-selects the first session and renders the v1.8.1 Hero header with Session ID, IP, PID, and OS badge.
    const hero = main.locator('.c2-session-hero');
    await expect(hero).toContainText('NIX');
    await expect(hero).toContainText('s_centos_01');
    await expect(hero).toContainText('10.0.2.11');
    await expect(hero).toContainText('PID 4120');

    // All 4 tabs and the interactive xterm console must be visible immediately.
    await expect(main.getByRole('tab', { name: label('c2.sessions.terminal', '终端') })).toBeVisible();
    await expect(main.getByRole('tab', { name: label('c2.sessions.files', '文件') })).toBeVisible();
    await expect(main.getByRole('tab', { name: label('c2.sessions.tasks', '任务') })).toBeVisible();
    await expect(main.getByRole('tab', { name: label('c2.sessions.info', '信息') })).toBeVisible();

    const terminalLog = main.locator('.c2-terminal-log');
    await expect(terminalLog).toBeVisible();
    // Selecting a session must not silently queue an ls implant task before the Files tab is opened.
    expect(mockApi.writes()).toEqual([]);

    const termTextarea = terminalLog.locator('.xterm-helper-textarea');
    await termTextarea.focus();
    await page.keyboard.type('whoami');
    await page.keyboard.press('Enter');

    await expect(terminalLog).toContainText('$ whoami');
    await expect(terminalLog).toContainText('root');
    expect(mockApi.calls('POST', `/api/c2/sessions/${activeSession.id}/tasks`)[0]?.body).toEqual({
        task_type: 'shell',
        payload: { command: 'whoami', timeout_seconds: 60 }
    });

    // Keyboard shortcuts inside xterm: ArrowUp recalls command history, Ctrl+C clears current draft line.
    await termTextarea.focus();
    await page.keyboard.type('draft');
    await expect(terminalLog).toContainText('$ draft');
    await page.keyboard.press('ArrowUp');
    await expect(terminalLog).toContainText('$ whoami');
    await page.keyboard.press('ArrowDown');
    await expect(terminalLog).toContainText('$ draft');
    await page.keyboard.press('Control+c');
    await expect(terminalLog).not.toContainText('$ draft');

    // Opening the Files tab dispatches ls once, renders directory rows, and supports uploading a file to the implant.
    await main.getByRole('tab', { name: label('c2.sessions.files', '文件') }).click();
    await expect(main.locator('.c2-files').getByText('flag.txt')).toBeVisible();
    expect(mockApi.calls('POST', '/api/c2/tasks').length).toBe(1);

    await main.locator('.c2-files input[type="file"]').setInputFiles({
        name: 'agent.bin',
        mimeType: 'application/octet-stream',
        buffer: Buffer.from('0123456789abcdef')
    });
    await expect(main.locator('.c2-files').getByText('agent.bin')).toBeVisible();
    expect(mockApi.calls('POST', '/api/c2/files/upload')).toHaveLength(1);

    // Switching to another session (Curl beacon) and switching back preserves the xterm buffer transcript.
    await main.locator('.c2-session-item').filter({ hasText: 'curl_10.0.2.22' }).click();
    await expect(main.locator('.c2-terminal')).toContainText(label('c2.sessions.curlBeaconTitle', '轻量级 Curl 信标'));

    await main.locator('.c2-session-item').filter({ hasText: 'prod-centos' }).click();
    await expect(main.locator('.c2-terminal-log')).toContainText('$ whoami');
    await expect(main.locator('.c2-terminal-log')).toContainText('root');

    const restoredTextarea = main.locator('.c2-terminal-log .xterm-helper-textarea');
    await restoredTextarea.focus();
    await page.keyboard.press('Control+l');
    await expect(main.locator('.c2-terminal-log')).not.toContainText('$ whoami');

    // Sleep drawer quick preset (30s) and interval preview.
    await main.getByRole('button', { name: label('c2.sessions.btnSleep', 'Sleep') }).click();
    const drawer = page.locator('.semi-sidesheet-inner:visible');
    await drawer.getByRole('button', { name: '30s', exact: true }).click();
    await drawer.getByRole('button', { name: /确定|保存|Confirm|OK|Save/ }).click();
    await expect.poll(() => mockApi.calls('PUT', `/api/c2/sessions/${activeSession.id}/sleep`)[0]?.body).toEqual({
        sleep_seconds: 30,
        jitter_percent: 0
    });

    // Kill session button dispatches an exit task after confirmation.
    await main.getByRole('button', { name: label('c2.sessions.kill', '终止会话') }).click();
    await page.locator('.semi-modal-content:visible').getByRole('button', { name: /确定|确认|Confirm|OK/ }).click();
    await expect.poll(() => mockApi.calls('POST', `/api/c2/sessions/${activeSession.id}/tasks`).at(-1)?.body).toEqual({
        task_type: 'exit',
        payload: {}
    });
    await expect(page.locator('.semi-modal-content:visible')).toHaveCount(0);

    // Batch checkbox selection and batch delete.
    await main.locator('.c2-session-item').filter({ hasText: 'curl_10.0.2.22' }).locator('.c2-session-item-check .semi-checkbox').click();
    await main.getByRole('button', { name: label('c2.sessions.batchDelete', '批量删除') }).click();
    await page.locator('.semi-modal-content:visible').getByRole('button', { name: /确定|确认|Confirm|OK/ }).click();
    await expect.poll(() => mockApi.calls('DELETE', '/api/c2/sessions').at(-1)?.body).toEqual({
        ids: [curlSession.id]
    });

    expect(mockApi.pageErrors).toEqual([]);
    expect(mockApi.unexpected).toEqual([]);
});

test('webshell workspace renders interactive xterm terminal and reruns commands from history', async ({ page, mockApi }) => {
    const conn = {
        id: 'ws_php_01',
        url: 'http://10.0.3.15/shell.php',
        type: 'php',
        method: 'post',
        encoding: 'utf-8',
        os: 'linux',
        remark: '测试站点 Shell'
    };

    mockApi.respond('GET', '/api/webshell/connections', { json: [conn] });
    mockApi.respond('GET', `/api/webshell/connections/${conn.id}/state`, { json: { state: { memo: '记录项', commands: [] } } });
    mockApi.respond('PUT', `/api/webshell/connections/${conn.id}/state`, { json: { ok: true } });
    mockApi.respond('POST', '/api/webshell/exec', req => ({
        json: { ok: true, output: `uid=33(www-data) [${req.body.command}]\n` }
    }));

    const main = await visit(page, 'webshell');
    await main.locator('.webshell-conn-item').filter({ hasText: '测试站点 Shell' }).click();

    await expect(main.getByRole('tab', { name: label('webshell.tabTerminal', '虚拟终端') })).toBeVisible();
    await expect(main.getByRole('tab', { name: label('webshell.tabFileManager', '文件管理') })).toBeVisible();
    await expect(main.getByRole('tab', { name: label('webshell.tabHistory', '命令历史') })).toBeVisible();
    await expect(main.getByRole('tab', { name: label('webshell.tabAiSessions', 'AI 会话') })).toBeVisible();
    await expect(main.getByRole('tab', { name: label('webshell.tabMemo', '备忘录') })).toBeVisible();

    // Selecting a connection must not invoke /api/webshell/file until File Manager tab is opened.
    expect(mockApi.calls('POST', '/api/webshell/file')).toHaveLength(0);

    const wsTerm = main.locator('.webshell-terminal-log');
    const wsTextarea = wsTerm.locator('.xterm-helper-textarea');
    await wsTextarea.focus();
    await page.keyboard.type('id');
    await page.keyboard.press('Enter');
    await expect(wsTerm).toContainText('uid=33(www-data) [id]');
    expect(mockApi.calls('POST', '/api/webshell/exec')).toHaveLength(1);

    // Rerunning from Command History switches back to Terminal and executes the command inside xterm.
    await main.getByRole('tab', { name: label('webshell.tabHistory', '命令历史') }).click();
    await main.locator('.webshell-history').getByRole('button', { name: label('webshell.rerun', '再执行') }).click();
    await expect.poll(() => mockApi.calls('POST', '/api/webshell/exec').length).toBe(2);
    await expect(main.locator('.webshell-terminal-log')).toBeVisible();

    expect(mockApi.pageErrors).toEqual([]);
    expect(mockApi.unexpected).toEqual([]);
});

test('settings terminal section connects multi-tab WebSocket PTY shell and syncs resize', async ({ page, mockApi }) => {
    const receivedFrames = [];
    let socketCount = 0;

    await page.routeWebSocket('**/api/terminal/ws*', ws => {
        socketCount += 1;
        const idx = socketCount;
        ws.send(`kali-pty-${idx}# `);
        ws.onMessage(message => {
            const text = typeof message === 'string' ? message : Buffer.from(message).toString('utf8');
            receivedFrames.push(text);
            if (!text.startsWith('{') && text.includes('\r')) {
                ws.send('\r\nLinux kali 6.12-amd64\r\nkali-pty-' + idx + '# ');
            }
        });
    });

    await page.goto('/static/app/#/settings?section=terminal');
    const main = await ready(page);

    const pane1 = main.locator('.settings-terminal-pane[data-tab-id="1"]');
    await expect(pane1).toContainText('kali-pty-1#');
    await expect.poll(() => receivedFrames.some(frame => frame.includes('"type":"resize"'))).toBe(true);

    const textarea1 = pane1.locator('.xterm-helper-textarea');
    await textarea1.focus();
    await page.keyboard.type('uname -a');
    await page.keyboard.press('Enter');
    await expect(pane1).toContainText('Linux kali 6.12-amd64');

    // Open a second independent PTY tab and close it cleanly.
    await main.locator('.settings-terminal-tab-add').click();
    const pane2 = main.locator('.settings-terminal-pane[data-tab-id="2"]');
    await expect(pane2).toContainText('kali-pty-2#');
    expect(socketCount).toBe(2);

    await main.locator('.settings-terminal-tab.is-active .settings-terminal-tab-close').click();
    await expect(main.locator('.settings-terminal-tab')).toHaveCount(1);
    await expect(pane1).toBeVisible();

    expect(mockApi.pageErrors).toEqual([]);
    expect(mockApi.unexpected).toEqual([]);
});

test('c2 tasks create drawer offers session picker dropdown without requiring manual packet inspection', async ({ page, mockApi }) => {
    mockApi.respond('GET', '/api/c2/sessions', {
        json: {
            sessions: [{
                id: 's_kali_99',
                hostname: 'kali-box',
                username: 'root',
                internalIp: '192.168.2.8',
                status: 'active'
            }]
        }
    });
    mockApi.respond('POST', '/api/c2/tasks', {
        json: { task: { id: 't_manual_1', sessionId: 's_kali_99', taskType: 'shell', status: 'queued' } }
    });

    const main = await visit(page, 'c2-tasks');
    await main.getByRole('button', { name: label('c2.tasks.createTitle', '下发任务') }).click();
    const drawer = page.locator('.semi-sidesheet-inner:visible');
    await expect.poll(() => mockApi.calls('GET', '/api/c2/sessions').filter(c => c.fulfilled).length).toBeGreaterThan(0);
    await drawer.locator('.semi-select').first().click();
    await page.locator('.semi-select-option', { hasText: 's_kali_99' }).click();
    await drawer.getByPlaceholder('whoami').fill('id');
    await drawer.getByRole('button', { name: label('c2.tasks.createSubmit', '下发') }).click();

    await expect.poll(() => mockApi.calls('POST', '/api/c2/tasks')[0]?.body).toMatchObject({
        session_id: 's_kali_99',
        task_type: 'shell',
        payload: { command: 'id', timeout_seconds: 60 }
    });
    expect(mockApi.pageErrors).toEqual([]);
    expect(mockApi.unexpected).toEqual([]);
});

test.describe('settings terminal permission guard', () => {
    test.use({ appPermissions: UI_PERMISSIONS });

    test('users without terminal:execute see permission banner and open no WebSocket', async ({ page, mockApi }) => {
        await page.goto('/static/app/#/settings?section=terminal');
        const main = await ready(page);
        await expect(main).toContainText('terminal:execute');
        await expect(main.locator('.settings-terminal-shell')).toHaveCount(0);
        expect(mockApi.pageErrors).toEqual([]);
        expect(mockApi.unexpected).toEqual([]);
    });
});
