import { test, expect, label, ready, PROJECT, UI_PERMISSIONS } from './fixtures.mjs';

test.describe('permanent project deletion', () => {
    test.use({ appPermissions: [...UI_PERMISSIONS, 'project:delete'] });

    for (const entry of ['settings', 'vulnerabilities']) {
        test(`cancel and then confirm from ${entry}`, async ({ page, mockApi }) => {
            const path = `/api/projects/${PROJECT.id}`;
            let deleted = false;
            mockApi.respond('DELETE', path, () => {
                deleted = true;
                return { json: { success: true } };
            });
            mockApi.respond('GET', '/api/projects', () => ({
                json: { projects: deleted ? [] : [PROJECT], total: deleted ? 0 : 1 }
            }));
            await page.goto(entry === 'settings'
                ? `/static/app/#/projects?id=${PROJECT.id}&tab=settings`
                : `/static/app/#/vulnerabilities?project_id=${PROJECT.id}`);
            const main = await ready(page);
            const remove = main.getByRole('button', { name: '删除项目', exact: true });
            await remove.click();
            await expect(page.getByText(`永久删除「${PROJECT.name}」`, { exact: false })).toBeVisible();
            await page.getByRole('button', { name: '取消', exact: true }).click();
            expect(mockApi.calls('DELETE', path)).toHaveLength(0);
            await remove.click();
            await page.getByRole('button', { name: '永久删除', exact: true }).click();
            await expect.poll(() => mockApi.calls('DELETE', path).length).toBe(1);
            await expect(page).not.toHaveURL(new RegExp(PROJECT.id));
            await expect(remove).toHaveCount(0);
        });
    }
});

test('finding write permission does not expose permanent project deletion', async ({ page }) => {
    await page.goto(`/static/app/#/vulnerabilities?project_id=${PROJECT.id}`);
    const main = await ready(page);
    await expect(main.getByRole('button', { name: '删除项目', exact: true })).toHaveCount(0);
});

test.describe('unbound filter guard', () => {
    test.use({ appPermissions: [...UI_PERMISSIONS, 'project:delete'] });

    test('unbound project sentinel does not expose delete button', async ({ page }) => {
        await page.goto('/static/app/#/vulnerabilities?project_id=__none__');
        const main = await ready(page);
        await expect(main.getByRole('button', { name: '删除项目', exact: true })).toHaveCount(0);
    });
});

test.describe('project cleanup status', () => {
    test.use({ appPermissions: [...UI_PERMISSIONS, 'project:delete'] });
    for (const status of [202, 403, 409]) {
        test(`confirmed deletion reports HTTP ${status} without replay`, async ({ page, mockApi }) => {
            const path = `/api/projects/${PROJECT.id}`;
            const error = status === 403 ? 'Access denied' : 'Project busy';
            let removed = false;
            mockApi.respond('DELETE', path, () => {
                removed = status === 202;
                return { status, json: removed ? { cleanup_pending: true } : { error } };
            });
            mockApi.respond('GET', '/api/projects', () => ({
                json: { projects: removed ? [] : [PROJECT], total: removed ? 0 : 1 }
            }));
            await page.goto(`/static/app/#/projects?id=${PROJECT.id}&tab=settings`);
            const main = await ready(page);
            const remove = main.getByRole('button', { name: label('projects.deleteProject'), exact: true });
            await remove.click();
            expect(mockApi.calls('DELETE', path)).toHaveLength(0);
            await page.getByRole('button', { name: label('projects.deletePermanently'), exact: true }).click();
            await expect(page.getByText(status === 202 ? label('projects.cleanupPending') : error, { exact: true })).toBeVisible();
            await expect(page.getByText(label('projects.projectDeleted'), { exact: true })).toHaveCount(0);
            if (status === 202) await expect(remove).toHaveCount(0);
            else await expect(remove).toBeVisible();
            expect(mockApi.calls('DELETE', path)).toHaveLength(1);
        });
    }
});
