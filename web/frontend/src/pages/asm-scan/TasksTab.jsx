import { useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Button, Input, Progress, Select, Space, Tag, Typography } from '@douyinfe/semi-ui';
import {
    IconArrowRight, IconCloudUploadStroked, IconPlus, IconSearch, IconShield, IconStop, IconSync
} from '@douyinfe/semi-icons';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { formatDateTime } from '../../lib/format';
import { DataTable, ErrorBanner, SectionCard, confirmAction, toastError, toastSuccess } from '../../components/ui';
import { asmApi, providerMeta, syncStatusMeta, taskStatusMeta } from './api';

const { Text } = Typography;

function buildProviderFilterOptions(t) {
    return [
        { value: '', label: t('asmScan.tasks.filterAllProviders', null, "All platforms") },
        { value: 'arl', label: t('asmScan.providers.arlLabel', null, "ARL / Lighthouse") },
        { value: 'xingrin', label: t('asmScan.providers.xingrinLabel', null, "XingRin") },
        { value: 'scopesentry', label: 'ScopeSentry' }
    ];
}

function buildStatusFilterOptions(t) {
    return [
        { value: '', label: t('asmScan.tasks.filterAllStatuses', null, "All task statuses") },
        { value: 'running', label: t('asmScan.status.running', null, "Scanning") },
        { value: 'submitted', label: t('asmScan.status.submitted', null, "Submitted") },
        { value: 'completed', label: t('asmScan.status.completed', null, "Completed") },
        { value: 'scheduled', label: t('asmScan.status.scheduled', null, "Scheduled") },
        { value: 'stopped', label: t('asmScan.status.stopped', null, "Stopped") },
        { value: 'failed', label: t('asmScan.status.failed', null, "Failed") }
    ];
}

