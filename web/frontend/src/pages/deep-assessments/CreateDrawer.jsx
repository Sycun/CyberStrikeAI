/** 新建深度测评表单：字段与 internal/handler/deep_assessment.go 的创建结构体一致。 */
import { useCallback, useEffect, useId, useRef, useState } from 'react';
import { Banner, Button, Form, Spin, Tag, Typography } from '@douyinfe/semi-ui';
import { IconPlus } from '@douyinfe/semi-icons';
import { useAuth } from '../../lib/auth';
import { api } from '../../lib/http';
import { LANGUAGES, useI18n, useT } from '../../lib/i18n';
import { modelChannelOptions, selectedModelChannelName } from '../../lib/model-channel';
import { useResource } from '../../components/hooks';
import { Drawer, ErrorBanner, toastError, toastSuccess } from '../../components/ui';
import ProjectFormModal from '../projects/project-form';
import { CAPABILITY_POLICY_OPTIONS, NO_YIELD_SEVERITY_OPTIONS, PROXY_MODE_OPTIONS } from './RuntimeConfigDrawers';

const HITL_OPTIONS = [
    { value: '', label: '系统默认' },
    { value: 'off', label: '关闭审批' },
    { value: 'human', label: '人工审批' },
    { value: 'audit_agent', label: '审计代理审批' },
    { value: 'review_edit', label: '复核并允许编辑' }
];
const NOISE_PROFILE_OPTIONS = [
    { value: '', label: '继承项目设置 / 默认不限速' },
    { value: 'off', label: '关闭限速提示（off）' },
    { value: 'quiet', label: '低噪串行（quiet · 2 RPS）' },
    { value: 'balanced', label: '均衡速率（balanced · 5 RPS）' },
    { value: 'aggressive', label: '维护窗口高吞吐（aggressive · 20 RPS）' }
];
const DEFAULT_ROLE = '默认';
const LANGUAGE_OPTIONS = LANGUAGES.map(item => ({ value: item.id, label: item.label }));

function assessmentRoleRecord(item) {
    if (typeof item === 'string') return { name: item.trim(), icon: '' };
    if (!item || typeof item !== 'object') return null;
    const name = String(item.name || '').trim();
    if (!name) return null;
    return { name, icon: String(item.icon || '').trim() };
}

function assessmentRoleOption(item) {
    const isDefault = item.name === DEFAULT_ROLE;
    return {
        value: isDefault ? '' : item.name,
        name: item.name,
        icon: item.icon,
        label: (
            <span className="assessment-role-option">
                {item.icon ? <span className="assessment-role-icon" aria-hidden="true">{item.icon}</span> : null}
                <span>{item.name}</span>
            </span>
        )
    };
}

function assessmentRoleOptions(raw) {
    const records = (Array.isArray(raw) ? raw : []).map(assessmentRoleRecord).filter(Boolean);
    const named = records.filter(item => item.name !== DEFAULT_ROLE);
    const fallback = records.find(item => item.name === DEFAULT_ROLE);
    return [
        ...(fallback ? [assessmentRoleOption(fallback)] : []),
        ...named.map(assessmentRoleOption)
    ];
}

function formatScopeAssetLabel(asset) {
    if (!asset || typeof asset !== 'object') return '';
    const base = String(asset.domain || asset.ip || asset.host || '').trim();
    if (!base) return '';
    const port = Number(asset.port);
    const hasPortInBase = base.includes(':') && !base.startsWith('[');
    if (Number.isFinite(port) && port > 0 && !hasPortInBase) {
        return `${base}:${port}`;
    }
    return base;
}

