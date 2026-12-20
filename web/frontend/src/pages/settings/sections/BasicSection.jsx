/**
 * Basic configuration: YAML editor for the full editable config.
 *
 * Reads GET /config (secrets are masked as ********); saving takes two steps:
 *   PUT  /config       writes config.yaml (backend incrementally updates fields present in the payload)
 *   POST /config/apply reloads and restarts related services
 * YAML is used instead of a field-by-field form: GET /config exposes 18 sections, so a per-field form would inevitably miss fields.
 */
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Banner, Button, Collapse, Space, Tag, TextArea, Typography } from '@douyinfe/semi-ui';
import { IconRefresh, IconTick } from '@douyinfe/semi-icons';
import { api, errorMessage } from '../../../lib/http';
import { useAuth } from '../../../lib/auth';
import { useT } from '../../../lib/i18n';
import { modelChannelName, resolveEffectiveVision } from '../../../lib/model-channel';
import { useResource } from '../../../components/hooks';
import {
    CopyButton, ErrorBanner, JsonViewer, KeyValueList, SectionCard, confirmAction, toastError, toastSuccess, toastWarning
} from '../../../components/ui';
import { formatNumber } from '../../../lib/format';
import { dumpYaml, parseYaml, YamlError } from '../lib/yaml';
import { Hint, LoadingBlock, PermissionBanner } from './common';

const { Paragraph } = Typography;

/** Top-level sections accepted by UpdateConfigRequest (internal/handler/config.go). */
const WRITABLE_SECTIONS = [
    'proxy', 'agent_runtime', 'ai', 'openai', 'vision', 'fofa', 'zoomeye', 'quake', 'shodan',
    'mcp', 'tools', 'agent', 'hitl', 'knowledge', 'robots', 'multi_agent', 'c2', 'storage'
];

const editorHeader = t => [
    t('settings.editor.header'),
    '',
    t('settings.editor.panels'),
    t('settings.editor.masked'),
    t('settings.editor.save'),
    t('settings.editor.changes'),
    t('settings.editor.storage'),
    '· server / auth / log / audit / monitor / database / security / external_mcp / update',
    t('settings.editor.excluded')
].join('\n');

function normalizeTools(tools) {
    if (!Array.isArray(tools)) return undefined;
    return tools.map(tool => ({
        name: tool.name,
        enabled: Boolean(tool.enabled),
        is_external: Boolean(tool.is_external),
        external_mcp: tool.external_mcp || undefined
    }));
}

