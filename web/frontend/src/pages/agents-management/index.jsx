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
            toastError(error, t('agents.loadFailed'));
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
            toastSuccess(t('agents.saved'));
            setEditor(null);
            agents.reload();
        } catch (error) {
            toastError(error, t('agents.saveFailed'));
        } finally {
            setSaving(false);
        }
    };

    const remove = row => confirmAction({
        title: t('agents.confirmDelete', { name: row.name || row.filename }),
        onOk: async () => {
            await api.del(`/multi-agent/markdown-agents/${encodeURIComponent(row.filename)}`);
            toastSuccess(t('agents.deleted'));
            agents.reload();
        }
    });

    const columns = [
        {
            title: t('agents.agent'), dataIndex: 'name', render: (value, record) => (
                <Space vertical spacing={0} align="start">
                    <Space>
                        <Text strong>{value || record.id}</Text>
                        {record.is_orchestrator && <Tag size="small" color="purple">{t('agents.orchestrator')}</Tag>}
                    </Space>
                    <Text type="tertiary">{record.filename}</Text>
                </Space>
            )
        },
        { title: t('agents.kind'), dataIndex: 'kind', width: 110, render: value => <Tag size="small">{value || 'sub'}</Tag> },
        { title: t('agents.description'), dataIndex: 'description', render: value => <Text type="tertiary" ellipsis={{ showTooltip: true }} style={{ maxWidth: 460 }}>{value || '—'}</Text> },
        {
            title: t('agents.actions'), width: 180, render: (_, record) => (
                <Space>
                    <Button size="small" theme="borderless" onClick={() => openDetail(record)}>{t('agents.details')}</Button>
                    {canWrite && <Button size="small" theme="borderless" icon={<IconEdit />} onClick={() => setEditor({ record, form: {} })} />}
                    {canDelete && <Button size="small" theme="borderless" type="danger" icon={<IconDelete />} onClick={() => remove(record)} />}
                </Space>
            )
        }
    ];

    return (
        <div>
            <PageHeader
                title={t('agents.title')}
                description={agents.data?.dir ? t('agents.dir', { dir: agents.data.dir }) : t('agents.pageDescription')}
                extra={(
                    <Space>
                        <Button icon={<IconRefresh />} onClick={() => agents.reload()} loading={agents.loading}>{t('common.refresh')}</Button>
                        {canWrite && <Button theme="solid" type="primary" icon={<IconPlus />} onClick={() => setEditor({ record: null, form: {} })}>{t('agents.create')}</Button>}
                    </Space>
                )}
            />
            {agents.data?.error && <ErrorBanner error={agents.data.error} />}
            <SectionCard title={t('agents.count', { count: rows.length })}>
                <ErrorBanner error={agents.error} onRetry={() => agents.reload()} />
                <DataTable
                    columns={columns}
                    dataSource={rows}
                    rowKey="filename"
                    loading={agents.loading}
                    pagination={{ pageSize: 20 }}
                    toolbar={<Input prefix={<IconSearch />} value={search} onChange={setSearch} placeholder={t('agents.searchPlaceholder')} style={{ width: 280 }} />}
                />
            </SectionCard>

            <Drawer
                title={editor?.record ? t('agents.edit') : t('agents.create')}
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
                    <Form.Input field="filename" label={t('agents.filenameLabel')} placeholder="recon.md" />
                    <Form.Input field="name" label={t('agents.nameLabel')} rules={[{ required: true, message: t('agents.nameRequired') }]} />
                    <Form.Input field="description" label={t('agents.description')} />
                    <Form.Select field="kind" label={t('agents.kind')} optionList={[
                        { value: 'sub', label: t('agents.kindSub') },
                        { value: 'orchestrator', label: t('agents.orchestrator') },
                        { value: 'plan_execute', label: t('agents.kindPlanExecute') }
                    ]} />
                    <Form.Input field="tools" label={t('agents.toolsLabel')} placeholder="toolName, mcp::tool" />
                    <Form.TextArea field="instruction" label={t('agents.instructionLabel')} autosize={{ minRows: 8, maxRows: 20 }} />
                </Form>
            </Drawer>

            <Drawer title={detail?.name || t('agents.detailTitle')} visible={Boolean(detail)} onCancel={() => setDetail(null)} width={720}>
                {detail && (
                    <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                        <KeyValueList items={[
                            { label: t('agents.filenameLabel'), value: detail.filename },
                            { label: 'ID', value: detail.id },
                            { label: t('agents.kind'), value: detail.kind },
                            { label: t('agents.bindRole'), value: detail.bind_role || '—' },
                            { label: t('agents.maxIterations'), value: detail.max_iterations ?? '—' },
                            { label: t('agents.toolsLabel'), value: Array.isArray(detail.tools) && detail.tools.length ? detail.tools.join(', ') : '—' }
                        ]} />
                        <MarkdownView content={detail.instruction || detail.raw || ''} />
                        <JsonViewer value={detail.raw || detail} title={t('agents.rawMarkdown')} collapsed />
                    </div>
                )}
            </Drawer>
        </div>
    );
}
