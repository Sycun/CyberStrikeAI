/** Deep assessment runtime tuning drawer and terminal-state in-place reopen (Reopen / Retarget) drawer. */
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
            label={t('deepAssessments.outputLanguage', null, "Output language")}
            optionList={LANGUAGE_OPTIONS}
            onSelect={value => formApi.current?.setValue('language', value)}
            placeholder={t('deepAssessments.runtime.languageUnset', null, "Unspecified (keep existing behavior)")}
            style={{ width: '100%' }}
        />
    );
}

export const policyOptions = t => [
    { value: 'shadow', label: t('deepAssessments.form.warn') },
    { value: 'strict', label: t('deepAssessments.form.strict') }
];

export const proxyOptions = t => [
    { value: 'inherit', label: t('deepAssessments.form.global') },
    { value: 'direct', label: t('deepAssessments.form.direct') },
    { value: 'fixed', label: t('deepAssessments.form.single') },
    { value: 'pool', label: t('deepAssessments.form.multiple') }
];

export const severityOptions = t => [
    { value: 'medium', label: t('deepAssessments.form.medium') },
    { value: 'high', label: t('deepAssessments.form.highSeverity') },
    { value: 'critical', label: t('deepAssessments.form.critical') },
    { value: 'low', label: t('deepAssessments.form.low') }
];

export const rateOptions = t => [
    { value: '', label: t('deepAssessments.form.inherit') },
    { value: 'off', label: t('deepAssessments.form.noLimit') },
    { value: 'quiet', label: t('deepAssessments.form.quiet') },
    { value: 'balanced', label: t('deepAssessments.form.balanced') },
    { value: 'aggressive', label: t('deepAssessments.form.high') }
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
    const title = t('deepAssessments.runtime.title', null, "Runtime settings");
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
            setError(new Error(t('deepAssessments.runtime.changed', null, "Runtime settings have changed. Reopen the panel to edit the latest settings.")));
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
            toastSuccess(t('deepAssessments.runtime.saved', null, "Runtime settings updated"));
            onSaved?.(data?.task);
        } catch (err) {
            toastError(err, t('deepAssessments.runtime.failed', null, "Could not update runtime settings"));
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
                    <Button onClick={onCancel} disabled={saving}>{t('common.cancel', null, "Cancel")}</Button>
                    <Button htmlType="submit" form={formId} theme="solid" type="primary" loading={saving} disabled={saving || loading}>
                        {t('deepAssessments.runtime.save', null, "Save and apply")}
                    </Button>
                </div>
            )}
        >
            <Text type="tertiary">
                {t('deepAssessments.form.changes')}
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
                            label={t('deepAssessments.form.workerLimit')}
                            min={1}
                            max={16}
                            style={{ width: '100%' }}
                        />
                        <OutputLanguageField formApi={formApi} />
                        <Form.Select
                            field="capability_policy"
                            label={t('deepAssessments.form.policy')}
                            optionList={policyOptions(t)}
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="model"
                            label={t('deepAssessments.form.model')}
                            optionList={[{ value: '', label: t('common.default') }, ...models]}
                            renderSelectedItem={selectedModelChannelName}
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="fallback_models"
                            label={t('deepAssessments.form.backup')}
                            multiple
                            optionList={models}
                            placeholder={t('deepAssessments.form.chooseModel')}
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="noise_profile"
                            label={t('deepAssessments.noiseProfile')}
                            optionList={rateOptions(t)}
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="proxy_mode"
                            label={t('deepAssessments.form.proxy')}
                            optionList={proxyOptions(t)}
                            onChange={val => setProxyMode(val || 'inherit')}
                            style={{ width: '100%' }}
                        />
                    </div>
                    {proxyMode === 'fixed' ? (
                        <Form.Input
                            field="proxy_url"
                            label={t('deepAssessments.form.proxyUrl')}
                            placeholder={t('deepAssessments.form.proxyHint')}
                            rules={[{ required: true, message: t('deepAssessments.form.requiredProxy') }]}
                        />
                    ) : null}
                    {proxyMode === 'pool' ? (
                        <Form.TextArea
                            field="proxy_pool"
                            label={t('deepAssessments.form.proxyList')}
                            rows={3}
                            placeholder={'http://127.0.0.1:8081\nsocks5://127.0.0.1:1080'}
                            rules={[{ required: true, message: t('deepAssessments.form.requiredList') }]}
                        />
                    ) : null}
                    <div className="assessment-form-grid">
                        <Form.InputNumber
                            field="no_yield_minutes"
                            label={t('deepAssessments.form.timeout')}
                            min={0}
                            max={10080}
                            style={{ width: '100%' }}
                        />
                        <Form.Select
                            field="no_yield_min_severity"
                            label={t('deepAssessments.form.minimum')}
                            optionList={severityOptions(t)}
                            style={{ width: '100%' }}
                        />
                    </div>
                </Form>
            )}
        </Drawer>
    );
}