export default function BasicSection({ active = true }) {
    const t = useT();
    const navigate = useNavigate();
    const { hasPermission } = useAuth();
    const canRead = hasPermission('config:read');
    const canWrite = hasPermission('config:write');
    const loader = useCallback(({ signal } = {}) => api.get('/config', null, { signal }), []);
    const config = useResource(loader, [canRead], { skip: !canRead });
    const prevActive = useRef(active);

    const [text, setText] = useState('');
    const [baseline, setBaseline] = useState('');
    const [parseError, setParseError] = useState(null);
    const [saveError, setSaveError] = useState(null);
    const [notice, setNotice] = useState('');
    const [phase, setPhase] = useState('idle');

    const loaded = useRef(null);
    const dirty = baseline !== '' && text !== baseline;
    useEffect(() => {
        if (!config.data) return;
        // A locale change may refresh generated comments, never an edited YAML draft.
        if (loaded.current === config.data && dirty) return;
        loaded.current = config.data;
        const {
            context_window_defaults: _defaults,
            image_input_defaults: _imageDefaults,
            ...configuration
        } = config.data;
        const next = dumpYaml(configuration, { header: editorHeader(t) });
        setText(next);
        setBaseline(next);
        setParseError(null);
    }, [config.data, t, dirty]);
    const busy = phase !== 'idle';

    useEffect(() => {
        if (active && !prevActive.current && canRead && !dirty && !busy) {
            config.reload({ silent: true });
        }
        prevActive.current = active;
    }, [active, busy, canRead, config.reload, dirty]);

    const summary = useMemo(() => {
        const data = config.data;
        if (!data) return [];
        const channels = data.ai?.channels || {};
        const channelNames = Object.entries(channels).map(([id, channel]) => modelChannelName(id, channel));
        const defaultId = data.ai?.default_channel;
        const tools = Array.isArray(data.tools) ? data.tools : [];
        const enabledTools = tools.filter(tool => tool.enabled).length;
        const visionState = resolveEffectiveVision(data);
        const visionOn = visionState.ready;
        const knowledgeOn = Boolean(data.knowledge?.enabled);
        return [
            { label: t('settings.defaultChannel', null, "Default AI channel"), value: defaultId ? modelChannelName(defaultId, channels[defaultId]) : '—' },
            {
                label: t('settingsBasic.aiChannelSavedList', null, "Saved channels"),
                value: `${formatNumber(channelNames.length)}${channelNames.length ? ` (${channelNames.slice(0, 4).join(', ')})` : ''}`
            },
            {
                label: t('settings.toolsEnabled', null, "Enabled tools"),
                value: `${formatNumber(enabledTools)} / ${formatNumber(tools.length)}`
            },
            {
                label: t('settings.visionLabel', null, "Vision model"),
                value: (
                    <span className="settings-overview-inline">
                        <span>{data.vision?.enabled ? (visionState.model || t('settings.editor.on')) : t('settings.editor.off')}</span>
                        <Button
                            size="small"
                            theme="borderless"
                            type="primary"
                            className="settings-overview-link"
                            onClick={() => navigate('/settings?section=models&focus=vision')}
                        >
                            {visionOn ? t('settings.editor.configure') : t('settings.editor.enable')}
                        </Button>
                    </span>
                )
            },
            {
                label: t('settings.knowledge.title', null, "Knowledge base"),
                value: (
                    <span className="settings-overview-inline">
                        <span>{knowledgeOn ? t('settings.editor.on') : t('settings.editor.off')}</span>
                        <Button
                            size="small"
                            theme="borderless"
                            type="primary"
                            className="settings-overview-link"
                            onClick={() => navigate('/settings?section=knowledge')}
                        >
                            {knowledgeOn ? t('settings.editor.configure') : t('settings.editor.enable')}
                        </Button>
                    </span>
                )
            },
            { label: 'C2', value: data.c2?.enabled ? t('settings.editor.on') : t('settings.editor.off') },
            {
                label: t('settings.editor.sources'),
                value: (
                    <span className="settings-overview-inline">
                        <span>{t('settings.editor.sourceNames')}</span>
                        <Button
                            size="small"
                            theme="borderless"
                            type="primary"
                            className="settings-overview-link"
                            onClick={() => navigate('/asm-scan?tab=resources')}
                        >
                            {t('settings.editor.go')}
                        </Button>
                    </span>
                )
            }
        ];
    }, [config.data, navigate, t]);

    const doReload = useCallback(async () => {
        setSaveError(null);
        setNotice('');
        await config.reload();
    }, [config.reload]);

    const reload = useCallback(() => {
        if (dirty) {
            confirmAction({
                title: t('settings.editor.reload'),
                content: t('settings.editor.confirmReload'),
                okText: t('common.ok'),
                onOk: doReload
            });
            return;
        }
        doReload();
    }, [doReload, dirty, t]);

    const formatEditor = () => {
        try {
            const value = parseYaml(text);
            if (!value || typeof value !== 'object' || Array.isArray(value)) {
                setParseError(new YamlError('settings.editor.mapping'));
                return;
            }
            setText(dumpYaml(value, { header: editorHeader(t) }));
            setParseError(null);
        } catch (error) {
            setParseError(error);
        }
    };

    const save = async () => {
        let parsed;
        try {
            parsed = parseYaml(text);
        } catch (error) {
            setParseError(error);
            return;
        }
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
            setParseError(new YamlError('settings.editor.mapping'));
            return;
        }
        setParseError(null);
        setSaveError(null);
        setNotice('');

        const ignored = Object.keys(parsed).filter(key => !WRITABLE_SECTIONS.includes(key));
        const payload = {};
        for (const key of WRITABLE_SECTIONS) {
            if (parsed[key] !== undefined && JSON.stringify(parsed[key]) !== JSON.stringify(config.data?.[key])) {
                payload[key] = parsed[key];
            }
        }
        if (payload.tools) payload.tools = normalizeTools(payload.tools);
        if (!Object.keys(payload).length) {
            setNotice(t('settings.editor.noChanges'));
            if (ignored.length) toastWarning(t('settings.apply.ignoredSections', { list: ignored.join(', ') }));
            return;
        }

        setPhase('saving');
        try {
            await api.put('/config', payload);
        } catch (error) {
            setPhase('idle');
            setSaveError(error);
            toastError(error, t('settings.apply.applyFailed', null, "Failed to apply configuration"));
            return;
        }

        let applyError = null;
        setPhase('applying');
        try {
            await api.post('/config/apply');
        } catch (error) {
            applyError = error;
        }
        setPhase('idle');

        if (applyError) {
            setSaveError(applyError);
            setNotice(t('settings.apply.appliedWithError', null, "Configuration saved but could not be applied. Some changes require a restart."));
            toastWarning(t('settings.apply.appliedWithError', null, "Configuration saved but could not be applied. Some changes require a restart."));
        } else {
            toastSuccess(t('settings.apply.applySuccess', null, "Configuration applied successfully!"));
        }
        if (ignored.length) {
            toastWarning(t('settings.apply.ignoredSections', { list: ignored.join(', ') }, "Ignored unsupported fields: {{list}}"));
        }
        await config.reload();
    };

    if (!canRead) {
        return <PermissionBanner permission="config:read" label={t('settings.nav.basic', null, "Basic")} />;
    }
    if (config.loading && !config.data) return <LoadingBlock rows={8} />;

    return (
        <>
            <ErrorBanner error={config.error} onRetry={reload} />
            {config.data && (
                <>
                    <SectionCard title={t('settings.overviewTitle', null, "Configuration overview")}>
                        <KeyValueList items={summary} columns={3} />
                    </SectionCard>

                    <SectionCard
                        title={t('settings.rawTitle', null, "YAML configuration")}
                        description={t('settingsDisplay.rawYamlHelp', null, "Generated from the current server configuration for viewing or bulk editing advanced options. Format and validate checks syntax; Save and apply writes supported changes and attempts to apply them.")}
                        extra={(
                            <Space>
                                <Tag color={dirty ? 'amber' : 'green'} size="small">
                                    {dirty ? t('settings.unsaved', null, "Unsaved changes") : t('settings.savedState', null, "Synced with server")}
                                </Tag>
                                <CopyButton text={text} label={t('common.copy', null, "Copy")} />
                            </Space>
                        )}
                    >
                        {notice && (
                            <Banner type="warning" bordered closeIcon={null} className="settings-yaml-notice" description={notice} />
                        )}
                        {parseError && <ErrorBanner error={parseError instanceof YamlError
                            ? parseError.localized(t)
                            : errorMessage(parseError, t('settings.editor.invalid'))} />}
                        <ErrorBanner error={saveError} onRetry={reload} />
                        <div className="settings-yaml-toolbar">
                            <Space>
                                <Button
                                    theme="solid"
                                    type="primary"
                                    icon={<IconTick />}
                                    loading={busy}
                                    disabled={!canWrite || !dirty}
                                    onClick={save}
                                >
                                    {phase === 'applying'
                                        ? t('settings.applying', null, "Applying…")
                                        : t('settings.saveAndApply', null, "Save and apply")}
                                </Button>
                                <Button onClick={formatEditor} disabled={busy}>
                                    {t('settings.formatAndValidate', null, "Format and validate")}
                                </Button>
                                <Button
                                    onClick={() => { setText(baseline); setParseError(null); setNotice(''); }}
                                    disabled={!dirty || busy}
                                >
                                    {t('toolGuard.reset', null, "Discard changes")}
                                </Button>
                                <Button icon={<IconRefresh />} onClick={reload} loading={config.loading} disabled={busy}>
                                    {t('common.refresh', null, "Refresh")}
                                </Button>
                            </Space>
                            <Hint>{t('settings.lineCount', { count: text.split('\n').length }, "Lines: {{count}}")}</Hint>
                        </div>
                        {!canWrite && (
                            <Paragraph type="tertiary" size="small" className="settings-hint">
                                {t('settings.readOnlyHint', null, "Read only. Saving requires config:write.")}
                            </Paragraph>
                        )}
                        <TextArea
                            className="settings-yaml-input"
                            value={text}
                            onChange={value => { setText(value); setNotice(''); }}
                            readOnly={!canWrite || busy}
                            spellCheck={false}
                            autosize={false}
                            rows={24}
                        />
                    </SectionCard>

                    <SectionCard title={t('settings.jsonTitle', null, "Read-only reference")}>
                        <Collapse>
                            <Collapse.Panel
                                header={t('settings.jsonPanel', null, "GET /config response (JSON)")}
                                itemKey="json"
                            >
                                <JsonViewer value={config.data} collapsed title="GET /config" />
                            </Collapse.Panel>
                        </Collapse>
                    </SectionCard>
                </>
            )}
        </>
    );
}
