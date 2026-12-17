/** 深度测评运行期热调优抽屉与终态原地重开（Reopen / Retarget）抽屉。 */
import { useEffect, useEffectEvent, useId, useRef, useState } from 'react';
import { Button, Form, Spin, Typography } from '@douyinfe/semi-ui';
import { api } from '../../lib/http';
import { LANGUAGES, useT } from '../../lib/i18n';
import { modelChannelOptions, selectedModelChannelName } from '../../lib/model-channel';
import { Drawer, ErrorBanner, toastError, toastSuccess } from '../../components/ui';

const { Text } = Typography;
const LANGUAGE_OPTIONS = LANGUAGES.map(item => ({ value: item.id, label: item.label }));

export function OutputLanguageField({ formApi }) {
    const t = useT();
    // Semi defers onChange until the menu finishes closing. A quick submit
    // must see the choice immediately, including keyboard selections.
    return (
        <Form.Select
            field="language"
            label={t('deepAssessments.outputLanguage', null, '输出语言')}
            optionList={LANGUAGE_OPTIONS}
            onSelect={value => formApi.current?.setValue('language', value)}
            placeholder={t('deepAssessments.runtime.languageUnset', null, '未指定（沿用原有行为）')}
            style={{ width: '100%' }}
        />
    );
}

export const CAPABILITY_POLICY_OPTIONS = [
    { value: 'shadow', label: 'Shadow 告警引导（默认 · 提示缺项不阻断）' },
    { value: 'strict', label: 'Strict 强门禁（强制声明收益并阻断不可达前置）' }
];

export const PROXY_MODE_OPTIONS = [
    { value: 'inherit', label: '继承全局 HTTP 代理设置' },
    { value: 'direct', label: '强制直连目标（绕过全局代理池）' },
    { value: 'fixed', label: '任务固定代理节点（http/https/socks5）' },
    { value: 'pool', label: '任务独立代理池轮换' }
];

export const NO_YIELD_SEVERITY_OPTIONS = [
    { value: 'medium', label: '中危及以上（medium+）' },
    { value: 'high', label: '高危及以上（high+）' },
    { value: 'critical', label: '仅严重级别（critical）' },
    { value: 'low', label: '低危及以上（low+）' }
];

export const NOISE_PROFILE_OPTIONS = [
    { value: '', label: '继承项目设置 / 默认不限速' },
    { value: 'off', label: '关闭限速提示（off）' },
    { value: 'quiet', label: '低噪串行（quiet · 2 RPS）' },
    { value: 'balanced', label: '均衡速率（balanced · 5 RPS）' },
    { value: 'aggressive', label: '维护窗口高吞吐（aggressive · 20 RPS）' }
];

function runtimeFormValues(task) {
    return {
        concurrency: task.concurrency || 2,
        model: task.model || '',
        fallback_models: task.fallback_models || [],
        capability_policy: task.capability_policy || 'shadow',
        noise_profile: task.noise_profile || '',
        language: task.language || '',
        no_yield_minutes: task.no_yield_minutes || 0,
        no_yield_min_severity: task.no_yield_min_severity || 'medium',
        proxy_mode: task.proxy_mode || 'inherit',
        proxy_url: task.proxy_policy?.proxy_url || '',
        proxy_pool: task.proxy_policy?.proxy_pool || '',
        proxy_strategy: task.proxy_policy?.strategy || 'round_robin'
    };
}

