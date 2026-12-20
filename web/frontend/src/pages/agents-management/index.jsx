import { useId, useMemo, useState } from 'react';
import { Banner, Button, Form, Input, Space, Tag, Tooltip, Typography } from '@douyinfe/semi-ui';
import { IconDelete, IconEdit, IconPlus, IconRefresh, IconSearch } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { useResource } from '../../components/hooks';
import { DataTable, ErrorBanner, JsonViewer, KeyValueList, MarkdownView, PageHeader, SectionCard, confirmAction, toastError, toastSuccess, Drawer } from '../../components/ui';

const { Text } = Typography;
const agentsPath = '/multi-agent/markdown-agents';
const agentPath = filename => `${agentsPath}/${encodeURIComponent(filename)}`;
const ORCHESTRATOR_MODES = ['deep', 'plan_execute', 'supervisor'];
// 固定文件名决定编排模式，且始终是该模式的默认编排器。
const FIXED_FILES = {
    'orchestrator.md': 'deep',
    'orchestrator-plan-execute.md': 'plan_execute',
    'orchestrator-supervisor.md': 'supervisor'
};

function fixedMode(filename) {
    return FIXED_FILES[String(filename || '').trim().toLowerCase()] || '';
}

function agentType(agent) {
    if (!agent) return 'sub';
    const fixed = fixedMode(agent.filename);
    if (fixed) return fixed;
    if (agent.is_orchestrator || agent.kind === 'orchestrator') {
        return ORCHESTRATOR_MODES.includes(agent.mode) ? agent.mode : 'deep';
    }
    return ORCHESTRATOR_MODES.includes(agent.kind) ? agent.kind : 'sub';
}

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
    const [editorType, setEditorType] = useState('sub');
    const [saving, setSaving] = useState(false);
    const editing = Boolean(editor?.filename);
    const editorFixed = editing ? fixedMode(editor.filename) : '';

    const modeLabel = mode => ({
        deep: t('agentsPage.catalog.modeDeep', null, '编排器（Deep）'),
        plan_execute: t('agentsPage.catalog.modePlanExecute', null, '编排器（Plan-Execute）'),
        supervisor: t('agentsPage.catalog.modeSupervisor', null, '编排器（Supervisor）')
    }[mode] || mode);

    const agents = useResource(() => api.get(agentsPath), []);
    const allRows = Array.isArray(agents.data?.agents) ? agents.data.agents : [];
    const warnings = Array.isArray(agents.data?.warnings) ? agents.data.warnings : [];
    const rows = allRows.filter(item => {
        if (!search) return true;
        const needle = search.toLowerCase();
        return [item.name, item.id, item.filename, item.description].some(value => String(value || '').toLowerCase().includes(needle));
    });
    const subAgentOptions = useMemo(() => allRows
        .filter(item => !item.is_orchestrator && !item.error && item.id)
        .map(item => ({ value: item.id, label: item.name && item.name !== item.id ? `${item.name} (${item.id})` : item.id })), [allRows]);
    const subAgentNames = useMemo(() => new Map(allRows
        .filter(item => !item.is_orchestrator && item.id)
        .map(item => [item.id, item.name || item.id])), [allRows]);

    const openEditor = agent => {
        setEditorType(agentType(agent));
        setEditor(agent);
    };

    const openAgent = async (filename, mode) => {
        setOpening({ filename, mode });
        try {
            const agent = await api.get(agentPath(filename));
            if (mode === 'edit') {
                openEditor({ ...agent, filename });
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
            const type = editorFixed || editorType;
            const orchestrator = type !== 'sub';
            const body = {
                name: values.name.trim(),
                description: values.description?.trim() || '',
                instruction: values.instruction,
                kind: orchestrator ? 'orchestrator' : 'sub',
                mode: orchestrator ? type : '',
                subagents: orchestrator && type !== 'plan_execute' && Array.isArray(values.subagents) ? values.subagents : [],
                default: orchestrator && !editorFixed ? Boolean(values.default) : false,
                tools: orchestrator ? [] : String(values.tools || '').split(',').map(item => item.trim()).filter(Boolean)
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

    const scopeText = list => (Array.isArray(list) && list.length
        ? list.map(id => subAgentNames.get(id) || id).join('、')
        : t('agentsPage.catalog.subagentsAll', null, '全部子智能体'));

    const columns = [
        {
            title: t('agentsPage.catalog.agent'), dataIndex: 'name', render: (value, record) => (
                <Space vertical spacing={0} align="start">
                    <Space>
                        <Text strong>{value || record.id}</Text>
                        {record.is_orchestrator && <Tag size="small" color="purple">{t('agentsPage.catalog.orchestrator')}</Tag>}
                        {record.is_default && <Tag size="small" color="green">{t('agentsPage.catalog.defaultTag', null, '默认')}</Tag>}
                        {record.error && (
                            <Tooltip content={record.error}>
                                <Tag size="small" color="red">{t('agentsPage.catalog.notLoaded', null, '未加载')}</Tag>
                            </Tooltip>
                        )}
                    </Space>
                    <Text type="tertiary">{record.filename}</Text>
                </Space>
            )
        },
        {
            title: t('agentsPage.catalog.type'), dataIndex: 'kind', width: 200, render: (_, record) => {
                if (!record.is_orchestrator) return <Tag size="small">{t('agentsPage.catalog.child')}</Tag>;
                return (
                    <Space vertical spacing={2} align="start">
                        <Tag size="small" color="purple">{modeLabel(record.mode || 'deep')}</Tag>
                        {record.mode !== 'plan_execute' && (
                            <Text type="tertiary" size="small" ellipsis={{ showTooltip: true }} style={{ maxWidth: 190 }}>
                                {scopeText(record.subagents)}
                            </Text>
                        )}
                    </Space>
                );
            }
        },
        { title: t('common.description'), dataIndex: 'description', render: value => <Text type="tertiary" ellipsis={{ showTooltip: true }} style={{ maxWidth: 460 }}>{value || '—'}</Text> },
        {
            title: t('common.actions'), width: 180, render: (_, record) => (
                <Space>
                    <Button size="small" theme="borderless" disabled={Boolean(opening) || Boolean(record.error)}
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

    const formType = editorFixed || editorType;
    const typeOptions = [
        { value: 'sub', label: t('agentsPage.catalog.child') },
        { value: 'deep', label: modeLabel('deep') },
        { value: 'plan_execute', label: modeLabel('plan_execute') },
        { value: 'supervisor', label: modeLabel('supervisor') }
    ];

    return (
        <div>
            <PageHeader
                title={t('nav.agentsManagement', null, '智能体管理')}
                description={agents.data?.dir ? t('agentsPage.catalog.directory', { path: agents.data.dir }) : t('agentsPage.catalog.description')}
                extra={(
                    <Space>
                        <Button icon={<IconRefresh />} onClick={() => agents.reload()} loading={agents.loading}>{t('common.refresh')}</Button>
                        {canWrite && <Button theme="solid" type="primary" icon={<IconPlus />} disabled={Boolean(opening)} onClick={() => openEditor({})}>{t('agentsPage.catalog.add')}</Button>}
                    </Space>
                )}
            />
            {agents.data?.error && <ErrorBanner error={agents.data.error} />}
            {warnings.length > 0 && (
                <Banner
                    type="warning"
                    bordered
                    closeIcon={null}
                    style={{ marginBottom: 12 }}
                    title={t('agentsPage.catalog.warnings', null, '以下定义存在问题，部分设置未生效：')}
                    description={<ul style={{ margin: 0, paddingInlineStart: 18 }}>{warnings.map(item => <li key={item}>{item}</li>)}</ul>}
                />
            )}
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
                        type: agentType(editor),
                        subagents: Array.isArray(editor.subagents) ? editor.subagents : [],
                        default: Boolean(editor.default),
                        tools: Array.isArray(editor.tools) ? editor.tools.join(', ') : '',
                        instruction: editor.instruction
                    } : { type: 'sub', subagents: [], default: false }}
                >
                    <Form.Input field="filename" disabled={editing} label={editing ? t('agentsPage.catalog.filename') : t('agentsPage.catalog.fileHint')} placeholder={t('agentsPage.catalog.example')} />
                    <Form.Input field="name" label={t('agentsPage.catalog.name')} rules={[{ required: true, whitespace: true, message: t('agentsPage.catalog.required') }]} />
                    <Form.Input field="description" label={t('common.description')} />
                    <Form.Select
                        field="type"
                        label={t('agentsPage.catalog.type')}
                        optionList={typeOptions}
                        disabled={Boolean(editorFixed)}
                        onChange={value => setEditorType(value || 'sub')}
                        extraText={formType === 'sub'
                            ? undefined
                            : (editorFixed
                                ? t('agentsPage.catalog.fixedHint', null, '固定文件名决定编排模式，并始终作为该模式的默认编排器。')
                                : t('agentsPage.catalog.profileHint', null, '每个编排器都是一套可在对话、项目、批量任务中选择的编排配置。'))}
                    />
                    {formType !== 'sub' && formType !== 'plan_execute' && (
                        <Form.Select
                            field="subagents"
                            multiple
                            filter
                            showClear
                            label={t('agentsPage.catalog.subagents', null, '可委派的子智能体')}
                            placeholder={t('agentsPage.catalog.subagentsAll', null, '全部子智能体')}
                            optionList={subAgentOptions}
                            extraText={t('agentsPage.catalog.subagentsHint', null, '留空表示可委派全部子智能体；选择后，该编排器只能委派所选子智能体。')}
                        />
                    )}
                    {formType === 'plan_execute' && (
                        <Text type="tertiary" size="small">{t('agentsPage.catalog.planExecuteHint', null, 'Plan-Execute 由内置执行器完成每一步，不使用子智能体列表。')}</Text>
                    )}
                    {formType !== 'sub' && !editorFixed && (
                        <Form.Switch
                            field="default"
                            label={t('agentsPage.catalog.default', null, '设为该模式的默认编排器')}
                            extraText={t('agentsPage.catalog.defaultHint', null, '对话未选择编排配置时使用默认编排器；该模式存在 orchestrator*.md 固定文件时以固定文件为准。')}
                        />
                    )}
                    {formType === 'sub' && (
                        <Form.Input field="tools" label={t('agentsPage.catalog.toolsHint')} placeholder="toolName, mcp::tool" />
                    )}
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
                            { label: t('agentsPage.catalog.type'), value: detail.is_orchestrator ? modeLabel(agentType(detail)) : t('agentsPage.catalog.child') },
                            detail.is_orchestrator && agentType(detail) !== 'plan_execute'
                                ? { label: t('agentsPage.catalog.subagents', null, '可委派的子智能体'), value: scopeText(detail.subagents) }
                                : null,
                            detail.is_orchestrator
                                ? { label: t('agentsPage.catalog.defaultTag', null, '默认'), value: (fixedMode(detail.filename) || detail.default) ? t('common.yes', null, '是') : t('common.no', null, '否') }
                                : null,
                            { label: t('agentsPage.catalog.role'), value: detail.bind_role || '—' },
                            { label: t('agentsPage.catalog.limit'), value: detail.max_iterations ?? '—' },
                            !detail.is_orchestrator
                                ? { label: t('agentsPage.catalog.tools'), value: Array.isArray(detail.tools) && detail.tools.length ? detail.tools.join('、') : '—' }
                                : null
                        ]} />
                        <MarkdownView content={detail.instruction || detail.raw || ''} />
                        <JsonViewer value={detail.raw || detail} title={t('agentsPage.catalog.markdown')} collapsed />
                    </div>
                )}
            </Drawer>
        </div>
    );
}
