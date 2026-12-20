import { useCallback, useEffect, useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import {
    Banner, Button, Checkbox, Input, Space, Spin, Tabs, TabPane, Tag, Tooltip, Typography
} from '@douyinfe/semi-ui';
import {
    IconApps, IconBolt, IconDelete, IconDownload, IconExternalOpen, IconPlay, IconPlus, IconRefresh,
    IconSearch, IconSetting, IconStop, IconSync, IconTerminal, IconWrench
} from '@douyinfe/semi-icons';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { queueAgentHandoff } from '../../lib/agent-handoff';
import { useInterval, useResource } from '../../components/hooks';
import {
    DataTable, ErrorBanner, PageHeader, SectionCard, StatGrid, confirmAction, toastError, toastSuccess
} from '../../components/ui';
import { formatDateTime } from '../../lib/format';
import {
    buildDriverFixPrompt, buildPluginTroubleshootPrompt, driverLabel, pluginApi, pluginErrorText, stateColor, stateLabel
} from './api';
import WorkspaceView from './WorkspaceView';
import { AddCatalogDrawer, ImportGitDrawer, PlanApprovalDrawer, PluginDetailDrawer, RuntimeProbesDrawer } from './Drawers';
import './page.css';

const { Text, Paragraph } = Typography;

export default function PluginHubPage() {
    const t = useT();
    const navigate = useNavigate();
    const { hasPermission } = useAuth();
    const canManage = hasPermission('plugins:manage');
    const canUse = hasPermission('plugins:use');
    const canUseAgent = hasPermission('chat:write') && hasPermission('agent:execute');
    const [searchParams, setSearchParams] = useSearchParams();

    const activeAppId = searchParams.get('app') || '';
    const explicitTab = searchParams.get('tab') || '';

    const [search, setSearch] = useState('');
    const [importOpen, setImportOpen] = useState(false);
    const [importInitialEntry, setImportInitialEntry] = useState(null);
    const [addCatalogOpen, setAddCatalogOpen] = useState(false);
    const [restoringCatalog, setRestoringCatalog] = useState(false);
    const [probesOpen, setProbesOpen] = useState(false);
    const [planDialog, setPlanDialog] = useState(null);
    const planResponse = planDialog?.response;
    const reviewController = planDialog?.controller;
    useEffect(() => () => reviewController?.abort(), [reviewController]);
    const [pendingInstalls, setPendingInstalls] = useState(() => new Set());
    const [detailTarget, setDetailTarget] = useState(null);
    const [activeOp, setActiveOp] = useState(null);
    const [busyInstallId, setBusyInstallId] = useState('');
    const [autoOpenTarget, setAutoOpenTarget] = useState(null);

    const installsRes = useResource(() => pluginApi.listInstalls(), []);
    const catalogRes = useResource(() => pluginApi.listCatalog(), []);
    const channelsRes = useResource(() => pluginApi.listLLMChannels(), []);
    const probesRes = useResource(() => pluginApi.probes('standard'), [], { skip: !canManage });

    const installs = Array.isArray(installsRes.data?.items) ? installsRes.data.items : [];
    const catalogItems = Array.isArray(catalogRes.data?.items) ? catalogRes.data.items : [];
    const hiddenBuiltins = Number(catalogRes.data?.hidden_builtins || 0);
    const channels = Array.isArray(channelsRes.data?.channels) ? channelsRes.data.channels : [];

    const activeTab = explicitTab || (!installsRes.loading && installs.length === 0 && catalogItems.length > 0 ? 'market' : 'installed');

    const activeApp = useMemo(
        () => installs.find(item => item.id === activeAppId) || null,
        [installs, activeAppId]
    );

    const setTab = useCallback(nextTab => {
        const next = new URLSearchParams(searchParams);
        next.set('tab', nextTab);
        next.delete('app');
        setSearchParams(next, { replace: true });
    }, [searchParams, setSearchParams]);

    const openApp = useCallback(install => {
        const next = new URLSearchParams(searchParams);
        next.set('tab', 'installed');
        next.set('app', install.id);
        setSearchParams(next);
    }, [searchParams, setSearchParams]);

    const closeApp = useCallback(() => {
        const next = new URLSearchParams(searchParams);
        next.delete('app');
        setSearchParams(next, { replace: true });
    }, [searchParams, setSearchParams]);

    const reloadAll = useCallback(() => {
        installsRes.reload({ silent: true });
        catalogRes.reload({ silent: true });
        channelsRes.reload({ silent: true });
    }, [installsRes, catalogRes, channelsRes]);

    // Poll active asynchronous operation until terminal state
    useInterval(async () => {
        if (!activeOp?.id || !canManage) return;
        try {
            const latest = await pluginApi.getOperation(activeOp.id);
            setActiveOp(latest);
            if (latest.status !== 'queued' && latest.status !== 'running') {
                await installsRes.reload({ silent: true });
                if (latest.status === 'succeeded') {
                    toastSuccess(t('pluginHub.opSucceeded', { kind: latest.kind }, "Operation {{kind}} completed"));
                } else if (latest.status === 'failed') {
                    if (autoOpenTarget?.installId === latest.install_id) {
                        setAutoOpenTarget(null);
                    }
                    toastError(t('pluginHub.opFailed', { kind: latest.kind }, "Operation {{kind}} failed; check plugin logs"));
                }
            }
        } catch {
            // keep last known status
        }
    }, activeOp && (activeOp.status === 'queued' || activeOp.status === 'running') ? 1200 : null);

    // Light background refresh when any install is transitioning or awaiting auto-open
    const hasTransitioning = Boolean(autoOpenTarget?.installId) || installs.some(i => ['installing', 'starting', 'stopping'].includes(i.observed_state));
    useInterval(() => {
        installsRes.reload({ silent: true });
    }, hasTransitioning ? 2000 : null);

    // Automatically enter the plugin workspace as soon as installation/startup becomes healthy
    useEffect(() => {
        if (!autoOpenTarget?.installId) return;
        if (activeOp && activeOp.install_id === autoOpenTarget.installId) {
            if (activeOp.status === 'failed') {
                setAutoOpenTarget(null);
                return;
            }
            if (activeOp.status === 'queued' || activeOp.status === 'running') {
                return;
            }
        }
        const readyInstall = installs.find(item => item.id === autoOpenTarget.installId);
        if (!readyInstall) return;
        if (readyInstall.observed_state === 'failed' || readyInstall.observed_state === 'degraded') {
            setAutoOpenTarget(null);
            return;
        }
        if (readyInstall.observed_state === 'healthy') {
            setAutoOpenTarget(null);
            if (canUse) {
                openApp(readyInstall);
            }
        }
    }, [activeOp, autoOpenTarget, canUse, installs, openApp]);

    const reviewCatalogPlan = async entry => {
        const pending = { entry, controller: new AbortController() };
        setPlanDialog(pending);
        try {
            const response = await pluginApi.createCatalogPlan(entry.id, { signal: pending.controller.signal });
            setPlanDialog(current => current === pending ? { response } : current);
        } catch (err) {
            if (pending.controller.signal.aborted) return;
            const error = pluginErrorText(t, err, t('pluginHub.createPlanFailed', null, "Failed to generate locked install plan"));
            setPlanDialog(current => current === pending ? { entry, error } : current);
        }
    };

    const handleCatalogInstall = async entry => {
        if (pendingInstalls.has(entry.id)) return;
        if (entry.availability !== 'plan_available') {
            setImportInitialEntry({ repository: entry.repository, revision: entry.revision || '' });
            setImportOpen(true);
            return;
        }
        setPendingInstalls(current => new Set(current).add(entry.id));
        try {
            const planRes = await pluginApi.createCatalogPlan(entry.id);
            const driverUnavailable = Boolean(planRes?.driver_probe && !planRes.driver_probe.available);
            if (!planRes?.can_confirm || driverUnavailable || !planRes?.plan?.id || !planRes?.plan_digest) {
                setPlanDialog(current => current ?? { response: planRes });
                return;
            }
            const llmDeclared = Boolean(planRes.manifest?.llm?.bindings?.length);
            const op = await pluginApi.install({
                planId: planRes.plan.id,
                planDigest: planRes.plan_digest,
                autoBindLLM: llmDeclared ? true : undefined
            });
            setActiveOp(op);
            if (canUse && op?.install_id) {
                setAutoOpenTarget({
                    installId: op.install_id,
                    pluginId: entry.id,
                    title: entry.title || entry.id
                });
            }
            toastSuccess(t(
                'pluginHub.autoInstallAndEnterQueued',
                { name: entry.title || entry.id },
                "Installing \"{{name}}\" with CSAI model settings; opening workspace when ready…"
            ));
            installsRes.reload({ silent: true });
        } catch (err) {
            toastError(pluginErrorText(t, err, t('pluginHub.createPlanFailed', null, "Failed to generate locked install plan")));
        } finally {
            setPendingInstalls(current => {
                const next = new Set(current);
                next.delete(entry.id);
                return next;
            });
        }
    };

    const confirmDeleteCatalog = entry => {
        confirmAction({
            title: t('pluginHub.confirmDeleteCatalogTitle', { name: entry.title || entry.id }, "Remove \"{name}\" from Capability Market?"),
            content: (
                <Text type="tertiary">
                    {entry.builtin
                        ? t('pluginHub.confirmHideBuiltinDesc', null, "This is a built-in curated entry. Removing it hides it from the market and you can restore it anytime via Restore Defaults; installed instances are unaffected.")
                        : t('pluginHub.confirmDeleteCustomDesc', null, "This will permanently remove the custom entry from the market without affecting installed plugin instances.")}
                </Text>
            ),
            okText: t('common.delete', null, "Delete"),
            onOk: async () => {
                try {
                    await pluginApi.deleteCatalog(entry.id);
                    toastSuccess(t('pluginHub.catalogDeleted', null, "Removed from Capability Market"));
                    catalogRes.reload({ silent: true });
                } catch (err) {
                    toastError(pluginErrorText(t, err, t('pluginHub.catalogDeleteFailed', null, "Failed to remove market entry")));
                }
            }
        });
    };

    const handleRestoreBuiltins = async () => {
        setRestoringCatalog(true);
        try {
            await pluginApi.restoreCatalog();
            toastSuccess(t('pluginHub.catalogRestored', null, "Restored all default curated entries"));
            catalogRes.reload({ silent: true });
        } catch (err) {
            toastError(pluginErrorText(t, err, t('pluginHub.catalogRestoreFailed', null, "Failed to restore default entries")));
        } finally {
            setRestoringCatalog(false);
        }
    };

    const askAgentFixDriver = useCallback(({ driver, probe, hostOS, hostArch, pluginTitle }) => {
        const prompt = buildDriverFixPrompt({
            driver,
            probe,
            hostOS: hostOS || probesRes.data?.os,
            hostArch: hostArch || probesRes.data?.arch,
            pluginTitle
        });
        queueAgentHandoff({ prompt, autoSend: true });
        setProbesOpen(false);
        setPlanDialog(null);
        toastSuccess(t('pluginHub.handoffToAgent', null, "Handed off setup task to CSAI Agent — opening Chat workspace…"));
        navigate('/chat');
    }, [navigate, probesRes.data?.arch, probesRes.data?.os, t]);

    const askAgentTroubleshootPlugin = useCallback(async install => {
        let logs = [];
        try {
            const res = await pluginApi.readLogs(install.id, 0, 50);
            logs = Array.isArray(res?.items) ? res.items : [];
        } catch {
            // proceed with error code even if log read fails
        }
        const prompt = buildPluginTroubleshootPrompt({
            install,
            logs,
            hostOS: probesRes.data?.os,
            hostArch: probesRes.data?.arch
        });
        queueAgentHandoff({ prompt, autoSend: true });
        setDetailTarget(null);
        toastSuccess(t('pluginHub.handoffTroubleshoot', null, "Handed off troubleshooting task to CSAI Agent — opening Chat workspace…"));
        navigate('/chat');
    }, [navigate, probesRes.data?.arch, probesRes.data?.os, t]);

    const runOperation = async (install, kind, extra = {}, { autoOpen = false } = {}) => {
        setBusyInstallId(install.id);
        try {
            const op = await pluginApi.operate(install.id, kind, extra);
            setActiveOp(op);
            if (autoOpen && canUse) {
                setAutoOpenTarget({
                    installId: install.id,
                    pluginId: install.plugin_id,
                    title: install.title || install.plugin_id
                });
                toastSuccess(t(
                    'pluginHub.startingAndEntering',
                    { name: install.title || install.plugin_id },
                    "Starting \"{{name}}\"; opening workspace when ready…"
                ));
            } else {
                toastSuccess(t('pluginHub.opQueued', { kind }, "Operation {{kind}} queued"));
            }
            installsRes.reload({ silent: true });
        } catch (err) {
            toastError(pluginErrorText(t, err));
        } finally {
            setBusyInstallId('');
        }
    };

    const confirmUninstall = install => {
        let purgeData = false;
        confirmAction({
            title: t('pluginHub.confirmUninstallTitle', { name: install.title || install.plugin_id }, "Uninstall plugin \"{{name}}\"?"),
            content: (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                    <Text type="tertiary">
                        {t('pluginHub.confirmUninstallDesc', null, "Stops processes/containers, revokes proxy sessions & LLM gateway tokens, and retires the isolated origin.")}
                    </Text>
                    <Checkbox onChange={e => { purgeData = Boolean(e.target.checked); }}>
                        {t('pluginHub.purgeDataOption', null, "Also delete persistent data volumes (preserved by default)")}
                    </Checkbox>
                </div>
            ),
            okText: t('pluginHub.uninstall', null, "Uninstall"),
            onOk: () => runOperation(install, 'uninstall', { purge_data: purgeData })
        });
    };

    const filteredInstalls = useMemo(() => {
        const kw = search.trim().toLowerCase();
        if (!kw) return installs;
        return installs.filter(item =>
            String(item.title || '').toLowerCase().includes(kw) ||
            String(item.plugin_id || '').toLowerCase().includes(kw) ||
            String(item.driver || '').toLowerCase().includes(kw)
        );
    }, [installs, search]);

    const filteredCatalog = useMemo(() => {
        const kw = search.trim().toLowerCase();
        if (!kw) return catalogItems;
        return catalogItems.filter(item =>
            String(item.title || '').toLowerCase().includes(kw) ||
            String(item.id || '').toLowerCase().includes(kw) ||
            String(item.summary || '').toLowerCase().includes(kw)
        );
    }, [catalogItems, search]);

    const healthyCount = installs.filter(i => i.observed_state === 'healthy').length;
    const probes = probesRes.data?.drivers || {};
    const readyDrivers = Object.entries(probes).filter(([, p]) => p?.available).map(([k]) => k);

    // Render embedded full-area workspace when an app is open
    if (activeAppId && activeApp) {
        return (
            <div className="cs-ph-root">
                <WorkspaceView
                    install={activeApp}
                    channels={channels}
                    canManage={canManage}
                    onBack={closeApp}
                    onBackToChat={() => navigate('/chat')}
                    onOpenDetail={() => setDetailTarget({ id: activeApp.id, tab: 'overview' })}
                    onOpenLLM={() => setDetailTarget({ id: activeApp.id, tab: 'llm' })}
                    onOpenLogs={() => setDetailTarget({ id: activeApp.id, tab: 'logs' })}
                />
                <PluginDetailDrawer
                    installId={detailTarget?.id}
                    initialTab={detailTarget?.tab}
                    visible={Boolean(detailTarget)}
                    canManage={canManage}
                    canUseAgent={canUseAgent}
                    channels={channels}
                    onCancel={() => setDetailTarget(null)}
                    onRestartRequested={item => runOperation(item, 'restart')}
                    onAskAgentTroubleshoot={askAgentTroubleshootPlugin}
                    onChanged={reloadAll}
                />
            </div>
        );
    }

    const installColumns = [
        {
            title: t('pluginHub.pluginTitle', null, "Plugin App"),
            dataIndex: 'title',
            render: (value, record) => (
                <Space vertical spacing={2} align="start">
                    <Space spacing={6}>
                        <Text strong>{value || record.plugin_id}</Text>
                        <Tag size="small" color="grey">{record.plugin_id}</Tag>
                    </Space>
                    {record.last_error_code && (
                        <Text type="danger" size="small">
                            {pluginErrorText(t, record.last_error_code, record.last_error_code)}
                        </Text>
                    )}
                </Space>
            )
        },
        {
            title: t('pluginHub.observedState', null, "State"),
            dataIndex: 'observed_state',
            width: 130,
            render: value => <Tag color={stateColor(value)} shape="square">{stateLabel(t, value)}</Tag>
        },
        {
            title: t('pluginHub.driver', null, "Driver"),
            dataIndex: 'driver',
            width: 160,
            render: value => driverLabel(t, value)
        },
        {
            title: t('pluginHub.updatedAt', null, "Updated"),
            dataIndex: 'updated_at',
            width: 170,
            render: value => formatDateTime(value)
        },
        {
            title: t('common.actions', null, "Actions"),
            width: 320,
            render: (_, record) => {
                const isRunning = record.observed_state === 'healthy';
                const isBusy = busyInstallId === record.id || ['installing', 'starting', 'stopping'].includes(record.observed_state);
                return (
                    <Space spacing={4} wrap>
                        {canUse && isRunning && (
                            <Button
                                size="small"
                                theme="solid"
                                type="primary"
                                icon={<IconExternalOpen />}
                                onClick={() => openApp(record)}
                            >
                                {t('pluginHub.openWorkspace', null, "Open App")}
                            </Button>
                        )}
                        {canManage && !isRunning && (
                            <Button
                                size="small"
                                theme="solid"
                                type="primary"
                                icon={<IconPlay />}
                                loading={isBusy}
                                onClick={() => runOperation(record, 'start', {}, { autoOpen: canUse })}
                            >
                                {record.observed_state === 'failed'
                                    ? t('pluginHub.retryInstallOrStart', null, "Retry Install / Start")
                                    : t('pluginHub.startAndOpen', null, "Start & Enter")}
                            </Button>
                        )}
                        {canUseAgent && (record.observed_state === 'failed' || record.observed_state === 'degraded') && (
                            <Button
                                size="small"
                                theme="light"
                                type="warning"
                                icon={<IconBolt />}
                                onClick={() => askAgentTroubleshootPlugin(record)}
                            >
                                {t('pluginHub.agentFixBtn', null, "Agent Fix")}
                            </Button>
                        )}
                        {canManage && isRunning && (
                            <>
                                <Tooltip content={t('pluginHub.restart', null, "Restart")}>
                                    <Button size="small" icon={<IconSync />} loading={isBusy} onClick={() => runOperation(record, 'restart')} />
                                </Tooltip>
                                <Tooltip content={t('pluginHub.stop', null, "Stop")}>
                                    <Button size="small" icon={<IconStop />} loading={isBusy} onClick={() => runOperation(record, 'stop')} />
                                </Tooltip>
                            </>
                        )}
                        {canManage && (
                            <Tooltip content={t('pluginHub.logs', null, "Logs")}>
                                <Button size="small" theme="borderless" icon={<IconTerminal />} onClick={() => setDetailTarget({ id: record.id, tab: 'logs' })} />
                            </Tooltip>
                        )}
                        <Tooltip content={t('pluginHub.settingsAndDetail', null, "Details & LLM")}>
                            <Button size="small" theme="borderless" icon={<IconSetting />} onClick={() => setDetailTarget({ id: record.id, tab: 'llm' })} />
                        </Tooltip>
                        {canManage && (
                            <Tooltip content={t('pluginHub.uninstall', null, "Uninstall")}>
                                <Button size="small" theme="borderless" type="danger" icon={<IconDelete />} onClick={() => confirmUninstall(record)} />
                            </Tooltip>
                        )}
                    </Space>
                );
            }
        }
    ];

    return (
        <div className="cs-ph-root">
            <PageHeader
                title={t('pluginHub.title', null, "Plugin Capability Platform")}
                description={t('pluginHub.subtitle', null, "Install standalone security & red-team WebUI projects on demand while keeping upstream repos isolated, embedded inside CSAI with unified LLM gateway reuse.")}
                extra={
                    <Space wrap>
                        {canManage && (
                            <Button icon={<IconWrench />} onClick={() => setProbesOpen(true)}>
                                {t('pluginHub.runtimeProbes', null, "Runtime Probes")}
                            </Button>
                        )}
                        {canManage && (
                            <Button theme="solid" type="primary" icon={<IconPlus />} onClick={() => setImportOpen(true)}>
                                {t('pluginHub.importGit', null, "Import Git Repo")}
                            </Button>
                        )}
                        <Button icon={<IconRefresh />} onClick={reloadAll} loading={installsRes.loading || catalogRes.loading}>
                            {t('common.refresh', null, "Refresh")}
                        </Button>
                    </Space>
                }
            />

            <StatGrid
                columns={4}
                metrics={[
                    {
                        id: 'installed',
                        label: t('pluginHub.statInstalled', null, "Installed Plugins"),
                        value: installs.length,
                        icon: <IconApps />,
                        onClick: () => setTab('installed')
                    },
                    {
                        id: 'healthy',
                        label: t('pluginHub.statRunning', null, "Running Apps"),
                        value: healthyCount,
                        tone: healthyCount > 0 ? 'success' : undefined,
                        icon: <IconPlay />,
                        onClick: () => setTab('installed')
                    },
                    {
                        id: 'catalog',
                        label: t('pluginHub.statCatalog', null, "Market Catalog"),
                        value: catalogItems.length,
                        icon: <IconDownload />,
                        onClick: () => setTab('market')
                    },
                    {
                        id: 'drivers',
                        label: t('pluginHub.statDrivers', null, "Available Drivers"),
                        value: canManage ? (readyDrivers.length ? readyDrivers.join(' / ') : '—') : '—',
                        detail: probesRes.data ? `${probesRes.data.os}/${probesRes.data.arch}` : undefined,
                        icon: <IconBolt />,
                        onClick: canManage ? () => setProbesOpen(true) : undefined
                    }
                ]}
            />

            {autoOpenTarget ? (
                <Banner
                    type="info"
                    bordered
                    onClose={() => setAutoOpenTarget(null)}
                    description={
                        <Space wrap>
                            <Spin size="small" />
                            <Text strong>
                                {t(
                                    'pluginHub.autoOpeningBanner',
                                    { name: autoOpenTarget.title },
                                    "Preparing \"{{name}}\" with CSAI model gateway settings; workspace will open automatically once healthy…"
                                )}
                            </Text>
                            {canManage && autoOpenTarget.installId && (
                                <Button size="small" theme="light" icon={<IconTerminal />} onClick={() => setDetailTarget({ id: autoOpenTarget.installId, tab: 'logs' })}>
                                    {t('pluginHub.viewLogs', null, "View Logs")}
                                </Button>
                            )}
                            <Button size="small" theme="borderless" onClick={() => setAutoOpenTarget(null)}>
                                {t('pluginHub.cancelAutoEnter', null, "Stay Here")}
                            </Button>
                        </Space>
                    }
                />
            ) : activeOp && (
                <Banner
                    type={activeOp.status === 'failed' ? 'danger' : activeOp.status === 'succeeded' ? 'success' : 'info'}
                    bordered
                    onClose={() => setActiveOp(null)}
                    description={
                        <Space wrap>
                            <Text strong>{t('pluginHub.latestOperation', null, "Latest Operation")}: {activeOp.kind}</Text>
                            <Tag size="small" color={activeOp.status === 'succeeded' ? 'green' : activeOp.status === 'failed' ? 'red' : 'blue'}>
                                {activeOp.status}
                            </Tag>
                            {canManage && activeOp.install_id && (
                                <Button size="small" theme="borderless" onClick={() => setDetailTarget({ id: activeOp.install_id, tab: 'logs' })}>
                                    {t('pluginHub.viewLogs', null, "View Logs")}
                                </Button>
                            )}
                        </Space>
                    }
                />
            )}

            <SectionCard>
                <ErrorBanner error={installsRes.error || catalogRes.error} onRetry={reloadAll} />
                <Tabs
                    activeKey={activeTab}
                    onChange={setTab}
                    tabBarExtraContent={
                        <Input
                            prefix={<IconSearch />}
                            value={search}
                            onChange={setSearch}
                            placeholder={t('pluginHub.searchPlaceholder', null, "Search plugin name or summary")}
                            style={{ width: 260 }}
                            showClear
                        />
                    }
                >
                    <TabPane tab={`${t('pluginHub.tabInstalled', null, "Installed Apps")} (${installs.length})`} itemKey="installed">
                        <div style={{ marginTop: 12 }}>
                            <DataTable
                                columns={installColumns}
                                dataSource={filteredInstalls}
                                loading={installsRes.loading}
                                emptyText={t('pluginHub.emptyInstalled', null, "No plugins installed yet. Switch to Capability Market to install one or import a Git repository.")}
                            />
                        </div>
                    </TabPane>

                    <TabPane tab={`${t('pluginHub.marketTitle', null, "Capability Market")} (${catalogItems.length})`} itemKey="market">
                        {canManage && (
                            <Space style={{ justifyContent: 'space-between', width: '100%', marginTop: 12 }} wrap>
                                <Text type="tertiary" size="small">
                                    {t('pluginHub.marketManageHint', null, "Add custom open-source repositories or delete/hide market entries freely; installed plugins are not affected.")}
                                </Text>
                                <Space wrap>
                                    {hiddenBuiltins > 0 && (
                                        <Button size="small" icon={<IconRefresh />} loading={restoringCatalog} onClick={handleRestoreBuiltins}>
                                            {t('pluginHub.restoreBuiltins', { count: hiddenBuiltins }, "Restore Defaults ({count})")}
                                        </Button>
                                    )}
                                    <Button size="small" theme="solid" type="primary" icon={<IconPlus />} onClick={() => setAddCatalogOpen(true)}>
                                        {t('pluginHub.addCatalogBtn', null, "Add Market Plugin")}
                                    </Button>
                                </Space>
                            </Space>
                        )}
                        <div className="cs-ph-catalog-grid" style={{ marginTop: 14 }}>
                            {filteredCatalog.length === 0 ? (
                                <Text type="tertiary" style={{ padding: '16px 0' }}>
                                    {t('pluginHub.emptyMarket', null, "No matching plugins in the market. Click Add Market Plugin to register one.")}
                                </Text>
                            ) : filteredCatalog.map(entry => {
                                const existing = installs.find(i => i.plugin_id === entry.id);
                                const oneClick = entry.availability === 'plan_available';
                                const isReviewing = Boolean(reviewController && planDialog.entry.id === entry.id);
                                const reviewLabel = isReviewing
                                    ? t('pluginHub.preparingReview', null, "Preparing install plan…")
                                    : t('pluginHub.reviewPlanTooltip', null, "Review install plan & SHA-256 digest");
                                const isAutoInstalling = pendingInstalls.has(entry.id) ||
                                    autoOpenTarget?.pluginId === entry.id ||
                                    Boolean(existing && (busyInstallId === existing.id || ['installing', 'starting'].includes(existing.observed_state)));
                                return (
                                    <div key={entry.id} className="cs-ph-card">
                                        <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                                            <div className="cs-ph-card-head">
                                                <div>
                                                    <Space spacing={6}>
                                                        <Text strong size="normal">{entry.title}</Text>
                                                        {!entry.builtin && (
                                                            <Tag size="small" color="violet">{t('pluginHub.catalogCustomBadge', null, "Custom")}</Tag>
                                                        )}
                                                    </Space>
                                                    <div>
                                                        <Text type="tertiary" size="small" className="cs-ph-mono">{entry.id}</Text>
                                                    </div>
                                                </div>
                                                <Tag size="small" color={oneClick ? 'green' : 'blue'}>
                                                    {oneClick
                                                        ? t('pluginHub.catalogOneClick', null, "One-click Install")
                                                        : t('pluginHub.catalogInspectOnly', null, "Inspect & Import")}
                                                </Tag>
                                            </div>
                                            <Paragraph type="tertiary" size="small" style={{ margin: 0 }}>
                                                {entry.summary || t('pluginHub.noSummary', null, "No summary")}
                                            </Paragraph>
                                            <div className="cs-ph-card-meta">
                                                <a href={entry.repository} target="_blank" rel="noreferrer" style={{ fontSize: 12 }}>
                                                    {entry.repository.replace('https://github.com/', 'github.com/')}
                                                </a>
                                            </div>
                                        </div>
                                        <div className="cs-ph-card-footer">
                                            {existing ? (
                                                <Tag color={stateColor(existing.observed_state)}>
                                                    {t('pluginHub.installedBadge', null, "Installed")} · {stateLabel(t, existing.observed_state)}
                                                </Tag>
                                            ) : (
                                                <Text type="tertiary" size="small">{t('pluginHub.externalRepoHint', null, "Source stays in upstream repo")}</Text>
                                            )}
                                            <Space spacing={6}>
                                                {canManage && (
                                                    <Tooltip content={entry.builtin ? t('pluginHub.hideBuiltinTooltip', null, "Hide from market") : t('common.delete', null, "Delete")}>
                                                        <Button
                                                            size="small"
                                                            theme="borderless"
                                                            type="danger"
                                                            icon={<IconDelete />}
                                                            onClick={() => confirmDeleteCatalog(entry)}
                                                        />
                                                    </Tooltip>
                                                )}
                                                {!existing && canManage && oneClick && (
                                                    <Tooltip content={reviewLabel}>
                                                        <Button
                                                            size="small"
                                                            theme="borderless"
                                                            icon={<IconSetting />}
                                                            aria-label={reviewLabel}
                                                            aria-busy={isReviewing}
                                                            loading={isReviewing}
                                                            disabled={isAutoInstalling}
                                                            onClick={() => reviewCatalogPlan(entry)}
                                                        />
                                                    </Tooltip>
                                                )}
                                                {existing && canUse && existing.observed_state === 'healthy' && (
                                                    <Button size="small" theme="solid" type="primary" icon={<IconExternalOpen />} onClick={() => openApp(existing)}>
                                                        {t('pluginHub.openWorkspace', null, "Open App")}
                                                    </Button>
                                                )}
                                                {existing && canManage && existing.observed_state !== 'healthy' && (
                                                    <Button
                                                        size="small"
                                                        theme="solid"
                                                        type="primary"
                                                        icon={<IconPlay />}
                                                        loading={isAutoInstalling}
                                                        onClick={() => runOperation(existing, 'start', {}, { autoOpen: canUse })}
                                                    >
                                                        {isAutoInstalling
                                                            ? t('pluginHub.installingAndEnteringBtn', null, "Installing…")
                                                            : t('pluginHub.startAndOpen', null, "Start & Enter")}
                                                    </Button>
                                                )}
                                                {!existing && canManage && (
                                                    <Button
                                                        size="small"
                                                        theme={oneClick ? 'solid' : 'light'}
                                                        type="primary"
                                                        icon={<IconDownload />}
                                                        disabled={isReviewing}
                                                        loading={isAutoInstalling}
                                                        onClick={() => handleCatalogInstall(entry)}
                                                    >
                                                        {isAutoInstalling
                                                            ? t('pluginHub.installingAndEnteringBtn', null, "Installing…")
                                                            : oneClick
                                                                ? t('pluginHub.oneClickInstallAndOpen', null, "Install & Enter")
                                                                : t('pluginHub.inspectAndImport', null, "Inspect & Import")}
                                                    </Button>
                                                )}
                                            </Space>
                                        </div>
                                    </div>
                                );
                            })}
                        </div>
                    </TabPane>
                </Tabs>
            </SectionCard>

            <AddCatalogDrawer
                visible={addCatalogOpen}
                onCancel={() => setAddCatalogOpen(false)}
                onSaved={() => {
                    setAddCatalogOpen(false);
                    catalogRes.reload({ silent: true });
                }}
            />

            <ImportGitDrawer
                visible={importOpen}
                initialEntry={importInitialEntry}
                onCancel={() => {
                    setImportOpen(false);
                    setImportInitialEntry(null);
                }}
                onCatalogSaved={() => catalogRes.reload({ silent: true })}
                onPlanReady={res => {
                    setImportOpen(false);
                    setImportInitialEntry(null);
                    setPlanDialog({ response: res });
                }}
            />

            <PlanApprovalDrawer
                planResponse={planResponse}
                reviewEntry={planDialog?.entry}
                reviewError={planDialog?.error}
                onRetry={() => reviewCatalogPlan(planDialog.entry)}
                channels={channels}
                visible={Boolean(planDialog)}
                canUseAgent={canUseAgent}
                onCancel={() => setPlanDialog(null)}
                onAskAgentDriverFix={askAgentFixDriver}
                onConfirmed={op => {
                    const title = planResponse?.manifest?.metadata?.title || planResponse?.manifest?.metadata?.id || op?.install_id;
                    const pluginId = planResponse?.manifest?.metadata?.id || '';
                    setPlanDialog(null);
                    setActiveOp(op);
                    if (canUse && op?.install_id) {
                        setAutoOpenTarget({ installId: op.install_id, pluginId, title });
                    } else {
                        setTab('installed');
                    }
                    installsRes.reload({ silent: true });
                }}
            />

            <PluginDetailDrawer
                installId={detailTarget?.id}
                initialTab={detailTarget?.tab}
                visible={Boolean(detailTarget)}
                canManage={canManage}
                canUseAgent={canUseAgent}
                channels={channels}
                onCancel={() => setDetailTarget(null)}
                onRestartRequested={item => runOperation(item, 'restart')}
                onAskAgentTroubleshoot={askAgentTroubleshootPlugin}
                onChanged={reloadAll}
            />

            <RuntimeProbesDrawer
                visible={probesOpen}
                canUseAgent={canUseAgent}
                onCancel={() => setProbesOpen(false)}
                onAskAgentDriverFix={askAgentFixDriver}
            />
        </div>
    );
}