export function RuntimeConfigDrawer({ visible, task, onCancel, onSaved }) {
    const t = useT();
    const title = t('deepAssessments.runtime.title', null, '运行配置热调优');
    const taskId = task?.id;
    const [initValues, setInitValues] = useState(null);
    const formId = useId();
    const formApi = useRef(null);
    const [options, setOptions] = useState(null);
    const [loading, setLoading] = useState(false);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState(null);
    const [proxyMode, setProxyMode] = useState('inherit');

    // Snapshot the form on open. Polling replaces the task object every 10 seconds.
    const openForm = useEffectEvent(() => {
        setInitValues(runtimeFormValues(task));
        setProxyMode(task.proxy_mode || 'inherit');
    });
    useEffect(() => {
        if (!visible || !taskId) {
            setInitValues(null);
            return;
        }
        let cancelled = false;
        openForm();
        setLoading(true);
        setError(null);
        setOptions(null);
        api.get('/deep-assessments/options')
            .then(data => { if (!cancelled) setOptions(data || {}); })
            .catch(err => { if (!cancelled) setError(err); })
            .finally(() => { if (!cancelled) setLoading(false); });
        return () => { cancelled = true; };
    }, [visible, taskId]);

    const models = modelChannelOptions((options?.models || []).map(item => [item.id, item]));

    const submit = async values => {
        if (!task || !initValues || saving) return;
        // Progress updates may advance the revision. Do not overwrite a concurrent edit.
        if (JSON.stringify(runtimeFormValues(task)) !== JSON.stringify(initValues)) {
            setError(new Error(t('deepAssessments.runtime.changed', null, '运行配置已更改，请重新打开后再编辑。')));
            return;
        }
        setSaving(true);
        try {
            const pMode = values.proxy_mode || 'inherit';
            let proxyPolicy = undefined;
            if (pMode === 'fixed') {
                proxyPolicy = { mode: 'fixed', proxy_url: String(values.proxy_url || '').trim() };
            } else if (pMode === 'pool') {
                proxyPolicy = {
                    mode: 'pool',
                    proxy_pool: String(values.proxy_pool || '').trim(),
                    strategy: values.proxy_strategy || 'round_robin'
                };
            }
            const data = await api.post(`/deep-assessments/${task.id}/control/runtime-config`, {
                revision: task.revision,
                concurrency: Number(values.concurrency) || 2,
                model: values.model || '',
                fallback_models: Array.isArray(values.fallback_models) ? values.fallback_models : [],
                capability_policy: values.capability_policy || 'shadow',
                noise_profile: values.noise_profile || '',
                language: values.language || task.language || '',
                no_yield_minutes: Math.max(0, Number(values.no_yield_minutes) || 0),
                no_yield_min_severity: values.no_yield_min_severity || 'medium',
                proxy_mode: pMode,
                proxy_policy: proxyPolicy
            });
            toastSuccess(t('deepAssessments.runtime.saved', null, '运行配置已热更新'));
            onSaved?.(data?.task);
        } catch (err) {
            toastError(err, t('deepAssessments.runtime.failed', null, '更新运行配置失败'));
        } finally {
            setSaving(false);
        }
    };

    return (
        <Drawer
            visible={visible}
            title={title}
            aria-label={title}
            onCancel={onCancel}
            width={620}
            closable={!saving}
            closeOnEsc={!saving}
            maskClosable={!saving}
            footer={(
                <div className="assessment-form-actions">
                    <Button onClick={onCancel} disabled={saving}>{t('common.cancel', null, '取消')}</Button>
                    <Button htmlType="submit" form={formId} theme="solid" type="primary" loading={saving} disabled={saving || loading}>
                        {t('deepAssessments.runtime.save', null, '保存并立即生效')}
                    </Button>
                </div>
            )}
        >
            <Text type="tertiary">
                扩容立即拉起待办意图；缩容或切换模型不中断正在执行的分段，当前分段收尾后平滑切换。
            </Text>
            <ErrorBanner error={error} />
            {loading || !initValues ? (
                <div className="assessment-loading"><Spin /></div>
            ) : (
                <Form
                    id={formId}
                    getFormApi={instance => { formApi.current = instance; }}
                    initValues={initValues}
                    labelPosition="top"
                    onSubmit={submit}
                >
                    <div className="assessment-form-grid">
                        <Form.InputNumber
                            field="concurrency"
                            label="并行 Worker 上限（1–16）"
                            min={1}
                            max={16}
                            style={{ width: '100%' }}
                        />
                        <OutputLanguageField formApi={formApi} />
                        <Form.Select
                            field="capability_policy"
                            label="利用能力账本门禁"
                            optionList={CAPABILITY_POLICY_OPTIONS}
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="model"
                            label="主模型渠道"
                            optionList={[{ value: '', label: '系统默认' }, ...models]}
                            renderSelectedItem={selectedModelChannelName}
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="fallback_models"
                            label="安全拒答/配额备用模型链"
                            multiple
                            optionList={models}
                            placeholder="可选：主模型风控拒答或配额耗尽时按序切换"
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="noise_profile"
                            label="任务速率/噪音档位"
                            optionList={NOISE_PROFILE_OPTIONS}
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="proxy_mode"
                            label="任务专属 HTTP 出口代理"
                            optionList={PROXY_MODE_OPTIONS}
                            onChange={val => setProxyMode(val || 'inherit')}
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
                            label="独立代理池列表（每行一个代理端点）"
                            rows={3}
                            placeholder={'http://127.0.0.1:8081\nsocks5://127.0.0.1:1080'}
                            rules={[{ required: true, message: '请至少填写一个代理节点' }]}
                        />
                    ) : null}
                    <div className="assessment-form-grid">
                        <Form.InputNumber
                            field="no_yield_minutes"
                            label="无成果止损时长（分钟，0 为关闭）"
                            min={0}
                            max={10080}
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="no_yield_min_severity"
                            label="无成果止损达标最低等级"
                            optionList={NO_YIELD_SEVERITY_OPTIONS}
                            style={{ width: '100%' }}
                        />
                    </div>
                </Form>
            )}
        </Drawer>
    );
}

