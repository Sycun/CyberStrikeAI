/** 任务管理：批量任务队列列表、统计、创建与队列详情抽屉，深链接 ?id=。 */
import { useCallback, useEffect, useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import {
    Button, Input, Progress, Select, Space, Tabs, Tag, Typography
} from '@douyinfe/semi-ui';
import { IconPlus, IconRefresh, IconSearch } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { useAuth } from '../../lib/auth';
import { useDebounced, useInterval, useResource } from '../../components/hooks';
import {
    DataTable, ErrorBanner, PageHeader, SectionCard, StatGrid, confirmAction, toastError, toastSuccess
} from '../../components/ui';
import { formatDateTime } from '../../lib/format';
import QueueFormModal from './queue-form';
import QueueDetailDrawer from './queue-detail';
import LiveTasks from './live-tasks';
import {
    QUEUE_STATUS_FILTERS, agentModeLabel, errText, errorProp, queueStats, queueStatusView
} from './helpers';
import './page.css';

const { Text } = Typography;

export default function TasksPage() {
    const t = useT();
    const { hasPermission } = useAuth();
    const canWrite = hasPermission('tasks:write');
    const canDelete = hasPermission('tasks:delete');

    const [params, setParams] = useSearchParams();
    const selectedId = params.get('id') || '';
    const tab = params.get('tab') || 'queues';

    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(10);
    const [statusFilter, setStatusFilter] = useState('all');
    const [keyword, setKeyword] = useState('');
    const debounced = useDebounced(keyword, 300);
    const [createVisible, setCreateVisible] = useState(false);
    const [rev, setRev] = useState(0);

    const overview = useResource(() => api.get('/batch-tasks', { limit: 100, page: 1 }), [rev]);

    const list = useResource(() => api.get('/batch-tasks', {
        limit: pageSize,
        page,
        status: statusFilter === 'all' ? undefined : statusFilter,
        keyword: debounced.trim() || undefined
    }), [page, pageSize, statusFilter, debounced, rev]);

    const queues = Array.isArray(list.data?.queues) ? list.data.queues : [];
    const total = list.data?.total ?? 0;
    const anyRunning = useMemo(
        () => (overview.data?.queues || []).some(queue => queue.status === 'running'),
        [overview.data]
    );

    useInterval(() => {
        if (anyRunning) {
            overview.reload({ silent: true });
            list.reload({ silent: true });
        }
    }, anyRunning ? 5000 : 0);

    const navigate = useCallback((nextId, nextTab) => {
        const next = new URLSearchParams(params);
        if (nextId) next.set('id', nextId);
        else next.delete('id');
        if (nextTab) next.set('tab', nextTab);
        else next.delete('tab');
        setParams(next, { replace: Boolean(nextId) });
    }, [params, setParams]);

    useEffect(() => {
        if (tab !== 'queues' && tab !== 'live') navigate(undefined, 'queues');
    }, [tab, navigate]);

    const refresh = () => setRev(value => value + 1);

    const overviewQueues = overview.data?.queues || [];
    const overviewTotals = useMemo(() => {
        const stats = overviewQueues.map(queueStats);
        return {
            queues: overview.data?.total ?? overviewQueues.length,
            running: overviewQueues.filter(queue => queue.status === 'running').length,
            pendingTasks: stats.reduce((sum, item) => sum + item.pending, 0),
            failedTasks: stats.reduce((sum, item) => sum + item.failed, 0)
        };
    }, [overviewQueues, overview.data]);

    const startQueue = async (record) => {
        try {
            await api.post(`/batch-tasks/${record.id}/start`);
            toastSuccess(t('tasks.startedExecution'));
            refresh();
        } catch (error) {
            toastError(errText(error, t('tasks.startBatchQueueFailed')));
        }
    });

    const pauseQueue = (record) => confirmAction({
        title: t('tasks.pauseQueueTitle'),
        content: t('tasks.pauseQueueConfirm'),
        okText: t('common.confirm'),
        onOk: async () => {
            try {
                await api.post(`/batch-tasks/${record.id}/pause`);
                toastSuccess(t('tasks.statusPaused'));
                refresh();
            } catch (error) {
                toastError(errText(error, t('tasks.pauseQueueFailed')));
            }
        }
    });

    const rerunQueue = (record) => confirmAction({
        title: t('tasks.retry'),
        content: t('tasks.rerunQueueConfirm'),
        okText: t('common.confirm'),
        onOk: async () => {
            try {
                await api.post(`/batch-tasks/${record.id}/rerun`);
                toastSuccess(t('tasks.rerunStarted'));
                refresh();
            } catch (error) {
                toastError(errText(error, t('tasks.rerunQueueFailed')));
            }
        }
    });

    const deleteQueue = (record) => confirmAction({
        title: t('tasks.deleteQueue'),
        content: t('tasks.deleteQueueConfirm'),
        okText: t('common.delete'),
        onOk: async () => {
            try {
                await api.del(`/batch-tasks/${record.id}`);
                toastSuccess(t('tasks.deleteQueue'));
                if (selectedId === record.id) navigate(undefined, tab);
                refresh();
            } catch (error) {
                toastError(errText(error, t('tasks.deleteQueueFailed')));
            }
        }
    });

    const metrics = [
        { id: 'queues', label: t('tasks.batchQueueTitle'), value: overviewTotals.queues, loading: overview.loading },
        {
            id: 'running',
            label: t('tasks.runningLabel'),
            value: overviewTotals.running,
            tone: overviewTotals.running ? 'success' : undefined,
            loading: overview.loading
        },
        { id: 'pending', label: t('tasks.pendingLabel'), value: overviewTotals.pendingTasks, loading: overview.loading },
        {
            id: 'failed',
            label: t('tasks.failedLabel'),
            value: overviewTotals.failedTasks,
            tone: overviewTotals.failedTasks ? 'danger' : undefined,
            loading: overview.loading
        }
    ];

    const columns = [
        {
            title: t('batchImportModal.queueTitle'),
            dataIndex: 'title',
            render: (value, record) => {
                const view = queueStatusView(record, t);
                return (
                    <button
                        type="button"
                        className="task-queue-name"
                        onClick={() => navigate(record.id, 'queues')}
                        title={record.id}
                    >
                        <span className="task-queue-title">{value || t('tasks.batchQueueUntitled')}</span>
                        {view.sublabel ? <span className="task-queue-sub">{view.sublabel}</span> : null}
                    </button>
                );
            }
        },
        {
            title: t('projects.status'),
            dataIndex: 'status',
            width: 170,
            render: (value, record) => {
                const view = queueStatusView(record, t);
                return <Tag size="small" color={view.color}>{view.label}</Tag>;
            }
        },
        {
            title: t('tasks.progressCol'),
            dataIndex: 'progress',
            width: 190,
            render: (value, record) => {
                const stats = queueStats(record);
                return (
                    <div className="task-queue-progress">
                        <Progress percent={stats.percent} showInfo={false} size="small" />
                        <Text type="tertiary" size="small">{t('tasks.progressValue', { percent: stats.percent, done: stats.done, total: stats.total })}</Text>
                    </div>
                );
            }
        },
        {
            title: t('batchImportModal.agentMode'),
            dataIndex: 'agentMode',
            width: 150,
            render: value => <Text size="small">{agentModeLabel(value, t)}</Text>
        },
        {
            title: t('batchImportModal.scheduleMode'),
            dataIndex: 'scheduleMode',
            width: 128,
            render: (value, record) => (
                <Text size="small">
                    {value === 'cron'
                        ? t('tasks.cronExprValue', { expr: record.cronExpr || '', paused: record.scheduleEnabled === false ? t('tasks.schedulePausedSuffix') : '' })
                        : t('batchImportModal.scheduleModeManual')}
                </Text>
            )
        },
        {
            title: t('tasks.createdTimeLabel'),
            dataIndex: 'createdAt',
            width: 160,
            render: value => <Text type="tertiary" size="small">{formatDateTime(value)}</Text>
        },
        {
            title: t('agents.actions'),
            dataIndex: 'id',
            width: 250,
            render: (value, record) => (
                <Space spacing={2} wrap>
                    <Button size="small" theme="borderless" onClick={() => navigate(record.id, 'queues')}>
                        {t('projects.details')}
                    </Button>
                    {record.status === 'running' ? (
                        <Button size="small" theme="borderless" disabled={!canWrite} onClick={() => pauseQueue(record)}>
                            {t('tasks.pauseQueueBtn')}
                        </Button>
                    ) : (
                        <Button size="small" theme="borderless" disabled={!canWrite} onClick={() => startQueue(record)}>
                            {t('tasks.startExecutionBtn')}
                        </Button>
                    )}
                    <Button
                        size="small"
                        theme="borderless"
                        disabled={!canWrite || !['completed', 'cancelled'].includes(record.status)}
                        onClick={() => rerunQueue(record)}
                    >
                        {t('tasks.retry')}
                    </Button>
                    <Button size="small" theme="borderless" type="danger" disabled={!canDelete} onClick={() => deleteQueue(record)}>
                        {t('common.delete')}
                    </Button>
                </Space>
            )
        }
    ];

    return (
        <div className="task-page">
            <PageHeader
                title={t('tasks.title')}
                description={t('tasks.pageDesc')}
                extra={(
                    <Space>
                        <Button icon={<IconRefresh />} theme="borderless" loading={list.loading} onClick={refresh}>
                            {t('common.refresh')}
                        </Button>
                        <Button type="primary" icon={<IconPlus />} disabled={!canWrite} onClick={() => setCreateVisible(true)}>
                            {t('batchImportModal.title')}
                        </Button>
                    </Space>
                )}
            />

            <ErrorBanner error={errorProp(overview.error || list.error, t('common.loadFailed'))} onRetry={refresh} />
            <StatGrid metrics={metrics} columns={4} />

            <Tabs
                type="line"
                activeKey={tab}
                onChange={key => navigate(undefined, key)}
                tabList={[
                    { itemKey: 'queues', tab: t('tasks.batchQueueTitle') },
                    { itemKey: 'live', tab: t('tasks.liveTasksTab') }
                ]}
                className="task-tabs"
            />

            {tab === 'live' ? (
                <LiveTasks />
            ) : (
                <SectionCard
                    title={t('tasks.batchQueueTitle')}
                    description={t('tasks.finishedProgressHint')}
                    extra={<Text type="tertiary" size="small">{t('tasks.taskCount', { count: total })}</Text>}
                >
                    <div className="task-toolbar">
                        <Input
                            prefix={<IconSearch />}
                            value={keyword}
                            showClear
                            placeholder={t('batchImportModal.queueTitlePlaceholder')}
                            onChange={value => { setKeyword(value); setPage(1); }}
                            style={{ width: 280 }}
                        />
                        <Select
                            value={statusFilter}
                            onChange={value => { setStatusFilter(value); setPage(1); }}
                            style={{ width: 150 }}
                            optionList={QUEUE_STATUS_FILTERS.map(item => ({ value: item.value, label: t(item.labelKey) }))}
                        />
                    </div>
                    <DataTable
                        columns={columns}
                        dataSource={queues}
                        rowKey="id"
                        loading={list.loading}
                        emptyText={statusFilter !== 'all' || keyword
                            ? t('tasks.noMatchingTasks')
                            : t('tasks.noBatchQueues')}
                        pagination={{
                            currentPage: page,
                            pageSize,
                            total,
                            onPageChange: nextPage => setPage(nextPage),
                            onPageSizeChange: nextSize => { setPageSize(nextSize); setPage(1); }
                        }}
                    />
                </SectionCard>
            )}

            <QueueFormModal
                visible={createVisible}
                onCancel={() => setCreateVisible(false)}
                onCreated={payload => {
                    setCreateVisible(false);
                    refresh();
                    if (payload?.queueId) navigate(payload.queueId, 'queues');
                }}
            />

            <QueueDetailDrawer
                queueId={selectedId}
                visible={Boolean(selectedId)}
                canWrite={canWrite}
                canDelete={canDelete}
                onClose={() => navigate(undefined, tab)}
                onChanged={refresh}
            />
        </div>
    );
}
