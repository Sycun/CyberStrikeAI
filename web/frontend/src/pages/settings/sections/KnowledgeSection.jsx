/**
 * Knowledge base settings (knowledge section): enable switch, embedding model configuration and connectivity test,
 * retrieval parameters (Top-K / threshold / MultiQuery / Rerank), and indexing chunking/rate-limit settings.
 */
import { useCallback, useEffect, useId, useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Banner, Button, Collapse, Input, Select, Space, Switch, Tag, Typography } from '@douyinfe/semi-ui';
import { api } from '../../../lib/http';
import { useAuth } from '../../../lib/auth';
import { useT } from '../../../lib/i18n';
import { modelChannelOptions, resolveVisionChannel } from '../../../lib/model-channel';
import { useResource } from '../../../components/hooks';
import { ErrorBanner, KeyValueList, SectionCard, toastSuccess } from '../../../components/ui';
import { Hint, LoadingBlock, PermissionBanner } from './common';

const { Text } = Typography;

const EMPTY_PROBE = { key: '', payload: null, error: null };

function strNum(val) {
    return val != null && val !== '' && Number(val) !== 0 ? String(val) : (val === 0 ? '0' : '');
}

function normalizeEmbeddingProvider(raw) {
    const value = String(raw || '').trim();
    const lower = value.toLowerCase();
    if (!lower) return '';
    if (lower === 'openai' || lower === 'openai_compatible') return 'openai';
    return value;
}

function knowledgeValues(knowledge = {}) {
    const emb = knowledge.embedding || {};
    const ret = knowledge.retrieval || {};
    const mq = ret.multi_query || {};
    const rerank = ret.rerank || {};
    const post = ret.post_retrieve || {};
    const idx = knowledge.indexing || {};
    return {
        enabled: Boolean(knowledge.enabled),
        base_path: knowledge.base_path || 'knowledge_base',
        embedding_channel_id: String(emb.channel_id || '').trim(),
        embedding_provider: normalizeEmbeddingProvider(emb.provider),
        embedding_model: emb.model || '',
        embedding_base_url: emb.base_url || '',
        embedding_api_key: emb.api_key || '',
        top_k: ret.top_k > 0 ? String(ret.top_k) : '5',
        similarity_threshold: ret.similarity_threshold > 0 ? String(ret.similarity_threshold) : '0.4',
        sub_index_filter: ret.sub_index_filter || '',
        multi_query_max_queries: mq.max_queries > 0 ? String(mq.max_queries) : '',
        rerank_provider: rerank.provider || '',
        rerank_model: rerank.model || '',
        rerank_base_url: rerank.base_url || '',
        rerank_api_key: rerank.api_key || '',
        prefetch_top_k: strNum(post.prefetch_top_k),
        max_context_chars: strNum(post.max_context_chars),
        max_context_tokens: strNum(post.max_context_tokens),
        chunk_strategy: idx.chunk_strategy || '',
        chunk_size: idx.chunk_size > 0 ? String(idx.chunk_size) : '',
        chunk_overlap: idx.chunk_overlap > 0 ? String(idx.chunk_overlap) : '',
        max_chunks_per_item: strNum(idx.max_chunks_per_item),
        batch_size: idx.batch_size > 0 ? String(idx.batch_size) : '',
        request_timeout_seconds: idx.request_timeout_seconds > 0 ? String(idx.request_timeout_seconds) : '',
        max_rpm: strNum(idx.max_rpm),
        rate_limit_delay_ms: strNum(idx.rate_limit_delay_ms),
        max_retries: idx.max_retries > 0 ? String(idx.max_retries) : '',
        retry_delay_ms: idx.retry_delay_ms > 0 ? String(idx.retry_delay_ms) : '',
        prefer_source_file: Boolean(idx.prefer_source_file),
        sub_indexes: Array.isArray(idx.sub_indexes) ? idx.sub_indexes.join(', ') : ''
    };
}