function ProjectAssetScope({ projectId }) {
    const t = useT();
    const assets = useResource(
        () => api.get('/assets', { project_id: projectId, page: 1, page_size: 6, sync_project_scope: 1 }),
        [projectId]
    );
    const total = Number.isFinite(Number(assets.data?.total)) ? Number(assets.data.total) : null;
    const factCount = Number(assets.data?.project_fact_count) || 0;
    const previewLabels = (Array.isArray(assets.data?.assets) ? assets.data.assets : [])
        .map(formatScopeAssetLabel)
        .filter(Boolean);
    let message = t('common.loading', null, '加载中…');
    if (!assets.loading && assets.error) {
        message = '资产库暂时读不到。保存后仍使用该项目在资产库中的资产。';
    } else if (!assets.loading && total === 0) {
        message = '这个项目的资产库还是空的。测评中新发现的目标会写进资产库，对话和批量任务也能看到。';
    } else if (!assets.loading && total != null) {
        message = `资产范围是资产库里这个项目的 ${total} 个资产。对话、批量任务和这次测评用的是同一批，会自动交给模型。`;
    }
    return (
        <Form.Slot label={t('deepAssessments.assetScope', null, '资产范围')}>
            <Typography.Text type="tertiary" role="status">{message}</Typography.Text>
            {!assets.loading && !assets.error && previewLabels.length > 0 ? (
                <div className="assessment-scope-preview">
                    {previewLabels.map(label => (
                        <Tag key={label} size="small" color="light-blue">{label}</Tag>
                    ))}
                    {total > previewLabels.length ? (
                        <Tag size="small" color="grey">{`+${total - previewLabels.length}`}</Tag>
                    ) : null}
                </div>
            ) : null}
            {!assets.loading && !assets.error && total === 0 && factCount > 0 ? (
                <div className="assessment-scope-hint">
                    <Typography.Text type="tertiary" size="small">
                        {`该项目已有 ${factCount} 条对话沉淀事实，测评启动时会自动带入上下文。`}
                    </Typography.Text>
                </div>
            ) : null}
        </Form.Slot>
    );
}

