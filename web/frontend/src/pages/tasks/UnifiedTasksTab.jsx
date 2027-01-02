/**
 * 全局派单总览：统一汇聚自主深度测评、批量任务队列、编排工作流与 ASM 资产测绘任务，支持跨引擎启停与一键进入专属工作台。
 */
import { useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Button, Input, Progress, Select, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { IconExternalOpen, IconPause, IconPlay, IconSearch } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { formatDateTime } from '../../lib/format';
import { useDebounced, useInterval, useResource } from '../../components/hooks';
import { DataTable, ErrorBanner, SectionCard, toastError, toastSuccess } from '../../components/ui';
import {
    TASK_KIND_META,
    TASK_STATUS_COLOR,
    isTaskRunningStatus,
    isTaskStartableStatus,
    resolveTaskWorkbenchRoute
} from '../chat/TaskDispatchCard';
import { errorProp } from './helpers';

const { Text } = Typography;

export default function UnifiedTasksTab({ rev = 0, onRefreshParent }) {
    const t = useT();
    const navigate = useNavigate();
    const { hasPermission } = useAuth();
    const [kindFilter, setKindFilter] = useState('all');
    const [statusFilter, setStatusFilter] = useState('all');
    const [keyword, setKeyword] = useState('');
    const debounced = useDebounced(keyword, 280);
    const [busyKey, setBusyKey] = useState('');

    const unified = useResource(
        () => api.get('/tasks/unified', {
            kind: kindFilter === 'all' ? undefined : kindFilter,
            status: statusFilter === 'all' ? undefined : statusFilter,
            keyword: debounced.trim() || undefined
        }),
        [kindFilter, statusFilter, debounced, rev]
    );

    const items = useMemo(
        () => (Array.isArray(unified.data?.items) ? unified.data.items : []),
        [unified.data]
    );
    const anyActive = useMemo(
        () => items.some(item => isTaskRunningStatus(item?.status)),
        [items]
    );

    useInterval(() => {
        if (anyActive) unified.reload({ silent: true });
    }, anyActive ? 5000 : 0);

    const canControlKind = kind => {
        if (kind === 'deep_assessment') return hasPermission('assessments:write');
        if (kind === 'batch_queue') return hasPermission('tasks:write');
        if (kind === 'workflow') return hasPermission('workflow:execute');
        return false;
    };

    const handleSteer = async (record, action) => {
        const key = `${record.task_kind}:${record.task_id}:${action}`;
        if (busyKey) return;
        setBusyKey(key);
        try {
            await api.post(
                `/tasks/${encodeURIComponent(record.task_kind)}/${encodeURIComponent(record.task_id)}/steer`,
                { action }
            );
            toastSuccess(action === 'start'
                ? t('taskCenter.startedToast', null, '后台任务已启动执行')
                : t('taskCenter.pausedToast', null, '后台任务已暂停'));
            unified.reload({ silent: true, force: true });
            onRefreshParent?.();
        } catch (err) {
            toastError(err, t('taskCenter.steerFailed', null, '操作后台任务失败'));
        } finally {
            setBusyKey('');
        }
    };

    const kindOptions = [
        { value: 'all', label: t('taskCenter.filterAllKinds', null, '全部任务引擎') },
        { value: 'deep_assessment', label: t('taskCenter.kindDeepAssessment', null, '自主深度测评') },
        { value: 'batch_queue', label: t('taskCenter.kindBatchQueue', null, '批量任务队列') },
        { value: 'workflow', label: t('taskCenter.kindWorkflow', null, '编排工作流') },
        { value: 'asm_scan', label: t('taskCenter.kindAsmScan', null, 'ASM 资产测绘') }
    ];

    const statusOptions = [
        { value: 'all', label: t('taskCenter.filterAllStatuses', null, '全部状态') },
        { value: 'draft', label: t('taskCenter.status_draft', null, '草稿待启动') },
        { value: 'running', label: t('taskCenter.status_running', null, '执行中') },
        { value: 'paused', label: t('taskCenter.status_paused', null, '已暂停') },
        { value: 'completed', label: t('taskCenter.status_completed', null, '已完成') },
        { value: 'failed', label: t('taskCenter.status_failed', null, '失败') }
    ];

    const columns = [
        {
            title: t('batchImportModal.queueTitle', null, '任务标题'),
            dataIndex: 'title',
            render: (value, record) => {
                const kind = record.task_kind || 'deep_assessment';
                const status = String(record.status || 'draft').toLowerCase();
                return (
                    <button
                        type="button"
                        className="task-queue-name"
                        onClick={() => navigate(resolveTaskWorkbenchRoute(kind, record.task_id, status))}
                        title={record.task_id}
                    >
                        <span className="task-unified-title-row">
                            <span className="task-queue-title">{value || record.task_id}</span>
                            {record.promoted_from_direct && (
                                <Tag size="small" color="cyan">{t('taskCenter.promotedBadge', null, '对话转入')}</Tag>
                            )}
                        </span>
                        {record.phase ? <span className="task-queue-sub">{record.phase}</span> : null}
                    </button>
                );
            }
        },
        {
            title: t('taskCenter.columnEngine', null, '执行引擎'),
            dataIndex: 'task_kind',
            width: 132,
            render: value => {
                const meta = TASK_KIND_META[value] || TASK_KIND_META.deep_assessment;
                return <Tag size="small" color={meta.color}>{t(meta.key, null, meta.fallback)}</Tag>;
            }
        },
        {
            title: t('projects.status', null, '状态'),
            dataIndex: 'status',
            width: 118,
            render: value => {
                const st = String(value || 'draft').toLowerCase();
                return (
                    <Tag size="small" color={TASK_STATUS_COLOR[st] || 'blue'} shape="circle">
                        {t(`taskCenter.status_${st}`, null, st)}
                    </Tag>
                );
            }
        },
        {
            title: t('common.progressLabel'),
            dataIndex: 'progress_done',
            width: 138,
            render: (_, record) => {
                const done = Number(record.progress_done || 0);
                const total = Number(record.progress_total || 0);
                if (total <= 0) return <Text type="tertiary" size="small">—</Text>;
                const pct = Math.min(100, Math.round((done / total) * 100));
                return (
                    <div className="task-queue-progress">
                        <Progress percent={pct} showInfo={false} size="small" />
                        <Text type="tertiary" size="small">{`${pct}% (${done}/${total})`}</Text>
                    </div>
                );
            }
        },
        {
            title: t('taskCenter.columnFindings', null, '漏洞产出'),
            dataIndex: 'total_vuln_count',
            width: 140,
            render: (_, record) => {
                const total = Number(record.total_vuln_count || 0);
                const high = Number(record.high_vuln_count || 0);
                if (!total && !high) return <Text type="tertiary" size="small">—</Text>;
                return (
                    <Tag size="small" color={high > 0 ? 'red' : 'orange'}>
                        {t('taskCenter.vulnSummary', { total, high }, `发现漏洞 ${total}（高危/严重 ${high}）`)}
                    </Tag>
                );
            }
        },
        {
            title: t('vulnerabilityMd.labelUpdated', null, '更新时间'),
            dataIndex: 'updated_at',
            width: 148,
            render: value => <Text type="tertiary" size="small">{formatDateTime(value)}</Text>
        },
        {
            title: t('common.actions', null, '操作'),
            dataIndex: 'task_id',
            width: 206,
            fixed: 'right',
            render: (_, record) => {
                const kind = record.task_kind || 'deep_assessment';
                const status = String(record.status || 'draft').toLowerCase();
                const meta = TASK_KIND_META[kind] || TASK_KIND_META.deep_assessment;
                const controllable = canControlKind(kind);
                const startable = controllable && isTaskStartableStatus(status) && kind !== 'asm_scan';
                const pausable = controllable && isTaskRunningStatus(status) && (kind === 'deep_assessment' || kind === 'batch_queue');
                return (
                    <Space spacing={4} wrap>
                        <Button
                            size="small"
                            theme="light"
                            icon={<IconExternalOpen />}
                            onClick={() => navigate(resolveTaskWorkbenchRoute(kind, record.task_id, status))}
                        >
                            {t(meta.openKey, null, meta.openFallback)}
                        </Button>
                        {startable && (
                            <Button
                                size="small"
                                theme="borderless"
                                type="primary"
                                icon={<IconPlay />}
                                loading={busyKey === `${kind}:${record.task_id}:start`}
                                onClick={() => handleSteer(record, 'start')}
                            >
                                {status === 'draft'
                                    ? t('batchQueueDetailModal.startExecute', null, '开始执行')
                                    : t('taskCenter.resumeTask', null, '继续执行')}
                            </Button>
                        )}
                        {pausable && (
                            <Button
                                size="small"
                                theme="borderless"
                                type="warning"
                                icon={<IconPause />}
                                loading={busyKey === `${kind}:${record.task_id}:pause`}
                                onClick={() => handleSteer(record, 'pause')}
                            >
                                {t('taskCenter.pauseTask', null, '暂停任务')}
                            </Button>
                        )}
                    </Space>
                );
            }
        }
    ];

    return (
        <SectionCard
            title={t('taskCenter.unifiedTabTitle', null, '全局派单总览')}
            description={t('taskCenter.unifiedTabDesc', null, '统一汇总总控派单与各专项引擎创建的后台持久化任务，可一键启停或跳转对应工作台查看完整证据。')}
            extra={<Text type="tertiary" size="small">{t('tasks.taskCount', { count: items.length }, `共 ${items.length} 个任务`)}</Text>}
        >
            <ErrorBanner error={errorProp(unified.error)} onRetry={() => unified.reload()} />
            <div className="task-toolbar">
                <Input
                    prefix={<IconSearch />}
                    value={keyword}
                    showClear
                    placeholder={t('taskCenter.searchUnifiedPlaceholder', null, '搜索任务名称或 ID')}
                    onChange={setKeyword}
                    className="task-toolbar-search"
                />
                <Select
                    value={kindFilter}
                    onChange={setKindFilter}
                    optionList={kindOptions}
                    className="task-toolbar-select"
                />
                <Select
                    value={statusFilter}
                    onChange={setStatusFilter}
                    optionList={statusOptions}
                    className="task-toolbar-select"
                />
            </div>
            <DataTable
                columns={columns}
                dataSource={items}
                rowKey={row => `${row.task_kind}:${row.task_id}`}
                loading={unified.loading}
                emptyText={t('taskCenter.emptyUnified', null, '当前暂无后台派单或持久化任务，可在对话「总控派单」模式中创建')}
            />
        </SectionCard>
    );
}
