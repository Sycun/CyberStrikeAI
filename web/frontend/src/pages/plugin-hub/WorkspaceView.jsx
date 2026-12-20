import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import { Button, Space, Spin, Tag, Tooltip, Typography } from '@douyinfe/semi-ui';
import {
    IconBolt, IconChevronLeft, IconComment, IconExternalOpen, IconMaximize, IconMinimize, IconRefresh, IconSetting, IconTerminal
} from '@douyinfe/semi-icons';
import { useT } from '../../lib/i18n';
import { toastError } from '../../components/ui';
import { pluginApi, pluginErrorText, stateColor, stateLabel } from './api';

const { Text } = Typography;

function submitTicketForm(action, ticket, target) {
    const form = document.createElement('form');
    form.method = 'POST';
    form.action = action;
    form.target = target;
    form.style.display = 'none';
    const input = document.createElement('input');
    input.type = 'hidden';
    input.name = 'ticket';
    input.value = ticket;
    form.appendChild(input);
    document.body.appendChild(form);
    form.submit();
    form.remove();
}

export default function WorkspaceView({
    install,
    channels = [],
    canManage,
    onBack,
    onBackToChat,
    onOpenDetail,
    onOpenLLM,
    onOpenLogs
}) {
    const t = useT();
    const rawId = useId();
    const frameName = `csai-plugin-frame-${rawId.replace(/[^a-zA-Z0-9_-]/g, '')}`;
    const containerRef = useRef(null);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState('');
    const [sessionInfo, setSessionInfo] = useState(null);
    const [expanded, setExpanded] = useState(false);
    const [detail, setDetail] = useState(null);

    const connect = useCallback(async () => {
        if (!install?.id) return;
        setLoading(true);
        setError('');
        try {
            const embed = await pluginApi.issueEmbedSession(install.id);
            setSessionInfo(embed);
            requestAnimationFrame(() => {
                submitTicketForm(embed.action, embed.ticket, frameName);
            });
        } catch (err) {
            setError(pluginErrorText(t, err, t('pluginHub.embedInitFailed', null, "Failed to create plugin workspace session")));
            setLoading(false);
        }
    }, [install?.id, frameName, t]);

    useEffect(() => {
        connect();
    }, [connect]);

    useEffect(() => {
        let active = true;
        if (!install?.id) return undefined;
        pluginApi.getInstall(install.id)
            .then(data => {
                if (active) setDetail(data);
            })
            .catch(() => {
                // ignore metadata fetch failure in workspace header
            });
        return () => {
            active = false;
        };
    }, [install?.id, install?.updated_at]);

    const llmBadge = useMemo(() => {
        const declared = Boolean(detail?.llm_declared?.bindings?.length);
        if (!declared) return null;
        const binding = Array.isArray(detail?.llm_bindings) ? detail.llm_bindings[0] : null;
        if (!binding || binding.mode === 'disabled') {
            return {
                color: 'amber',
                text: t('pluginHub.llmUnboundBadge', null, "CSAI Model Unbound (Configure)")
            };
        }
        let channel = null;
        if (binding.mode === 'channel' && binding.channel_id) {
            channel = channels.find(ch => ch.id === binding.channel_id) || null;
        } else {
            channel = channels.find(ch => ch.is_default) || channels[0] || null;
        }
        if (channel) {
            const label = channel.model ? `${channel.name} · ${channel.model}` : channel.name;
            return {
                color: 'blue',
                text: t('pluginHub.llmReusedBadgeWithModel', { model: label }, "CSAI Model: {{model}}")
            };
        }
        return {
            color: 'blue',
            text: t('pluginHub.llmReusedBadge', null, "CSAI Model Active")
        };
    }, [channels, detail, t]);

    const exitFullscreenIfNeeded = async () => {
        if (document.fullscreenElement) {
            try { await document.exitFullscreen(); } catch { /* ignore */ }
        }
        setExpanded(false);
    };

    const handleBackToHub = async () => {
        await exitFullscreenIfNeeded();
        onBack?.();
    };

    const handleBackToChat = async () => {
        await exitFullscreenIfNeeded();
        onBackToChat?.();
    };

    const openStandaloneWindow = async () => {
        try {
            const embed = await pluginApi.issueEmbedSession(install.id);
            const winName = `csai-plugin-standalone-${Date.now()}`;
            window.open('about:blank', winName, 'noopener');
            submitTicketForm(embed.action, embed.ticket, winName);
        } catch (err) {
            toastError(pluginErrorText(t, err, t('pluginHub.embedInitFailed', null, "Failed to create plugin workspace session")));
        }
    };

    const toggleFullscreen = async () => {
        const el = containerRef.current;
        if (!el) return;
        if (document.fullscreenElement) {
            try { await document.exitFullscreen(); } catch { /* ignore */ }
            setExpanded(false);
            return;
        }
        if (el.requestFullscreen) {
            try {
                await el.requestFullscreen();
                setExpanded(true);
                return;
            } catch {
                // fallback to CSS overlay expand
            }
        }
        setExpanded(current => !current);
    };

    useEffect(() => {
        const onFsChange = () => {
            if (!document.fullscreenElement) setExpanded(false);
        };
        document.addEventListener('fullscreenchange', onFsChange);
        return () => document.removeEventListener('fullscreenchange', onFsChange);
    }, []);

    return (
        <div ref={containerRef} className={`cs-ph-workspace ${expanded ? 'is-expanded' : ''}`}>
            <div className="cs-ph-workspace-bar">
                <div className="cs-ph-workspace-title">
                    <Button size="small" theme="light" type="primary" icon={<IconChevronLeft />} onClick={handleBackToHub}>
                        {t('pluginHub.backToHub', null, "Back to Plugin Hub")}
                    </Button>
                    {onBackToChat && (
                        <Button size="small" theme="light" icon={<IconComment />} onClick={handleBackToChat}>
                            {t('pluginHub.backToCSAI', null, "Back to CSAI Chat")}
                        </Button>
                    )}
                    <Text strong ellipsis style={{ maxWidth: 240 }}>{install.title || install.plugin_id}</Text>
                    <Tag size="small" color={stateColor(install.observed_state)} shape="square">
                        {stateLabel(t, install.observed_state)}
                    </Tag>
                    {llmBadge && (
                        <Tooltip content={t('pluginHub.clickToConfigureLLM', null, "Click to view or switch bound CSAI model channel")}>
                            <Tag
                                size="small"
                                color={llmBadge.color}
                                prefixIcon={<IconBolt />}
                                style={{ cursor: 'pointer' }}
                                onClick={onOpenLLM || onOpenDetail}
                            >
                                {llmBadge.text}
                            </Tag>
                        </Tooltip>
                    )}
                    {sessionInfo?.origin && (
                        <Text type="tertiary" size="small" className="cs-ph-mono" ellipsis style={{ maxWidth: 220 }}>
                            {sessionInfo.origin}
                        </Text>
                    )}
                </div>
                <Space spacing={6} wrap>
                    <Tooltip content={t('pluginHub.reconnectSession', null, "Refresh / Re-establish Isolated Session")}>
                        <Button size="small" icon={<IconRefresh />} onClick={connect} loading={loading}>
                            {t('common.refresh', null, "Refresh")}
                        </Button>
                    </Tooltip>
                    <Tooltip content={t('pluginHub.openFirstPartyTip', null, "Open in a dedicated first-party window if strict cross-site cookie rules block embedding")}>
                        <Button size="small" icon={<IconExternalOpen />} onClick={openStandaloneWindow}>
                            {t('pluginHub.openStandalone', null, "New Window")}
                        </Button>
                    </Tooltip>
                    {canManage && (
                        <Button size="small" icon={<IconTerminal />} onClick={onOpenLogs}>
                            {t('pluginHub.logs', null, "Logs")}
                        </Button>
                    )}
                    <Button size="small" icon={<IconSetting />} onClick={onOpenLLM || onOpenDetail}>
                        {t('pluginHub.settingsAndDetail', null, "Details & LLM")}
                    </Button>
                    <Button
                        size="small"
                        icon={expanded ? <IconMinimize /> : <IconMaximize />}
                        onClick={toggleFullscreen}
                    >
                        {expanded ? t('pluginHub.exitFullscreen', null, "Exit Fullscreen") : t('mobile.fullscreen', null, "Fullscreen")}
                    </Button>
                </Space>
            </div>

            <div className="cs-ph-workspace-frame-wrap">
                <iframe
                    name={frameName}
                    title={install.title || install.plugin_id}
                    className="cs-ph-workspace-iframe"
                    sandbox="allow-scripts allow-same-origin allow-forms allow-downloads allow-modals allow-popups"
                    allow="clipboard-read; clipboard-write"
                    onLoad={() => setLoading(false)}
                />
                {loading && !error && (
                    <div className="cs-ph-workspace-overlay">
                        <Spin size="large" />
                        <Text type="tertiary">{t('pluginHub.connectingWorkspace', null, "Establishing isolated proxy session and loading plugin UI…")}</Text>
                    </div>
                )}
                {error && (
                    <div className="cs-ph-workspace-overlay">
                        <Text type="danger" strong>{error}</Text>
                        <Text type="tertiary" size="small">
                            {t('pluginHub.embedTroubleshooting', null, "Ensure the plugin is healthy. If strict browser cookie policies block iframe cookies, use New Window above.")}
                        </Text>
                        <Space>
                            <Button theme="solid" type="primary" onClick={connect}>{t('pluginHub.retryConnect', null, "Retry")}</Button>
                            <Button icon={<IconExternalOpen />} onClick={openStandaloneWindow}>{t('pluginHub.openStandalone', null, "New Window")}</Button>
                        </Space>
                    </div>
                )}
            </div>
        </div>
    );
}
