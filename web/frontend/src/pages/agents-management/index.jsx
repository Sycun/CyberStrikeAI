import { useId, useState } from 'react';
import { Button, Form, Input, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { IconDelete, IconEdit, IconPlus, IconRefresh, IconSearch } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { useResource } from '../../components/hooks';
import { DataTable, ErrorBanner, JsonViewer, KeyValueList, MarkdownView, PageHeader, SectionCard, confirmAction, toastError, toastSuccess, Drawer } from '../../components/ui';

const { Text } = Typography;
const agentsPath = '/multi-agent/markdown-agents';
const agentPath = filename => `${agentsPath}/${encodeURIComponent(filename)}`;

export default function AgentsManagementPage() {
    const t = useT();
    const { hasPermission } = useAuth();
    const canWrite = hasPermission('agents:write');
    const canDelete = hasPermission('agents:delete');
    const formId = useId();
    const [search, setSearch] = useState('');
    const [opening, setOpening] = useState(null);
    const [detail, setDetail] = useState(null);
    const [editor, setEditor] = useState(null);
    const [saving, setSaving] = useState(false);
    const editing = Boolean(editor?.filename);

    const agents = useResource(() => api.get(agentsPath), []);
    const rows = (Array.isArray(agents.data?.agents) ? agents.data.agents : []).filter(item => {
        if (!search) return true;
        const needle = search.toLowerCase();
        return [item.name, item.id, item.filename, item.description].some(value => String(value || '').toLowerCase().includes(needle));
    });

    const openAgent = async (filename, mode) => {
        setOpening({ filename, mode });
        try {
            const agent = await api.get(agentPath(filename));
            if (mode === 'edit') {
                setEditor({ ...agent, filename });
            } else {
                setDetail(agent);
            }
        } catch (error) {
            toastError(error, t('agentsPage.catalog.load'));
        } finally {
            setOpening(null);
        }
    };

    const save = async values => {
        if (saving || !editor) return;
        setSaving(true);
        try {
            const body = {
                name: values.name.trim(),
                description: values.description?.trim() || '',
                instruction: values.instruction,
                kind: values.kind || 'sub',
                tools: String(values.tools || '').split(',').map(item => item.trim()).filter(Boolean)
            };
            if (editing) {
                // The server prefers raw Markdown over edited fields. Carry over only the unedited metadata.
                await api.put(agentPath(editor.filename), {
                    ...body, id: editor.id, bind_role: editor.bind_role, max_iterations: editor.max_iterations
                });
            } else {
                await api.post(agentsPath, { ...body, filename: values.filename?.trim() || '' });
            }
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
            await api.del(agentPath(row.filename));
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
                    <Button size="small" theme="borderless" disabled={Boolean(opening)}
                        loading={opening?.filename === record.filename && opening?.mode === 'details'}
                        onClick={() => openAgent(record.filename, 'details')}>{t('common.details')}</Button>
                    {canWrite && <Button size="small" theme="borderless" icon={<IconEdit />} aria-label={t('common.edit')}
                        disabled={Boolean(opening)} loading={opening?.filename === record.filename && opening?.mode === 'edit'}
                        onClick={() => openAgent(record.filename, 'edit')} />}
                    {canDelete && <Button size="small" theme="borderless" type="danger" icon={<IconDelete />} disabled={Boolean(opening)} onClick={() => remove(record)} />}
                </Space>
            )
        }
    ];

    return (
        <div>
            <PageHeader
                title={t('nav.agentsManagement', null, "Agent management")}
                description={agents.data?.dir ? t('agentsPage.catalog.directory', { path: agents.data.dir }) : t('agentsPage.catalog.description')}
                extra={(
                    <Space>
                        <Button icon={<IconRefresh />} onClick={() => agents.reload()} loading={agents.loading}>{t('common.refresh')}</Button>
                        {canWrite && <Button theme="solid" type="primary" icon={<IconPlus />} disabled={Boolean(opening)} onClick={() => setEditor({})}>{t('agentsPage.catalog.add')}</Button>}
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
                title={editing ? t('agentsPage.catalog.edit') : t('agentsPage.catalog.add')}
                visible={Boolean(editor)}
                onCancel={() => setEditor(null)}
                closable={!saving}
                closeOnEsc={!saving}
                cancelButtonProps={{ disabled: saving }}
                formId={formId}
                okText={t('common.save')}
                confirmLoading={saving}
                width={760}
            >
                <Form
                    id={formId}
                    key={editor ? editor.filename || 'new' : 'closed'}
                    onSubmit={save}
                    initValues={editing ? {
                        filename: editor.filename,
                        name: editor.name,
                        description: editor.description,
                        kind: editor.kind || 'sub',
                        tools: Array.isArray(editor.tools) ? editor.tools.join(', ') : '',
                        instruction: editor.instruction
                    } : { kind: 'sub' }}
                >
                    <Form.Input field="filename" disabled={editing} label={editing ? t('agentsPage.catalog.filename') : t('agentsPage.catalog.fileHint')} placeholder={t('agentsPage.catalog.example')} />
                    <Form.Input field="name" label={t('agentsPage.catalog.name')} rules={[{ required: true, whitespace: true, message: t('agentsPage.catalog.required') }]} />
                    <Form.Input field="description" label={t('common.description')} />
                    <Form.Select field="kind" label={t('agentsPage.catalog.type')} optionList={[
                        { value: 'sub', label: t('agentsPage.catalog.child') },
                        { value: 'orchestrator', label: t('agentsPage.catalog.orchestrator') },
                        { value: 'plan_execute', label: t('agentsPage.catalog.plan') }
                    ]} />
                    <Form.Input field="tools" label={t('agentsPage.catalog.toolsHint')} placeholder="toolName, mcp::tool" />
                    <Form.TextArea field="instruction" label={t('agentsPage.catalog.instructions')} autosize={{ minRows: 8, maxRows: 20 }}
                        rules={[{ required: true, whitespace: true, message: t('agentsPage.instructionRequired') }]} />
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
                            { label: t('agentsPage.catalog.tools'), value: Array.isArray(detail.tools) && detail.tools.length ? detail.tools.join(', ') : '—' }
                        ]} />
                        <MarkdownView content={detail.instruction || detail.raw || ''} />
                        <JsonViewer value={detail.raw || detail} title={t('agentsPage.catalog.markdown')} collapsed />
                    </div>
                )}
            </Drawer>
        </div>
    );
}
