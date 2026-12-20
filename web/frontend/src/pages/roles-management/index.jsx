import { useMemo, useState } from 'react';
import { Button, Input, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { IconDelete, IconEdit, IconPlus, IconRefresh, IconSearch } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { useResource } from '../../components/hooks';
import {
    DataTable, ErrorBanner, PageHeader, SectionCard, confirmAction, toastError, toastSuccess
} from '../../components/ui';
import RoleEditorDrawer, { DEFAULT_ROLE_NAME, formatRoleIcon } from './role-editor-drawer';
import './page.css';

const { Text } = Typography;

function sortRoles(list) {
    return [...list].sort((a, b) => {
        if (a?.name === DEFAULT_ROLE_NAME && b?.name !== DEFAULT_ROLE_NAME) return -1;
        if (b?.name === DEFAULT_ROLE_NAME && a?.name !== DEFAULT_ROLE_NAME) return 1;
        return String(a?.name || '').localeCompare(String(b?.name || ''), 'en-US');
    });
}

export default function RolesManagementPage() {
    const t = useT();
    const { hasPermission } = useAuth();
    const canWrite = hasPermission('roles:write');
    const canDelete = hasPermission('roles:delete');

    const [search, setSearch] = useState('');
    const [editorState, setEditorState] = useState(null); // null | { role: object | null }

    const roles = useResource(() => api.get('/roles'), []);
    const rows = useMemo(() => {
        const list = Array.isArray(roles.data?.roles) ? sortRoles(roles.data.roles) : [];
        if (!search.trim()) return list;
        const needle = search.trim().toLowerCase();
        return list.filter(role =>
            [role.name, role.description, role.workflow_id].some(value => String(value || '').toLowerCase().includes(needle))
        );
    }, [roles.data, search]);

    const remove = role => confirmAction({
        title: t('rbac.removeRole', { name: role.name }),
        content: t('roles.catalog.unlink'),
        onOk: async () => {
            try {
                await api.del(`/roles/${encodeURIComponent(role.name)}`);
                toastSuccess(t('common.deleted'));
                roles.reload();
            } catch (error) {
                toastError(error, t('roles.catalog.failure'));
            }
        }
    });

    const columns = [
        {
            title: t('common.role'), dataIndex: 'name', render: (value, record) => {
                const isDefault = value === DEFAULT_ROLE_NAME;
                const icon = formatRoleIcon(record.icon) || (isDefault ? '🔵' : '👤');
                return (
                    <div className="cs-role-name-cell">
                        <span className="cs-role-icon-badge" aria-hidden="true">{icon}</span>
                        <Space vertical spacing={0} align="start">
                            <Space spacing={6}>
                                <Text strong>{isDefault ? t('chat.defaultRole') : value}</Text>
                                {isDefault && <Tag size="small" color="blue">{t('chat.defaultRole')}</Tag>}
                                {record.enabled === false && <Tag size="small" color="grey">{t('roles.catalog.disabled')}</Tag>}
                            </Space>
                            <Text type="tertiary" ellipsis={{ showTooltip: true }} style={{ maxWidth: 460 }}>
                                {record.description || '—'}
                            </Text>
                        </Space>
                    </div>
                );
            }
        },
        {
            title: t('roles.catalog.tools'), dataIndex: 'tools', width: 260,
            render: (value, record) => {
                if (record.name === DEFAULT_ROLE_NAME) {
                    return <Text type="tertiary">{t('roles.catalog.all')}</Text>;
                }
                return Array.isArray(value) && value.length
                    ? (
                        <Space wrap spacing={4}>
                            {value.slice(0, 4).map(tool => <Tag size="small" key={tool}>{tool}</Tag>)}
                            {value.length > 4 && <Text type="tertiary">+{value.length - 4}</Text>}
                        </Space>
                    )
                    : <Text type="tertiary">{t('roles.catalog.all')}</Text>;
            }
        },
        {
            title: t('roles.catalog.workflow'), dataIndex: 'workflow_id', width: 180,
            render: (value, record) => (value ? (
                <Space spacing={4} wrap>
                    <Text>{value}</Text>
                    {record.workflow_policy === 'off' && <Tag size="small" color="grey">{t('roles.catalog.manual')}</Tag>}
                </Space>
            ) : '—')
        }
    ];

    if (canWrite || canDelete) {
        columns.push({
            title: t('common.actions'), width: 150, render: (_, record) => (
                <Space>
                    {canWrite && (
                        <Button
                            size="small"
                            theme="borderless"
                            icon={<IconEdit />}
                            onClick={() => setEditorState({ role: record })}
                        >
                            {t('common.edit')}
                        </Button>
                    )}
                    {canDelete && record.name !== DEFAULT_ROLE_NAME && (
                        <Button
                            size="small"
                            theme="borderless"
                            type="danger"
                            icon={<IconDelete />}
                            aria-label={t('roles.catalog.delete', { name: record.name })}
                            onClick={() => remove(record)}
                        />
                    )}
                </Space>
            )
        });
    }

    return (
        <div>
            <PageHeader
                title={t('roles.title', null, "Role Management")}
                description={t('roles.catalog.description')}
                extra={(
                    <Space>
                        <Button icon={<IconRefresh />} onClick={() => roles.reload()} loading={roles.loading}>{t('common.refresh')}</Button>
                        {canWrite && (
                            <Button
                                theme="solid"
                                type="primary"
                                icon={<IconPlus />}
                                onClick={() => setEditorState({ role: null })}
                            >
                                {t('rbac.createRole')}
                            </Button>
                        )}
                    </Space>
                )}
            />
            <SectionCard title={t('roles.catalog.total', { count: rows.length })}>
                <ErrorBanner error={roles.error} onRetry={() => roles.reload()} />
                <DataTable
                    columns={columns}
                    dataSource={rows}
                    rowKey="name"
                    loading={roles.loading}
                    pagination={{ pageSize: 20 }}
                    toolbar={
                        <Input
                            prefix={<IconSearch />}
                            value={search}
                            onChange={setSearch}
                            placeholder={t('roles.catalog.search')}
                            showClear
                            style={{ width: 260 }}
                        />
                    }
                />
            </SectionCard>

            <RoleEditorDrawer
                visible={Boolean(editorState)}
                role={editorState?.role || null}
                onCancel={() => setEditorState(null)}
                onSaved={() => {
                    setEditorState(null);
                    roles.reload();
                }}
            />
        </div>
    );
}
