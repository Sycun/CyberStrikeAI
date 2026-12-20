import { useEffect, useState } from 'react';
import {
    Banner, Button, Input, Select, Space, Spin, Switch, Tag, TextArea, Typography
} from '@douyinfe/semi-ui';
import {
    IconBolt, IconDelete, IconEdit, IconLayers, IconPlus, IconSync
} from '@douyinfe/semi-icons';
import { formatDateTime } from '../../lib/format';
import { useT } from '../../lib/i18n';
import {
    DataTable, Drawer, ErrorBanner, JsonViewer, KeyValueList, SectionCard,
    confirmAction, toastError, toastSuccess
} from '../../components/ui';
import { asmApi, presetMeta, providerMeta, resourceStatusMeta } from './api';

const { Text, Paragraph } = Typography;

function buildProviderOptions(t) {
    return [
        { value: 'arl', label: t('asmScan.resources.providerArlOption', null, "ARL / Lighthouse (2.6.3)") },
        { value: 'xingrin', label: t('asmScan.resources.providerXingrinOption', null, "XingRin (v1.5.8)") },
        { value: 'scopesentry', label: 'ScopeSentry (v1.9.3)' }
    ];
}

function buildAuthOptions(t) {
    return [
        { value: 'password', label: t('asmScan.resources.authPasswordOption', null, "Username & password login (password)") },
        { value: 'api_key', label: 'API Key / Token (api_key)' }
    ];
}

function buildContinuationBehaviorOptions(t) {
    return [
        { value: 'auto', label: t('asmScan.resources.behaviorAutoOption', null, "Auto-resume the source conversation for analysis (auto)") },
        { value: 'notify_only', label: t('asmScan.resources.behaviorNotifyOption', null, "Only record ready status without auto wake-up (notify_only)") },
        { value: 'none', label: t('asmScan.resources.behaviorNoneOption', null, "Disable Agent linkage (none)") }
    ];
}

function buildDeliveryModeOptions(t) {
    return [
        { value: 'after_turn', label: t('asmScan.resources.deliveryAfterTurnOption', null, "Queue continuation after the current turn ends (after_turn)") },
        { value: 'next_checkpoint', label: t('asmScan.resources.deliveryCheckpointOption', null, "Inject immediately at the next safe point of an active turn (next_checkpoint)") }
    ];
}

const EMPTY_FORM = {
    name: '',
    provider: 'arl',
    base_url: '',
    auth_type: 'password',
    username: '',
    credential: '',
    verify_tls: false,
    enabled: true,
    behavior: 'auto',
    delivery_mode: 'after_turn',
    running_prompt: '',
    idle_prompt: ''
};