function parseNonNegInt(t, raw, labelText) {
    const trimmed = String(raw ?? '').trim();
    if (!trimmed) return 0;
    if (!/^\d+$/.test(trimmed)) {
        throw new Error(t('settingsProbe.invalidLimit', { field: labelText }));
    }
    const num = Number(trimmed);
    if (!Number.isSafeInteger(num) || num < 0) {
        throw new Error(t('settingsProbe.invalidLimit', { field: labelText }));
    }
    return num;
}

export default function KnowledgeSection() {
    const t = useT();
    const navigate = useNavigate();
    const { hasPermission } = useAuth();
    const canRead = hasPermission('config:read');
    const canWrite = hasPermission('config:write');
    const loader = useCallback(({ signal } = {}) => api.get('/config', { include_tools: 0 }, { signal }), []);
    const configRes = useResource(loader, [canRead], { skip: !canRead });

    const channelLabelId = useId();
    const providerLabelId = useId();
    const rerankProviderId = useId();
    const strategyLabelId = useId();
    const pickerLabelId = useId();

    const baseline = useMemo(() => knowledgeValues(configRes.data?.knowledge), [configRes.data?.knowledge]);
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

    if (!canRead) {
        return <PermissionBanner permission="config:read" label={t('settings.nav.knowledge', null, "Knowledge base")} />;
    }
    if (configRes.loading && !configRes.data) return <LoadingBlock rows={6} />;

    const locked = !canWrite || saving || Boolean(busy);
    const channels = configRes.data?.ai?.channels || {};
    const savedChannelEntries = Object.entries(channels).sort(([a], [b]) => a.localeCompare(b));
    const defaultChannel = resolveVisionChannel(configRes.data, '');
    const selectedChannel = resolveVisionChannel(configRes.data, form.embedding_channel_id);
    const selectedChannelValue = selectedChannel.explicit && !selectedChannel.missing
        ? selectedChannel.channelId
        : form.embedding_channel_id;
    const channelOptions = [
        {
            value: '',
            label: defaultChannel.displayName
                ? `${t('settingsBasic.embeddingFollowDefaultChannel', null, "Follow default AI channel")} · ${defaultChannel.displayName}`
                : t('settingsBasic.embeddingFollowDefaultChannel', null, "Follow default AI channel")
        },
        ...modelChannelOptions(savedChannelEntries)
    ];
    if (selectedChannelValue && !channelOptions.some(opt => opt.value === selectedChannelValue)) {
        channelOptions.push({
            value: selectedChannelValue,
            label: `${selectedChannelValue} (${t('settingsBasic.embeddingChannelMissingTag', null, "Channel missing")})`
        });
    }
    const customEndpointOverride = Boolean(
        String(form.embedding_base_url || '').trim() || String(form.embedding_api_key || '').trim()
    );
    const embeddingProvider = form.embedding_provider.trim() || (customEndpointOverride ? 'openai' : '');
    const channelProvider = String(selectedChannel.openai.provider || '').trim() || 'openai_compatible';
    const providerOptions = [
        {
            value: '',
            label: selectedChannel.missing
                ? t('settingsBasic.embeddingProviderReuseChannel', null, "Reuse selected channel")
                : selectedChannel.displayName
                    ? `${t('settingsBasic.embeddingProviderReuseChannel', null, "Reuse selected channel")} · ${selectedChannel.displayName}`
                    : t('settingsBasic.embeddingProviderReuseChannel', null, "Reuse default AI channel")
        },
        { value: 'openai', label: t('settingsProbe.compatible', null, "OpenAI-compatible API") }
    ];
    if (form.embedding_provider && !providerOptions.some(opt => opt.value === form.embedding_provider)) {
        providerOptions.push({ value: form.embedding_provider, label: form.embedding_provider });
    }
    const inheritedChannelProvider = String(selectedChannel.openai.provider || '').toLowerCase();
    const inheritedChannelBaseUrl = String(selectedChannel.openai.base_url || '');
    const needsSeparateEmbeddingNotice = !form.embedding_base_url.trim()
        && !selectedChannel.missing
        && (['claude', 'anthropic'].includes(inheritedChannelProvider) || /api\.deepseek\.com/i.test(inheritedChannelBaseUrl));

    const update = (field, value) => {
        if (probe.key !== 'list' || ['embedding_channel_id', 'embedding_provider', 'embedding_base_url', 'embedding_api_key'].includes(field)) {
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

    const buildKnowledgePayload = () => {
        const topK = parseNonNegInt(t, form.top_k, t('settingsBasic.topK', null, "Top-K results")) || 5;
        const rawThreshold = String(form.similarity_threshold ?? '').trim();
        const threshold = rawThreshold === '' ? 0.4 : Number(rawThreshold);
        if (!Number.isFinite(threshold) || threshold < 0 || threshold > 1) {
            throw new Error(t('settings.knowledge.threshold'));
        }
        const maxQueries = parseNonNegInt(t, form.multi_query_max_queries, t('settingsBasic.multiQueryMaxQueries', null, "MultiQuery rewrite variant limit"));
        if (maxQueries > 8) {
            throw new Error(t('settings.knowledge.variants'));
        }
        const subIndexes = String(form.sub_indexes || '')
            .split(/[,\n\r]+/)
            .map(item => item.trim())
            .filter(Boolean);

        return {
            enabled: Boolean(form.enabled),
            base_path: form.base_path.trim() || 'knowledge_base',
            embedding: {
                channel_id: selectedChannel.explicit && !selectedChannel.missing
                    ? selectedChannel.channelId
                    : form.embedding_channel_id.trim(),
                provider: embeddingProvider,
                model: form.embedding_model.trim(),
                base_url: form.embedding_base_url.trim(),
                api_key: form.embedding_api_key
            },
            retrieval: {
                top_k: topK,
                similarity_threshold: threshold,
                sub_index_filter: form.sub_index_filter.trim(),
                multi_query: {
                    max_queries: maxQueries
                },
                rerank: {
                    provider: form.rerank_provider.trim(),
                    model: form.rerank_model.trim(),
                    base_url: form.rerank_base_url.trim(),
                    api_key: form.rerank_api_key
                },
                post_retrieve: {
                    prefetch_top_k: parseNonNegInt(t, form.prefetch_top_k, t('settingsBasic.prefetchTopK', null, "Prefetch candidates (vector stage)")),
                    max_context_chars: parseNonNegInt(t, form.max_context_chars, t('settingsBasic.maxContextChars', null, "Max returned characters (Unicode)")),
                    max_context_tokens: parseNonNegInt(t, form.max_context_tokens, t('settingsBasic.maxContextTokens', null, "Max returned tokens"))
                }
            },
            indexing: {
                chunk_strategy: form.chunk_strategy.trim(),
                chunk_size: parseNonNegInt(t, form.chunk_size, t('settingsBasic.chunkSize', null, "Chunk size")),
                chunk_overlap: parseNonNegInt(t, form.chunk_overlap, t('settingsBasic.chunkOverlap', null, "Chunk overlap")),
                max_chunks_per_item: parseNonNegInt(t, form.max_chunks_per_item, t('settingsBasic.maxChunksPerItem', null, "Max chunks per item")),
                batch_size: parseNonNegInt(t, form.batch_size, t('settingsBasic.batchSize', null, "Embedding batch size")),
                request_timeout_seconds: parseNonNegInt(t, form.request_timeout_seconds, t('settingsBasic.requestTimeoutSeconds', null, "Embedding HTTP timeout (seconds)")),
                max_rpm: parseNonNegInt(t, form.max_rpm, t('settingsBasic.maxRpm', null, "Max RPM")),
                rate_limit_delay_ms: parseNonNegInt(t, form.rate_limit_delay_ms, t('settingsBasic.rateLimitDelay', null, "Rate limit delay (ms)")),
                max_retries: parseNonNegInt(t, form.max_retries, t('settingsBasic.maxRetries', null, "Max retries")),
                retry_delay_ms: parseNonNegInt(t, form.retry_delay_ms, t('settingsBasic.retryDelay', null, "Retry delay (ms)")),
                prefer_source_file: Boolean(form.prefer_source_file),
                sub_indexes: subIndexes
            }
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
            setSaveError(new Error(t('settingsBasic.embeddingChannelMissingError', null, "The selected model channel for knowledge embeddings no longer exists. Please reselect.")));
            return;
        }
        if (form.enabled && !form.embedding_model.trim()) {
            setSaveError(new Error(t('settings.knowledge.modelRequired')));
            return;
        }
        let payload;
        try {
            payload = buildKnowledgePayload();
        } catch (error) {
            setSaveError(error);
            return;
        }
        setSaving(true);
        try {
            await api.put('/config', { knowledge: payload });
            setDraft({});
            await applyConfig(t('settings.knowledge.applied'));
            await configRes.reload({ silent: true });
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

    const testEmbedding = async () => {
        if (locked) return;
        if (selectedChannel.missing) {
            setProbe({
                key: 'embedding',
                payload: null,
                error: new Error(t('settingsBasic.embeddingChannelMissingError', null, "The selected model channel for knowledge embeddings no longer exists. Please reselect."))
            });
            return;
        }
        if (!form.embedding_model.trim()) {
            setProbe({ key: 'embedding', payload: null, error: new Error(t('settings.knowledge.enterModel')) });
            return;
        }
        setBusy('embedding');
        setProbe(EMPTY_PROBE);
        try {
            const payload = await api.post('/config/test-embedding', {
                channel_id: selectedChannel.channelId || undefined,
                embedding: {
                    channel_id: selectedChannel.explicit && !selectedChannel.missing
                        ? selectedChannel.channelId
                        : form.embedding_channel_id.trim(),
                    provider: embeddingProvider,
                    model: form.embedding_model.trim(),
                    base_url: form.embedding_base_url.trim(),
                    api_key: form.embedding_api_key
                },
                openai: selectedChannel.openai
            });
            setProbe({ key: 'embedding', payload, error: null });
        } catch (error) {
            setProbe({ key: 'embedding', payload: null, error });
        } finally {
            setBusy('');
        }
    };

    const fetchModels = async () => {
        if (locked) return;
        if (selectedChannel.missing && !form.embedding_api_key) {
            setProbe({
                key: 'list',
                payload: null,
                error: new Error(t('settingsBasic.embeddingChannelMissingError', null, "The selected model channel for knowledge embeddings no longer exists. Please reselect."))
            });
            return;
        }
        setBusy('list');
        setProbe(EMPTY_PROBE);
        const usingOwnKey = Boolean(form.embedding_api_key);
        const effectiveBaseUrl = form.embedding_base_url.trim()
            || selectedChannel.openai.base_url
            || 'https://api.openai.com/v1';
        try {
            const payload = await api.post('/config/list-models', {
                provider: embeddingProvider || channelProvider,
                credential_scope: usingOwnKey ? 'knowledgeEmbedding' : (selectedChannel.channelId ? undefined : 'openai'),
                channel_id: !usingOwnKey && selectedChannel.channelId ? selectedChannel.channelId : undefined,
                base_url: effectiveBaseUrl,
                api_key: usingOwnKey ? form.embedding_api_key : selectedChannel.openai.api_key
            });
            setProbe({ key: 'list', payload, error: null });
        } catch (error) {
            setProbe({ key: 'list', payload: null, error });
        } finally {
            setBusy('');
        }
    };

    const listedModels = probe.key === 'list' && Array.isArray(probe.payload?.models) ? probe.payload.models : [];

    return (
        <>
            <ErrorBanner error={configRes.error} onRetry={configRes.reload} />
            {configRes.data && (
                <SectionCard
                    title={(
                        <Space wrap spacing={8}>
                            <span>{t('settings.knowledge.title', null, "Knowledge base")}</span>
                            <Tag color={form.enabled ? 'green' : 'grey'} size="small">
                                {form.enabled ? t('common.enabled', null, "Enabled") : t('common.disabled', null, "Disabled")}
                            </Tag>
                            {dirty && <Tag color="amber" size="small">{t('settings.unsaved', null, "Unsaved changes")}</Tag>}
                        </Space>
                    )}
                    description={t('settings.knowledge.description')}
                    className="settings-knowledge-panel"
                    extra={(
                        <Space wrap>
                            <Button onClick={() => navigate('/knowledge-management')}>
                                {t('settings.knowledge.manage')}
                            </Button>
                            {canWrite ? (
                                <>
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
                                        {t('settings.saveAndApply', null, "Save and apply")}
                                    </Button>
                                </>
                            ) : (
                                <Tag color="grey" size="small">{t('settingsProbe.channelReadOnly', null, "Read-only")}</Tag>
                            )}
                        </Space>
                    )}
                >
                    <div className="settings-switch-row">
                        <Switch
                            checked={form.enabled}
                            disabled={locked}
                            onChange={next => update('enabled', next)}
                            aria-label={t('settingsBasic.enableKnowledge', null, "Enable knowledge retrieval")}
                        />
                        <div className="settings-switch-copy">
                            <Text strong>{t('settingsBasic.enableKnowledge', null, "Enable knowledge retrieval")}</Text>
                            <Hint>{t('settings.knowledge.live')}</Hint>
                        </div>
                    </div>

                    <div className="settings-vision-grid">
                        <label className="settings-field settings-field-wide">
                            <Text type="tertiary" size="small">{t('settingsBasic.knowledgeBasePath', null, "Knowledge base path")}</Text>
                            <Input
                                value={form.base_path}
                                onChange={value => update('base_path', value)}
                                readOnly={locked}
                                placeholder={t('settingsBasic.knowledgeBasePathPlaceholder', null, 'knowledge_base')}
                            />
                            <Hint>{t('settingsBasic.knowledgeBasePathHint', null, "Relative to config file directory")}</Hint>
                        </label>
                    </div>

                    <div className="settings-subsection">
                        <Text strong className="settings-subsection-title">{t('settingsBasic.embeddingConfig', null, "Embedding config")}</Text>
                        {needsSeparateEmbeddingNotice && (
                            <Banner
                                type="info"
                                bordered
                                closeIcon={null}
                                description={t('settings.knowledge.providerHint')}
                            />
                        )}
                        <div className="settings-vision-grid">
                            <div className="settings-field">
                                <Text id={channelLabelId} type="tertiary" size="small">{t('settingsBasic.embeddingReuseChannel', null, "Reuse model channel")}</Text>
                                <Select
                                    value={selectedChannelValue}
                                    onChange={value => update('embedding_channel_id', value)}
                                    optionList={channelOptions}
                                    aria-labelledby={channelLabelId}
                                    disabled={locked}
                                    style={{ width: '100%' }}
                                />
                            </div>
                            <label className="settings-field">
                                <Text type="tertiary" size="small">{t('settingsBasic.embeddingModel', null, "Embedding model")}</Text>
                                <Input
                                    value={form.embedding_model}
                                    onChange={value => update('embedding_model', value)}
                                    readOnly={locked}
                                    placeholder={t('settingsBasic.embeddingModelPlaceholder', null, "Select or enter an embedding model")}
                                />
                            </label>
                            <div className="settings-field">
                                <Text id={providerLabelId} type="tertiary" size="small">{t('settingsBasic.provider', null, "Provider")}</Text>
                                <Select
                                    value={form.embedding_provider}
                                    onChange={value => update('embedding_provider', value)}
                                    optionList={providerOptions}
                                    aria-labelledby={providerLabelId}
                                    disabled={locked}
                                    style={{ width: '100%' }}
                                />
                            </div>
                            <label className="settings-field settings-field-wide">
                                <Text type="tertiary" size="small">{t('settingsBasic.baseUrl', null, "Base URL")}</Text>
                                <Input
                                    value={form.embedding_base_url}
                                    onChange={value => update('embedding_base_url', value)}
                                    readOnly={locked}
                                    placeholder={!selectedChannel.missing && selectedChannel.openai.base_url
                                        ? t('settingsBasic.embeddingBaseUrlReuseChannel', { url: selectedChannel.openai.base_url }, "Leave empty to reuse selected channel ({{url}})")
                                        : t('settings.knowledge.exampleUrl')}
                                />
                            </label>
                            <label className="settings-field">
                                <Text type="tertiary" size="small">{t('settingsBasic.apiKey', null, "API Key")}</Text>
                                <Input
                                    mode="password"
                                    autoComplete="new-password"
                                    value={form.embedding_api_key}
                                    onChange={value => update('embedding_api_key', value)}
                                    readOnly={locked}
                                    placeholder={!selectedChannel.missing && selectedChannel.displayName
                                        ? t('settingsBasic.embeddingApiKeyReuseChannel', { channel: selectedChannel.displayName }, "Leave empty to reuse selected channel key ({{channel}})")
                                        : t('settingsBasic.embeddingApiKeyPlaceholder', null, "Enter the API key for the selected or custom endpoint")}
                                />
                            </label>
                        </div>

                        <Space wrap className="settings-probe-actions">
                            <Button
                                loading={busy === 'embedding'}
                                disabled={!canWrite || saving || (Boolean(busy) && busy !== 'embedding')}
                                onClick={testEmbedding}
                            >
                                {t('settings.knowledge.testModel')}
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
                        {probe.key === 'embedding' && probe.payload && (
                            <div className="settings-probe-result">
                                {probe.payload.success ? (
                                    <KeyValueList
                                        columns={4}
                                        items={[
                                            { label: t('settingsProbe.result', null, "Test result"), value: <Tag color="green">{t('settingsBasic.testSuccess', null, "Connection successful")}</Tag> },
                                            { label: t('settingsBasic.modelName', null, "Model name"), value: probe.payload.model || form.embedding_model || '—' },
                                            { label: t('settings.knowledge.dimensions'), value: probe.payload.dimensions ? t('settings.knowledge.dimensionValue', { count: probe.payload.dimensions }) : '—' },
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
                                                value={listedModels.includes(form.embedding_model) ? form.embedding_model : undefined}
                                                optionList={listedModels.map(id => ({ value: id, label: id }))}
                                                onChange={value => update('embedding_model', value)}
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
                    </div>

                    <div className="settings-subsection">
                        <Text strong className="settings-subsection-title">{t('settingsBasic.retrievalConfig', null, "Retrieval config")}</Text>
                        <div className="settings-vision-grid">
                            <label className="settings-field">
                                <Text type="tertiary" size="small">{t('settingsBasic.topK', null, "Top-K results")}</Text>
                                <Input
                                    value={form.top_k}
                                    onChange={value => update('top_k', value)}
                                    inputMode="numeric"
                                    readOnly={locked}
                                    placeholder={t('settingsBasic.topKPlaceholder', null, '5')}
                                />
                            </label>
                            <label className="settings-field">
                                <Text type="tertiary" size="small">{t('settingsBasic.similarityThreshold', null, "Similarity threshold")}</Text>
                                <Input
                                    value={form.similarity_threshold}
                                    onChange={value => update('similarity_threshold', value)}
                                    readOnly={locked}
                                    placeholder="0.4"
                                />
                            </label>
                            <label className="settings-field">
                                <Text type="tertiary" size="small">{t('settingsBasic.multiQueryMaxQueries', null, "MultiQuery rewrite variant limit")}</Text>
                                <Input
                                    value={form.multi_query_max_queries}
                                    onChange={value => update('multi_query_max_queries', value)}
                                    inputMode="numeric"
                                    readOnly={locked}
                                    placeholder={t('settingsBasic.multiQueryMaxQueriesPlaceholder', null, '4')}
                                />
                            </label>
                            <label className="settings-field">
                                <Text type="tertiary" size="small">{t('settingsBasic.subIndexFilter', null, "Sub-index filter (optional)")}</Text>
                                <Input
                                    value={form.sub_index_filter}
                                    onChange={value => update('sub_index_filter', value)}
                                    readOnly={locked}
                                    placeholder={t('settingsBasic.subIndexFilterPlaceholder', null, "e.g. prod, must match an indexing sub_indexes tag")}
                                />
                            </label>
                        </div>
                        <Hint>{t('settingsBasic.similarityHint', null, "Results below this value are filtered (0-1)")}</Hint>
                    </div>

                    {(applyPending || saveError) && (
                        <div className="settings-channel-notices">
                            {applyPending && (
                                <Banner type="warning" bordered closeIcon={null} description={(
                                    <Space wrap>
                                        <span>{t('settings.knowledge.applyFailed')}</span>
                                        <Button size="small" disabled={locked} onClick={retryApply}>
                                            {t('settingsProbe.retryApply', null, "Retry Apply")}
                                        </Button>
                                    </Space>
                                )} />
                            )}
                            <ErrorBanner error={saveError} />
                        </div>
                    )}

                    <Collapse className="settings-audit-model">
                        <Collapse.Panel
                            itemKey="knowledge-rerank"
                            header={<Text strong>{t('settingsBasic.ragPipelineHeader', null, "RAG pipeline (MultiQuery + Rerank)")}</Text>}
                        >
                            <Hint>{t('settingsBasic.ragPipelineHint', null, "MultiQuery and rerank are always on: LLM query rewrite → vector prefetch & fusion → HTTP rerank → dedupe & budget truncate.")}</Hint>
                            <div className="settings-vision-grid" style={{ marginTop: 8 }}>
                                <div className="settings-field">
                                    <Text id={rerankProviderId} type="tertiary" size="small">{t('settingsBasic.rerankProvider', null, "Rerank provider")}</Text>
                                    <Select
                                        value={form.rerank_provider}
                                        onChange={value => update('rerank_provider', value)}
                                        optionList={[
                                            { value: '', label: t('settingsBasic.rerankProviderAuto', null, "Auto (infer from Base URL)") },
                                            { value: 'dashscope', label: 'DashScope (gte-rerank)' },
                                            { value: 'cohere', label: t('settingsBasic.rerankProviderCohere', null, "Cohere-compatible API") }
                                        ]}
                                        aria-labelledby={rerankProviderId}
                                        disabled={locked}
                                        style={{ width: '100%' }}
                                    />
                                </div>
                                <label className="settings-field">
                                    <Text type="tertiary" size="small">{t('settingsBasic.rerankModel', null, "Rerank model (optional)")}</Text>
                                    <Input
                                        value={form.rerank_model}
                                        onChange={value => update('rerank_model', value)}
                                        readOnly={locked}
                                        placeholder={t('settingsBasic.rerankModelPlaceholder', null, "Empty: DashScope→gte-rerank, Cohere→rerank-multilingual-v3.0")}
                                    />
                                </label>
                                <label className="settings-field settings-field-wide">
                                    <Text type="tertiary" size="small">{t('settingsBasic.rerankBaseUrl', null, "Rerank Base URL (optional)")}</Text>
                                    <Input
                                        value={form.rerank_base_url}
                                        onChange={value => update('rerank_base_url', value)}
                                        readOnly={locked}
                                        placeholder={t('settingsBasic.rerankBaseUrlPlaceholder', null, "Leave empty to reuse embedding / OpenAI base_url")}
                                    />
                                </label>
                                <label className="settings-field">
                                    <Text type="tertiary" size="small">{t('settingsBasic.rerankApiKey', null, "Rerank API Key (optional)")}</Text>
                                    <Input
                                        mode="password"
                                        autoComplete="new-password"
                                        value={form.rerank_api_key}
                                        onChange={value => update('rerank_api_key', value)}
                                        readOnly={locked}
                                        placeholder={t('settingsBasic.rerankApiKeyPlaceholder', null, "Leave empty to reuse embedding / OpenAI api_key")}
                                    />
                                </label>
                                <label className="settings-field">
                                    <Text type="tertiary" size="small">{t('settingsBasic.prefetchTopK', null, "Prefetch candidates (vector stage)")}</Text>
                                    <Input
                                        value={form.prefetch_top_k}
                                        onChange={value => update('prefetch_top_k', value)}
                                        inputMode="numeric"
                                        readOnly={locked}
                                        placeholder={t('settingsBasic.prefetchTopKPlaceholder', null, '20')}
                                    />
                                </label>
                                <label className="settings-field">
                                    <Text type="tertiary" size="small">{t('settingsBasic.maxContextChars', null, "Max returned characters (Unicode)")}</Text>
                                    <Input
                                        value={form.max_context_chars}
                                        onChange={value => update('max_context_chars', value)}
                                        inputMode="numeric"
                                        readOnly={locked}
                                        placeholder="0"
                                    />
                                </label>
                                <label className="settings-field">
                                    <Text type="tertiary" size="small">{t('settingsBasic.maxContextTokens', null, "Max returned tokens")}</Text>
                                    <Input
                                        value={form.max_context_tokens}
                                        onChange={value => update('max_context_tokens', value)}
                                        inputMode="numeric"
                                        readOnly={locked}
                                        placeholder="0"
                                    />
                                </label>
                            </div>
                        </Collapse.Panel>

                        <Collapse.Panel
                            itemKey="knowledge-indexing"
                            header={<Text strong>{t('settingsBasic.indexConfig', null, "Index config")}</Text>}
                        >
                            <div className="settings-vision-grid">
                                <div className="settings-field">
                                    <Text id={strategyLabelId} type="tertiary" size="small">{t('settingsBasic.chunkStrategy', null, "Chunking strategy")}</Text>
                                    <Select
                                        value={form.chunk_strategy}
                                        onChange={value => update('chunk_strategy', value)}
                                        optionList={[
                                            { value: '', label: t('settingsBasic.chunkStrategyMarkdownRecursive', null, "Markdown headers, then recursive (recommended)") },
                                            { value: 'markdown_then_recursive', label: t('settingsBasic.chunkStrategyMarkdownRecursive', null, "Markdown headers, then recursive (recommended)") },
                                            { value: 'recursive', label: t('settingsBasic.chunkStrategyRecursive', null, "Recursive only") }
                                        ]}
                                        aria-labelledby={strategyLabelId}
                                        disabled={locked}
                                        style={{ width: '100%' }}
                                    />
                                </div>
                                {[
                                    ['chunk_size', 'chunkSize', 'Chunk size', '512'],
                                    ['chunk_overlap', 'chunkOverlap', 'Chunk overlap', '50'],
                                    ['max_chunks_per_item', 'maxChunksPerItem', 'Max chunks per item', '0'],
                                    ['batch_size', 'batchSize', 'Embedding batch size', '64'],
                                    ['request_timeout_seconds', 'requestTimeoutSeconds', 'Embedding HTTP timeout (seconds)', '120'],
                                    ['max_rpm', 'maxRpm', 'Max RPM', '0'],
                                    ['rate_limit_delay_ms', 'rateLimitDelay', 'Rate limit delay (ms)', '0'],
                                    ['max_retries', 'maxRetries', 'Max retries', '3'],
                                    ['retry_delay_ms', 'retryDelay', 'Retry delay (ms)', '1000']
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
                                <label className="settings-field settings-field-wide">
                                    <Text type="tertiary" size="small">{t('settingsBasic.subIndexes', null, "Pi sub-indexes (comma-separated)")}</Text>
                                    <Input
                                        value={form.sub_indexes}
                                        onChange={value => update('sub_indexes', value)}
                                        readOnly={locked}
                                        placeholder={t('settingsBasic.subIndexesPlaceholder', null, "e.g. prod, knowledge")}
                                    />
                                </label>
                                <div className="settings-field">
                                    <Text type="tertiary" size="small">{t('settingsBasic.preferSourceFile', null, "Prefer on-disk source file when indexing (Pi FileLoader)")}</Text>
                                    <Switch
                                        checked={form.prefer_source_file}
                                        disabled={locked}
                                        onChange={next => update('prefer_source_file', next)}
                                        aria-label={t('settingsBasic.preferSourceFile', null, "Prefer on-disk source file when indexing (Pi FileLoader)")}
                                    />
                                </div>
                            </div>
                        </Collapse.Panel>
                    </Collapse>
                </SectionCard>
            )}
        </>
    );
}
