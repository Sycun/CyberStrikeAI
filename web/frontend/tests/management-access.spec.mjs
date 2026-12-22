import { test, expect, visit, label, UI_PERMISSIONS } from './fixtures.mjs';

function access(mockApi, permissions, scopes = {}) {
    mockApi.respond('GET', '/api/auth/validate', { json: {
        ...mockApi.reads.get('/api/auth/validate'),
        scope: 'all', permissions, permission_scopes: scopes
    } });
}

async function refresh(page) {
    await page.locator('.cs-user-trigger').click();
    await page.getByText(label('auth.refreshSession'), { exact: true }).click();
    await expect(page.getByText(label('auth.sessionRefreshed'), { exact: true }).first()).toBeVisible();
}

test('role directory and navigation disappear when read access is revoked', async ({ page, mockApi }) => {
    access(mockApi, [...UI_PERMISSIONS, 'rbac:write']);
    mockApi.respond('GET', '/api/rbac/roles', { json: { roles: [{ id: 'example', name: 'Example role', permissions: [] }] } });
    const main = await visit(page, 'platform-rbac');
    const role = main.getByText('Example role', { exact: true });
    await expect(role).toBeVisible();
    const nav = page.locator('.cs-nav-section').getByText(label('nav.platformRbac'), { exact: true });
    await expect(nav).toBeVisible();
    access(mockApi, UI_PERMISSIONS.filter(p => p !== 'rbac:read'));
    await refresh(page);
    await expect(main.getByText(label('common.forbidden'), { exact: true })).toBeVisible();
    await expect(role).toHaveCount(0);
    await expect(nav).toHaveCount(0);
    const count = mockApi.calls('GET', '/api/rbac/roles').length;
    await page.reload();
    await expect(main.getByText(label('common.forbidden'), { exact: true })).toBeVisible();
    expect(mockApi.calls('GET', '/api/rbac/roles')).toHaveLength(count);
    expect(mockApi.writes()).toEqual([]);
});

test('scope refresh replaces the audit list and removes revoked exports', async ({ page, mockApi }) => {
    access(mockApi, UI_PERMISSIONS);
    const personal = { id: 'a', actor: 'alice', message: 'Personal notice' };
    const other = { id: 'b', actor: 'bob', message: 'Other notice' };
    mockApi.respond('GET', '/api/audit/meta', { json: { enabled: true } });
    mockApi.respond('GET', '/api/audit/logs', { json: { logs: [personal, other], total: 2 } });
    mockApi.respond('GET', '/api/audit/summary', { json: { total: 2 } });
    mockApi.respond('GET', '/api/audit/logs/b', { json: { log: other } });
    const main = await visit(page, 'settings?section=audit');
    await main.getByText('Other notice', { exact: true }).click();
    await expect(page.locator('.settings-audit-message-block')).toContainText('Other notice');
    await page.locator('.semi-sidesheet:visible .semi-sidesheet-close').click();
    await expect(page.locator('.settings-audit-message-block')).not.toBeVisible();
    mockApi.respond('GET', '/api/audit/logs', { json: { logs: [personal], total: 1 } });
    mockApi.respond('GET', '/api/audit/summary', { json: { total: 1 } });
    access(mockApi, UI_PERMISSIONS, { 'audit:read': 'own' });
    await refresh(page);
    await expect(main.getByText('Other notice', { exact: true })).toHaveCount(0);
    await expect(main.getByText('Personal notice', { exact: true })).toBeVisible();
    access(mockApi, UI_PERMISSIONS.filter(p => p !== 'audit:read'));
    await refresh(page);
    await expect(main.getByText('Personal notice', { exact: true })).toHaveCount(0);
    await expect(main.getByRole('button', { name: label('settingsAudit.exportJson') })).toHaveCount(0);
    expect(mockApi.writes()).toEqual([]);
});

test('a broad account scope cannot replace a restricted backup permission', async ({ page, mockApi }) => {
    const permissions = [...UI_PERMISSIONS, 'config:write'];
    access(mockApi, permissions, { 'config:write': 'assigned' });
    const main = await visit(page, 'settings?section=backup');
    const button = main.getByRole('button', { name: label('backup.exportBtn'), exact: true });
    await expect(button).toBeDisabled();
    access(mockApi, permissions, { 'config:write': 'all' });
    await refresh(page);
    await expect(button).toBeEnabled();
    expect(mockApi.writes()).toEqual([]);
});

test('a server denial clears an open audit view before the next permission refresh', async ({ page, mockApi }) => {
    const row = { id: 'one', actor: 'alice', message: 'Archived notice' };
    const response = { json: { logs: [row], total: 1 } };
    mockApi.respond('GET', '/api/audit/logs', response);
    mockApi.respond('GET', '/api/audit/meta', { json: { enabled: true } });
    mockApi.respond('GET', '/api/audit/summary', { json: { total: 1 } });
    const main = await visit(page, 'settings?section=audit');
    await expect(main.getByText(row.message, { exact: true })).toBeVisible();
    mockApi.respond('GET', '/api/audit/logs/export', { status: 403, json: { error: 'Audit access revoked' } });
    await main.getByRole('button', { name: label('settingsAudit.exportJson'), exact: true }).click();
    const error = main.locator('.cs-error-banner:visible');
    await expect(error).toContainText('Audit access revoked');
    await expect(main.getByText(row.message, { exact: true })).toHaveCount(0);
    await expect(main.getByRole('button', { name: label('settingsAudit.exportCsv') })).toHaveCount(0);
    mockApi.respond('GET', '/api/audit/logs', { json: { logs: [], total: 0 } });
    mockApi.respond('GET', '/api/audit/summary', { json: { total: 0 } });
    await error.getByRole('button', { name: label('common.refresh') }).click();
    await expect(main.getByRole('button', { name: label('settingsAudit.exportCsv') })).toBeVisible();
    await expect(main.getByText(row.message, { exact: true })).toHaveCount(0);
    expect(mockApi.calls('GET', '/api/audit/logs/export')).toHaveLength(1);
    expect(mockApi.writes()).toEqual([]);
});

test('a user directory denial hides the other previously loaded administrative tables', async ({ page, mockApi }) => {
    mockApi.respond('GET', '/api/rbac/roles', { json: { roles: [{ id: 'example', name: 'Example role', permissions: [] }] } });
    const main = await visit(page, 'platform-rbac');
    await expect(main.getByText('Example role', { exact: true })).toBeVisible();
    mockApi.respond('GET', '/api/rbac/users', { status: 403, json: { error: 'Directory access revoked' } });
    await main.getByRole('button', { name: label('common.refresh') }).first().click();
    await expect(main.locator('.cs-error-banner:visible')).toContainText('Directory access revoked');
    await expect(main.getByText('Example role', { exact: true })).toHaveCount(0);
    expect(mockApi.writes()).toEqual([]);
});
