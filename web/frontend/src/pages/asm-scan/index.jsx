import { useCallback, useEffect, useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { Button, Space, Tabs } from '@douyinfe/semi-ui';
import { IconPlus, IconRefresh, IconSetting } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { useInterval, useResource } from '../../components/hooks';
import { PageHeader, StatGrid } from '../../components/ui';
import { asmApi } from './api';
import TasksTab from './TasksTab';
import ResourcesTab from './ResourcesTab';
import ContinuationsTab from './ContinuationsTab';
import CreateTaskDrawer from './CreateTaskDrawer';
import TaskDetailDrawer from './TaskDetailDrawer';
import { ImportAssetsDrawer, ImportVulnerabilitiesDrawer } from './EcosystemImportDrawers';
import './page.css';

export default function ASMScanPage() {
    const t = useT();
    const { hasPermission } = useAuth();
    const canManage = hasPermission('mcp:write');
    const canImportAssets = hasPermission('asset:write');
    const canImportVulns = hasPermission('vulnerability:write');
    const canReadProjects = hasPermission('project:read');
    const canReadRoles = hasPermission('roles:read');

    const [searchParams, setSearchParams] = useSearchParams();
    const activeTab = searchParams.get('tab') || 'tasks';
    const activeTaskId = searchParams.get('task') || '';

    const [filters, setFilters] = useState(() => ({
        provider: '',
        resourceId: '',
        projectId: searchParams.get('project_id') || '',
        status: '',
        query: '',
        page: 1,
        pageSize: 20
    }));
    const [createOpen, setCreateOpen] = useState(false);
    const [createResourceId, setCreateResourceId] = useState('');
    const [createPrefill, setCreatePrefill] = useState(null);
    const [resourceCreateSignal, setResourceCreateSignal] = useState(0);
    const [contRev, setContRev] = useState(0);
    const [importAssetsState, setImportAssetsState] = useState(null);
    const [importVulnsState, setImportVulnsState] = useState(null);
    const [projects, setProjects] = useState([]);
    const [roles, setRoles] = useState([]);

    const resourcesRes = useResource(() => asmApi.listResources(), []);
    const tasksRes = useResource(
        () => asmApi.listTasks({
            provider: filters.provider,
            resource_id: filters.resourceId,
            project_id: filters.projectId,
            status: filters.status,
            query: filters.query,
            page: filters.page,
            page_size: filters.pageSize
        }),
        [filters.provider, filters.resourceId, filters.projectId, filters.status, filters.query, filters.page, filters.pageSize]
    );

    useEffect(() => {
        if (!canReadProjects) return undefined;
        let cancelled = false;
        api.get('/projects', { limit: 500 })
            .then(res => { if (!cancelled) setProjects(Array.isArray(res?.projects) ? res.projects : []); })
            .catch(() => { if (!cancelled) setProjects([]); });
        return () => { cancelled = true; };
    }, [canReadProjects]);

    useEffect(() => {
        if (!canReadRoles) return undefined;
        let cancelled = false;
        api.get('/roles')
            .then(res => {
                if (cancelled) return;
                const mapOrList = res?.roles || res || [];
                if (Array.isArray(mapOrList)) setRoles(mapOrList);
                else if (mapOrList && typeof mapOrList === 'object') setRoles(Object.keys(mapOrList));
            })
            .catch(() => { if (!cancelled) setRoles([]); });
        return () => { cancelled = true; };
    }, [canReadRoles]);

    useEffect(() => {
        if (searchParams.get('create') !== '1') return;
        let prefill = {
            projectId: searchParams.get('project_id') || '',
            targets: '',
            name: ''
        };
        try {
        const raw = sessionStorage.getItem('csai.asm.prefill');
        if (raw) {
            sessionStorage.removeItem('csai.asm.prefill');
            const parsed = JSON.parse(raw);
            if (parsed && typeof parsed === 'object') {
                prefill = {
                    projectId: parsed.projectId || prefill.projectId,
                    targets: parsed.targets || '',
                    name: parsed.name || ''
                };
            }
        }
        } catch {
            // Ignore storage parse failures.
        }
        if (canManage) {
            setCreateResourceId('');
            setCreatePrefill(prev => (prefill.targets || !prev?.targets ? prefill : prev));
            setCreateOpen(true);
        }
        const next = new URLSearchParams(searchParams);
        next.delete('create');
        setSearchParams(next, { replace: true });
    }, [canManage, searchParams, setSearchParams]);

    const resources = useMemo(
        () => (Array.isArray(resourcesRes.data?.resources) ? resourcesRes.data.resources : []),
        [resourcesRes.data]
    );
    const tasks = Array.isArray(tasksRes.data?.tasks)
        ? tasksRes.data.tasks
        : (Array.isArray(tasksRes.data?.items) ? tasksRes.data.items : []);
    const totalTasks = Number(tasksRes.data?.total || 0);

    const hasRunningTasks = useMemo(
        () => tasks.some(t => ['running', 'submitted', 'waiting'].includes(t.status) || t.result_sync?.status === 'syncing'),
        [tasks]
    );

    useInterval(() => {
        tasksRes.reload({ silent: true });
    }, hasRunningTasks ? 8000 : null);

    const setTab = useCallback(tab => {
        const next = new URLSearchParams(searchParams);
        next.set('tab', tab);
        setSearchParams(next, { replace: true });
    }, [searchParams, setSearchParams]);

    const openAddResource = useCallback(() => {
        const next = new URLSearchParams(searchParams);
        next.set('tab', 'resources');
        next.delete('add_resource');
        setSearchParams(next, { replace: true });
        setResourceCreateSignal(n => n + 1);
    }, [searchParams, setSearchParams]);

    useEffect(() => {
        if (searchParams.get('add_resource') !== '1') return;
        openAddResource();
    }, [openAddResource, searchParams]);

    const openTaskDetail = useCallback(taskId => {
        const next = new URLSearchParams(searchParams);
        if (taskId) next.set('task', taskId);
        else next.delete('task');
        setSearchParams(next);
    }, [searchParams, setSearchParams]);

    const metrics = useMemo(() => {
        const connectedCount = resources.filter(r => r.enabled && ['connected', 'ok'].includes(String(r.status || '').toLowerCase())).length;
        const activeCount = tasks.filter(t => ['running', 'submitted', 'waiting'].includes(t.status)).length;
        const localizedItems = tasks.reduce((sum, t) => sum + Number(t.result_sync?.item_count || 0), 0);
        const ingestedAssets = tasks.reduce((sum, t) => sum + Number(t.ingested_assets || 0), 0);
        const ingestedVulns = tasks.reduce((sum, t) => sum + Number(t.ingested_vulns || 0), 0);
        const autoContCount = resources.filter(r => (r.agent_continuation?.behavior || 'auto') === 'auto').length;
        return [
            {
                id: 'resources',
                label: t('asmScan.page.metricResources', null, "Connected platforms"),
                value: resources.length,
                detail: resources.length > 0
                    ? t('asmScan.page.metricResourcesOnline', { count: connectedCount }, "{{count}} online and ready")
                    : t('asmScan.page.metricResourcesHint', null, "Supports ARL / XingRin / ScopeSentry"),
                tone: connectedCount > 0 ? 'success' : undefined,
                pressed: activeTab === 'resources',
                onClick: () => setTab('resources')
            },
            {
                id: 'tasks',
                label: t('asmScan.page.metricTasks', null, "Scan tasks"),
                value: totalTasks,
                detail: activeCount > 0
                    ? t('asmScan.page.metricTasksRunning', { count: activeCount }, "{{count}} running")
                    : t('asmScan.page.metricTasksHint', null, "Historical localized task records"),
                tone: activeCount > 0 ? 'primary' : undefined,
                pressed: activeTab === 'tasks',
                onClick: () => setTab('tasks')
            },
            {
                id: 'localized',
                label: t('asmScan.page.metricLocalized', null, "Localized results"),
                value: localizedItems,
                detail: (ingestedAssets > 0 || ingestedVulns > 0)
                    ? t('asmScan.page.metricLocalizedIngested', { assets: ingestedAssets, vulns: ingestedVulns }, "{{assets}} assets · {{vulns}} vulnerabilities ingested")
                    : t('asmScan.page.metricLocalizedHint', null, "Auto-ingested into asset and vulnerability libraries")
            },
            {
                id: 'continuations',
                label: t('asmScan.page.metricContinuations', null, "Agent continuations"),
                value: autoContCount,
                detail: t('asmScan.page.metricContinuationsHint', null, "Pi Runtime auto wake-up policy"),
                pressed: activeTab === 'continuations',
                onClick: () => setTab('continuations')
            }
        ];
    }, [activeTab, resources, tasks, totalTasks, setTab, t]);

    const refreshAll = () => {
        resourcesRes.reload();
        tasksRes.reload();
        setContRev(v => v + 1);
    };

    return (
        <div className="asm-scan-page">
            <PageHeader
                title={t('nav.asmScan', null, "ASM Scanning")}
                description={t('asmScan.page.description', null, "Manage ARL, XingRin and ScopeSentry mapping resources; results are localized automatically and ingested into the unified asset library and vulnerability library.")}
                extra={(
                    <Space>
                        <Button icon={<IconRefresh />} theme="borderless" onClick={refreshAll} loading={resourcesRes.loading || tasksRes.loading}>
                            {t('common.refresh', null, "Refresh")}
                        </Button>
                        {canManage && (
                            <Button
                                icon={<IconSetting />}
                                onClick={() => (resources.length === 0 ? openAddResource() : setTab('resources'))}
                            >
                                {resources.length === 0 ? t('asmScan.page.addResource', null, "Add resource") : t('asmScan.page.resourceConfig', null, "Resource settings")}
                            </Button>
                        )}
                        {canManage && (
                            <Button
                                theme="solid"
                                type="primary"
                                icon={<IconPlus />}
                                onClick={() => { setCreateResourceId(''); setCreatePrefill(null); setCreateOpen(true); }}
                            >
                                {t('asmScan.page.newScan', null, "New scan")}
                            </Button>
                        )}
                    </Space>
                )}
            />

            <StatGrid metrics={metrics} columns={4} />

            <Tabs
                activeKey={activeTab}
                onChange={setTab}
                type="line"
                className="asm-tabs"
                tabList={[
                    { itemKey: 'tasks', tab: t('asmScan.page.tabTasks', null, "Scan task center") },
                    { itemKey: 'resources', tab: t('asmScan.page.tabResources', { count: resources.length }, "Resources & templates ({{count}})") },
                    { itemKey: 'continuations', tab: t('asmScan.page.tabContinuations', null, "Agent async linkage records") }
                ]}
            />

            {activeTab === 'tasks' && (
                <TasksTab
                    tasksRes={tasksRes}
                    filters={filters}
                    setFilters={setFilters}
                    resources={resources}
                    projects={projects}
                    canManage={canManage}
                    canImportAssets={canImportAssets}
                    canImportVulns={canImportVulns}
                    onOpenCreate={() => { setCreateResourceId(''); setCreatePrefill(null); setCreateOpen(true); }}
                    onOpenAddResource={openAddResource}
                    onSelectTask={openTaskDetail}
                    onOpenImportAssets={(task, itemKeys) => setImportAssetsState({ task, itemKeys })}
                    onOpenImportVulns={(task, itemKeys) => setImportVulnsState({ task, itemKeys })}
                />
            )}

            {activeTab === 'resources' && (
                <ResourcesTab
                    resourcesRes={resourcesRes}
                    canManage={canManage}
                    openCreateSignal={resourceCreateSignal}
                    onSelectResourceForTask={res => {
                        setCreateResourceId(res.id);
                        setCreatePrefill(null);
                        setCreateOpen(true);
                    }}
                />
            )}

            {activeTab === 'continuations' && (
                <ContinuationsTab refreshKey={contRev} />
            )}

            <CreateTaskDrawer
                visible={createOpen}
                resources={resources}
                initialResourceId={createResourceId}
                initialPrefill={createPrefill}
                projects={projects}
                roles={roles}
                onGoAddResource={() => {
                    setCreateOpen(false);
                    setCreatePrefill(null);
                    openAddResource();
                }}
                onCancel={() => { setCreateOpen(false); setCreatePrefill(null); }}
                onCreated={created => {
                    tasksRes.reload({ silent: true });
                    setTab('tasks');
                    if (created?.local_task_id) openTaskDetail(created.local_task_id);
                }}
            />

            <TaskDetailDrawer
                visible={Boolean(activeTaskId)}
                taskId={activeTaskId}
                projects={projects}
                canManage={canManage}
                canImportAssets={canImportAssets}
                canImportVulns={canImportVulns}
                onClose={() => openTaskDetail('')}
                onOpenImportAssets={(task, itemKeys) => setImportAssetsState({ task, itemKeys })}
                onOpenImportVulns={(task, itemKeys) => setImportVulnsState({ task, itemKeys })}
                onReloadList={() => tasksRes.reload({ silent: true })}
            />

            <ImportAssetsDrawer
                visible={Boolean(importAssetsState)}
                task={importAssetsState?.task || null}
                itemKeys={importAssetsState?.itemKeys || []}
                projects={projects}
                onCancel={() => setImportAssetsState(null)}
            />

            <ImportVulnerabilitiesDrawer
                visible={Boolean(importVulnsState)}
                task={importVulnsState?.task || null}
                itemKeys={importVulnsState?.itemKeys || []}
                projects={projects}
                onCancel={() => setImportVulnsState(null)}
            />
        </div>
    );
}
