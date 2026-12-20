/**
 * Standalone vision analysis model configuration (vision section / analyze_image tool):
 * When the main chat model does not support image input, or security testing needs to inspect local screenshots or CAPTCHA files,
 * a separate VL model recognizes the image and returns the text result to the main model.
 */
import { useEffect, useId, useRef, useState } from 'react';
import { Banner, Button, Collapse, Input, Select, Space, Switch, Tag, Typography } from '@douyinfe/semi-ui';
import { api } from '../../../lib/http';
import { useT } from '../../../lib/i18n';
import {
    isKnownTextOnlyChannelModel,
    modelChannelOptions,
    resolveEffectiveVision,
    resolveVisionChannel
} from '../../../lib/model-channel';
import { ErrorBanner, KeyValueList, SectionCard, toastSuccess } from '../../../components/ui';
import { Hint } from './common';

const { Text } = Typography;

const EMPTY_PROBE = { key: '', payload: null, error: null };

function normalizeProvider(raw) {
    const value = String(raw || '').trim();
    const lower = value.toLowerCase();
    if (!lower) return '';
    if (lower === 'openai' || lower === 'openai_compatible') return 'openai_compatible';
    if (lower === 'claude' || lower === 'anthropic') return 'claude';
    return value;
}

function visionValues(vision = {}) {
    return {
        enabled: Boolean(vision.enabled),
        channel_id: String(vision.channel_id || '').trim(),
        provider: normalizeProvider(vision.provider),
        base_url: vision.base_url || '',
        api_key: vision.api_key || '',
        model: vision.model || '',
        detail: vision.detail || '',
        timeout_seconds: vision.timeout_seconds > 0 ? String(vision.timeout_seconds) : '',
        max_image_bytes: vision.max_image_bytes > 0 ? String(vision.max_image_bytes) : '',
        max_dimension: vision.max_dimension > 0 ? String(vision.max_dimension) : '',
        jpeg_quality: vision.jpeg_quality > 0 ? String(vision.jpeg_quality) : '',
        max_payload_bytes: vision.max_payload_bytes > 0 ? String(vision.max_payload_bytes) : '',
        skip_preprocess_below_bytes: vision.skip_preprocess_below_bytes != null && vision.skip_preprocess_below_bytes !== 0
            ? String(vision.skip_preprocess_below_bytes)
            : (vision.skip_preprocess_below_bytes === 0 && Object.hasOwn(vision, 'skip_preprocess_below_bytes') ? '0' : '')
    };
}

function parseNonNegInt(raw) {
    const trimmed = String(raw ?? '').trim();
    if (!trimmed) return 0;
    if (!/^\d+$/.test(trimmed)) return null;
    const num = Number(trimmed);
    return Number.isSafeInteger(num) && num >= 0 ? num : null;
}