export function ReopenAssessmentDrawer({ visible, task, onCancel, onSaved }) {
    const t = useT();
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
            toastError(new Error(t('deepAssessments.reopen.needInput', null, "To reopen a completed assessment, fill in at least one of: additional objective, acceptance criteria, guidance, or a new exploration intent")));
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
            toastSuccess(t('deepAssessments.reopen.success', null, "Assessment reopened in place; existing graph and evidence are retained"));
            onSaved?.(data?.task);
        } catch (err) {
            toastError(err, t('deepAssessments.reopen.failed', null, "Failed to reopen assessment"));
        } finally {
            setSaving(false);
        }
    };

    return (
        <Drawer
            visible={visible}
            title={t('deepAssessments.reopen.title', null, "Reopen in place and append exploration objectives")}
            aria-label={t('deepAssessments.reopen.title', null, "Reopen in place and append exploration objectives")}
            onCancel={onCancel}
            width={600}
            closable={!saving}
            closeOnEsc={!saving}
            maskClosable={!saving}
            footer={(
                <div className="assessment-form-actions">
                    <Button onClick={onCancel} disabled={saving}>{t('common.cancel', null, "Cancel")}</Button>
                    <Button htmlType="submit" form={formId} theme="solid" type="primary" loading={saving}>
                        {t('deepAssessments.reopen.submit', null, "Reopen assessment")}
                    </Button>
                </div>
            )}
        >
            <Text type="tertiary">
                {t('deepAssessments.reopen.description', null, "While fully preserving the existing exploration graph, cold archives, facts, coverage ledger, and Pi session memory, append new acceptance objectives or inject new intents directly to keep digging.")}
            </Text>
            <Form
                id={formId}
                initValues={{ auto_start: true, step_priority: 50 }}
                labelPosition="top"
                onSubmit={submit}
            >
                <Form.TextArea
                    field="append_objective"
                    label={t('deepAssessments.reopen.appendObjective', null, "Additional objective scope (optional)")}
                    rows={2}
                    placeholder={t('deepAssessments.reopen.appendObjectivePlaceholder', null, "Example: also test the newly launched /api/v2 settlement module and multi-role authorization in the admin backend.")}
                />
                <Form.TextArea
                    field="append_criteria"
                    label={t('deepAssessments.reopen.appendCriteria', null, "Additional acceptance criteria, one per line (optional)")}
                    rows={2}
                    placeholder={t('deepAssessments.reopen.appendCriteriaPlaceholder', null, "One new acceptance requirement per line; they are added to the acceptance evidence matrix automatically.")}
                />
                <Form.TextArea
                    field="guidance"
                    label={t('deepAssessments.reopen.guidance', null, "Additional guidance for the planner (optional)")}
                    rows={2}
                    placeholder={t('deepAssessments.reopen.guidancePlaceholder', null, "Example: use user_a and user_b from the test credential vault to focus on horizontal privilege comparison.")}
                />
                <Form.Input
                    field="step_title"
                    label={t('deepAssessments.reopen.stepTitle', null, "Priority intent title to inject directly (optional)")}
                    placeholder={t('deepAssessments.reopen.stepTitlePlaceholder', null, "If both title and instruction are filled, it is inserted directly into the high-priority queue")}
                />
                <Form.TextArea
                    field="step_instruction"
                    label={t('deepAssessments.reopen.stepInstruction', null, "Detailed instruction for the injected priority intent (optional)")}
                    rows={2}
                    placeholder={t('deepAssessments.reopen.stepInstructionPlaceholder', null, "Specify the entry point, inputs, expected results, and receipt requirements to verify")}
                />
                <Form.Switch field="auto_start" label={t('deepAssessments.reopen.autoStart', null, "Start executing immediately after saving")} />
            </Form>
        </Drawer>
    );
}