export function ReopenAssessmentDrawer({ visible, task, onCancel, onSaved }) {
    const formId = useId();
    const [saving, setSaving] = useState(false);

    const submit = async values => {
        if (!task || saving) return;
        const appendObj = String(values.append_objective || '').trim();
        const appendCrit = String(values.append_criteria || '').trim();
        const guidance = String(values.guidance || '').trim();
        const stepTitle = String(values.step_title || '').trim();
        const stepInst = String(values.step_instruction || '').trim();
        if (task.status === 'completed' && !appendObj && !appendCrit && !guidance && (!stepTitle || !stepInst)) {
            toastError(new Error('重开已完成测评请至少填写一项补充目标、验收条件、方向说明或新探索意图'));
            return;
        }
        let newStep = undefined;
        if (stepTitle && stepInst) {
            newStep = {
                id: `reopen-${Date.now().toString(36)}`,
                title: stepTitle,
                instruction: stepInst,
                priority: Number(values.step_priority) || 50,
                depends_on: []
            };
        }
        setSaving(true);
        try {
            const data = await api.post(`/deep-assessments/${task.id}/control/reopen`, {
                revision: task.revision,
                append_objective: appendObj,
                append_criteria: appendCrit,
                message: guidance,
                new_step: newStep,
                auto_start: values.auto_start !== false
            });
            toastSuccess('已原地重开测评，保留原有图谱与证据');
            onSaved?.(data?.task);
        } catch (err) {
            toastError(err, '重开测评失败');
        } finally {
            setSaving(false);
        }
    };

    return (
        <Drawer
            visible={visible}
            title="原地重开并追加探索目标"
            aria-label="原地重开并追加探索目标"
            onCancel={onCancel}
            width={600}
            closable={!saving}
            closeOnEsc={!saving}
            maskClosable={!saving}
            footer={(
                <div className="assessment-form-actions">
                    <Button onClick={onCancel} disabled={saving}>取消</Button>
                    <Button htmlType="submit" form={formId} theme="solid" type="primary" loading={saving}>
                        重开测评
                    </Button>
                </div>
            )}
        >
            <Text type="tertiary">
                在完整保留已有探索图谱、冷归档、事实、覆盖账本与 Pi 会话记忆的前提下，追加新验收目标或直接注入新意图继续深挖。
            </Text>
            <Form
                id={formId}
                initValues={{ auto_start: true, step_priority: 50 }}
                labelPosition="top"
                onSubmit={submit}
            >
                <Form.TextArea
                    field="append_objective"
                    label="追加目标范围（选填）"
                    rows={2}
                    placeholder="例如：补充测试新上线的 /api/v2 结算模块与后台多角色越权。"
                />
                <Form.TextArea
                    field="append_criteria"
                    label="追加逐行验收条件（选填）"
                    rows={2}
                    placeholder="每行一条新增验收要求，将自动加入验收证据矩阵。"
                />
                <Form.TextArea
                    field="guidance"
                    label="给规划器的补充线索（选填）"
                    rows={2}
                    placeholder="例如：结合测试凭据库中的 user_a 与 user_b 重点做水平越权对照。"
                />
                <Form.Input
                    field="step_title"
                    label="直接注入优先意图标题（选填）"
                    placeholder="若填写标题与指令，将直接插入高优待办队列"
                />
                <Form.TextArea
                    field="step_instruction"
                    label="直接注入优先意图具体指令（选填）"
                    rows={2}
                    placeholder="明确要验证的入口、输入、预期结果与回执要求"
                />
                <Form.Switch field="auto_start" label="保存后立即启动执行" />
            </Form>
        </Drawer>
    );
}
