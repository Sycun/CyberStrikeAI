import { test, expect, ready, PROJECT, ASSESSMENT, STAMP } from './fixtures.mjs';

test('deep assessment credentials support multi-select candidates, full-width semicolon splitting, and pending input flush', async ({ page, mockApi }) => {
    const credPath = `/api/deep-assessments/${ASSESSMENT.id}/credentials`;
    const assetsPath = `/api/deep-assessments/${ASSESSMENT.id}/assets`;
    const eventsPath = `/api/deep-assessments/${ASSESSMENT.id}/events`;
    const credentials = [];

    mockApi.respond('GET', eventsPath, { json: { events: [] } });
    mockApi.respond('GET', assetsPath, {
        json: {
            coverage: { linked: 2, with_observed_evidence: 1 },
            assets: [
                { id: 'asset-sso', host: 'account.example.test', domain: 'account.example.test', port: 443, protocol: 'https', status: 'active', last_seen_at: STAMP },
                { id: 'asset-mall', host: 'mall.example.test', domain: 'mall.example.test', port: 443, protocol: 'https', status: 'active', last_seen_at: STAMP }
            ],
            nodes: [
                {
                    id: 'endpoint:sso-login',
                    kind: 'endpoint',
                    state: 'inventory',
                    title: 'POST /sso/login',
                    body: JSON.stringify({ id: 'endpoint:sso-login', asset_id: 'asset-sso', method: 'POST', path: '/sso/login' }),
                    asset_ids: ['asset-sso']
                }
            ],
            edges: [],
            total: 2,
            next_offset: 2,
            has_more: false
        }
    });
    mockApi.respond('GET', credPath, () => ({ json: { credentials } }));
    mockApi.respond('POST', credPath, ({ body }) => {
        const saved = {
            id: 'cred:sso-user-a',
            task_id: ASSESSMENT.id,
            label: body.label,
            role_tag: body.role_tag,
            auth_kind: body.auth_kind,
            username: body.username,
            target_scope: body.target_scope,
            target_scopes: body.target_scopes,
            secret_hint: '••••FAKE',
            notes: body.notes,
            revision: 1,
            updated_at: STAMP
        };
        credentials.splice(0, credentials.length, saved);
        return { status: 201, json: { credential: saved } };
    });

    await page.goto(`/static/app/#/deep-assessments?id=${ASSESSMENT.id}&tab=assets`);
    const main = await ready(page);

    await main.getByRole('button', { name: '新增凭据' }).click();
    const drawer = page.getByRole('dialog', { name: '新增测试凭据' });
    await expect(drawer).toBeVisible();

    await drawer.getByLabel('凭据名称').fill('统一账号A');
    await drawer.getByLabel('角色标识（推荐）').fill('user_a');
    await drawer.getByLabel('密码 / Token 原文').fill('FAKE-CREDENTIAL-ONLY-FOR-TEST');

    const scopeSelect = drawer.locator('.semi-select').filter({ hasText: /可多选关联目标|https:\/\// }).first();
    await scopeSelect.click();

    // 1. Multi-select discovered login endpoint & linked asset from dropdown
    await page.getByRole('option', { name: 'https://account.example.test/sso/login' }).click();
    await page.getByRole('option', { name: 'https://mall.example.test' }).click();

    // 2. Type full-width Chinese semicolon '；' to auto-split into a tag, then leave trailing pending input without pressing Enter
    const scopeInput = scopeSelect.locator('input');
    await scopeInput.fill('https://bbs.example.test/login；');
    await expect(scopeSelect).toContainText('https://bbs.example.test/login');
    await scopeInput.fill('https://h5.example.test/auth');

    await drawer.getByRole('button', { name: '加密保存' }).click();

    await expect.poll(() => mockApi.calls('POST', credPath).length).toBe(1);
    const submitted = mockApi.calls('POST', credPath)[0].body;
    expect(submitted.target_scopes).toEqual([
        'https://account.example.test/sso/login',
        'https://mall.example.test',
        'https://bbs.example.test/login',
        'https://h5.example.test/auth'
    ]);
    expect(submitted.target_scope).toBe(
        'https://account.example.test/sso/login; https://mall.example.test; https://bbs.example.test/login; https://h5.example.test/auth'
    );

    await expect(main.getByText('https://account.example.test/sso/login')).toBeVisible();
    await expect(main.getByText('https://h5.example.test/auth')).toBeVisible();
});

test('project credentials support multi-select scope targets, semicolon splitting, and editing scopes', async ({ page, mockApi }) => {
    const projectPath = `/api/projects/${PROJECT.id}`;
    const credPath = `/api/projects/${PROJECT.id}/credentials`;
    const credentials = [];

    mockApi.respond('GET', projectPath, {
        json: {
            ...PROJECT,
            scope_json: JSON.stringify({ targets: ['app.example.test', '10.10.0.0/16'] })
        }
    });
    mockApi.respond('GET', credPath, () => ({ json: { credentials } }));
    mockApi.respond('POST', credPath, ({ body }) => {
        const created = {
            id: 'proj-cred-1',
            project_id: PROJECT.id,
            label: body.label,
            role_tag: body.role_tag,
            auth_kind: body.auth_kind,
            username: body.username,
            target_scope: body.target_scope,
            target_scopes: body.target_scopes,
            allowed_purposes: body.allowed_purposes,
            secret_hint: '••••FAKE',
            status: 'active',
            revision: 1,
            created_at: STAMP,
            updated_at: STAMP
        };
        credentials.push(created);
        return { status: 201, json: { credential: created } };
    });
    mockApi.respond('PUT', `${credPath}/proj-cred-1`, ({ body }) => {
        const updated = {
            ...credentials[0],
            label: body.label,
            target_scope: body.target_scope,
            target_scopes: body.target_scopes,
            revision: 2
        };
        credentials[0] = updated;
        return { status: 200, json: { credential: updated } };
    });

    await page.goto(`/static/app/#/projects?id=${PROJECT.id}&tab=settings`);
    const main = await ready(page);

    await main.getByRole('button', { name: '新增凭据' }).click();
    await main.getByPlaceholder('名称（如：测试管理员 Token）').fill('项目统一凭据');
    await main.getByPlaceholder('密钥 / Token / Cookie / 密码值（加密保存，不回显）').fill('FAKE-PROJECT-SECRET-TOKEN');

    const scopeSelect = main.locator('.semi-select').filter({ has: page.locator('input[aria-label="目标范围"]') }).first();
    await scopeSelect.click();
    await page.getByRole('option', { name: 'app.example.test' }).click();
    await scopeSelect.locator('input').fill('api.example.test；10.20.0.0/16');

    await main.getByRole('button', { name: '加密保存' }).click();

    await expect.poll(() => mockApi.calls('POST', credPath).length).toBe(1);
    const createdBody = mockApi.calls('POST', credPath)[0].body;
    expect(createdBody.target_scopes).toEqual(['app.example.test', 'api.example.test', '10.20.0.0/16']);
    expect(createdBody.target_scope).toBe('app.example.test; api.example.test; 10.20.0.0/16');

    const credRow = main.getByRole('row', { name: /项目统一凭据/ });
    await credRow.getByRole('button', { name: '编辑' }).click();
    const editScopeSelect = main.locator('.semi-select').filter({ has: page.locator('input[aria-label="目标范围"]') }).first();
    await editScopeSelect.click();
    await page.getByRole('option', { name: '10.10.0.0/16' }).click();
    await main.getByRole('button', { name: '加密保存' }).click();

    await expect.poll(() => mockApi.calls('PUT', `${credPath}/proj-cred-1`).length).toBe(1);
    const updatedBody = mockApi.calls('PUT', `${credPath}/proj-cred-1`)[0].body;
    expect(updatedBody.target_scopes).toEqual(['app.example.test', 'api.example.test', '10.20.0.0/16', '10.10.0.0/16']);
});