export default function CreateAssessmentDrawer({ visible, initialProjectId = '', onCancel, onCreated }) {
    const t = useT();
    const { lang } = useI18n();
    const title = t('deepAssessments.create', null, '新建测评');
    const { hasPermission } = useAuth();
    const canCreateProject = hasPermission('project:read') && hasPermission('project:write');
    const formId = useId();
    const formApi = useRef(null);
    const [options, setOptions] = useState(null);
    const [error, setError] = useState(null);
    const [saving, setSaving] = useState(false);
    const [projectFormOpen, setProjectFormOpen] = useState(false);
    const [projectId, setProjectId] = useState('');
    const [proxyMode, setProxyMode] = useState('inherit');
    const busy = saving || projectFormOpen;

    const loadOptions = useCallback(() => {
        setOptions(null);
        setError(null);
        setProjectId(initialProjectId || '');
        api.get('/deep-assessments/options')
            .then(data => setOptions(data || {}))
            .catch(err => setError(err));
    }, [initialProjectId]);

    useEffect(() => {
        if (!visible) return;
        loadOptions();
    }, [visible, loadOptions]);

    const changeProject = value => {
        setProjectId(value || '');
    };

    const submit = async values => {
        if (busy) return;
        setSaving(true);
        try {
            const pMode = values.proxy_mode || 'inherit';
            let proxyPolicy = undefined;
            if (pMode === 'fixed') {
                proxyPolicy = { mode: 'fixed', proxy_url: String(values.proxy_url || '').trim() };
            } else if (pMode === 'pool') {
                proxyPolicy = { mode: 'pool', proxy_pool: String(values.proxy_pool || '').trim(), strategy: 'round_robin' };
            }
            const body = {
                name: String(values.name || '').trim(),
                objective: String(values.objective || '').trim(),
                scope: String(values.scope || '').trim(),
                criteria: String(values.criteria || '').trim(),
                project_id: values.project_id || '',
                role: values.role || '',
                model: values.model || '',
                language: values.language || lang,
                fallback_models: Array.isArray(values.fallback_models) ? values.fallback_models : [],
                hitl_policy: values.hitl_policy || '',
                noise_profile: values.noise_profile || '',
                capability_policy: values.capability_policy || 'shadow',
                no_yield_minutes: Math.max(0, Number(values.no_yield_minutes) || 0),
                no_yield_min_severity: values.no_yield_min_severity || 'medium',
                proxy_mode: pMode,
                proxy_policy: proxyPolicy,
                concurrency: Number(values.concurrency) || 2,
                auto_resume: values.auto_resume !== false
            };
            const data = await api.post('/deep-assessments', body);
            toastSuccess(t('deepAssessments.saved', null, '已创建测评'));
            onCreated?.(data?.task);
        } catch (err) {
            toastError(err, t('deepAssessments.saveFailed', null, '创建失败'));
        } finally {
            setSaving(false);
        }
    };

    const handleProjectCreated = project => {
        setProjectFormOpen(false);
        if (!project?.id) return;
        setOptions(current => ({ ...current, projects: [project, ...(current?.projects || [])] }));
        formApi.current?.setValue('project_id', project.id);
        changeProject(project.id);
    };

    const models = modelChannelOptions((options?.models || []).map(item => [item.id, item]));
    const roles = assessmentRoleOptions(options?.roles);
    const projects = (options?.projects || []).map(project => ({ value: project.id, label: project.name || project.id }));

    return (
        <Drawer
            visible={visible}
            title={title}
            aria-label={title}
            onCancel={onCancel}
            width={680}
            closable={!busy}
            closeOnEsc={!busy}
            maskClosable={!busy}
            footer={(
                <div className="assessment-form-actions">
                    <Button theme="borderless" onClick={onCancel} disabled={busy}>
                        {t('deepAssessments.close', null, '关闭')}
                    </Button>
                    <Button
                        htmlType="submit"
                        form={formId}
                        theme="solid"
                        type="primary"
                        loading={saving}
                        disabled={busy || (!options && !error)}
                    >
                        {t('deepAssessments.save', null, '保存草稿')}
                    </Button>
                </div>
            )}
        >
            {error ? (
                <div className="assessment-error-block">
                    <ErrorBanner error={error} />
                    <Button size="small" onClick={loadOptions}>重试</Button>
                </div>
            ) : null}
            {!options && !error ? (
                <div className="assessment-loading"><Spin /></div>
            ) : (
                <Form
                    id={formId}
                    getFormApi={instance => { formApi.current = instance; }}
                    initValues={{ concurrency: 2, auto_resume: true, hitl_policy: '', noise_profile: '', capability_policy: 'shadow', proxy_mode: 'inherit', no_yield_minutes: 0, no_yield_min_severity: 'medium', role: '', language: lang, project_id: initialProjectId || '' }}
                    labelPosition="top"
                    autoScrollToError
                    onSubmit={submit}
                >
                    <Form.Input
                        field="name"
                        label={t('deepAssessments.name', null, '测评名称')}
                        maxLength={200}
                        placeholder="留空则取目标前 80 个字符"
                    />
                    <Form.TextArea
                        field="objective"
                        label={t('deepAssessments.objective', null, '目标')}
                        rows={3}
                        maxLength={16000}
                        placeholder="要达成的最终结果，例如：评估 example.com 对外接口的认证与越权风险并给出可复现证据。"
                        rules={[{ required: true, message: '请填写测评目标' }]}
                    />
                    <Form.TextArea
                        field="scope"
                        label={t('deepAssessments.scopeOptional', null, '补充限制与排除项（选填）')}
                        rows={2}
                        maxLength={16000}
                        placeholder="例如：排除支付接口；不修改生产数据；不做压力测试。留空表示无额外限制。"
                    />
                    <Form.TextArea
                        field="criteria"
                        label={t('deepAssessments.criteriaOptional', null, '验收条件（选填）')}
                        rows={3}
                        maxLength={8000}
                        placeholder="每行一条验收条件，例如：确认的漏洞附复现步骤和原始证据。留空沿用目标。"
                    />
                    <div className="assessment-form-grid">
                        <Form.Select
                            field="language"
                            label={t('deepAssessments.outputLanguage', null, '输出语言')}
                            optionList={LANGUAGE_OPTIONS}
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="model"
                            label={t('deepAssessments.model', null, '模型渠道')}
                            optionList={[{ value: '', label: '系统默认' }, ...models]}
                            renderSelectedItem={selectedModelChannelName}
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="role"
                            label={t('deepAssessments.role', null, '角色')}
                            optionList={roles}
                            renderSelectedItem={option => (
                                <span className="assessment-role-option">
                                    {option.icon ? <span className="assessment-role-icon" aria-hidden="true">{option.icon}</span> : null}
                                    <span>{option.name}</span>
                                </span>
                            )}
                            style={{ width: '100%' }}
                        />
                        <div className="assessment-project-field">
                            <Form.Select
                                field="project_id"
                                label={t('deepAssessments.project', null, '关联项目')}
                                optionList={[{ value: '', label: '不关联' }, ...projects]}
                                style={{ width: '100%' }}
                                onChange={changeProject}
                            />
                            {canCreateProject && (
                                <Button
                                    icon={<IconPlus aria-hidden />}
                                    theme="light"
                                    type="primary"
                                    disabled={saving}
                                    onClick={() => setProjectFormOpen(true)}
                                >
                                    {t('projects.newProject', null, '新建项目')}
                                </Button>
                            )}
                        </div>
                        {projectId && <ProjectAssetScope key={projectId} projectId={projectId} />}
                        <Form.InputNumber
                            field="concurrency"
                            label={t('deepAssessments.concurrency', null, '并行步骤（1–16）')}
                            min={1}
                            max={16}
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="fallback_models"
                            label="安全拒答/配额备用模型链（选填）"
                            multiple
                            optionList={models}
                            placeholder="主模型拒答或超额时自动按序降级"
                            style={{ width: '100%' }}
                        />
                    </div>
                    <div className="assessment-form-grid">
                        <Form.Select
                            field="hitl_policy"
                            label="人工审批策略"
                            optionList={HITL_OPTIONS}
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="noise_profile"
                            label={t('deepAssessments.noiseProfile', null, '任务速率/噪音档位')}
                            optionList={NOISE_PROFILE_OPTIONS}
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="capability_policy"
                            label="利用能力账本门禁"
                            optionList={CAPABILITY_POLICY_OPTIONS}
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="proxy_mode"
                            label="任务 HTTP 出口代理"
                            optionList={PROXY_MODE_OPTIONS}
                            onChange={v => setProxyMode(v || 'inherit')}
                            style={{ width: '100%' }}
                        />
                        <Form.InputNumber
                            field="no_yield_minutes"
                            label="无成果止损（分钟，0 关闭）"
                            min={0}
                            max={10080}
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="no_yield_min_severity"
                            label="止损达标最低等级"
                            optionList={NO_YIELD_SEVERITY_OPTIONS}
                            style={{ width: '100%' }}
                        />
                    </div>
                    {proxyMode === 'fixed' ? (
                        <Form.Input
                            field="proxy_url"
                            label="固定代理地址"
                            placeholder="例如 http://127.0.0.1:8080 或 socks5://127.0.0.1:1080"
                            rules={[{ required: true, message: '请填写代理地址' }]}
                        />
                    ) : null}
                    {proxyMode === 'pool' ? (
                        <Form.TextArea
                            field="proxy_pool"
                            label="任务独立代理池（每行一个代理端点）"
                            rows={2}
                            placeholder={'http://127.0.0.1:8081\nsocks5://127.0.0.1:1080'}
                            rules={[{ required: true, message: '请至少填写一个代理节点' }]}
                        />
                    ) : null}
                    <Form.Switch
                        field="auto_resume"
                        label={t('deepAssessments.autoResume', null, '服务重启后自动恢复结果明确的步骤')}
                    />
                    <Banner
                        type="info"
                        bordered
                        closeIcon={null}
                        className="assessment-form-note"
                        description="创建后保存为草稿，需要手动点击“开始 / 继续”才会执行。关联项目后，资产范围直接使用资产库中的项目资产。"
                    />
                </Form>
            )}
            {projectFormOpen && (
                <ProjectFormModal
                    visible
                    onCancel={() => setProjectFormOpen(false)}
                    onSaved={handleProjectCreated}
                />
            )}
        </Drawer>
    );
}
