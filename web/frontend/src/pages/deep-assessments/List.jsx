/** Deep assessment list: filtering, progress, creation, deletion, and opening the workbench. */
import { useEffect, useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { Button, Input, Progress, RadioGroup, Select, Space, Typography } from '@douyinfe/semi-ui';
import { IconDelete, IconPlus, IconRefresh, IconSearch } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { useAuth } from '../../lib/auth';
import { useDebounced, useResource } from '../../components/hooks';
import {
    PageHeader, SectionCard, DataTable, ErrorBanner, StatusTag, confirmAction, toastError, toastSuccess
} from '../../components/ui';
import { formatDateTime, formatNumber } from '../../lib/format';
import { PERM_DELETE, PERM_WRITE, canDeleteTask, countsProgress, needsReview, statusText } from './labels';
import CreateAssessmentDrawer from './CreateDrawer';

const { Text } = Typography;

const FILTER_STATUSES = [
    'draft', 'running', 'paused', 'waiting_progress', 'blocked', 'failed', 'waiting_input', 'waiting_retry',
    'recovering', 'uncertain', 'cleanup_unconfirmed', 'stopped_no_yield', 'completed', 'cancelled'
];

export default function AssessmentList({ onOpen }) {
    const t = useT();
    const { hasPermission } = useAuth();
    const [searchParams, setSearchParams] = useSearchParams();
    const [query, setQuery] = useState('');
    const [status, setStatus] = useState('');
    const [archived, setArchived] = useState(false);
    const [page, setPage] = useState(0);
    const [createOpen, setCreateOpen] = useState(false);
    const [initialProjectId, setInitialProjectId] = useState('');
    const [summaries, setSummaries] = useState({});
    const debouncedQuery = useDebounced(query, 300);

    const canWrite = hasPermission(PERM_WRITE);
    const canDelete = hasPermission(PERM_DELETE);

    useEffect(() => {
        if (searchParams.get('create') !== '1') return;
        const requestedProject = searchParams.get('project_id') || '';
        if (canWrite) {
            setInitialProjectId(requestedProject);
            setCreateOpen(true);
        }
        const next = new URLSearchParams(searchParams);
        next.delete('create');
        next.delete('project_id');
        setSearchParams(next, { replace: true });
    }, [canWrite, searchParams, setSearchParams]);

    const listQuery = useMemo(() => ({
        q: debouncedQuery,
        status,
        limit: 20,
        offset: page * 20,
        archived: archived ? 'true' : ''
    }), [debouncedQuery, status, page, archived]);

    const resource = useResource(() => api.get('/deep-assessments', listQuery), [listQuery]);
    const tasks = useMemo(() => resource.data?.tasks || [], [resource.data]);

    useEffect(() => { setPage(0); }, [debouncedQuery, status, archived]);

    // The list projection omits the objective and steps; fetch a lightweight detail with step_limit=1 per row for real progress and objective display.
    useEffect(() => {
        const pending = tasks.filter(task => !summaries[`${task.id}:${task.updated_at}`]);
        if (!pending.length) return undefined;
        let cancelled = false;
        let cursor = 0;
        const collected = {};
        const worker = async () => {
            while (!cancelled && cursor < pending.length) {
                const task = pending[cursor];
                cursor += 1;
                try {
                    const data = await api.get(`/deep-assessments/${task.id}`, { step_limit: 1 });
                    collected[`${task.id}:${task.updated_at}`] = {
                        objective: data?.task?.objective || '',
                        counts: data?.intent_counts || {},
                        total: data?.step_total ?? (data?.task?.steps || []).length
                    };
                } catch (error) {
                    collected[`${task.id}:${task.updated_at}`] = { objective: '', counts: {}, total: 0, failed: true };
                }
            }
        };
        Promise.all([worker(), worker(), worker(), worker()]).then(() => {
            if (!cancelled && Object.keys(collected).length) {
                setSummaries(prev => ({ ...prev, ...collected }));
            }
        });
        return () => { cancelled = true; };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [tasks]);

    const removeTask = task => {
        confirmAction({
            title: t('deepAssessments.delete', null, "Delete"),
            content: t('deepAssessments.deleteNamed', { name: task.name || task.id }),
            okText: t('deepAssessments.delete', null, "Delete"),
            onOk: async () => {
                try {
                    await api.del(`/deep-assessments/${task.id}`);
                    toastSuccess(t('deepAssessments.deleted', null, "Assessment deleted"));
                    await resource.reload();
                } catch (error) {
                    toastError(error, t('deepAssessments.deleteFailed', null, "Could not delete assessment"));
                }
            }
        });
    };

    const columns = [
        {
            title: t('deepAssessments.name', null, "Name"),
            dataIndex: 'name',
            width: 240,
            ellipsis: true,
            render: (value, record) => (
                <div className="assessment-list-name">
                    <Button theme="borderless" className="assessment-link" onClick={() => onOpen?.(record.id)}>
                        {value || record.id}
                    </Button>
                    <Text type="tertiary" size="small" className="assessment-ellipsis">{record.id}</Text>
                </div>
            )
        },
        {
            title: t('deepAssessments.status', null, "Status"),
            dataIndex: 'status',
            width: 130,
            render: (value, record) => (
                <Space spacing={4}>
                    <StatusTag status={value} label={statusText(t, value)} />
                    {record.archived ? <StatusTag status="archived" label={statusText(t, 'archived')} /> : null}
                    {needsReview(record) ? <StatusTag status="needs_review" label={statusText(t, 'needs_review')} /> : null}
                </Space>
            )
        },
        {
            title: t('deepAssessments.objective', null, "Objective"),
            dataIndex: 'summary',
            ellipsis: true,
            render: (value, record) => {
                const summary = summaries[`${record.id}:${record.updated_at}`];
                const text = summary?.objective || value || '—';
                return <Text ellipsis={{ showTooltip: true }} className="assessment-ellipsis">{text}</Text>;
            }
        },
        {
            title: t('deepAssessments.progress'),
            width: 190,
            align: 'left',
            render: (_, record) => {
                const summary = summaries[`${record.id}:${record.updated_at}`];
                if (!summary) return <Text type="tertiary">—</Text>;
                const progress = countsProgress(summary.counts, summary.total);
                return (
                    <div className="assessment-progress">
                        <Progress percent={progress.percent} showInfo size="small" strokeWidth={6} />
                        <Text type="tertiary" size="small">{t('deepAssessments.progressCount', { done: progress.done, total: progress.total })}</Text>
                    </div>
                );
            }
        },
        {
            title: t('deepAssessments.rounds', null, "Planning rounds"),
            dataIndex: 'rounds',
            width: 100,
            render: value => formatNumber(value || 0)
        },
        {
            title: t('deepAssessments.createdAt', null, "Created"),
            dataIndex: 'created_at',
            width: 170,
            render: value => formatDateTime(value)
        },
        {
            title: t('common.actions'),
            width: 150,
            render: (_, record) => (
                <Space spacing={4}>
                    <Button theme="borderless" size="small" onClick={() => onOpen?.(record.id)}>
                        {t('deepAssessments.open')}
                    </Button>
                    <Button
                        theme="borderless"
                        type="danger"
                        size="small"
                        icon={<IconDelete />}
                        disabled={!canDelete || !canDeleteTask(record)}
                        onClick={() => removeTask(record)}
                    >
                        {t('deepAssessments.delete', null, "Delete")}
                    </Button>
                </Space>
            )
        }
    ];

    return (
        <div className="assessment-page">
            <PageHeader
                title={t('deepAssessments.title', null, "Deep assessments")}
                description={t('deepAssessments.subtitle', null, "Explore a target over time, preserve evidence and resume across sessions.")}
                extra={[
                    <Button key="refresh" icon={<IconRefresh />} onClick={() => resource.reload()} loading={resource.loading}>
                        {t('deepAssessments.refresh', null, "Refresh")}
                    </Button>,
                    <Button key="create" icon={<IconPlus />} theme="solid" type="primary" disabled={!canWrite} onClick={() => setCreateOpen(true)}>
                        {t('deepAssessments.create', null, "New assessment")}
                    </Button>
                ]}
            />
            <ErrorBanner error={resource.error} onRetry={() => resource.reload()} />
            <SectionCard
                className="assessment-list-card"
                title={t('deepAssessments.listTitle', null, "Assessments")}
                extra={(
                    <RadioGroup
                        className="assessment-view-options"
                        aria-label={t('deepAssessments.archiveFilter', null, "Archive status")}
                        type="button"
                        value={archived ? 'archived' : 'unarchived'}
                        options={[
                            { value: 'unarchived', label: t('deepAssessments.unarchivedTasks', null, "Unarchived") },
                            { value: 'archived', label: t('deepAssessments.archivedTasks', null, "Archived") }
                        ]}
                        onChange={event => setArchived(event.target.value === 'archived')}
                    />
                )}
            >
                <div className="assessment-toolbar">
                    <Input
                        prefix={<IconSearch />}
                        value={query}
                        onChange={setQuery}
                        placeholder={t('deepAssessments.search', null, "Search assessments")}
                        style={{ width: 260 }}
                        showClear
                    />
                    <Select
                        value={status}
                        onChange={value => setStatus(value || '')}
                        optionList={[{ value: '', label: t('deepAssessments.all', null, "All statuses") }, ...FILTER_STATUSES.map(value => ({ value, label: statusText(t, value) }))]}
                        style={{ width: 160 }}
                    />
                </div>
                <DataTable
                    columns={columns}
                    dataSource={tasks}
                    rowKey="id"
                    loading={resource.loading}
                    pagination={false}
                    scroll={{ x: 1220 }}
                    emptyText={t('deepAssessments.empty', null, "No assessments yet. Create an objective to begin.")}
                />
                <div className="assessment-pager">
                    <Space>
                        <Button size="small" disabled={page === 0} onClick={() => setPage(value => Math.max(0, value - 1))}>
                            {t('deepAssessments.previous', null, "Previous")}
                        </Button>
                        <Text type="tertiary">{t('deepAssessments.page', { number: page + 1 })}</Text>
                        <Button size="small" disabled={!resource.data?.has_more} onClick={() => setPage(value => value + 1)}>
                            {t('deepAssessments.next', null, "Next")}
                        </Button>
                    </Space>
                </div>
            </SectionCard>
            <CreateAssessmentDrawer
                visible={createOpen}
                initialProjectId={initialProjectId}
                onCancel={() => { setCreateOpen(false); setInitialProjectId(''); }}
                onCreated={task => {
                    setCreateOpen(false);
                    setInitialProjectId('');
                    resource.reload();
                    if (task?.id) onOpen?.(task.id);
                }}
            />
        </div>
    );
}
