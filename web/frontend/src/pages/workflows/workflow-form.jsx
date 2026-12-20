/** Create/edit workflow: metadata + graph JSON text area (validate, format, template). */
import { useEffect, useMemo, useState } from 'react';
import { Banner, Button, Checkbox, Input, InputNumber, Space, Table, Tag, TextArea, Typography } from '@douyinfe/semi-ui';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { useAuth } from '../../lib/auth';
import { Drawer, toastError, toastSuccess } from '../../components/ui';
import RecordGraph from '../graph/RecordGraph';
import WorkflowAiModal from './ai-draft-modal';
import {
    graphTemplate, nodeTypeLabel, nodeTypeOptions, errText, graphSummary
} from './helpers';

const { Text } = Typography;

const ID_PATTERN = /^[A-Za-z0-9][A-Za-z0-9_-]*$/;

const EMPTY = { id: '', name: '', description: '', version: 1, enabled: true, graph: '' };

export default function WorkflowFormModal({ visible, workflow, draft, onCancel, onSaved }) {
    const t = useT();
    const { hasPermission } = useAuth();
    const canValidate = hasPermission('workflow:execute');
    const canWrite = hasPermission('workflow:write');

    const [form, setForm] = useState(EMPTY);
    const [saving, setSaving] = useState(false);
    const [validating, setValidating] = useState(false);
    const [dryRunning, setDryRunning] = useState(false);
    const [dryRunResult, setDryRunResult] = useState(null);
    const [aiVisible, setAiVisible] = useState(false);
    const [check, setCheck] = useState(null);

    const editing = Boolean(workflow?.id);

    useEffect(() => {
        if (!visible) {
            setAiVisible(false);
            return;
        }
        setCheck(null);
        setDryRunResult(null);
        setSaving(false);
        if (workflow) {
            let graphText = workflow.graph_json || '';
            try {
                graphText = JSON.stringify(JSON.parse(graphText), null, 2);
            } catch (error) { /* Keep raw text and let validation report it */ }
            setForm({
                id: workflow.id || '',
                name: workflow.name || '',
                description: workflow.description || '',
                version: workflow.version || 1,
                enabled: workflow.enabled !== false,
                graph: graphText
            });
            return;
        }
        if (draft?.graph) {
            setForm({
                id: draft.meta?.id || '',
                name: draft.meta?.name || '',
                description: draft.meta?.description || '',
                version: 1,
                enabled: draft.meta?.enabled !== false,
                graph: JSON.stringify(draft.graph, null, 2)
            });
            return;
        }
        setForm({ ...EMPTY, graph: JSON.stringify(graphTemplate(t), null, 2) });
    }, [visible, workflow, draft]);

    const update = patch => setForm(prev => ({ ...prev, ...patch }));

    const summary = useMemo(() => graphSummary(form.graph), [form.graph]);
    const savePositions = positions => {
        try {
            const graph = JSON.parse(form.graph);
            graph.nodes = (graph.nodes || []).map(node => positions.has(node?.id) ? { ...node, position: positions.get(node.id) } : node);
            update({ graph: JSON.stringify(graph, null, 2) });
        } catch (error) { /* ignore invalid JSON */ }
    };

    const applyAiDraft = result => {
        if (!result?.graph) return;
        setAiVisible(false);
        setCheck(null);
        setDryRunResult(null);
        setForm(prev => ({
            ...prev,
            id: editing ? prev.id : (result.meta?.id || prev.id),
            name: result.meta?.name || prev.name,
            description: result.meta?.description || prev.description,
            enabled: result.meta?.enabled !== false,
            graph: JSON.stringify(result.graph, null, 2)
        }));
        toastSuccess(t('workflows.ai.applied', null, "Workflow draft generated. Review it before saving."));
    };

    const format = () => {
        try {
            update({ graph: JSON.stringify(JSON.parse(form.graph), null, 2) });
            setCheck(null);
        } catch (error) {
            toastError(`${t('projects.invalidJson', null, "Invalid JSON format")}: ${errText(error, '')}`);
        }
    };

    const insertTemplate = () => {
        update({ graph: JSON.stringify(graphTemplate(t), null, 2) });
        setCheck(null);
    };

    const validate = async () => {
        if (!form.graph.trim()) {
            setCheck({ type: 'danger', text: t('workflows.validation.serverFailed', null, "Server graph validation failed") });
            return;
        }
        let parsed;
        try {
            parsed = JSON.parse(form.graph);
        } catch (error) {
            setCheck({ type: 'danger', text: t('workflows.graph.parseFailedDetail', { message: errText(error, '') }, "JSON parse failed: {{message}}") });
            return;
        }
        setValidating(true);
        setCheck(null);
        try {
            await api.post('/workflows/validate', { graph: parsed });
            setCheck({ type: 'success', text: t('workflows.validation.passed', null, "Structure validation passed") });
        } catch (error) {
            setCheck({ type: 'danger', text: errText(error, t('workflows.validation.serverFailed', null, "Server graph validation failed")) });
        } finally {
            setValidating(false);
        }
    };

    const dryRun = async () => {
        if (!form.graph.trim()) {
            setCheck({ type: 'danger', text: t('workflows.validation.serverFailed', null, "Server graph validation failed") });
            return;
        }
        let parsed;
        try {
            parsed = JSON.parse(form.graph);
        } catch (error) {
            setCheck({ type: 'danger', text: t('workflows.graph.parseFailedDetail', { message: errText(error, '') }, "JSON parse failed: {{message}}") });
            return;
        }
        setDryRunning(true);
        setCheck(null);
        try {
            const response = await api.post('/workflows/dry-run', {
                graph: parsed,
                inputs: { message: 'ping', target: 'example.com' }
            });
            setDryRunResult(response?.result || response || {});
            toastSuccess(t('workflows.dryRunDone', null, "Dry-run completed"));
        } catch (error) {
            setCheck({ type: 'danger', text: errText(error, t('workflows.dryRunFailed', null, "Dry-run failed")) });
        } finally {
            setDryRunning(false);
        }
    };

    const submit = async () => {
        const id = (editing ? workflow.id : form.id).trim();
        const name = form.name.trim();
        if (!id || !name) {
            toastError(t('workflows.idNameRequired', null, "Workflow ID and name are required"));
            return;
        }
        if (!editing && !ID_PATTERN.test(id)) {
            toastError(t('workflows.validation.idFormat', null, "Workflow ID must start with a letter or digit and contain only letters, digits, underscores and hyphens"));
            return;
        }
        if (form.graph.trim()) {
            try {
                JSON.parse(form.graph);
            } catch (error) {
                toastError(t('workflows.validation.graphInvalidJson', { message: errText(error, '') }, "graph must be valid JSON: {{message}}"));
                return;
            }
        }
        setSaving(true);
        try {
            const body = {
                id,
                name,
                description: form.description,
                version: Number(form.version) || 0,
                enabled: Boolean(form.enabled),
                graph: form.graph.trim() ? JSON.parse(form.graph) : undefined
            };
            const saved = editing
                ? await api.put(`/workflows/${encodeURIComponent(id)}`, body)
                : await api.post('/workflows', body);
            toastSuccess(t('workflows.saved', null, "Workflow saved"));
            onSaved?.(saved?.workflow || null);
        } catch (error) {
            toastError(errText(error, t('workflows.saveFailed', null, "Failed to save workflow")));
        } finally {
            setSaving(false);
        }
    };

    return (
        <Drawer
            visible={visible}
            title={editing ? t('workflows.metaModalTitle', null, "Workflow details") : t('workflows.newGraph', null, "New workflow")}
            onCancel={onCancel}
            onOk={submit}
            okText={t('common.save', null, "Save")}
            cancelText={t('common.cancel', null, "Cancel")}
            confirmLoading={saving}
            width={860}
        >
            <div className="workflow-form-grid">
                <div className="workflow-form-field">
                    <Text strong size="small">{t('workflows.metaId', null, 'ID')}</Text>
                    <Input
                        value={form.id}
                        disabled={editing}
                        placeholder="web-scan-basic"
                        onChange={value => update({ id: value })}
                    />
                    <Text type="tertiary" size="small">{t('workflows.metaIdHint', null, "Cannot be changed after creation; used for API and role binding")}</Text>
                </div>
                <div className="workflow-form-field">
                    <Text strong size="small">{t('workflows.metaName', null, "Name")}</Text>
                    <Input
                        value={form.name}
                        placeholder={t('workflows.namePlaceholder', null, "Basic Web scan")}
                        onChange={value => update({ name: value })}
                    />
                </div>
            </div>

            <div className="workflow-form-grid">
                <div className="workflow-form-field">
                    <Text strong size="small">{t('workflows.metaDescription', null, "Description")}</Text>
                    <Input
                        value={form.description}
                        placeholder={t('workflows.descriptionPlaceholder', null, "Optional")}
                        onChange={value => update({ description: value })}
                    />
                </div>
                <div className="workflow-form-grid workflow-form-grid--tight">
                    <div className="workflow-form-field">
                        <Text strong size="small">{t('common.tableVersion', null, "Version")}</Text>
                        <InputNumber
                            value={form.version}
                            min={0}
                            style={{ width: '100%' }}
                            onChange={value => update({ version: value || 0 })}
                        />
                    </div>
                    <div className="workflow-form-field">
                        <Text strong size="small">{t('workflows.metaEnabled', null, "Enabled")}</Text>
                        <Checkbox checked={form.enabled} onChange={event => update({ enabled: event.target.checked })}>
                            {t('workflows.metaEnabledHint', null, "Disabled workflows cannot be auto-triggered by roles")}
                        </Checkbox>
                    </div>
                </div>
            </div>

            <div className="workflow-form-field">
                <Space>
                    <Text strong size="small">graph JSON</Text>
                    <Text type="tertiary" size="small">
                        {summary.error
                            ? t('workflows.graph.parseFailedPrefix', { message: summary.error }, "Parse failed: {{message}}")
                            : t('workflows.package.summary.graphSizeValue', {
                                nodes: summary.nodes.length,
                                edges: summary.edges.length
                            }, "{{nodes}} nodes · {{edges}} edges")}
                    </Text>
                </Space>
                {!summary.error && summary.nodes.length > 0 && <RecordGraph nodes={summary.nodes} edges={summary.edges} onLayoutChange={savePositions} />}
                <TextArea
                    value={form.graph}
                    rows={16}
                    spellCheck={false}
                    className="workflow-graph-input"
                    placeholder='{"nodes":[],"edges":[],"config":{}}'
                    onChange={value => { update({ graph: value }); setCheck(null); }}
                />
                <Space wrap>
                    {canWrite && (
                        <Button size="small" type="secondary" onClick={() => setAiVisible(true)}>
                            {t('workflows.ai.generate', null, "Generate draft")}
                        </Button>
                    )}
                    <Button size="small" onClick={format}>{t('projects.formatJson', null, "Format")}</Button>
                    <Button size="small" onClick={insertTemplate}>{t('workflows.insertTemplate', null, "Insert minimal template")}</Button>
                    <Button
                        size="small"
                        loading={validating}
                        disabled={!canValidate}
                        title={canValidate ? '' : t('workflows.needExecutePermission', null, "Requires the workflow:execute permission")}
                        onClick={validate}
                    >
                        {t('workflows.validate', null, "Validate diagram")}
                    </Button>
                    <Button
                        size="small"
                        loading={dryRunning}
                        disabled={!canValidate}
                        title={canValidate ? '' : t('workflows.needExecutePermission', null, "Requires the workflow:execute permission")}
                        onClick={dryRun}
                    >
                        {t('workflows.dryRun', null, "Dry run")}
                    </Button>
                    <Text type="tertiary" size="small">
                        {t('workflows.nodeTypesLabel', null, "Node types: ")}{nodeTypeOptions(t).map(item => item.label).join(' / ')}
                    </Text>
                </Space>
            </div>

            {dryRunResult ? (
                <div className="workflow-dryrun-box">
                    <Space style={{ justifyContent: 'space-between', width: '100%' }}>
                        <Text strong size="small">{t('workflows.dryRunTrace', null, "Dry-run trace")}</Text>
                        <Button size="small" theme="borderless" onClick={() => setDryRunResult(null)}>
                            {t('common.close', null, "Close")}
                        </Button>
                    </Space>
                    <Table
                        size="small"
                        pagination={false}
                        rowKey={(row, idx) => row.nodeId || String(idx)}
                        dataSource={Array.isArray(dryRunResult.trace) ? dryRunResult.trace : []}
                        columns={[
                            { title: t('workflows.previewNode', null, "Node"), dataIndex: 'nodeId', width: 140, render: v => <code>{v || '—'}</code> },
                            { title: t('workflows.previewKind', null, "Type"), dataIndex: 'type', width: 88, render: v => <Tag size="small" color="blue" type="light">{nodeTypeLabel(v, t) || v || '—'}</Tag> },
                            { title: t('workflows.propLabel', null, "Name"), dataIndex: 'label', render: v => v || '—' },
                            { title: t('projects.status', null, "Status"), dataIndex: 'status', width: 96, render: v => <Tag size="small" color={v === 'failed' ? 'red' : 'green'}>{v || 'completed'}</Tag> }
                        ]}
                    />
                </div>
            ) : null}

            {check ? (
                <Banner
                    type={check.type}
                    bordered
                    closeIcon={null}
                    description={check.text}
                    style={{ marginTop: 12 }}
                />
            ) : null}

            <WorkflowAiModal
                visible={aiVisible}
                onCancel={() => setAiVisible(false)}
                onApply={applyAiDraft}
            />
        </Drawer>
    );
}
