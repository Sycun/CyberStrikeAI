import { useMemo, useState } from 'react';
import {
    Button, Checkbox, Form, Input, Space, Tabs, Tag, Typography
} from '@douyinfe/semi-ui';
import { IconDelete, IconEdit, IconPlus, IconRefresh } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { useResource } from '../../components/hooks';
import {
    Drawer, DataTable, ErrorBanner, PageHeader, SectionCard, confirmAction, toastError, toastSuccess
} from '../../components/ui';

import ResourceGrant from './ResourceGrant';
import { formatDateTime } from '../../lib/format';

const { Text } = Typography;

function PermissionPicker({ value = [], options, onChange }) {
    const t = useT();
    const groups = useMemo(() => {
        const map = new Map();
        options.forEach(key => {
            const [resource] = key.split(':');
            if (!map.has(resource)) map.set(resource, []);
            map.get(resource).push(key);
        });
        return [...map.entries()].sort((a, b) => a[0].localeCompare(b[0]));
    }, [options]);
    return (
        <div style={{ maxHeight: 320, overflow: 'auto', border: '1px solid var(--semi-color-border)', borderRadius: 8, padding: 12 }}>
            {groups.map(([resource, keys]) => (
                <div key={resource} style={{ marginBottom: 10 }}>
                    <Text type="tertiary" style={{ fontSize: 12 }} title={resource}>
                        {t(`rbac.permissionModules.${resource}`, null, resource)}
                    </Text>
                    <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, marginTop: 4 }}>
                        {keys.map(key => (
                            <Checkbox
                                key={key}
                                checked={value.includes(key)}
                                onChange={event => {
                                    const next = new Set(value);
                                    if (event.target.checked) next.add(key);
                                    else next.delete(key);
                                    onChange([...next]);
                                }}
                            >
                                <span title={key}>{t(`rbac.actions.${key.split(':')[1]}`, null, key)}</span>
                            </Checkbox>
                        ))}
                    </div>
                </div>
            ))}
        </div>
    );
}

export default function PlatformRbacPage() {
    const { accessKey } = useAuth();
    return <Directory key={accessKey('rbac:read', 'rbac:write')} />;
}