export default function TasksTab({
    tasksRes, filters, setFilters, resources, projects,
    canManage, canImportAssets, canImportVulns,
    onOpenCreate, onOpenAddResource, onSelectTask, onOpenImportAssets, onOpenImportVulns
}) {
    const t = useT();
    const navigate = useNavigate();
    const { hasPermission } = useAuth();
    const canAssess = hasPermission('assessments:write');
    const [queryDraft, setQueryDraft] = useState(filters.query || '');
    const [syncingId, setSyncingId] = useState('');

    const items = Array.isArray(tasksRes.data?.tasks)
        ? tasksRes.data.tasks
        : (Array.isArray(tasksRes.data?.items) ? tasksRes.data.items : []);
    const total = Number(tasksRes.data?.total || 0);
    const providerFilterOptions = buildProviderFilterOptions(t);
    const statusFilterOptions = buildStatusFilterOptions(t);
    const resourceOptions = [
        { value: '', label: t('asmScan.tasks.filterAllResources', null, "All ASM resources") },
        ...(Array.isArray(resources) ? resources.map(r => ({ value: r.id, label: r.name })) : [])
    ];
    const projectMap = useMemo(() => {
        const m = new Map();
        (Array.isArray(projects) ? projects : []).forEach(p => { if (p?.id) m.set(p.id, p.name || p.id); });
        return m;
    }, [projects]);
    const projectOptions = useMemo(() => [
        { value: '', label: t('assets.allProjects', null, "All projects") },
        ...(Array.isArray(projects) ? projects.map(p => ({ value: p.id, label: p.name || p.id })) : [])
    ], [projects, t]);

    const quickSync = async item => {
        setSyncingId(item.id);
        try {
            await asmApi.syncTask(item.id);
            toastSuccess(t('asmScan.tasks.synced', null, "Task status synced"));
            tasksRes.reload({ silent: true });
        } catch (err) {
            toastError(err, t('asmScan.tasks.syncFailed', null, "Failed to sync task status"));
        } finally {
            setSyncingId('');
        }
    };

    const quickStop = item => {
        confirmAction({
            title: t('asmScan.tasks.confirmStop', { name: item.name || item.target }, "Stop task \"{{name}}\"?"),
            onOk: async () => {
                try {
                    await asmApi.stopTask(item.id);
                    toastSuccess(t('asmScan.tasks.stopSent', null, "Stop command sent"));
                    tasksRes.reload({ silent: true });
                } catch (err) {
                    toastError(err, t('asmScan.tasks.stopFailed', null, "Failed to stop task"));
                }
            }
        });
    };

    const columns = [
        {
            title: t('asmScan.tasks.colNameTarget', null, "Task name / Target"),
            dataIndex: 'name',
            render: (_, item) => {
                const meta = providerMeta(item.provider);
                return (
                    <div className="asm-provider-badge">
                        {meta.logo && <img src={meta.logo} alt={meta.label} className="asm-provider-logo" />}
                        <div>
                            <Space spacing={6} wrap>
                                <Text strong>{item.name || item.target || item.id}</Text>
                                {item.project_id && (
                                    <Tag size="small" color="blue">{projectMap.get(item.project_id) || item.project_id}</Tag>
                                )}
                                {item.batch_size > 1 && (
                                    <Tag size="small" color="purple">{t('asmScan.tasks.batchTag', { index: item.batch_index + 1, total: item.batch_size }, "Batch {{index}}/{{total}}")}</Tag>
                                )}
                                {item.creation_source === 'agent_mcp' && <Tag size="small" color="cyan">{t('asmScan.tasks.agentDispatched', null, "Dispatched by Agent")}</Tag>}
                            </Space>
                            <div className="asm-mono">
                                <Text type="tertiary" size="small">{item.target}</Text>
                            </div>
                        </div>
                    </div>
                );
            }
        },
        {
            title: t('asmScan.tasks.colResource', null, "Resource"),
            dataIndex: 'resource_name',
            width: 160,
            render: (_, item) => (
                <div>
                    <div><Text size="small" strong>{item.resource_name || item.resource_id}</Text></div>
                    <Text type="tertiary" size="small">{providerMeta(item.provider).label}</Text>
                </div>
            )
        },
        {
            title: t('asmScan.tasks.colProgress', null, "Scan progress"),
            dataIndex: 'status',
            width: 175,
            render: (_, item) => {
                const st = taskStatusMeta(item.status);
                return (
                    <Space vertical align="start" spacing={4} style={{ width: '100%' }}>
                        <Space spacing={6}>
                            <Tag color={st.color}>{st.label}</Tag>
                            {item.stage && <Text type="tertiary" size="small">{item.stage}</Text>}
                        </Space>
                        <Progress percent={Number(item.progress || 0)} size="small" style={{ width: 130 }} aria-label={t('asmScan.tasks.progressAria', null, "Task progress")} />
                    </Space>
                );
            }
        },
        {
            title: t('asmScan.tasks.colSync', null, "Results & ecosystem sync"),
            dataIndex: 'result_sync',
            width: 195,
            render: (sync, item) => {
                const sm = syncStatusMeta(sync?.status);
                const hasIngested = Number(item.ingested_assets || 0) > 0 || Number(item.ingested_vulns || 0) > 0;
                return (
                    <Space vertical align="start" spacing={2}>
                        <Space spacing={4} wrap>
                            <Tag color={sm.color}>{sm.label}</Tag>
                            {hasIngested && (
                                <Tag size="small" color="green">
                                    {t('asmScan.tasks.ingestedTag', { assets: item.ingested_assets || 0, vulns: item.ingested_vulns || 0 }, "{{assets}} assets / {{vulns}} vulnerabilities ingested")}
                                </Tag>
                            )}
                        </Space>
                        <Text type="tertiary" size="small">
                            {t('asmScan.tasks.syncSummary', {
                                completed: sync?.completed_types || 0,
                                total: sync?.total_types || 0,
                                count: sync?.item_count || 0
                            }, "{{completed}}/{{total}} types · {{count}} local records")}
                        </Text>
                    </Space>
                );
            }
        },
        {
            title: t('common.createdAt', null, "Created"),
            dataIndex: 'created_at',
            width: 155,
            render: v => formatDateTime(v)
        },
        {
            title: t('common.actions', null, "Actions"),
            key: 'actions',
            width: 300,
            render: (_, item) => (
                <Space wrap spacing={6}>
                    <Button size="small" type="primary" theme="light" onClick={() => onSelectTask(item.id)}>
                        {t('asmScan.tasks.viewDetails', null, "Results & details")}
                    </Button>
                    {canImportAssets && (
                        <Button
                            size="small"
                            icon={<IconCloudUploadStroked />}
                            onClick={() => onOpenImportAssets(item, [])}
                            title={t('asmScan.ecosystem.importAssetsTitle', null, "Import into unified asset library")}
                        >
                            {t('asmScan.tasks.importAssetsBtn', null, "To asset library")}
                        </Button>
                    )}
                    {canImportVulns && (
                        <Button
                            size="small"
                            icon={<IconShield />}
                            onClick={() => onOpenImportVulns(item, [])}
                            title={t('asmScan.ecosystem.importVulnsTitle', null, "Import into vulnerability management")}
                        >
                            {t('asmScan.tasks.importVulnsBtn', null, "To vulnerability library")}
                        </Button>
                    )}
                    {canAssess && item.project_id && (
                        <Button
                            size="small"
                            icon={<IconArrowRight />}
                            onClick={() => navigate(`/deep-assessments?create=1&project_id=${encodeURIComponent(item.project_id)}`)}
                            title={t('asmScan.tasks.assessTitle', null, "Start a deep assessment based on this project's assets")}
                        >
                            {t('deepAssessments.title', null, "Deep assessments")}
                        </Button>
                    )}
                    <Button
                        size="small"
                        theme="borderless"
                        icon={<IconSync />}
                        loading={syncingId === item.id}
                        onClick={() => quickSync(item)}
                        aria-label={t('asmScan.tasks.syncProgress', null, "Sync progress")}
                    />
                    {canManage && ['running', 'submitted', 'waiting'].includes(item.status) && (
                        <Button
                            size="small"
                            theme="borderless"
                            type="danger"
                            icon={<IconStop />}
                            onClick={() => quickStop(item)}
                            aria-label={t('tasks.stopTask', null, "Stop task")}
                        />
                    )}
                </Space>
            )
        }
    ];

    const hasNoResourcesAndNoTasks = !tasksRes.loading && resources.length === 0 && items.length === 0 && !filters.query && !filters.status && !filters.provider;

    return (
        <>
            <ErrorBanner error={tasksRes.error} onRetry={tasksRes.reload} />
            <SectionCard
                title={t('asmScan.tasks.listTitle', null, "Scan task list")}
                extra={<Text type="tertiary" size="small">{t('asmScan.tasks.totalTasks', { total }, "{{total}} tasks in total")}</Text>}
            >
                {hasNoResourcesAndNoTasks ? (
                    <div className="asm-empty-guide">
                        <Text strong>{t('asmScan.tasks.emptyTitle', null, "No external ASM mapping resources configured yet")}</Text>
                        <Text type="tertiary" size="small">
                            {t('asmScan.tasks.emptyHint', null, "Connect an ARL (Lighthouse), XingRin or ScopeSentry service to dispatch scans here, browse local snapshots, or let the Pi Agent automatically review them.")}
                        </Text>
                        {canManage && onOpenAddResource && (
                            <Button theme="solid" type="primary" icon={<IconPlus />} onClick={onOpenAddResource}>
                                {t('asmScan.resources.addTitle', null, "Add ASM resource")}
                            </Button>
                        )}
                    </div>
                ) : (
                    <>
                        <div className="asm-toolbar">
                            <div className="asm-filter-bar">
                                {projectOptions.length > 1 && (
                                    <Select
                                        optionList={projectOptions}
                                        value={filters.projectId || ''}
                                        onChange={val => setFilters(prev => ({ ...prev, projectId: val || '', page: 1 }))}
                                        filter
                                        style={{ width: 160 }}
                                    />
                                )}
                                <Select
                                    optionList={providerFilterOptions}
                                    value={filters.provider}
                                    onChange={val => setFilters(prev => ({ ...prev, provider: val || '', page: 1 }))}
                                    style={{ width: 145 }}
                                />
                                <Select
                                    optionList={resourceOptions}
                                    value={filters.resourceId}
                                    onChange={val => setFilters(prev => ({ ...prev, resourceId: val || '', page: 1 }))}
                                    style={{ width: 165 }}
                                />
                                <Select
                                    optionList={statusFilterOptions}
                                    value={filters.status}
                                    onChange={val => setFilters(prev => ({ ...prev, status: val || '', page: 1 }))}
                                    style={{ width: 145 }}
                                />
                                <Input
                                    prefix={<IconSearch />}
                                    value={queryDraft}
                                    onChange={setQueryDraft}
                                    onEnterPress={() => setFilters(prev => ({ ...prev, query: queryDraft.trim(), page: 1 }))}
                                    placeholder={t('asmScan.tasks.searchPlaceholder', null, "Search task name, target or task ID")}
                                    style={{ width: 240 }}
                                    showClear
                                />
                                <Button onClick={() => setFilters(prev => ({ ...prev, query: queryDraft.trim(), page: 1 }))}>
                                    {t('asmScan.common.query', null, "Query")}
                                </Button>
                            </div>
                        </div>
                        <DataTable
                            columns={columns}
                            dataSource={items}
                            loading={tasksRes.loading}
                            emptyText={t('asmScan.tasks.emptyText', null, "No matching ASM scan tasks")}
                            pagination={{
                                currentPage: filters.page,
                                pageSize: filters.pageSize,
                                total,
                                onPageChange: page => setFilters(prev => ({ ...prev, page })),
                                onPageSizeChange: pageSize => setFilters(prev => ({ ...prev, page: 1, pageSize }))
                            }}
                        />
                    </>
                )}
            </SectionCard>
        </>
    );
}
