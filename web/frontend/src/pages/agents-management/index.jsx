import { useState } from 'react';
import { Button, Form, Input, Select, Space, Switch, Tag, Typography } from '@douyinfe/semi-ui';
import { IconDelete, IconEdit, IconPlus, IconRefresh, IconSearch } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { useResource } from '../../components/hooks';
import { DataTable, ErrorBanner, JsonViewer, KeyValueList, MarkdownView, PageHeader, SectionCard, confirmAction, toastError, toastSuccess, Drawer } from '../../components/ui';

const { Text } = Typography;

export default function AgentsManagementPage() {
    const t = useT();
    const { hasPermission } = useAuth();
    const canWrite = hasPermission('agents:write');
    const canDelete = hasPermission('agents:delete');
    const [search, setSearch] = useState('');
    const [detail, setDetail] = useState(null);
    const [editor, setEditor] = useState(null);
    const [saving, setSaving] = useState(false);

    const agents = useResource(() => api.get('/multi-agent/markdown-agents'), []);
    const rows = (Array.isArray(agents.data?.agents) ? agents.data.agents : []).filter(item => {
        if (!search) return true;
        const needle = search.toLowerCase();
        return [item.name, item.id, item.filename, item.description].some(value => String(value || '').toLowerCase().includes(needle));
    });

    const openDetail = async record => {
        try {
            setDetail(await api.get(`/multi-agent/markdown-agents/${encodeURIComponent(record.filename)}`));
        } catch (error) {
            toastError(error, t('agentsPage.catalog.load'));
        }
    };

    const save = async () => {
        const values = await editor.form.validate();
        setSaving(true);
        try {
            await api.post('/multi-agent/markdown-agents', {
                filename: values.filename?.trim() || '',
                name: values.name.trim(),
                description: values.description?.trim() || '',
                instruction: values.instruction,
                kind: values.kind || 'sub',
                tools: String(values.tools || '').split(',').map(item => item.trim()).filter(Boolean)
            });
            toastSuccess(t('agentsPage.catalog.saved'));
            setEditor(null);
            agents.reload();
        } catch (error) {
            toastError(error, t('agentsPage.catalog.error'));
        } finally {
            setSaving(false);
        }
    };

    const remove = row => confirmAction({
        title: t('agentsPage.catalog.delete', { name: row.name || row.filename }),
        onOk: async () => {
            await api.del(`/multi-agent/markdown-agents/${encodeURIComponent(row.filename)}`);
            toastSuccess(t('common.deleted'));
            agents.reload();
        }
    });

    const columns = [
        {
            title: t('agentsPage.catalog.agent'), dataIndex: 'name', render: (value, record) => (
                <Space vertical spacing={0} align="start">
                    <Space>
                        <Text strong>{value || record.id}</Text>
                        {record.is_orchestrator && <Tag size="small" color="purple">{t('agentsPage.catalog.orchestrator')}</Tag>}
                    </Space>
                    <Text type="tertiary">{record.filename}</Text>
                </Space>
            )
        },
        { title: t('agentsPage.catalog.type'), dataIndex: 'kind', width: 110, render: value => <Tag size="small">{value || 'sub'}</Tag> },
        { title: t('common.description'), dataIndex: 'description', render: value => <Text type="tertiary" ellipsis={{ showTooltip: true }} style={{ maxWidth: 460 }}>{value || '—'}</Text> },
        {
            title: t('common.actions'), width: 180, render: (_, record) => (
                <Space>
                    <Button size="small" theme="borderless" onClick={() => openDetail(record)}>{t('common.details')}</Button>
                    {canWrite && <Button size="small" theme="borderless" icon={<IconEdit />} onClick={() => setEditor({ record, form: {} })} />}
                    {canDelete && <Button size="small" theme="borderless" type="danger" icon={<IconDelete />} onClick={() => remove(record)} />}
                </Space>
            )
        }
    ];

    return (
        <div>
            <PageHeader
                title={t('nav.agentsManagement', null, '智能体管理')}
                description={agents.data?.dir ? t('agentsPage.catalog.directory', { path: agents.data.dir }) : t('agentsPage.catalog.description')}
                extra={(
                    <Space>
                        <Button icon={<IconRefresh />} onClick={() => agents.reload()} loading={agents.loading}>{t('common.refresh')}</Button>
                        {canWrite && <Button theme="solid" type="primary" icon={<IconPlus />} onClick={() => setEditor({ record: null, form: {} })}>{t('agentsPage.catalog.add')}</Button>}
                    </Space>
                )}
            />
            {agents.data?.error && <ErrorBanner error={agents.data.error} />}
            <SectionCard title={t('agentsPage.catalog.total', { count: rows.length })}>
                <ErrorBanner error={agents.error} onRetry={() => agents.reload()} />
                <DataTable
                    columns={columns}
                    dataSource={rows}
                    rowKey="filename"
                    loading={agents.loading}
                    pagination={{ pageSize: 20 }}
                    toolbar={<Input prefix={<IconSearch />} value={search} onChange={setSearch} placeholder={t('agentsPage.catalog.search')} style={{ width: 280 }} />}
                />
            </SectionCard>

            <Drawer
                title={editor?.record ? t('agentsPage.catalog.edit') : t('agentsPage.catalog.add')}
                visible={Boolean(editor)}
                key={editor?.record?.filename || 'new-agent'}
                onCancel={() => setEditor(null)}
                onOk={save}
                confirmLoading={saving}
                width={760}
            >
                <Form
                    getFormApi={form => setEditor(current => (current ? { ...current, form } : current))}
                    initValues={editor?.record ? {
                        filename: editor.record.filename,
                        name: editor.record.name,
                        description: editor.record.description,
                        kind: editor.record.kind || 'sub'
                    } : { kind: 'sub' }}
                >
                    <Form.Input field="filename" label={t('agentsPage.catalog.fileHint')} placeholder={t('agentsPage.catalog.example')} />
                    <Form.Input field="name" label={t('agentsPage.catalog.name')} rules={[{ required: true, message: t('agentsPage.catalog.required') }]} />
                    <Form.Input field="description" label={t('common.description')} />
                    <Form.Select field="kind" label={t('agentsPage.catalog.type')} optionList={[
                        { value: 'sub', label: t('agentsPage.catalog.child') },
                        { value: 'orchestrator', label: t('agentsPage.catalog.orchestrator') },
                        { value: 'plan_execute', label: t('agentsPage.catalog.plan') }
                    ]} />
                    <Form.Input field="tools" label={t('agentsPage.catalog.toolsHint')} placeholder="toolName, mcp::tool" />
                    <Form.TextArea field="instruction" label={t('agentsPage.catalog.instructions')} autosize={{ minRows: 8, maxRows: 20 }} />
                </Form>
            </Drawer>

            <Drawer title={detail?.name || t('agentsPage.catalog.details')} visible={Boolean(detail)} onCancel={() => setDetail(null)} width={720}>
                {detail && (
                    <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                        <KeyValueList items={[
                            { label: t('agentsPage.catalog.filename'), value: detail.filename },
                            { label: 'ID', value: detail.id },
                            { label: t('agentsPage.catalog.type'), value: detail.kind },
                            { label: t('agentsPage.catalog.role'), value: detail.bind_role || '—' },
                            { label: t('agentsPage.catalog.limit'), value: detail.max_iterations ?? '—' },
                            { label: t('agentsPage.catalog.tools'), value: Array.isArray(detail.tools) && detail.tools.length ? detail.tools.join('、') : '—' }
                        ]} />
                        <MarkdownView content={detail.instruction || detail.raw || ''} />
                        <JsonViewer value={detail.raw || detail} title={t('agentsPage.catalog.markdown')} collapsed />
                    </div>
                )}
            </Drawer>
        </div>
    );
}