export default function VisionPanel({ config, canWrite, reloadConfig, focused }) {
    const t = useT();
    const cardRef = useRef(null);
    const channelLabelId = useId();
    const providerLabelId = useId();
    const detailLabelId = useId();
    const pickerLabelId = useId();

    const baseline = visionValues(config.vision);
    const baselineSig = JSON.stringify(baseline);
    const [draft, setDraft] = useState({});
    const form = { ...baseline, ...draft };
    const dirty = Object.keys(draft).length > 0;

    const [busy, setBusy] = useState('');
    const [saving, setSaving] = useState(false);
    const [saveError, setSaveError] = useState(null);
    const [applyPending, setApplyPending] = useState(false);
    const [probe, setProbe] = useState(EMPTY_PROBE);

    useEffect(() => {
        setDraft({});
        setProbe(EMPTY_PROBE);
    }, [baselineSig]);

    useEffect(() => {
        if (focused && cardRef.current) {
            cardRef.current.scrollIntoView({ behavior: 'smooth', block: 'start' });
        }
    }, [focused]);

    const locked = !canWrite || saving || Boolean(busy);
    const defaultChannel = resolveVisionChannel(config, '');
    const selectedChannel = resolveVisionChannel(config, form.channel_id);
    const visionState = resolveEffectiveVision(config, form);
    const channels = config?.ai?.channels || {};
    const savedChannelEntries = Object.entries(channels).sort(([a], [b]) => a.localeCompare(b));

    const channelOptions = [
        {
            value: '',
            label: defaultChannel.displayName
                ? `${t('settingsBasic.visionFollowDefaultChannel', null, "Follow default AI channel")} · ${defaultChannel.displayName}`
                : t('settingsBasic.visionFollowDefaultChannel', null, "Follow default AI channel")
        },
        ...modelChannelOptions(savedChannelEntries).map(opt => {
            const chModel = String(channels[opt.value]?.model || '').trim();
            return { ...opt, label: chModel ? `${opt.label} (${chModel})` : opt.label };
        })
    ];
    const selectedChannelValue = selectedChannel.explicit && !selectedChannel.missing
        ? selectedChannel.channelId
        : form.channel_id;
    if (selectedChannelValue && !channelOptions.some(opt => opt.value === selectedChannelValue)) {
        channelOptions.push({
            value: selectedChannelValue,
            label: `${selectedChannelValue} (${t('settingsBasic.visionChannelMissingTag', null, "Channel missing")})`
        });
    }

    const effectiveProvider = form.provider || normalizeProvider(selectedChannel.openai.provider) || 'openai_compatible';
    const effectiveBaseUrl = form.base_url.trim() || selectedChannel.openai.base_url || (
        effectiveProvider === 'claude' ? 'https://api.anthropic.com' : 'https://api.openai.com/v1'
    );

    const providerOptions = [
        {
            value: '',
            label: selectedChannel.displayName && !selectedChannel.missing
                ? `${t('settingsBasic.visionProviderReuseChannel', null, "Reuse selected channel")} · ${selectedChannel.displayName}`
                : t('settingsBasic.visionProviderReuseOpenAI', null, "Reuse default AI channel")
        },
        { value: 'openai_compatible', label: t('settingsProbe.compatible', null, "OpenAI-compatible API") },
        { value: 'claude', label: t('settingsBasic.providerClaude', null, 'Claude (Anthropic Messages API)') }
    ];
    if (form.provider && !providerOptions.some(opt => opt.value === form.provider)) {
        providerOptions.push({ value: form.provider, label: form.provider });
    }

    const detailOptions = [
        { value: '', label: t('settingsProbe.detailDefault') },
        { value: 'auto', label: t('settingsProbe.detailAuto') },
        { value: 'low', label: t('settingsProbe.detailLow') },
        { value: 'high', label: t('settingsProbe.detailHigh') }
    ];

    const update = (field, value) => {
        if (probe.key !== 'list' || ['channel_id', 'provider', 'base_url', 'api_key'].includes(field)) {
            setProbe(EMPTY_PROBE);
        }
        if (!applyPending) setSaveError(null);
        setDraft(current => {
            const next = { ...current };
            if (value === baseline[field]) delete next[field];
            else next[field] = value;
            return next;
        });
    };

    const discard = () => {
        setDraft({});
        setProbe(EMPTY_PROBE);
        if (!applyPending) setSaveError(null);
    };

    const buildVisionPayload = () => {
        const numericFields = [
            ['timeout_seconds', t('settingsBasic.visionTimeout', null, "Timeout (seconds)")],
            ['max_image_bytes', t('settingsBasic.visionMaxImageBytes', null, "Max original file size (bytes)")],
            ['max_dimension', t('settingsBasic.visionMaxDimension', null, "Max long-edge pixels")],
            ['jpeg_quality', t('settingsBasic.visionJpegQuality', null, "JPEG quality")],
            ['max_payload_bytes', t('settingsBasic.visionMaxPayloadBytes', null, "Max API payload (bytes)")],
            ['skip_preprocess_below_bytes', t('settingsBasic.visionSkipPreprocessBytes', null, "Passthrough below (bytes)")]
        ];
        const parsedNums = {};
        for (const [key, labelText] of numericFields) {
            const num = parseNonNegInt(form[key]);
            if (num === null) {
                throw new Error(t('settingsProbe.invalidLimit', { field: labelText }, "Enter a non-negative integer for {{field}}."));
            }
            parsedNums[key] = num;
        }
        if (parsedNums.jpeg_quality > 100) {
            throw new Error(t('settingsProbe.jpegRange'));
        }
        return {
            enabled: Boolean(form.enabled),
            channel_id: selectedChannel.explicit && !selectedChannel.missing
                ? selectedChannel.channelId
                : form.channel_id.trim(),
            provider: form.provider.trim(),
            base_url: form.base_url.trim(),
            api_key: form.api_key,
            model: form.model.trim(),
            detail: form.detail.trim(),
            ...parsedNums
        };
    };

    const applyConfig = async message => {
        try {
            await api.post('/config/apply');
            setApplyPending(false);
            toastSuccess(message);
        } catch (error) {
            setApplyPending(true);
            setSaveError(error);
        }
    };

    const save = async () => {
        if (locked || !dirty) return;
        setSaveError(null);
        if (selectedChannel.missing) {
            setSaveError(new Error(t('settingsBasic.visionChannelMissingError', null, "The selected model channel for Vision analysis no longer exists. Please reselect.")));
            return;
        }
        if (form.enabled && !visionState.model) {
            setSaveError(new Error(t('settingsBasic.visionModelRequired', null, "Vision model name is required when vision is enabled")));
            return;
        }
        let visionPayload;
        try {
            visionPayload = buildVisionPayload();
        } catch (error) {
            setSaveError(error);
            return;
        }
        setSaving(true);
        try {
            await api.put('/config', { vision: visionPayload });
            setDraft({});
            await applyConfig(t('settingsProbe.visionSaved', null, "Vision settings saved and applied"));
            await reloadConfig({ silent: true });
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
            await applyConfig(t('settings.apply.applySuccess', null, "Configuration applied successfully!"));
        } finally {
            setSaving(false);
        }
    };

    const testVision = async () => {
        if (locked) return;
        if (selectedChannel.missing) {
            setProbe({
                key: 'vision',
                payload: null,
                error: new Error(t('settingsBasic.visionChannelMissingError', null, "The selected model channel for Vision analysis no longer exists. Please reselect."))
            });
            return;
        }
        if (!visionState.model) {
            setProbe({
                key: 'vision',
                payload: null,
                error: new Error(t('settingsBasic.visionTestFillRequired', null, "Enter a vision model or select a channel with a configured model, and ensure an API key is available"))
            });
            return;
        }
        setBusy('vision');
        setProbe(EMPTY_PROBE);
        try {
            const visionPayload = buildVisionPayload();
            const payload = await api.post('/config/test-vision', {
                channel_id: selectedChannel.channelId || undefined,
                vision: visionPayload,
                openai: selectedChannel.openai
            });
            setProbe({ key: 'vision', payload, error: null });
        } catch (error) {
            setProbe({ key: 'vision', payload: null, error });
        } finally {
            setBusy('');
        }
    };

    const fetchModels = async () => {
        if (locked) return;
        if (selectedChannel.missing && !form.api_key) {
            setProbe({
                key: 'list',
                payload: null,
                error: new Error(t('settingsBasic.visionChannelMissingError', null, "The selected model channel for Vision analysis no longer exists. Please reselect."))
            });
            return;
        }
        setBusy('list');
        setProbe(EMPTY_PROBE);
        const usingOwnKey = Boolean(form.api_key);
        try {
            const payload = await api.post('/config/list-models', {
                provider: effectiveProvider,
                credential_scope: usingOwnKey ? 'vision' : (selectedChannel.channelId ? undefined : 'openai'),
                channel_id: !usingOwnKey && selectedChannel.channelId ? selectedChannel.channelId : undefined,
                base_url: effectiveBaseUrl,
                api_key: usingOwnKey ? form.api_key : selectedChannel.openai.api_key
            });
            setProbe({ key: 'list', payload, error: null });
        } catch (error) {
            setProbe({ key: 'list', payload: null, error });
        } finally {
            setBusy('');
        }
    };

    const statusTag = form.enabled
        ? (selectedChannel.missing
            ? <Tag color="red" size="small">{t('settingsBasic.visionChannelMissingTag', null, "Channel missing")}</Tag>
            : visionState.model
                ? <Tag color="green" size="small">{`${t('common.enabled', null, "Enabled")} · ${visionState.model}`}</Tag>
                : <Tag color="amber" size="small">{t('settingsBasic.visionModelPendingTag', null, "Model required")}</Tag>)
        : <Tag color="grey" size="small">{t('common.disabled', null, "Disabled")}</Tag>;

    const warnTextOnlyInherited = form.enabled
        && !form.model.trim()
        && !form.base_url.trim()
        && isKnownTextOnlyChannelModel(config, selectedChannel);

    const listedModels = probe.key === 'list' && Array.isArray(probe.payload?.models) ? probe.payload.models : [];

    return (
        <div id="settings-vision-panel" ref={cardRef} className={focused ? 'settings-focus-ring' : undefined}>
            <SectionCard
                title={(
                    <Space wrap spacing={8}>
                        <span>{t('settingsBasic.visionConfig', null, "Vision analysis (analyze_image)")}</span>
                        {statusTag}
                        {dirty && <Tag color="amber" size="small">{t('settings.unsaved', null, "Unsaved changes")}</Tag>}
                    </Space>
                )}
                description={t('settingsProbe.visionDescription')}
                className="settings-vision-panel"
                extra={canWrite ? (
                    <Space wrap>
                        {dirty && (
                            <Button disabled={saving || Boolean(busy)} onClick={discard}>
                                {t('toolGuard.reset', null, "Discard changes")}
                            </Button>
                        )}
                        <Button
                            theme="solid"
                            type="primary"
                            loading={saving}
                            disabled={!dirty || Boolean(busy)}
                            onClick={save}
                        >
                            {t('settingsProbe.saveVision')}
                        </Button>
                    </Space>
                ) : (
                    <Tag color="grey" size="small">{t('settingsProbe.channelReadOnly', null, "Read-only")}</Tag>
                )}
            >
                <div className="settings-switch-row">
                    <Switch
                        checked={form.enabled}
                        disabled={locked}
                        onChange={next => update('enabled', next)}
                        aria-label={t('settingsBasic.visionEnabled', null, "Enable analyze_image vision tool")}
                    />
                    <div className="settings-switch-copy">
                        <Text strong>{t('settingsBasic.visionEnabled', null, "Enable analyze_image vision tool")}</Text>
                        <Hint>{t('settingsBasic.visionEnabledHint', null, "Registers the MCP tool when enabled; images are sent only for one VL call; agent context keeps text summaries only. Save & apply to take effect.")}</Hint>
                    </div>
                </div>

                <div className="settings-vision-grid">
                    <div className="settings-field">
                        <Text id={channelLabelId} type="tertiary" size="small">{t('settingsBasic.visionReuseChannel', null, "Reuse model channel")}</Text>
                        <Select
                            value={selectedChannelValue}
                            onChange={value => update('channel_id', value)}
                            optionList={channelOptions}
                            aria-labelledby={channelLabelId}
                            disabled={locked}
                            style={{ width: '100%' }}
                        />
                    </div>
                    <label className="settings-field">
                        <Text type="tertiary" size="small">{t('settingsBasic.visionModel', null, "Vision model")}</Text>
                        <Input
                            value={form.model}
                            onChange={value => update('model', value)}
                            readOnly={locked}
                            placeholder={!selectedChannel.missing && selectedChannel.openai.model
                                ? t('settingsBasic.visionModelReuseChannelPlaceholder', { model: selectedChannel.openai.model }, "Leave empty to reuse channel model ({{model}})")
                                : t('settingsBasic.visionModelPlaceholder', null, 'qwen-vl-max')}
                        />
                    </label>
                    <div className="settings-field">
                        <Text id={providerLabelId} type="tertiary" size="small">{t('settingsBasic.apiProvider', null, "API Provider")}</Text>
                        <Select
                            value={form.provider}
                            onChange={value => update('provider', value)}
                            optionList={providerOptions}
                            aria-labelledby={providerLabelId}
                            disabled={locked}
                            style={{ width: '100%' }}
                        />
                    </div>
                    <label className="settings-field settings-field-wide">
                        <Text type="tertiary" size="small">{t('settingsBasic.baseUrl', null, "Base URL")}</Text>
                        <Input
                            value={form.base_url}
                            onChange={value => update('base_url', value)}
                            readOnly={locked}
                            placeholder={!selectedChannel.missing && selectedChannel.openai.base_url
                                ? t('settingsBasic.visionBaseUrlReuseChannel', { url: selectedChannel.openai.base_url }, "Leave empty to reuse selected channel ({{url}})")
                                : t('settingsBasic.visionBaseUrlPlaceholder', null, "Leave empty to reuse OpenAI Base URL")}
                        />
                    </label>
                    <label className="settings-field">
                        <Text type="tertiary" size="small">{t('settingsBasic.apiKey', null, "API Key")}</Text>
                        <Input
                            mode="password"
                            autoComplete="new-password"
                            value={form.api_key}
                            onChange={value => update('api_key', value)}
                            readOnly={locked}
                            placeholder={!selectedChannel.missing && selectedChannel.displayName
                                ? t('settingsBasic.visionApiKeyReuseChannel', { channel: selectedChannel.displayName }, "Leave empty to reuse selected channel key ({{channel}})")
                                : t('settingsBasic.visionApiKeyPlaceholder', null, "Leave empty to reuse OpenAI API Key")}
                        />
                    </label>
                </div>

                {(warnTextOnlyInherited || applyPending || saveError) && (
                    <div className="settings-channel-notices">
                        {warnTextOnlyInherited && (
                            <Banner
                                type="warning"
                                bordered
                                closeIcon={null}
                                description={t(
                                    'settingsBasic.visionTextOnlyChannelWarn',
                                    { model: selectedChannel.openai.model },
                                    "The inherited channel model ({{model}}) typically does not support image input. Switch to a multimodal channel or specify a vision-capable model name."
                                )}
                            />
                        )}
                        {applyPending && (
                            <Banner type="warning" bordered closeIcon={null} description={(
                                <Space wrap>
                                    <span>{t('settingsProbe.visionApplyFailed')}</span>
                                    <Button size="small" disabled={locked} onClick={retryApply}>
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
                        loading={busy === 'vision'}
                        disabled={!canWrite || saving || (Boolean(busy) && busy !== 'vision')}
                        onClick={testVision}
                    >
                        {t('settingsProbe.testVision', null, "Test vision model")}
                    </Button>
                    <Button
                        loading={busy === 'list'}
                        disabled={!canWrite || saving || (Boolean(busy) && busy !== 'list')}
                        onClick={fetchModels}
                    >
                        {t('settingsBasic.modelsList', null, "Get model list")}
                    </Button>
                </Space>

                {probe.error && <div className="settings-probe-result"><ErrorBanner error={probe.error} /></div>}
                {probe.key === 'vision' && probe.payload && (
                    <div className="settings-probe-result">
                        {probe.payload.success ? (
                            <KeyValueList
                                columns={3}
                                items={[
                                    { label: t('settingsProbe.result', null, "Test result"), value: <Tag color="green">{t('settingsBasic.testSuccess', null, "Connection successful")}</Tag> },
                                    { label: t('settingsBasic.visionModel', null, "Vision model"), value: probe.payload.model || visionState.model || '—' },
                                    {
                                        label: t('settingsProbe.latency', null, "Response latency"),
                                        value: probe.payload.latency_ms != null
                                            ? t('settingsProbe.milliseconds', { value: probe.payload.latency_ms }, "{{value}} ms")
                                            : '—'
                                    }
                                ]}
                            />
                        ) : (
                            <Banner type="danger" bordered closeIcon={null} description={probe.payload.error || t('settingsBasic.testFailed', null, "Connection failed")} />
                        )}
                    </div>
                )}
                {probe.key === 'list' && probe.payload && (
                    <div className="settings-probe-result">
                        {probe.payload.success ? (
                            <Space wrap spacing={8}>
                                <Text>
                                    {t('settingsBasic.modelsListSuccess', { count: probe.payload.count ?? listedModels.length }, "Retrieved {{count}} models")}
                                </Text>
                                <span id={pickerLabelId} hidden>{t('settingsBasic.modelsListSelectPlaceholder', null, "Select a model")}</span>
                                {listedModels.length > 0 && (
                                    <Select
                                        filter
                                        aria-labelledby={pickerLabelId}
                                        placeholder={t('settingsBasic.modelsListSelectPlaceholder', null, "Select a model")}
                                        value={listedModels.includes(form.model) ? form.model : (listedModels.includes(visionState.model) ? visionState.model : undefined)}
                                        optionList={listedModels.map(id => ({ value: id, label: id }))}
                                        onChange={value => update('model', value)}
                                        disabled={locked}
                                        className="settings-model-picker"
                                    />
                                )}
                            </Space>
                        ) : (
                            <Banner
                                type={probe.payload.supported === false ? 'info' : 'danger'}
                                bordered
                                closeIcon={null}
                                description={probe.payload.error || t('settingsBasic.modelsListFailed', null, "Failed to fetch model list")}
                            />
                        )}
                    </div>
                )}

                <Collapse className="settings-audit-model">
                    <Collapse.Panel
                        itemKey="vision-advanced"
                        header={<Text strong>{t('settingsBasic.visionAdvanced', null, "Advanced: preprocessing & limits")}</Text>}
                    >
                        <div className="settings-vision-grid">
                            <div className="settings-field">
                                <Text id={detailLabelId} type="tertiary" size="small">{t('settingsBasic.visionDetail', null, "Image detail")}</Text>
                                <Select
                                    value={form.detail}
                                    onChange={value => update('detail', value)}
                                    optionList={detailOptions}
                                    aria-labelledby={detailLabelId}
                                    disabled={locked}
                                    style={{ width: '100%' }}
                                />
                            </div>
                            {[
                                ['timeout_seconds', 'visionTimeout', 'Timeout (seconds)', '60'],
                                ['max_image_bytes', 'visionMaxImageBytes', 'Max original file size (bytes)', '5242880'],
                                ['max_dimension', 'visionMaxDimension', 'Max long-edge pixels', '2048'],
                                ['jpeg_quality', 'visionJpegQuality', 'JPEG quality', '82'],
                                ['max_payload_bytes', 'visionMaxPayloadBytes', 'Max API payload (bytes)', '524288'],
                                ['skip_preprocess_below_bytes', 'visionSkipPreprocessBytes', 'Passthrough below (bytes)', '2097152']
                            ].map(([field, key, fallback, placeholder]) => (
                                <label key={field} className="settings-field">
                                    <Text type="tertiary" size="small">{t('settingsBasic.' + key, null, fallback)}</Text>
                                    <Input
                                        value={form[field]}
                                        onChange={value => update(field, value)}
                                        inputMode="numeric"
                                        readOnly={locked}
                                        placeholder={placeholder}
                                    />
                                </label>
                            ))}
                        </div>
                        <Hint>{t('settingsBasic.visionSkipPreprocessHint', null, "0 = always JPEG compress; must also fit long-edge and payload limits.")}</Hint>
                    </Collapse.Panel>
                </Collapse>
            </SectionCard>
        </div>
    );
}
