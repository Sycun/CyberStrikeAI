/**
 * Edit the selected model channel and test connectivity or probe model capabilities using the values in the form.
 */
import { useEffect, useId, useState } from 'react';
import { Banner, Button, Collapse, Input, Select, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { api } from '../../../lib/http';
import { useT } from '../../../lib/i18n';
import { modelChannelName, modelChannelOptions, normalizeModelChannelId, selectedModelChannelName } from '../../../lib/model-channel';
import { ErrorBanner, KeyValueList, SectionCard, confirmAction, toastSuccess } from '../../../components/ui';
import { Hint } from './common';

const { Text } = Typography;

const MAIN_CHANNEL = '__main__';
const NEW_CHANNEL = Symbol('new channel draft');
const NO_CHANNELS = {};
const DEFAULT_FORM_CONTEXT_WINDOW = 1048576;
const PROVIDERS = [
    { value: 'openai_compatible', key: 'settingsProbe.compatible', fallback: "OpenAI-compatible API" },
    { value: 'claude', key: 'settingsBasic.providerClaude', fallback: 'Claude (Anthropic Messages API)' }
];
const AUDIT_BACKENDS = [
    { value: 'openai', key: 'settingsProbe.auditBackendChat', fallback: "Chat model" },
    { value: 'typesafe', key: 'settingsProbe.auditBackendTypeSafe', fallback: 'TypeSafe / Jev' }
];
const CONTEXT_PROFILES = ['', 'auto', 'local_auto', 'local', 'economy', 'custom'];
const TOKEN_LIMITS = [
    ['context_window', 'settingsBasic.contextWindow', 'Model Context Window (tokens)'],
    ['max_total_tokens', 'settingsBasic.maxTotalTokens', 'Max Context Tokens'],
    ['max_completion_tokens', 'settingsBasic.maxCompletionTokens', 'Max Output Tokens']
];
const EMPTY_PROBE = { key: '', payload: null, error: null };
const CONTEXT_WARNING_KEYS = {
    context_window_unknown: 'contextWarnUnknown',
    context_runtime_unknown: 'contextWarnRuntimeUnknown',
    local_context_window_unknown: 'contextWarnWindowUnknown',
    local_context_window_small: 'contextWarnWindowSmall',
    max_total_tokens_clamped: 'contextWarnBudgetClamped',
    max_completion_tokens_clamped: 'contextWarnCompletionClamped',
    configured_budget_exceeds_context_window: 'contextWarnBudgetExceedsWindow',
    ollama_v1_ignores_num_ctx: 'contextWarnOllamaV1',
    ollama_runtime_context_unknown: 'contextWarnOllamaRuntime',
    llamacpp_parallel_slots: 'contextWarnLlamaCppSlots'
};
const BACKEND_NAMES = { ollama: 'Ollama', llamacpp: 'llama.cpp', lmstudio: 'LM Studio', omlx: 'oMLX', vllm: 'vLLM' };

function profileLabel(t, value) {
    return t('settingsProbe.profiles.' + (value || 'default'), null, value || 'Use defaults');
}

function numberValue(raw) {
    const value = Number(raw);
    return Number.isSafeInteger(value) && value >= 0 ? value : 0;
}

function normalizeAuditProvider(raw) {
    const value = (raw || '').trim();
    const lower = value.toLowerCase();
    if (!lower) return '';
    if (lower === 'openai' || lower === 'openai_compatible') return 'openai_compatible';
    if (lower === 'claude' || lower === 'anthropic') return 'claude';
    return value;
}

function channelValues(channel) {
    let provider = channel.provider || 'openai_compatible';
    if (provider === 'openai') provider = 'openai_compatible';
    if (provider === 'anthropic') provider = 'claude';
    return {
        name: channel.name || '',
        provider,
        base_url: channel.base_url || '',
        api_key: channel.api_key || '',
        model: channel.model || '',
        image_input: channel.image_input || '',
        context_profile: channel.context_profile || '',
        context_window: channel.context_window > 0 ? String(channel.context_window) : '',
        max_total_tokens: channel.max_total_tokens || 0,
        max_completion_tokens: channel.max_completion_tokens || 0,
        headers: channel.headers || undefined
    };
}

function summarizeTest(t, payload) {
    return [
        { label: t('settingsProbe.result', null, "Test result"), value: <Tag color="green">{t('settingsBasic.testSuccess', null, "Connection successful")}</Tag> },
        { label: t('settingsBasic.model', null, "Model"), value: payload.model || '—' },
        {
            label: t('settingsProbe.latency', null, "Response latency"),
            value: payload.latency_ms != null
                ? t('settingsProbe.milliseconds', { value: payload.latency_ms }, "{{value}} ms")
                : '—'
        }
    ];
}

function summarizeContext(t, payload, fallbackWindow, fallbackSource, isContextOnly = false) {
    const source = payload.context_source;
    const sourceKey = source?.replace(/^omlx_models_(?=max_model_len|context_length|max_context_length|context_window)/, 'openai_models_');
    const backend = payload.context_backend;
    const fallbackLabel = fallbackSource === 'configured'
        ? t('settingsProbe.windowConfigured', null, "Manual")
        : t('settingsProbe.windowDefault', null, "Default");
    const summaryHead = isContextOnly
        ? [
            {
                label: t('settingsProbe.result', null, "Test result"),
                value: payload.context_window
                    ? <Tag color="green">{t('settingsProbe.contextDetected', null, "Window detected")}</Tag>
                    : <Tag color="amber">{t('settingsProbe.contextUndetected', null, "Window not detected")}</Tag>
            },
            { label: t('settingsBasic.model', null, "Model"), value: payload.model || '—' }
        ]
        : summarizeTest(t, payload);
    return [
        ...summaryHead,
        { label: t('settingsProbe.window', null, "Context window"), value: payload.context_window || fallbackWindow || '—' },
        {
            label: t('settingsProbe.backend', null, "Model API type"),
            value: backend === 'openai_compatible'
                ? t('settingsProbe.compatible', null, "OpenAI-compatible API")
                : BACKEND_NAMES[backend] || backend || '—'
        },
        {
            label: t('settingsProbe.source', null, "Context window source"),
            value: fallbackWindow ? fallbackLabel : (source ? t('settingsProbe.sources.' + sourceKey, null, source) : '—')
        },
        { label: t('settingsProbe.profile', null, "Context profile"), value: profileLabel(t, payload.context_profile) },
        { label: t('settingsProbe.effectiveBudget', null, "Effective context token budget"), value: payload.effective_max_total_tokens ?? '—' }
    ];
}

function ProbeOutput({ state, defaultWindow, defaultWindowSource, model, onModelChange, disabled }) {
    const t = useT();
    const pickerLabelId = useId();
    const { key, payload, error } = state;
    if (error) return <ErrorBanner error={error} />;
    if (!payload) return null;

    if (key === 'list') {
        if (!payload.success) {
            return (
                <Banner
                    type={payload.supported === false ? 'info' : 'danger'}
                    bordered
                    closeIcon={null}
                    description={payload.error || t('settingsBasic.modelsListFailed', null, "Failed to fetch model list")}
                />
            );
        }
        const models = Array.isArray(payload.models) ? payload.models : [];
        const selectLabel = t('settingsBasic.modelsListSelectPlaceholder', null, "Select a model");
        return (
            <div className="settings-probe-result">
                <Space wrap spacing={8}>
                    <Text>{t('settingsBasic.modelsListSuccess', { count: payload.count ?? models.length }, "Retrieved {{count}} models")}</Text>
                    <span id={pickerLabelId} hidden>{selectLabel}</span>
                    {models.length > 0 && (
                        <Select
                            filter
                            aria-labelledby={pickerLabelId}
                            placeholder={selectLabel}
                            value={models.includes(model) ? model : undefined}
                            optionList={models.map(id => ({ value: id, label: id }))}
                            onChange={onModelChange}
                            disabled={disabled}
                            className="settings-model-picker"
                        />
                    )}
                </Space>
            </div>
        );
    }

    if (key === 'audit') {
        return (
            <div className="settings-probe-result">
                {payload.success ? (
                    <KeyValueList columns={3} items={summarizeTest(t, payload)} />
                ) : (
                    <Banner type="danger" bordered closeIcon={null} description={payload.error || t('settingsBasic.testFailed', null, "Connection failed")} />
                )}
            </div>
        );
    }

    if (!payload.success) {
        return <Banner type="danger" bordered closeIcon={null} description={payload.error || t('settingsBasic.testFailed', null, "Connection failed")} />;
    }
    const isContextOnly = key === 'context';
    const fallbackWindow = !isContextOnly && !payload.context_window && !payload.context_runtime_unknown ? defaultWindow : 0;
    const warnings = (Array.isArray(payload.context_warnings) ? payload.context_warnings : [])
        .filter(code => isContextOnly || !fallbackWindow || code !== 'context_window_unknown');
    return (
        <div className="settings-probe-result">
            <KeyValueList columns={3} items={summarizeContext(t, payload, fallbackWindow, defaultWindowSource, isContextOnly)} />
            {warnings.length > 0 && (
                <Banner
                    type="warning"
                    bordered
                    closeIcon={null}
                    description={(
                        <div>
                            <Text strong>{t('settingsProbe.warnings', null, "Context notices")}</Text>
                            <ul>
                                {[...new Set(warnings)].map(code => (
                                    <li key={code}>
                                        {Object.hasOwn(CONTEXT_WARNING_KEYS, code)
                                            ? t('settingsBasic.' + CONTEXT_WARNING_KEYS[code], null, code)
                                            : t('settingsProbe.unknownWarning', { code }, "Unrecognized context notice ({{code}})")}
                                    </li>
                                ))}
                            </ul>
                        </div>
                    )}
                />
            )}
        </div>
    );
}

export default function ProbePanel({ config, canWrite, reloadConfig }) {
    const t = useT();
    const channelLabelId = useId();
    const imageModeLabelId = useId();
    const channels = config.ai?.channels || NO_CHANNELS;
    const channelIds = Object.keys(channels);
    const defaultId = config.ai?.default_channel;
    const [selectedId, setSelectedId] = useState('');
    const [newChannelId, setNewChannelId] = useState(null);
    const creating = newChannelId !== null;
    const channelId = [selectedId, defaultId].find(id => Object.hasOwn(channels, id)) || channelIds[0] || MAIN_CHANNEL;
    const legacy = channelId === MAIN_CHANNEL;
    const savedChannel = legacy ? config.openai : channels[channelId];
    const baseline = channelValues(creating ? {} : (savedChannel || {}));
    const draftKey = creating ? NEW_CHANNEL : legacy ? (defaultId || 'default') : channelId;
    const [drafts, setDrafts] = useState({});
    const draft = drafts[draftKey] || {};
    const form = { ...baseline, ...draft };
    const [listedDefaults, setListedDefaults] = useState(null);
    const listedModel = listedDefaults && Object.hasOwn(listedDefaults, form.model) ? listedDefaults[form.model] : undefined;
    const sameModelEndpoint = !creating && ['model', 'base_url', 'provider'].every(field => form[field] === baseline[field]);
    const imageMode = draft.image_input ?? (sameModelEndpoint ? baseline.image_input : '');
    const imageDefault = sameModelEndpoint ? config.image_input_defaults?.[legacy ? '' : channelId] : listedModel?.image_input;
    const imageEnabled = imageMode === 'enabled' || (imageMode !== 'disabled' && imageDefault === true);
    const defaultWindow = sameModelEndpoint && form.context_profile === baseline.context_profile
        ? config.context_window_defaults?.[legacy ? '' : channelId]
        : listedModel?.context_window;
    const isLocalProfile = ['local', 'local_auto'].includes(String(form.context_profile || '').trim().toLowerCase());
    const needsDefaultWindow = Boolean(form.model.trim()) && !form.context_window;
    const useDefaultWindow = needsDefaultWindow && !Object.hasOwn(draft, 'context_window');
    const explicitWindow = numberValue(form.context_window);
    const probeFallbackWindow = explicitWindow > 0
        ? explicitWindow
        : (useDefaultWindow ? (isLocalProfile ? (defaultWindow || 0) : (defaultWindow || DEFAULT_FORM_CONTEXT_WINDOW)) : 0);
    const probeFallbackSource = explicitWindow > 0 ? 'configured' : (probeFallbackWindow > 0 ? 'default' : '');
    const matchesServerDefault = defaultWindow === DEFAULT_FORM_CONTEXT_WINDOW;
    const dirty = Object.keys(draft).length > 0;
    const [busy, setBusy] = useState('');
    const [state, setState] = useState(EMPTY_PROBE);
    const [saving, setSaving] = useState(false);
    const [saveError, setSaveError] = useState(null);
    const [applyPending, setApplyPending] = useState(false);
    const locked = !canWrite || saving || busy === 'list' || busy === 'delete';
    const visionChannelId = normalizeModelChannelId(config.vision?.channel_id);
    const knowledgeEmbeddingChannelId = normalizeModelChannelId(config.knowledge?.embedding?.channel_id);
    const savedFailoverList = Array.isArray(config.multi_agent?.model_failover_channels)
        ? config.multi_agent.model_failover_channels.map(item => String(item || '').trim()).filter(Boolean)
        : [];
    const channelInFailover = !legacy && savedFailoverList.some(item => {
        const lower = item.toLowerCase();
        if (lower === channelId.toLowerCase() || normalizeModelChannelId(item) === normalizeModelChannelId(channelId)) return true;
        const chName = String(channels[channelId]?.name || '').trim().toLowerCase();
        return Boolean(chName && chName === lower);
    });
    const deleteHint = channelIds.length <= 1 || legacy ? t('settingsProbe.keepOneChannel')
        : channelId === defaultId ? t('settingsProbe.changeDefaultFirst')
            : channelInFailover
                ? t('settingsProbe.failoverChannelInUse', null, "This channel is used in the model failover chain. Remove it from the failover chain below before deleting it.")
                : (visionChannelId && visionChannelId === normalizeModelChannelId(channelId))
                    ? t('settingsProbe.visionChannelInUse', null, "This channel is currently used by Vision analysis. Switch Vision analysis to another channel before deleting it.")
                    : (knowledgeEmbeddingChannelId && knowledgeEmbeddingChannelId === normalizeModelChannelId(channelId))
                        ? t('settingsProbe.knowledgeEmbeddingChannelInUse', null, "This channel is currently used for knowledge embeddings. Switch the knowledge embedding channel before deleting it.")
                        : '';
    const channelOptions = legacy
        ? [{ value: MAIN_CHANNEL, label: t('settingsProbe.mainChannel', null, "Primary model channel") }]
        : modelChannelOptions(Object.entries(channels));
    const providerOptions = PROVIDERS.map(({ value, key, fallback }) => ({ value, label: t(key, null, fallback) }));
    if (!providerOptions.some(option => option.value === form.provider)) {
        providerOptions.push({ value: form.provider, label: form.provider });
    }

    const clearDraft = () => {
        setDrafts(current => {
            const next = { ...current };
            delete next[draftKey];
            return next;
        });
    };
    const update = (key, value) => {
        const listChanged = ['provider', 'base_url', 'api_key', 'context_profile'].includes(key);
        if (listChanged) setListedDefaults(null);
        if (state.key !== 'list' || !state.payload?.success || listChanged) {
            setState(EMPTY_PROBE);
        }
        setDrafts(current => {
            const next = { ...current[draftKey] };
            const modelFields = ['model', 'base_url', 'provider'];
            if (modelFields.includes(key) && value !== form[key]) delete next.image_input;
            const baselineValue = key === 'image_input' && !sameModelEndpoint ? '' : baseline[key];
            if (value === String(baselineValue)) delete next[key];
            else next[key] = value;
            return { ...current, [draftKey]: next };
        });
    };
    const selectChannel = id => {
        setListedDefaults(null);
        setSelectedId(id);
        setState(EMPTY_PROBE);
        if (!applyPending) setSaveError(null);
    };

    const startCreating = () => {
        let n = 1;
        while (Object.hasOwn(channels, 'channel-' + n)) n++;
        setNewChannelId('channel-' + n);
        setListedDefaults(null);
        setState(EMPTY_PROBE);
        if (!applyPending) setSaveError(null);
    };

    const discardDraft = () => {
        setListedDefaults(null);
        clearDraft();
        setState(EMPTY_PROBE);
        if (!applyPending) setSaveError(null);
    };

    const apply = async message => {
        try {
            await api.post('/config/apply');
            setApplyPending(false);
            toastSuccess(message);
        } catch (error) {
            setApplyPending(true);
            setSaveError(error);
        }
    };

    const save = async (makeDefault = false) => {
        if (locked || busy || (!dirty && !makeDefault)) return;
        setSaveError(null);
        const targetId = creating ? newChannelId.trim() : legacy ? '' : channelId;
        if (creating) {
            if (!/^[a-z0-9]+(-[a-z0-9]+)*$/.test(targetId)) {
                setSaveError(new Error(t('settingsProbe.invalidChannelId')));
                return;
            }
            if (Object.hasOwn(channels, targetId)) {
                setSaveError(new Error(t('settingsProbe.duplicateChannelId')));
                return;
            }
            if (!form.model.trim()) {
                setSaveError(new Error(t('settingsProbe.modelRequired')));
                return;
            }
        }
        const invalidLimit = TOKEN_LIMITS.find(([key]) => !/^\d*$/.test(String(form[key]).trim())
            || !Number.isSafeInteger(Number(form[key])));
        if (invalidLimit) {
            const [, key, fallback] = invalidLimit;
            setSaveError(new Error(t('settingsProbe.invalidLimit', { field: t(key, null, fallback) }, "Enter a non-negative integer for {{field}}.")));
            return;
        }
        const changes = { ...draft };
        for (const [key] of TOKEN_LIMITS) {
            if (Object.hasOwn(changes, key)) changes[key] = numberValue(form[key]);
        }

        if (dirty && needsDefaultWindow && !matchesServerDefault) {
            changes.context_window = DEFAULT_FORM_CONTEXT_WINDOW;
        }

        setSaving(true);
        try {
            await api.put('/config', { ai_channel: {
                channel_id: targetId, make_default: makeDefault,
                ...(creating ? { create: true, provider: form.provider } : {}), ...changes
            } });
            await apply(makeDefault
                ? t('settingsBasic.aiChannelDefaultSaved', null, "Default channel saved")
                : t('settingsBasic.aiChannelSaved', null, "Channel saved"));
            await reloadConfig({ silent: true });
            clearDraft();
            if (creating) {
                setSelectedId(targetId);
                setNewChannelId(null);
            }
        } catch (error) {
            setSaveError(error);
        } finally {
            setSaving(false);
        }
    };

    const retryApply = async () => {
        if (locked || !applyPending) return;
        setSaving(true);
        setSaveError(null);
        try {
            await apply(t('settings.apply.applySuccess', null, "Configuration applied successfully!"));
        } finally {
            setSaving(false);
        }
    };

    const requestDelete = () => {
        if (creating || locked || busy || deleteHint) return;
        const name = savedChannel.name?.trim();
        const label = name && name !== channelId ? `${name} · ID ${channelId}` : channelId;
        confirmAction({
            title: t('settingsProbe.deleteChannel'),
            content: t('settingsBasic.aiChannelDeleteConfirm', { name: label }),
            okText: t('common.delete'),
            cancelText: t('common.cancel'),
            onOk: async () => {
                setBusy('delete');
                setSaveError(null);
                try {
                    await api.put('/config', { ai_channel: { channel_id: channelId, delete: true } });
                    clearDraft();
                    selectChannel('');
                    await apply(t('settingsBasic.aiChannelDeleted'));
                    await reloadConfig({ silent: true, force: true });
                } catch (error) {
                    setSaveError(error);
                } finally {
                    setBusy('');
                }
            }
        });
    };

    const run = async (key, path, body) => {
        if (locked || busy) return;
        setBusy(key);
        if (key === 'list') setListedDefaults(null);
        setState(EMPTY_PROBE);
        try {
            const payload = await api.post(path, body);
            if (key === 'list' && payload.success) setListedDefaults(payload.model_defaults || null);
            const detectedWindow = payload.context_window;
            const fillWindow = key === 'context' || (key === 'test' && ['', '0'].includes(form.context_window.trim()));
            if (fillWindow && payload.success && Number.isSafeInteger(detectedWindow) && detectedWindow > 0
                && !payload.context_runtime_unknown && !(useDefaultWindow && matchesServerDefault && detectedWindow === defaultWindow)) {
                const value = String(detectedWindow);
                setDrafts(current => {
                    const next = { ...current[draftKey] };
                    // The response may arrive after the user has changed the model or window.
                    if (['provider', 'base_url', 'api_key', 'model', 'context_window'].some(field => next[field] !== draft[field])) {
                        return current;
                    }
                    if (value === baseline.context_window) delete next.context_window;
                    else next.context_window = value;
                    return { ...current, [draftKey]: next };
                });
            }
            setState({ key, payload, error: null });
        } catch (error) {
            setState({ key, payload: null, error });
        } finally {
            setBusy('');
        }
    };

    const probeChannel = {
        channel_id: creating || legacy ? undefined : channelId,
        credential_scope: creating ? 'new_channel' : legacy ? 'openai' : undefined
    };
    const probeBody = () => ({
        provider: form.provider,
        ...probeChannel,
        base_url: form.base_url,
        api_key: form.api_key,
        model: form.model,
        headers: form.headers,
        context_window: probeFallbackWindow || undefined,
        max_total_tokens: numberValue(form.max_total_tokens),
        max_completion_tokens: numberValue(form.max_completion_tokens),
        context_profile: form.context_profile
    });

    // Global Pi model failover chain (multi_agent.runtime.model_failover_channels & model_failover_max_retries).
    const failoverChannelsLabelId = useId();
    const failoverMaxRetriesLabelId = useId();
    const failoverBaselineMaxRetries = String(Math.max(0, Number(config.multi_agent?.model_failover_max_retries) || 0));
    const [failoverDraftChannels, setFailoverDraftChannels] = useState(null);
    const [failoverDraftMaxRetries, setFailoverDraftMaxRetries] = useState(null);
    const [failoverSaving, setFailoverSaving] = useState(false);
    const [failoverSaveError, setFailoverSaveError] = useState(null);
    const [failoverApplyPending, setFailoverApplyPending] = useState(false);
    const savedFailoverSignature = savedFailoverList.join('\n');
    useEffect(() => {
        setFailoverDraftChannels(null);
        setFailoverDraftMaxRetries(null);
    }, [savedFailoverSignature, failoverBaselineMaxRetries]);
    const failoverChannelsValue = failoverDraftChannels ?? savedFailoverList;
    const failoverMaxRetriesValue = failoverDraftMaxRetries ?? failoverBaselineMaxRetries;
    const failoverDirty = (failoverDraftChannels !== null && failoverDraftChannels.join('\n') !== savedFailoverSignature)
        || (failoverDraftMaxRetries !== null && failoverDraftMaxRetries !== failoverBaselineMaxRetries);
    const failoverLocked = !canWrite || failoverSaving;
    const failoverOptionMap = new Map((legacy ? [] : channelOptions).map(opt => [opt.value, opt]));
    for (const rawId of failoverChannelsValue) {
        if (!failoverOptionMap.has(rawId)) {
            const matched = Object.entries(channels).find(([id, ch]) => (
                id.toLowerCase() === rawId.toLowerCase()
                || String(ch?.name || '').trim().toLowerCase() === rawId.toLowerCase()
            ));
            failoverOptionMap.set(rawId, {
                value: rawId,
                label: matched ? `${modelChannelName(matched[0], matched[1])} (${rawId})` : rawId
            });
        }
    }
    const failoverSelectOptions = [...failoverOptionMap.values()];
    const failoverSummary = savedFailoverList.length > 0
        ? savedFailoverList.map(id => {
            if (Object.hasOwn(channels, id)) return modelChannelName(id, channels[id]);
            const byName = Object.entries(channels).find(([k, ch]) => (
                k.toLowerCase() === id.toLowerCase() || String(ch?.name || '').trim().toLowerCase() === id.toLowerCase()
            ));
            return byName ? modelChannelName(byName[0], byName[1]) : id;
        }).join(' → ')
        : t('common.disabled', null, "Disabled");

    const discardFailoverDraft = () => {
        setFailoverDraftChannels(null);
        setFailoverDraftMaxRetries(null);
        if (!failoverApplyPending) setFailoverSaveError(null);
    };

    const applyFailover = async message => {
        try {
            await api.post('/config/apply');
            setFailoverApplyPending(false);
            toastSuccess(message);
        } catch (error) {
            setFailoverApplyPending(true);
            setFailoverSaveError(error);
        }
    };

    const saveFailover = async () => {
        if (failoverLocked || saving || !!busy || !failoverDirty) return;
        const trimmedMax = String(failoverMaxRetriesValue).trim();
        if (!/^\d*$/.test(trimmedMax) || !Number.isSafeInteger(Number(trimmedMax || '0'))) {
            setFailoverSaveError(new Error(t('settingsProbe.invalidLimit', {
                field: t('settingsBasic.piModelFailoverMaxRetries', null, "Pi model failover switch limit")
            }, "Enter a non-negative integer for {{field}}.")));
            return;
        }
        setFailoverSaveError(null);
        setFailoverSaving(true);
        try {
            await api.put('/config', {
                multi_agent: {
                    model_failover_channels: failoverChannelsValue,
                    model_failover_max_retries: Number(trimmedMax || '0')
                }
            });
            setFailoverDraftChannels(null);
            setFailoverDraftMaxRetries(null);
            await applyFailover(t('settingsProbe.failoverSaved', null, "Model failover chain saved"));
            await reloadConfig({ silent: true });
        } catch (error) {
            setFailoverSaveError(error);
        } finally {
            setFailoverSaving(false);
        }
    };

    const retryFailoverApply = async () => {
        if (failoverLocked || saving || !!busy || !failoverApplyPending) return;
        setFailoverSaving(true);
        setFailoverSaveError(null);
        try {
            await applyFailover(t('settings.apply.applySuccess', null, "Configuration applied successfully!"));
        } finally {
            setFailoverSaving(false);
        }
    };

    // Audit model configuration and connection probe (hitl.audit_backend + hitl.audit_model).
    const auditBackendLabelId = useId();
    const auditProviderLabelId = useId();
    const auditModel = config.hitl?.audit_model || {};
    const rawAuditBackend = (config.hitl?.audit_backend || '').trim().toLowerCase();
    const savedAuditTypeSafe = ['typesafe', 'jev', 'type-safe', 'typesafe-ai'].includes(rawAuditBackend);
    const auditBaseline = {
        audit_backend: savedAuditTypeSafe ? 'typesafe' : 'openai',
        provider: normalizeAuditProvider(auditModel.provider),
        base_url: auditModel.base_url || '',
        api_key: auditModel.api_key || '',
        model: auditModel.model || ''
    };
    const [auditDraft, setAuditDraft] = useState({});
    const auditForm = { ...auditBaseline, ...auditDraft };
    const auditDirty = Object.keys(auditDraft).length > 0;
    const auditTypeSafe = auditForm.audit_backend === 'typesafe';
    const auditProvider = auditForm.provider || config.openai?.provider || 'openai';
    const auditClaude = ['claude', 'anthropic'].includes(auditProvider.toLowerCase());
    const auditProtocol = auditTypeSafe ? 'TypeSafe / Jev'
        : auditClaude ? 'Claude (Anthropic Messages)'
            : t('settingsProbe.compatible', null, "OpenAI-compatible API");
    const savedAuditProvider = auditModel.provider?.trim() || config.openai?.provider || 'openai';
    const savedAuditProtocol = savedAuditTypeSafe ? 'TypeSafe / Jev'
        : ['claude', 'anthropic'].includes(savedAuditProvider.toLowerCase()) ? 'Claude (Anthropic Messages)'
            : t('settingsProbe.compatible', null, "OpenAI-compatible API");
    const auditSource = savedAuditTypeSafe || ['provider', 'base_url', 'api_key', 'model'].some(key => auditModel[key])
        ? auditModel.model || savedAuditProtocol
        : t('settingsProbe.auditInherit', null, "Inherits primary model");
    const auditURLPlaceholder = auditTypeSafe ? 'https://api.typesafe.ai'
        : config.openai?.base_url || (auditClaude ? 'https://api.anthropic.com' : 'https://api.openai.com/v1');
    const auditBackendOptions = AUDIT_BACKENDS.map(({ value, key, fallback }) => ({ value, label: t(key, null, fallback) }));
    const auditProviderOptions = [
        { value: '', label: t('settingsProbe.auditInherit', null, "Inherits primary model") },
        ...PROVIDERS.map(({ value, key, fallback }) => ({ value, label: t(key, null, fallback) }))
    ];
    if (auditForm.provider && !auditProviderOptions.some(option => option.value === auditForm.provider)) {
        auditProviderOptions.push({ value: auditForm.provider, label: auditForm.provider });
    }
    const [auditState, setAuditState] = useState(EMPTY_PROBE);
    const [auditBusy, setAuditBusy] = useState(false);
    const [auditSaving, setAuditSaving] = useState(false);
    const [auditSaveError, setAuditSaveError] = useState(null);
    const [auditApplyPending, setAuditApplyPending] = useState(false);
    const auditLocked = !canWrite || auditSaving || auditBusy;
    useEffect(() => {
        setAuditDraft({});
        setAuditState(EMPTY_PROBE);
    }, [auditBaseline.audit_backend, auditBaseline.provider, auditBaseline.base_url, auditBaseline.api_key, auditBaseline.model]);

    const updateAudit = (field, value) => {
        setAuditState(EMPTY_PROBE);
        if (!auditApplyPending) setAuditSaveError(null);
        setAuditDraft(current => {
            const next = { ...current };
            if (value === auditBaseline[field]) delete next[field];
            else next[field] = value;
            return next;
        });
    };

    const discardAuditDraft = () => {
        setAuditDraft({});
        setAuditState(EMPTY_PROBE);
        if (!auditApplyPending) setAuditSaveError(null);
    };

    const applyAudit = async message => {
        try {
            await api.post('/config/apply');
            setAuditApplyPending(false);
            toastSuccess(message);
        } catch (error) {
            setAuditApplyPending(true);
            setAuditSaveError(error);
        }
    };

    const saveAuditModel = async () => {
        if (auditLocked || saving || !!busy || !auditDirty) return;
        setAuditSaveError(null);
        setAuditSaving(true);
        try {
            await api.put('/config', { hitl_audit_model: auditDraft });
            setAuditDraft({});
            await applyAudit(t('settingsProbe.auditModelSaved', null, "Audit model saved"));
            await reloadConfig({ silent: true });
        } catch (error) {
            setAuditSaveError(error);
        } finally {
            setAuditSaving(false);
        }
    };

    const retryAuditApply = async () => {
        if (auditLocked || saving || !!busy || !auditApplyPending) return;
        setAuditSaving(true);
        setAuditSaveError(null);
        try {
            await applyAudit(t('settings.apply.applySuccess', null, "Configuration applied successfully!"));
        } finally {
            setAuditSaving(false);
        }
    };

    const testAuditModel = async () => {
        if (auditLocked) return;
        setAuditBusy(true);
        setAuditState({ key: 'audit', payload: null, error: null });
        const body = {
            base_url: auditForm.base_url,
            api_key: auditForm.api_key,
            model: auditForm.model,
            ...(Object.hasOwn(auditDraft, 'audit_backend') ? { audit_backend: auditForm.audit_backend } : {}),
            ...(Object.hasOwn(auditDraft, 'provider') ? { provider: auditForm.provider } : {}),
            ...(auditBaseline.api_key !== '' && auditForm.api_key === '' ? { clear_api_key: true } : {})
        };
        try {
            const payload = await api.post('/config/test-audit-model', body);
            setAuditState({ key: 'audit', payload, error: null });
        } catch (error) {
            setAuditState({ key: 'audit', payload: null, error });
        } finally {
            setAuditBusy(false);
        }
    };

    return (
        <SectionCard
            title={t('settingsProbe.channelTitle', null, "Model Channels and Connection Tests")}
            description={t('settingsProbe.channelHelp', null, "Connection tests use the values in the form. Save Channel applies your changes. A key shown as ******** uses the saved credential.")}
            className="settings-channel-panel"
            extra={canWrite ? (
                <Space wrap>
                    {creating ? (
                        <Button disabled={saving || !!busy} onClick={() => { discardDraft(); setNewChannelId(null); }}>
                            {t('common.cancel', null, "Cancel")}
                        </Button>
                    ) : (
                        <Button disabled={saving || !!busy} onClick={startCreating}>
                            {t('settingsProbe.newChannel')}
                        </Button>
                    )}
                    {dirty && !creating && (
                        <Button disabled={saving || !!busy} onClick={discardDraft}>
                            {t('toolGuard.reset', null, "Discard changes")}
                        </Button>
                    )}
                    {!creating && !legacy && channelId !== defaultId && (
                        <Button disabled={saving || !!busy} onClick={() => save(true)}>
                            {t('settingsBasic.aiChannelSetDefault', null, "Set default")}
                        </Button>
                    )}
                    {!creating && (
                        <span title={deleteHint || undefined}>
                            <Button type="danger" disabled={Boolean(deleteHint) || saving || !!busy} onClick={requestDelete}>
                                {t('settingsProbe.deleteChannel')}
                            </Button>
                        </span>
                    )}
                    <Button theme="solid" type="primary" loading={saving} disabled={!dirty || !!busy} onClick={() => save()}>
                        {t('settingsProbe.saveChannel', null, "Save Channel")}
                    </Button>
                </Space>
            ) : (
                <Tag color="grey" size="small">{t('settingsProbe.channelReadOnly', null, "Read-only")}</Tag>
            )}
        >
            <div className="settings-probe-form">
                {creating ? (
                    <label className="settings-field">
                        <Text type="tertiary" size="small">{t('settingsProbe.channelId')}</Text>
                        <Input autoFocus value={newChannelId} onChange={setNewChannelId} readOnly={locked} />
                    </label>
                ) : (
                    <div className="settings-field">
                        <Text id={channelLabelId} type="tertiary" size="small">{t('settings.checkChannel', null, "Channel")}</Text>
                        <Select
                            value={channelId}
                            onChange={selectChannel}
                            optionList={channelOptions}
                            renderSelectedItem={selectedModelChannelName}
                            aria-labelledby={channelLabelId}
                            disabled={saving || !!busy}
                            style={{ width: '100%' }}
                        />
                    </div>
                )}
                <label className="settings-field">
                    <Text type="tertiary" size="small">{t('settingsBasic.apiProvider', null, "API Provider")}</Text>
                    <Select
                        value={form.provider}
                        onChange={value => update('provider', value)}
                        optionList={providerOptions}
                        disabled={locked}
                        style={{ width: '100%' }}
                    />
                </label>
                <label className="settings-field settings-field-wide">
                    <Text type="tertiary" size="small">{t('settingsBasic.baseUrl', null, "Base URL")}</Text>
                    <Input value={form.base_url} onChange={value => update('base_url', value)} readOnly={locked} placeholder="https://api.openai.com/v1" />
                </label>
                <label className="settings-field">
                    <Space spacing={6}>
                        <Text type="tertiary" size="small">{t('settingsBasic.model', null, "Model")}</Text>
                        {imageEnabled && (
                            <Tag size="small" color="green">{t('settingsProbe.imageInputSupported', null, "Image input")}</Tag>
                        )}
                    </Space>
                    <Input value={form.model} onChange={value => update('model', value)} readOnly={locked} placeholder="gpt-4o-mini" />
                </label>
                <label className="settings-field">
                    <Text type="tertiary" size="small">{t('settingsBasic.aiChannelName', null, "Channel name")}</Text>
                    <Input value={form.name} onChange={value => update('name', value)} readOnly={locked} placeholder={creating ? newChannelId : legacy ? '' : channelId} />
                </label>
                <label className="settings-field">
                    <Text type="tertiary" size="small">{t('settingsBasic.apiKey', null, "API Key")}</Text>
                    <Input mode="password" autoComplete="new-password" value={form.api_key} onChange={value => update('api_key', value)} readOnly={locked} />
                </label>
                <label className="settings-field">
                    <Text type="tertiary" size="small">{t('settingsProbe.profile', null, "Context profile")}</Text>
                    <Select
                        value={form.context_profile || ''}
                        onChange={value => update('context_profile', value)}
                        disabled={locked}
                        optionList={[...new Set([...CONTEXT_PROFILES, form.context_profile || ''])].map(value => ({
                            value, label: profileLabel(t, value)
                        }))}
                        style={{ width: '100%' }}
                    />
                </label>
                <div className="settings-field">
                    <Text id={imageModeLabelId} type="tertiary" size="small">{t('settingsProbe.imageInput')}</Text>
                    <Select
                        value={imageMode || ''}
                        onChange={value => update('image_input', value)}
                        disabled={locked}
                        aria-labelledby={imageModeLabelId}
                        optionList={[
                            {
                                value: '',
                                label: imageDefault === true
                                    ? t('settingsProbe.imageAutoYes')
                                    : imageDefault === false
                                        ? t('settingsProbe.imageAutoNo')
                                        : t('settingsProbe.imageAuto')
                            },
                            { value: 'enabled', label: t('settingsProbe.imageNative') },
                            { value: 'disabled', label: t('settingsProbe.imageOff') }
                        ]}
                        style={{ width: '100%' }}
                    />
                </div>
                {TOKEN_LIMITS.map(([field, key, fallback]) => {
                    const isWindow = field === 'context_window';
                    const showDefault = isWindow && useDefaultWindow;
                    const labelId = `${channelLabelId}-${field}`;
                    return (
                        <label className="settings-field" key={field}>
                            <Text id={labelId} type="tertiary" size="small">{t(key, null, fallback)}</Text>
                            <Input
                                aria-labelledby={labelId}
                                value={String(showDefault ? DEFAULT_FORM_CONTEXT_WINDOW : form[field])}
                                onChange={value => update(field, value)}
                                inputMode="numeric"
                                readOnly={locked}
                                placeholder={isWindow
                                    ? t('settingsProbe.windowExample', { value: t('settingsBasic.contextWindowPlaceholder', null, '131072') }, "e.g. {{value}}")
                                    : '0'}
                            />
                        </label>
                    );
                })}
            </div>

            {(applyPending || saveError) && (
                <div className="settings-channel-notices">
                    {applyPending && (
                        <Banner type="warning" bordered closeIcon={null} description={(
                            <Space wrap>
                                {t('settingsProbe.savedApplyFailed', null, "Channel configuration changes were saved. Applying them failed.")}
                                <Button size="small" disabled={locked || !!busy} onClick={retryApply}>
                                    {t('settingsProbe.retryApply', null, "Retry Apply")}
                                </Button>
                            </Space>
                        )} />
                    )}
                    <ErrorBanner error={saveError} />
                </div>
            )}

            <Space wrap className="settings-probe-actions">
                <Button
                    loading={busy === 'test'}
                    disabled={locked || !!busy}
                    onClick={() => run('test', '/config/test-openai', probeBody())}
                >
                    {t('settingsBasic.test', null, "Test connection")}
                </Button>
                <Button
                    loading={busy === 'context'}
                    disabled={locked || !!busy}
                    onClick={() => run('context', '/config/detect-context', probeBody())}
                >
                    {t('settingsBasic.detectContext', null, "Auto-detect")}
                </Button>
                <Button
                    loading={busy === 'list'}
                    disabled={locked || !!busy}
                    onClick={() => run('list', '/config/list-models', {
                        context_profile: form.context_profile,
                        provider: form.provider,
                        ...probeChannel,
                        base_url: form.base_url,
                        api_key: form.api_key
                    })}
                >
                    {t('settingsBasic.modelsList', null, "Get model list")}
                </Button>
            </Space>
            <ProbeOutput
                state={state}
                defaultWindow={probeFallbackWindow}
                defaultWindowSource={probeFallbackSource}
                model={form.model}
                onModelChange={value => update('model', value)}
                disabled={locked}
            />
            {!imageEnabled && (
                <div className="settings-image-fallback-tip">
                    <Hint>
                        {t('settingsProbe.imageHint')}
                    </Hint>
                </div>
            )}

            <Collapse className="settings-audit-model">
                <Collapse.Panel itemKey="failover-models" header={(
                    <Space wrap spacing={8}>
                        <Text strong>{t('settingsBasic.piModelFailoverChannels', null, "Pi model failover channels")}</Text>
                        <Text type="tertiary" size="small">{failoverSummary}</Text>
                        {failoverDirty && (
                            <Tag size="small" color="amber">{t('settings.unsaved', null, "Unsaved changes")}</Tag>
                        )}
                    </Space>
                )}>
                    <div className="settings-probe-card">
                        <Hint>
                            {t(
                                'settingsBasic.piModelFailoverChannelsHint',
                                null,
                                "After the primary channel exhausts native retries, switch through these ai.channels IDs in order. One per line; commas are also accepted."
                            )}
                        </Hint>
                        <div className="settings-probe-inline">
                            <div className="settings-field settings-field-wide">
                                <Text id={failoverChannelsLabelId} type="tertiary" size="small">
                                    {t('settingsBasic.piModelFailoverChannels', null, "Pi model failover channels")}
                                </Text>
                                <Select
                                    multiple
                                    filter
                                    value={failoverChannelsValue}
                                    onChange={values => {
                                        if (!failoverApplyPending) setFailoverSaveError(null);
                                        setFailoverDraftChannels(Array.isArray(values) ? values : []);
                                    }}
                                    optionList={failoverSelectOptions}
                                    aria-labelledby={failoverChannelsLabelId}
                                    placeholder={t('settingsProbe.failoverSelectPlaceholder', null, "Select saved fallback AI channels in switch priority order")}
                                    disabled={failoverLocked || legacy}
                                    style={{ width: '100%' }}
                                />
                            </div>
                            <label className="settings-field">
                                <Text id={failoverMaxRetriesLabelId} type="tertiary" size="small">
                                    {t('settingsBasic.piModelFailoverMaxRetries', null, "Pi model failover switch limit")}
                                </Text>
                                <Input
                                    aria-labelledby={failoverMaxRetriesLabelId}
                                    value={failoverMaxRetriesValue}
                                    onChange={value => {
                                        if (!failoverApplyPending) setFailoverSaveError(null);
                                        setFailoverDraftMaxRetries(value);
                                    }}
                                    inputMode="numeric"
                                    readOnly={failoverLocked}
                                    placeholder="0"
                                />
                            </label>
                        </div>
                        <Hint>
                            {t('settingsBasic.piModelFailoverMaxRetriesHint', null, "0 tries all configured fallback channels. A positive value limits how many fallback channels may be tried.")}
                        </Hint>
                        {(failoverApplyPending || failoverSaveError) && (
                            <div className="settings-channel-notices">
                                {failoverApplyPending && (
                                    <Banner type="warning" bordered closeIcon={null} description={(
                                        <Space wrap>
                                            {t('settingsProbe.failoverSavedApplyFailed', null, "The failover chain was saved, but applying the configuration failed.")}
                                            <Button size="small" disabled={failoverLocked || saving || !!busy} onClick={retryFailoverApply}>
                                                {t('settingsProbe.retryApply', null, "Retry Apply")}
                                            </Button>
                                        </Space>
                                    )} />
                                )}
                                <ErrorBanner error={failoverSaveError} />
                            </div>
                        )}
                        {canWrite && (
                            <Space wrap>
                                <Button
                                    size="small"
                                    theme="solid"
                                    type="primary"
                                    loading={failoverSaving}
                                    disabled={!failoverDirty || saving || !!busy}
                                    onClick={saveFailover}
                                >
                                    {t('settingsProbe.saveFailover', null, "Save Failover Chain")}
                                </Button>
                                {failoverDirty && (
                                    <Button size="small" disabled={failoverSaving} onClick={discardFailoverDraft}>
                                        {t('toolGuard.reset', null, "Discard changes")}
                                    </Button>
                                )}
                            </Space>
                        )}
                    </div>
                </Collapse.Panel>
                <Collapse.Panel itemKey="audit-model" header={(
                    <Space wrap spacing={8}>
                        <Text strong>{t('settingsProbe.auditModelTitle', null, "Audit model")}</Text>
                        <Text type="tertiary" size="small">{auditSource}</Text>
                        {auditDirty && (
                            <Tag size="small" color="amber">{t('settings.unsaved', null, "Unsaved changes")}</Tag>
                        )}
                    </Space>
                )}>
                    <div className="settings-probe-card">
                        {!auditTypeSafe && !auditForm.provider && (
                            <div><Tag size="small">{auditProtocol}</Tag></div>
                        )}
                        <Hint>
                            {auditTypeSafe
                                ? t('settingsProbe.auditTypeSafeHint', null, "Save Audit Model applies your changes. Blank URL and model use Jev defaults. A separate audit key is required and never inherits the main model key.")
                                : t('settingsProbe.auditChatHint', null, "Save Audit Model applies your changes. Blank URL, provider, and model inherit the main model. A key shown as ******** keeps the saved audit key; leaving it blank inherits the main model key.")}
                        </Hint>
                        <div className="settings-probe-inline">
                            <div className="settings-field">
                                <Text id={auditBackendLabelId} type="tertiary" size="small">
                                    {t('settingsProbe.auditBackendLabel', null, "Audit backend")}
                                </Text>
                                <Select
                                    value={auditForm.audit_backend}
                                    onChange={value => updateAudit('audit_backend', value)}
                                    optionList={auditBackendOptions}
                                    aria-labelledby={auditBackendLabelId}
                                    disabled={auditLocked}
                                    style={{ width: '100%' }}
                                />
                            </div>
                            {!auditTypeSafe && (
                                <div className="settings-field">
                                    <Text id={auditProviderLabelId} type="tertiary" size="small">
                                        {t('settingsBasic.apiProvider', null, "API Provider")}
                                    </Text>
                                    <Select
                                        value={auditForm.provider}
                                        onChange={value => updateAudit('provider', value)}
                                        optionList={auditProviderOptions}
                                        aria-labelledby={auditProviderLabelId}
                                        disabled={auditLocked}
                                        style={{ width: '100%' }}
                                    />
                                </div>
                            )}
                            {[
                                ['base_url', 'baseUrl', 'Base URL', auditURLPlaceholder],
                                [
                                    'api_key',
                                    'apiKey',
                                    'API Key',
                                    auditTypeSafe
                                        ? t('settingsProbe.auditKeyRequiredPlaceholder', null, "Required (not inherited)")
                                        : t('settingsProbe.auditKeyInheritPlaceholder', null, "Leave blank to inherit main model")
                                ],
                                ['model', 'model', 'Model', auditTypeSafe ? 'jev-latest' : config.openai?.model || '']
                            ].map(([field, key, fallback, placeholder]) => (
                                <label key={field} className="settings-field">
                                    <Text type="tertiary" size="small">{t('settingsBasic.' + key, null, fallback)}</Text>
                                    <Input
                                        value={auditForm[field]}
                                        onChange={value => updateAudit(field, value)}
                                        placeholder={placeholder}
                                        readOnly={auditLocked}
                                        mode={field === 'api_key' ? 'password' : undefined}
                                        autoComplete={field === 'api_key' ? 'new-password' : undefined}
                                    />
                                </label>
                            ))}
                        </div>
                        {(auditApplyPending || auditSaveError) && (
                            <div className="settings-channel-notices">
                                {auditApplyPending && (
                                    <Banner type="warning" bordered closeIcon={null} description={(
                                        <Space wrap>
                                            {t('settingsProbe.auditSavedApplyFailed', null, "The audit model was saved, but applying the configuration failed.")}
                                            <Button size="small" disabled={auditLocked || saving || !!busy} onClick={retryAuditApply}>
                                                {t('settingsProbe.retryApply', null, "Retry Apply")}
                                            </Button>
                                        </Space>
                                    )} />
                                )}
                                <ErrorBanner error={auditSaveError} />
                            </div>
                        )}
                        <Space wrap>
                            {canWrite && (
                                <Button
                                    size="small"
                                    theme="solid"
                                    type="primary"
                                    loading={auditSaving}
                                    disabled={!auditDirty || auditBusy || saving || !!busy}
                                    onClick={saveAuditModel}
                                >
                                    {t('settingsProbe.saveAuditModel', null, "Save Audit Model")}
                                </Button>
                            )}
                            <Button size="small" loading={auditBusy} disabled={!canWrite || auditSaving} onClick={testAuditModel}>
                                {t('settingsProbe.testAuditModel', null, "Test audit model")}
                            </Button>
                            {canWrite && auditDirty && (
                                <Button size="small" disabled={auditSaving || auditBusy} onClick={discardAuditDraft}>
                                    {t('toolGuard.reset', null, "Discard changes")}
                                </Button>
                            )}
                        </Space>
                        <ProbeOutput state={auditState} />
                    </div>
                </Collapse.Panel>
            </Collapse>
        </SectionCard>
    );
}