export default function ResourcesTab({ resourcesRes, canManage, openCreateSignal = 0, onSelectResourceForTask }) {
    const t = useT();
    const [editorOpen, setEditorOpen] = useState(false);
    const [editingItem, setEditingItem] = useState(null);
    const [form, setForm] = useState(EMPTY_FORM);
    const [saving, setSaving] = useState(false);
    const [testingId, setTestingId] = useState('');

    const [templateResource, setTemplateResource] = useState(null);
    const [presets, setPresets] = useState([]);
    const [upstreamItems, setUpstreamItems] = useState([]);
    const [templateLoading, setTemplateLoading] = useState(false);
    const [calibratingPreset, setCalibratingPreset] = useState('');
    const [inspectTarget, setInspectTarget] = useState(null);

    const resources = Array.isArray(resourcesRes.data?.resources) ? resourcesRes.data.resources : [];

    const openCreate = () => {
        setEditingItem(null);
        setForm({ ...EMPTY_FORM });
        setEditorOpen(true);
    };

    useEffect(() => {
        if (!openCreateSignal || !canManage) return;
        openCreate();
    }, [openCreateSignal, canManage]);

    const openEdit = item => {
        const cont = item.agent_continuation || {};
        setEditingItem(item);
        setForm({
            name: item.name || '',
            provider: item.provider || 'arl',
            base_url: item.base_url || '',
            auth_type: item.auth_type || 'password',
            username: item.username || '',
            credential: '',
            verify_tls: Boolean(item.verify_tls),
            enabled: item.enabled !== false,
            behavior: cont.behavior || 'auto',
            delivery_mode: cont.delivery_mode || 'after_turn',
            running_prompt: cont.running_prompt || '',
            idle_prompt: cont.idle_prompt || ''
        });
        setEditorOpen(true);
    };

    const saveResource = async () => {
        if (!form.name.trim() || !form.base_url.trim()) {
            toastError(t('asmScan.resources.nameUrlRequired', null, "Enter resource name and service address"));
            return;
        }
        setSaving(true);
        try {
            const payload = {
                name: form.name.trim(),
                provider: form.provider,
                base_url: form.base_url.trim(),
                auth_type: form.auth_type,
                username: form.username.trim(),
                verify_tls: Boolean(form.verify_tls),
                enabled: Boolean(form.enabled),
                agent_continuation: {
                    behavior: form.behavior,
                    delivery_mode: form.delivery_mode,
                    running_prompt: form.running_prompt,
                    idle_prompt: form.idle_prompt
                }
            };
            if (form.credential.trim() || !editingItem) {
                payload.credential = form.credential;
            }
            if (editingItem) {
                await asmApi.updateResource(editingItem.id, payload);
                toastSuccess(t('asmScan.resources.updated', null, "ASM resource updated"));
            } else {
                await asmApi.createResource(payload);
                toastSuccess(t('asmScan.resources.created', null, "ASM resource created"));
            }
            setEditorOpen(false);
            resourcesRes.reload({ silent: true });
        } catch (err) {
            toastError(err, t('asmScan.resources.saveFailed', null, "Failed to save ASM resource"));
        } finally {
            setSaving(false);
        }
    };

    const testConnection = async item => {
        setTestingId(item.id);
        try {
            await asmApi.testResource(item.id);
            toastSuccess(t('asmScan.resources.testSuccess', { name: item.name }, "Connection succeeded: {{name}}"));
            resourcesRes.reload({ silent: true });
        } catch (err) {
            toastError(err, t('asmScan.resources.testFailed', { name: item.name }, "Connection test failed: {{name}}"));
            resourcesRes.reload({ silent: true });
        } finally {
            setTestingId('');
        }
    };

    const removeResource = item => {
        confirmAction({
            title: t('asmScan.resources.deleteConfirmTitle', { name: item.name }, "Delete ASM resource \"{{name}}\"?"),
            content: t('asmScan.resources.deleteConfirmContent', null, "Linked credentials are destroyed immediately after deletion; locally cached historical task results are kept for reference."),
            onOk: async () => {
                try {
                    await asmApi.deleteResource(item.id);
                    toastSuccess(t('asmScan.resources.deleted', null, "ASM resource deleted"));
                    resourcesRes.reload({ silent: true });
                } catch (err) {
                    toastError(err, t('projects.deleteFailed', null, "Delete failed"));
                }
            }
        });
    };

    const loadTemplatesForResource = async item => {
        setTemplateResource(item);
        setInspectTarget(null);
        setTemplateLoading(true);
        try {
            const presetRes = await asmApi.listTaskOptions(item.id, { kind: 'template_presets' });
            const presetList = Array.isArray(presetRes?.options?.items)
                ? presetRes.options.items
                : (Array.isArray(presetRes?.items) ? presetRes.items : []);
            setPresets(presetList);

            const upstreamKind = item.provider === 'arl'
                ? 'policies'
                : (item.provider === 'scopesentry' ? 'templates' : 'engines');
            const upRes = await asmApi.listTaskOptions(item.id, { kind: upstreamKind, page: 1, page_size: 50 });
            const upList = Array.isArray(upRes?.items)
                ? upRes.items
                : (Array.isArray(upRes?.options?.items) ? upRes.options.items : []);
            setUpstreamItems(upList);
        } catch (err) {
            toastError(err, t('asmScan.resources.loadTemplatesFailed', null, "Failed to read templates and presets"));
        } finally {
            setTemplateLoading(false);
        }
    };

    useEffect(() => {
        if (!templateResource) return;
        const fresh = resources.find(r => r.id === templateResource.id);
        if (fresh) setTemplateResource(fresh);
    }, [resources, templateResource]);

    const handleCalibratePreset = async preset => {
        if (!templateResource) return;
        setCalibratingPreset(preset.id);
        try {
            const created = await asmApi.createTemplate(templateResource.id, { preset_id: preset.id });
            toastSuccess(t('asmScan.resources.calibrated', { name: created.template_name || preset.name }, "Calibrated upstream template synced: {{name}}"));
            await loadTemplatesForResource(templateResource);
        } catch (err) {
            toastError(err, t('asmScan.resources.calibrateFailed', null, "Failed to create or calibrate preset template"));
        } finally {
            setCalibratingPreset('');
        }
    };

    const inspectUpstreamDetail = async row => {
        if (!templateResource) return;
        const id = row.id || row._id || row.policy_id || row.template_id;
        if (!id) {
            setInspectTarget({ title: row.name || t('asmScan.resources.upstreamConfig', null, "Upstream configuration"), data: row });
            return;
        }
        const detailKind = templateResource.provider === 'arl'
            ? 'policy_detail'
            : (templateResource.provider === 'scopesentry' ? 'template_detail' : 'engines');
        try {
            const detail = await asmApi.listTaskOptions(templateResource.id, { kind: detailKind, option_id: String(id) });
            setInspectTarget({ title: t('asmScan.resources.liveDetail', { name: row.name || id }, "Live details of {{name}}"), data: detail });
        } catch (err) {
            toastError(err, t('asmScan.resources.loadUpstreamDetailFailed', null, "Failed to read upstream configuration details"));
        }
    };

    const columns = [
        {
            title: t('asmScan.resources.colName', null, "Resource name / Platform"),
            dataIndex: 'name',
            render: (_, item) => {
                const meta = providerMeta(item.provider);
                return (
                    <div className="asm-provider-badge">
                        {meta.logo && <img src={meta.logo} alt={meta.label} className="asm-provider-logo" />}
                        <div>
                            <div><Text strong>{item.name}</Text></div>
                            <Text type="tertiary" size="small">{meta.label} {meta.version && `· ${meta.version}`}</Text>
                        </div>
                    </div>
                );
            }
        },
        {
            title: t('asmScan.resources.colAddress', null, "Service address / Authentication"),
            dataIndex: 'base_url',
            render: (_, item) => (
                <div>
                    <div className="asm-mono">{item.base_url}</div>
                    <Text type="tertiary" size="small">
                        {item.auth_type || 'password'}{item.username ? ` · ${item.username}` : ''} · {item.verify_tls ? t('asmScan.resources.verifyTls', null, "Verify TLS") : t('asmScan.resources.skipTlsVerify', null, "Skip TLS verification")}
                    </Text>
                </div>
            )
        },
        {
            title: t('asmScan.resources.colStatus', null, "Connection status"),
            dataIndex: 'status',
            width: 150,
            render: (_, item) => {
                const st = resourceStatusMeta(item.status, item.enabled);
                return (
                    <Space vertical align="start" spacing={2}>
                        <Tag color={st.color}>{st.label}</Tag>
                        {item.last_test_at && <Text type="tertiary" size="small">{formatDateTime(item.last_test_at)}</Text>}
                    </Space>
                );
            }
        },
        {
            title: t('asmScan.resources.colAgentPolicy', null, "Agent linkage policy"),
            dataIndex: 'agent_continuation',
            width: 190,
            render: cont => {
                const behavior = cont?.behavior || 'auto';
                const mode = cont?.delivery_mode || 'after_turn';
                return (
                    <Space wrap spacing={4}>
                        <Tag color={behavior === 'auto' ? 'blue' : 'grey'}>{behavior}</Tag>
                        {behavior === 'auto' && <Tag color="cyan">{mode}</Tag>}
                    </Space>
                );
            }
        },
        {
            title: t('common.actions', null, "Actions"),
            key: 'actions',
            width: 310,
            render: (_, item) => (
                <Space wrap spacing={6}>
                    {canManage && (
                        <Button
                            size="small"
                            icon={<IconSync />}
                            loading={testingId === item.id}
                            onClick={() => testConnection(item)}
                        >
                            {t('settingsBasic.testConnection', null, "Test Connection")}
                        </Button>
                    )}
                    <Button
                        size="small"
                        icon={<IconLayers />}
                        onClick={() => loadTemplatesForResource(item)}
                    >
                        {t('asmScan.resources.templatesBtn', null, "Templates & policies")}
                    </Button>
                    {canManage && item.enabled && (
                        <Button
                            size="small"
                            type="primary"
                            theme="light"
                            icon={<IconBolt />}
                            onClick={() => onSelectResourceForTask?.(item)}
                        >
                            {t('asmScan.resources.dispatchScan', null, "Dispatch scan")}
                        </Button>
                    )}
                    {canManage && (
                        <Button size="small" theme="borderless" icon={<IconEdit />} onClick={() => openEdit(item)} aria-label={t('common.edit', null, "Edit")} />
                    )}
                    {canManage && (
                        <Button size="small" theme="borderless" type="danger" icon={<IconDelete />} onClick={() => removeResource(item)} aria-label={t('common.delete', null, "Delete")} />
                    )}
                </Space>
            )
        }
    ];

    return (
        <>
            <ErrorBanner error={resourcesRes.error} onRetry={resourcesRes.reload} />
            <SectionCard
                title={t('asmScan.resources.configuredTitle', null, "Configured ASM platform resources")}
                extra={canManage && (
                    <Button theme="solid" type="primary" icon={<IconPlus />} onClick={openCreate}>
                        {t('asmScan.resources.addTitle', null, "Add ASM resource")}
                    </Button>
                )}
            >
                <DataTable
                    columns={columns}
                    dataSource={resources}
                    loading={resourcesRes.loading}
                    emptyText={t('asmScan.resources.emptyText', null, "No external ASM platform resources configured yet. Click \"Add ASM resource\" in the top right to connect ARL, XingRin or ScopeSentry")}
                />
            </SectionCard>

            <Drawer
                title={editingItem ? t('asmScan.resources.editTitle', { name: editingItem.name }, "Edit ASM resource · {{name}}") : t('asmScan.resources.addTitle', null, "Add ASM resource")}
                visible={editorOpen}
                onCancel={() => setEditorOpen(false)}
                width={620}
                confirmLoading={saving}
                onOk={saveResource}
                okText={editingItem ? t('projects.saveSettings', null, "Save changes") : t('asmScan.resources.createBtn', null, "Create resource")}
            >
                <div className="asm-form-stack">
                    <div className="asm-form-grid-2">
                        <div className="asm-form-field">
                            <Text strong>{t('asmScan.resources.nameLabel', null, "Resource name")}</Text>
                            <Input value={form.name} onChange={v => setForm(p => ({ ...p, name: v }))} placeholder={t('asmScan.resources.namePlaceholder', null, "e.g. Intranet Lighthouse ARL")} />
                        </div>
                        <div className="asm-form-field">
                            <Text strong>{t('asmScan.resources.providerLabel', null, "Platform type")}</Text>
                            <Select
                                optionList={buildProviderOptions(t)}
                                value={form.provider}
                                onChange={v => setForm(p => ({ ...p, provider: v }))}
                                style={{ width: '100%' }}
                            />
                        </div>
                    </div>

                    <div className="asm-form-field">
                        <Text strong>{t('asmScan.resources.baseUrlLabel', null, "Service address (Base URL)")}</Text>
                        <Input value={form.base_url} onChange={v => setForm(p => ({ ...p, base_url: v }))} placeholder="https://arl.example.internal:5003" />
                    </div>

                    <div className="asm-form-grid-2">
                        <div className="asm-form-field">
                            <Text strong>{t('asmScan.resources.authLabel', null, "Authentication")}</Text>
                            <Select
                                optionList={buildAuthOptions(t)}
                                value={form.auth_type}
                                onChange={v => setForm(p => ({ ...p, auth_type: v }))}
                                style={{ width: '100%' }}
                            />
                        </div>
                        <div className="asm-form-field">
                            <Text strong>{t('asmScan.resources.usernameLabel', null, "Login username (for Password mode)")}</Text>
                            <Input value={form.username} onChange={v => setForm(p => ({ ...p, username: v }))} placeholder="admin" />
                        </div>
                    </div>

                    <div className="asm-form-field">
                        <Text strong>{editingItem ? t('asmScan.resources.credentialEditLabel', null, "Password / API Token (leave empty to keep the existing encrypted credential)") : t('asmScan.resources.credentialLabel', null, "Password / API Token")}</Text>
                        <Input
                            mode="password"
                            value={form.credential}
                            onChange={v => setForm(p => ({ ...p, credential: v }))}
                            placeholder={editingItem?.has_credential ? t('asmScan.resources.credentialPlaceholderExisting', null, "Encrypted credential is configured; enter a new value to replace it") : t('asmScan.resources.credentialPlaceholder', null, "Enter login password or token")}
                        />
                    </div>

                    <div className="asm-form-grid-2">
                        <div className="asm-switch-item">
                            <Text strong>{t('asmScan.resources.enabledLabel', null, "Enable this resource (visible to Agent and task center)")}</Text>
                            <Switch checked={form.enabled} onChange={v => setForm(p => ({ ...p, enabled: v }))} />
                        </div>
                        <div className="asm-switch-item">
                            <Text strong>{t('asmScan.resources.verifyTlsLabel', null, "Strictly verify upstream HTTPS certificates")}</Text>
                            <Switch checked={form.verify_tls} onChange={v => setForm(p => ({ ...p, verify_tls: v }))} />
                        </div>
                    </div>

                    <div className="asm-subcard">
                        <Text strong>{t('asmScan.resources.continuationTitle', null, "Auto-linkage settings after Agent scan completes")}</Text>
                        <Text type="tertiary" size="small">
                            {t('asmScan.resources.continuationDesc', null, "After the Agent creates or resumes a task via MCP, the backend waits until remote scanning and result/screenshot localization finish, then resumes the original conversation according to the policy below.")}
                        </Text>
                        <div className="asm-form-grid-2">
                            <div className="asm-form-field">
                                <Text size="small" strong>{t('asmScan.resources.behaviorLabel', null, "Completion action")}</Text>
                                <Select
                                    optionList={buildContinuationBehaviorOptions(t)}
                                    value={form.behavior}
                                    onChange={v => setForm(p => ({ ...p, behavior: v }))}
                                    style={{ width: '100%' }}
                                />
                            </div>
                            <div className="asm-form-field">
                                <Text size="small" strong>{t('asmScan.resources.deliveryLabel', null, "Delivery timing (Pi Runtime)")}</Text>
                                <Select
                                    optionList={buildDeliveryModeOptions(t)}
                                    value={form.delivery_mode}
                                    onChange={v => setForm(p => ({ ...p, delivery_mode: v }))}
                                    style={{ width: '100%' }}
                                />
                            </div>
                        </div>
                        {form.behavior === 'auto' && (
                            <>
                                <div className="asm-form-field">
                                    <Text size="small" strong>{t('asmScan.resources.idlePromptLabel', null, "Wake-up prompt when the conversation is idle (leave empty for the system default template)")}</Text>
                                    <TextArea rows={3} value={form.idle_prompt} onChange={v => setForm(p => ({ ...p, idle_prompt: v }))} placeholder={t('asmScan.resources.promptPlaceholders', null, "Supported placeholders: {{provider}} {{task_id}} {{task_name}} {{targets}} {{sync_status}}")} />
                                </div>
                                <div className="asm-form-field">
                                    <Text size="small" strong>{t('asmScan.resources.runningPromptLabel', null, "Prompt while the conversation is still running (leave empty for the system default template)")}</Text>
                                    <TextArea rows={3} value={form.running_prompt} onChange={v => setForm(p => ({ ...p, running_prompt: v }))} placeholder={t('asmScan.resources.promptPlaceholders', null, "Supported placeholders: {{provider}} {{task_id}} {{task_name}} {{targets}} {{sync_status}}")} />
                                </div>
                            </>
                        )}
                    </div>
                </div>
            </Drawer>

            <Drawer
                title={templateResource ? t('asmScan.resources.templatesDrawerTitle', { name: templateResource.name }, "Scan templates & policy library · {{name}}") : t('asmScan.resources.templatesDrawerTitlePlain', null, "Templates & policy library")}
                visible={Boolean(templateResource)}
                onCancel={() => setTemplateResource(null)}
                width={760}
            >
                {templateLoading ? (
                    <div style={{ padding: 32, textAlign: 'center' }}><Spin size="large" /></div>
                ) : (
                    <div className="asm-form-stack">
                        {providerMeta(templateResource?.provider).supportsPresets ? (
                            <SectionCard
                                title={t('asmScan.resources.presetsTitle', null, "CyberStrikeAI built-in four-tier preset templates")}
                                description={t('asmScan.resources.presetsDesc', null, "Shares the same controlled presets as the MCP tool asm_create_template; clicking again automatically calibrates the upstream policy/template with the same name.")}
                            >
                                <div className="asm-preset-grid">
                                    {presets.map(preset => {
                                        const meta = presetMeta(preset.id, preset.level);
                                        return (
                                            <div key={preset.id} className="asm-preset-card">
                                                <div>
                                                    <Space wrap style={{ marginBottom: 6 }}>
                                                        <Text strong>{preset.name || preset.id}</Text>
                                                        <Tag color={meta.color}>{meta.badge}</Tag>
                                                    </Space>
                                                    <Paragraph type="tertiary" size="small" style={{ marginBottom: 0 }}>
                                                        {preset.summary || preset.description || ''}
                                                    </Paragraph>
                                                </div>
                                                <Space wrap>
                                                    {canManage && (
                                                        <Button
                                                            size="small"
                                                            theme="solid"
                                                            type="primary"
                                                            loading={calibratingPreset === preset.id}
                                                            onClick={() => handleCalibratePreset(preset)}
                                                        >
                                                            {t('asmScan.resources.calibrateBtn', null, "Create / calibrate upstream in one click")}
                                                        </Button>
                                                    )}
                                                    <Button
                                                        size="small"
                                                        onClick={() => setInspectTarget({ title: t('asmScan.resources.presetConfigTitle', { name: preset.name || preset.id }, "Exact platform configuration of {{name}}"), data: preset })}
                                                    >
                                                        {t('asmScan.resources.viewConfig', null, "View configuration")}
                                                    </Button>
                                                </Space>
                                            </div>
                                        );
                                    })}
                                </div>
                            </SectionCard>
                        ) : (
                            <Banner type="info" bordered closeIcon={null} description={t('asmScan.resources.xingrinNoTemplate', null, "The XingRin platform uses controlled YAML and upstream scan engine configuration; template clone/save API is not exposed.")} />
                        )}

                        <SectionCard
                            title={t('asmScan.resources.upstreamListTitle', null, "Existing upstream policies / templates / engines")}
                            extra={<Button size="small" icon={<IconSync />} onClick={() => loadTemplatesForResource(templateResource)}>{t('asmScan.resources.refreshUpstream', null, "Refresh upstream list")}</Button>}
                        >
                            <DataTable
                                size="small"
                                dataSource={upstreamItems}
                                rowKey={row => String(row.id || row._id || row.name)}
                                pagination={{ pageSize: 8 }}
                                columns={[
                                    { title: t('webshell.colName', null, "Name"), dataIndex: 'name', render: (v, r) => <Text strong>{v || r.title || r.id}</Text> },
                                    { title: t('asmScan.resources.upstreamId', null, "Upstream ID"), dataIndex: 'id', render: (v, r) => <span className="asm-mono">{v || r._id || '—'}</span> },
                                    {
                                        title: t('common.actions', null, "Actions"),
                                        width: 120,
                                        render: (_, r) => (
                                            <Button size="small" onClick={() => inspectUpstreamDetail(r)}>{t('asmScan.resources.readDetail', null, "Load details")}</Button>
                                        )
                                    }
                                ]}
                            />
                        </SectionCard>

                        {inspectTarget && (
                            <KeyValueList items={[{ label: t('asmScan.resources.currentView', null, "Currently viewing"), value: inspectTarget.title }]} columns={1} />
                        )}
                        {inspectTarget && <JsonViewer title={inspectTarget.title} value={inspectTarget.data} />}
                    </div>
                )}
            </Drawer>
        </>
    );
}