function Directory() {
    const t = useT();
    const { hasPermission } = useAuth();
    const canWrite = hasPermission('rbac:write');
    const [tab, setTab] = useState('roles');
    const [roleEditor, setRoleEditor] = useState(null);
    const [userEditor, setUserEditor] = useState(null);
    const [grantOpen, setGrantOpen] = useState(false);
    const [saving, setSaving] = useState(false);

    const metadata = useResource(() => api.get('/rbac/metadata'), []);
    const roles = useResource(() => api.get('/rbac/roles'), []);
    const users = useResource(() => api.get('/rbac/users'), []);
    const assignments = useResource(() => api.get('/rbac/resource-assignments'), []);

    const permissionKeys = metadata.data?.permissions ? Object.keys(metadata.data.permissions) : [];
    const roleRows = Array.isArray(roles.data?.roles) ? roles.data.roles : [];
    const userRows = Array.isArray(users.data?.users) ? users.data.users : [];
    const assignmentRows = Array.isArray(assignments.data?.assignments) ? assignments.data.assignments : [];
    // Translate only built-in roles. Editors and request bodies use the original data.
    const roleText = (role, field) => role.is_system
        ? t(`rbac.systemRoles.${role.id}.${field}`, null, role[field] || '—')
        : role[field] || '—';
    const scopeName = scope => t(`rbac.scopes.${scope}.label`, null, scope);
    const roleNames = new Map(roleRows.map(role => [role.id, roleText(role, 'name')]));
    const roleOptions = Array.from(roleNames, ([value, label]) => ({ value, label }));
    const userNames = new Map(userRows.map(user => [user.id, user.display_name || user.username]));

    const saveRole = async () => {
        const values = await roleEditor.form.validate();
        setSaving(true);
        try {
            const payload = {
                name: values.name.trim(),
                description: values.description || '',
                scope: values.scope || '',
                permissions: roleEditor.permissions || []
            };
            if (roleEditor.role?.id) await api.put(`/rbac/roles/${encodeURIComponent(roleEditor.role.id)}`, payload);
            else await api.post('/rbac/roles', payload);
            toastSuccess(t('rbac.savedRole'));
            setRoleEditor(null);
            roles.reload();
            metadata.reload();
        } catch (error) {
            toastError(error, t('rbac.failedRole'));
        } finally {
            setSaving(false);
        }
    };

    const saveUser = async () => {
        const values = await userEditor.form.validate();
        setSaving(true);
        try {
            const payload = {
                display_name: values.display_name || '',
                enabled: values.enabled !== false,
                roles: values.roles || []
            };
            if (userEditor.user?.id) {
                if (values.password) payload.password = values.password;
                await api.put(`/rbac/users/${encodeURIComponent(userEditor.user.id)}`, payload);
            } else {
                await api.post('/rbac/users', { ...payload, username: values.username.trim(), password: values.password });
            }
            toastSuccess(t('rbac.savedUser'));
            setUserEditor(null);
            users.reload();
        } catch (error) {
            toastError(error, t('rbac.failedUser'));
        } finally {
            setSaving(false);
        }
    };

    const removeRole = role => confirmAction({
        title: t('rbac.removeRole', { name: role.name }),
        onOk: async () => {
            await api.del(`/rbac/roles/${encodeURIComponent(role.id)}`);
            toastSuccess(t('common.deleted'));
            roles.reload();
        }
    });

    const removeUser = user => confirmAction({
        title: t('rbac.removeUser', { name: user.username }),
        onOk: async () => {
            await api.del(`/rbac/users/${encodeURIComponent(user.id)}`);
            toastSuccess(t('common.deleted'));
            users.reload();
        }
    });

    const removeAssignment = row => confirmAction({
        title: t('rbac.removeAssignment'),
        content: `${row.resourceType || ''} ${row.resourceId || ''}`,
        onOk: async () => {
            await api.del(`/rbac/resource-assignments/${encodeURIComponent(row.id)}`);
            toastSuccess(t('common.deleted'));
            assignments.reload();
        }
    });

    const resources = [roles, users, assignments, metadata];
    const denied = resources.find(resource => resource.error?.status === 403);
    const reloadDirectory = () => {
        if (denied) {
            setRoleEditor(null);
            setUserEditor(null);
            setGrantOpen(false);
            resources.forEach(resource => resource.setData(null));
        }
        resources.forEach(resource => resource.reload());
    };
    if (denied) return <ErrorBanner error={denied.error} onRetry={reloadDirectory} />;

    return (
        <div>
            <PageHeader
                title={t('rbac.title', null, '平台权限')}
                description={t('rbac.overview')}
                extra={<Button icon={<IconRefresh />} onClick={reloadDirectory}>{t('common.refresh')}</Button>}
            />
            <Tabs type="line" activeKey={tab} onChange={setTab}>
                <Tabs.TabPane itemKey="roles" tab={t('common.countLabel', { label: t('rbac.tabRoles'), count: roleRows.length })}>
                    <SectionCard
                        extra={canWrite && <Button theme="solid" type="primary" icon={<IconPlus />} onClick={() => setRoleEditor({ role: null, permissions: [], form: {} })}>{t('rbac.createRole')}</Button>}
                    >
                        <ErrorBanner error={roles.error} onRetry={() => roles.reload()} />
                        <DataTable
                            columns={[
                                { title: t('common.role'), dataIndex: 'name', render: (value, record) => <Space vertical spacing={0} align="start"><Text strong>{roleNames.get(record.id)}</Text><Text type="tertiary">{roleText(record, 'description')}</Text></Space> },
                                { title: t('rbac.scope'), dataIndex: 'scope', width: 130, render: value => (value ? <Tag size="small">{scopeName(value)}</Tag> : '—') },
                                { title: t('rbac.permissionColumn'), dataIndex: 'permissions', width: 100, render: value => (Array.isArray(value) ? value.length : 0) },
                                { title: t('rbac.systemBuiltin'), dataIndex: 'is_system', width: 100, render: value => (value ? <Tag size="small" color="blue">{t('common.yes')}</Tag> : t('common.no')) },
                                {
                                    title: t('common.actions'), width: 160, render: (_, record) => (
                                        <Space>
                                            {canWrite && !record.is_system && <Button size="small" theme="borderless" icon={<IconEdit />} onClick={() => setRoleEditor({ role: record, permissions: record.permissions || [], form: {} })}>{t('common.edit')}</Button>}
                                            {canWrite && !record.is_system && <Button size="small" theme="borderless" type="danger" icon={<IconDelete />} onClick={() => removeRole(record)} />}
                                        </Space>
                                    )
                                }
                            ]}
                            dataSource={roleRows}
                            rowKey="id"
                            loading={roles.loading}
                            pagination={{ pageSize: 20 }}
                        />
                    </SectionCard>
                </Tabs.TabPane>
                <Tabs.TabPane itemKey="users" tab={t('common.countLabel', { label: t('rbac.userTab'), count: userRows.length })}>
                    <SectionCard extra={canWrite && <Button theme="solid" type="primary" icon={<IconPlus />} onClick={() => setUserEditor({ user: null, form: {} })}>{t('rbac.newUser')}</Button>}>
                        <ErrorBanner error={users.error} onRetry={() => users.reload()} />
                        <DataTable
                            columns={[
                                { title: t('rbac.username'), dataIndex: 'username', render: (value, record) => <Space vertical spacing={0} align="start"><Text strong>{value}</Text><Text type="tertiary">{record.display_name || '—'}</Text></Space> },
                                { title: t('common.role'), dataIndex: 'roles', width: 260, render: value => (Array.isArray(value) && value.length ? <Space wrap spacing={4}>{value.map(role => <Tag size="small" key={role}>{roleNames.get(role) || role}</Tag>)}</Space> : '—') },
                                { title: t('common.status'), dataIndex: 'enabled', width: 100, render: value => (value === false ? <Tag size="small" color="grey">{t('common.disabled')}</Tag> : <Tag size="small" color="green">{t('common.enabled')}</Tag>) },
                                {
                                    title: t('common.actions'), width: 160, render: (_, record) => (
                                        <Space>
                                            {canWrite && <Button size="small" theme="borderless" icon={<IconEdit />} onClick={() => setUserEditor({ user: record, form: {} })}>{t('common.edit')}</Button>}
                                            {canWrite && <Button size="small" theme="borderless" type="danger" icon={<IconDelete />} onClick={() => removeUser(record)} />}
                                        </Space>
                                    )
                                }
                            ]}
                            dataSource={userRows}
                            rowKey="id"
                            loading={users.loading}
                            pagination={{ pageSize: 20 }}
                        />
                    </SectionCard>
                </Tabs.TabPane>
                <Tabs.TabPane itemKey="assignments" tab={t('common.countLabel', { label: t('rbac.tabAssignments'), count: assignmentRows.length })}>
                    <SectionCard extra={canWrite && <Button theme="solid" icon={<IconPlus />} onClick={() => setGrantOpen(true)}>{t('rbac.addGrant')}</Button>}>
                        <ErrorBanner error={assignments.error} onRetry={() => assignments.reload()} />
                        <DataTable
                            columns={[
                                { title: t('rbac.resourceType'), dataIndex: 'resourceType', width: 160, render: value => value ? t(`rbac.resourceTypes.${value}`, null, value) : '—' },
                                { title: t('rbac.resource'), dataIndex: 'resourceId', render: (value, record) => record.resourceLabel || value || '—' },
                                { title: t('common.user'), dataIndex: 'userId', render: value => userNames.get(value) || value || '—' },
                                { title: t('common.createdAt'), dataIndex: 'createdAt', width: 180, render: value => formatDateTime(value) },
                                {
                                    title: t('common.actions'), width: 100, render: (_, record) => (
                                        canWrite && <Button size="small" theme="borderless" type="danger" icon={<IconDelete />} onClick={() => removeAssignment(record)} />
                                    )
                                }
                            ]}
                            dataSource={assignmentRows}
                            rowKey="id"
                            loading={assignments.loading}
                            pagination={{ pageSize: 20 }}
                        />
                    </SectionCard>
                </Tabs.TabPane>
            </Tabs>

            {canWrite && grantOpen && (
                <ResourceGrant users={userRows} onCancel={() => setGrantOpen(false)} onSaved={() => {
                    setGrantOpen(false);
                    assignments.reload();
                }} />
            )}

            <Drawer
                title={roleEditor?.role ? t('rbac.editRole') : t('rbac.createRole')}
                visible={Boolean(roleEditor)}
                key={roleEditor?.role?.id || 'new-rbac-role'}
                onCancel={() => setRoleEditor(null)}
                onOk={saveRole}
                confirmLoading={saving}
                width={820}
            >
                {roleEditor && (
                    <Form
                        getFormApi={form => setRoleEditor(current => (current ? { ...current, form } : current))}
                        initValues={roleEditor.role ? {
                            name: roleEditor.role.name,
                            description: roleEditor.role.description,
                            scope: roleEditor.role.scope
                        } : {}}
                    >
                        <Form.Input field="name" label={t('rbac.roleName')} rules={[{ required: true, message: t('rbac.requireRole') }]} />
                        <Form.Input field="description" label={t('common.description')} />
                        <Form.Select
                            field="scope"
                            label={t('rbac.scope')}
                            optionList={(metadata.data?.scopes || ['all', 'assigned', 'own']).map(item => ({ value: item, label: scopeName(item) }))}
                        />
                        <Form.Slot label={t('rbac.permissions')}>
                            <PermissionPicker
                                value={roleEditor.permissions}
                                options={permissionKeys}
                                onChange={next => setRoleEditor(current => ({ ...current, permissions: next }))}
                            />
                        </Form.Slot>
                    </Form>
                )}
            </Drawer>

            <Drawer
                title={userEditor?.user ? t('rbac.editUserTitle') : t('rbac.newUser')}
                visible={Boolean(userEditor)}
                key={userEditor?.user?.id || 'new-rbac-user'}
                onCancel={() => setUserEditor(null)}
                onOk={saveUser}
                confirmLoading={saving}
                width={620}
            >
                {userEditor && (
                    <Form
                        getFormApi={form => setUserEditor(current => (current ? { ...current, form } : current))}
                        initValues={userEditor.user ? {
                            username: userEditor.user.username,
                            display_name: userEditor.user.display_name,
                            enabled: userEditor.user.enabled !== false,
                            roles: userEditor.user.roles || []
                        } : { enabled: true, roles: [] }}
                    >
                        <Form.Input field="username" label={t('rbac.username')} disabled={Boolean(userEditor.user)} rules={[{ required: true, message: t('login.usernameRequired') }]} />
                        <Form.Input field="display_name" label={t('rbac.displayName')} />
                        <Form.Input field="password" label={userEditor.user ? t('rbac.resetPasswordOptional') : t('rbac.password')} mode="password" rules={userEditor.user ? [] : [{ required: true, min: 8, message: t('auth.passwordMin') }]} />
                        <Form.Select field="roles" label={t('common.role')} multiple optionList={roleOptions} />
                        <Form.Slot label={t('common.enable')}><Form.Switch field="enabled" /></Form.Slot>
                    </Form>
                )}
            </Drawer>
        </div>
    );
}
