/**
 * 统一任务派单与实时操控卡片（支持草稿一键确认启动、实时进度/漏洞统计、对话内补充方向、按引擎精准跳转所属工作台）。
 */
import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Button, Card, Input, Progress, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { IconExternalOpen, IconPause, IconPlay, IconRefresh, IconSend } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { toastError, toastSuccess } from '../../components/ui';

const { Text } = Typography;

export const TASK_KIND_META = {
    deep_assessment: {
        key: 'taskCenter.kindDeepAssessment',
        fallback: '自主深度测评',
        openKey: 'taskCenter.openDeepAssessment',
        openFallback: '打开深度测评',
        color: 'purple'
    },
    batch_queue: {
        key: 'taskCenter.kindBatchQueue',
        fallback: '批量任务队列',
        openKey: 'taskCenter.openBatchQueue',
        openFallback: '打开批量队列',
        color: 'blue'
    },
    workflow: {
        key: 'taskCenter.kindWorkflow',
        fallback: '编排工作流',
        openKey: 'taskCenter.openWorkflow',
        openFallback: '打开工作流',
        color: 'cyan'
    },
    asm_scan: {
        key: 'taskCenter.kindAsmScan',
        fallback: 'ASM 资产测绘',
        openKey: 'taskCenter.openAsmScan',
        openFallback: '打开 ASM 扫描',
        color: 'teal'
    }
};

export const TASK_STATUS_COLOR = {
    draft: 'amber',
    paused: 'amber',
    pending: 'amber',
    queued: 'amber',
    waiting_window: 'amber',
    running: 'blue',
    planning: 'blue',
    recovering: 'blue',
    reviewing: 'cyan',
    waiting_progress: 'orange',
    waiting_input: 'orange',
    awaiting_hitl: 'orange',
    stopped_no_yield: 'orange',
    blocked: 'red',
    failed: 'red',
    completed: 'green',
    succeeded: 'green',
    cancelled: 'grey',
    unknown: 'grey'
};

export function resolveTaskWorkbenchRoute(kind, taskId, status = '') {
    const rawId = String(taskId || '').trim();
    const id = encodeURIComponent(rawId);
    const normalizedStatus = String(status || '').trim().toLowerCase();
    switch (kind) {
        case 'deep_assessment':
            return id ? `/deep-assessments?id=${id}` : '/deep-assessments';
        case 'batch_queue':
            return id ? `/tasks?id=${id}&tab=queues` : '/tasks?tab=queues';
        case 'workflow':
            if (!id) return '/workflows';
            return normalizedStatus === 'draft'
                ? `/workflows?id=${id}`
                : `/workflows?tab=runs&run=${id}`;
        case 'asm_scan':
            return id ? `/asm-scan?task=${id}` : '/asm-scan';
        default:
            return '/tasks?tab=unified';
    }
}

export function isTaskStartableStatus(status) {
    return ['draft', 'paused', 'pending', 'cancelled', 'stopped_no_yield', 'waiting_progress'].includes(String(status || '').toLowerCase());
}

export function isTaskRunningStatus(status) {
    return ['running', 'planning', 'reviewing', 'recovering'].includes(String(status || '').toLowerCase());
}

function statusAccentTone(status) {
    const s = String(status || '').toLowerCase();
    if (s === 'completed' || s === 'succeeded') return 'success';
    if (s === 'failed' || s === 'blocked') return 'danger';
    if (['running', 'planning', 'reviewing', 'recovering'].includes(s)) return 'running';
    return 'draft';
}

export default function TaskDispatchCard({ task: initialTask, conversationId = '', onUpdated }) {
    const t = useT();
    const navigate = useNavigate();
    const [task, setTask] = useState(initialTask || null);
    const [busyAction, setBusyAction] = useState('');
    const [guidance, setGuidance] = useState('');

    const current = task && initialTask && task.task_id === initialTask.task_id
        ? (initialTask.updated_at && task.updated_at && initialTask.updated_at >= task.updated_at ? initialTask : task)
        : (initialTask || task);

    if (!current || !current.task_id) return null;

    const kind = String(current.task_kind || 'deep_assessment');
    const kindMeta = TASK_KIND_META[kind] || TASK_KIND_META.deep_assessment;
    const status = String(current.status || 'draft').toLowerCase();
    const statusColor = TASK_STATUS_COLOR[status] || 'blue';
    const accent = statusAccentTone(status);
    const isStartable = isTaskStartableStatus(status);
    const isRunning = isTaskRunningStatus(status);
    const done = Number(current.progress_done || 0);
    const total = Number(current.progress_total || 0);
    const percent = total > 0 ? Math.min(100, Math.round((done / total) * 100)) : 0;

    const steer = async (action, guidanceText = '') => {
        if (busyAction) return;
        setBusyAction(action);
        try {
            const res = await api.post(
                `/tasks/${encodeURIComponent(kind)}/${encodeURIComponent(current.task_id)}/steer`,
                {
                    action,
                    guidance: guidanceText || undefined,
                    conversation_id: conversationId || undefined
                }
            );
            if (res?.task) {
                setTask(res.task);
                onUpdated?.(res.task);
            }
            if (action === 'start') {
                toastSuccess(t('taskCenter.startedToast', null, '后台任务已启动执行'));
            } else if (action === 'pause') {
                toastSuccess(t('taskCenter.pausedToast', null, '后台任务已暂停'));
            } else if (action === 'guidance') {
                setGuidance('');
                toastSuccess(t('taskCenter.guidanceSentToast', null, '补充方向已实时同步至后台任务引擎'));
            }
        } catch (err) {
            toastError(err, t('taskCenter.steerFailed', null, '操作后台任务失败'));
        } finally {
            setBusyAction('');
        }
    };

    const refreshStatus = async () => {
        if (busyAction || !conversationId) return;
        setBusyAction('refresh');
        try {
            const res = await api.get(`/conversations/${encodeURIComponent(conversationId)}/task-links`);
            const list = Array.isArray(res?.items) ? res.items : [];
            const matched = list.find(item => item.task_id === current.task_id && item.task_kind === kind);
            if (matched) {
                setTask(matched);
                onUpdated?.(matched);
            }
        } catch {
            // silent refresh fallback
        } finally {
            setBusyAction('');
        }
    };

    return (
        <Card
            bordered
            className={`chat-task-dispatch-card chat-task-dispatch-card--${accent}`}
            title={(
                <Space spacing={8} wrap>
                    <Tag size="small" color={kindMeta.color}>
                        {t(kindMeta.key, null, kindMeta.fallback)}
                    </Tag>
                    <Text strong className="chat-task-dispatch-title">{current.title || current.task_id}</Text>
                    <Tag size="small" color={statusColor} shape="circle">
                        {t(`taskCenter.status_${status}`, null, status)}
                    </Tag>
                    {current.promoted_from_direct && (
                        <Tag size="small" color="cyan">
                            {t('taskCenter.promotedBadge', null, '对话转入')}
                        </Tag>
                    )}
                </Space>
            )}
            headerExtraContent={(
                <Space spacing={6}>
                    {conversationId && (
                        <Button
                            size="small"
                            theme="borderless"
                            icon={<IconRefresh />}
                            loading={busyAction === 'refresh'}
                            onClick={refreshStatus}
                            aria-label={t('common.refresh', null, '刷新')}
                            title={t('common.refresh', null, '刷新')}
                        />
                    )}
                    <Button
                        size="small"
                        theme="light"
                        icon={<IconExternalOpen />}
                        onClick={() => navigate(resolveTaskWorkbenchRoute(kind, current.task_id, status))}
                    >
                        {t(kindMeta.openKey, null, kindMeta.openFallback)}
                    </Button>
                </Space>
            )}
        >
            <div className="chat-task-dispatch-body">
                {current.phase && (
                    <Text type="secondary" size="small" className="chat-task-dispatch-phase">
                        {current.phase}
                    </Text>
                )}
                {current.draft_payload?.objective && status === 'draft' && (
                    <Text type="tertiary" size="small" className="chat-task-dispatch-objective">
                        {`${t('deepAssessments.objective', null, '目标')}: ${String(current.draft_payload.objective).slice(0, 240)}`}
                    </Text>
                )}
                <div className="chat-task-dispatch-metrics">
                    {total > 0 && (
                        <span className="chat-task-dispatch-progress">
                            <Text type="tertiary" size="small">
                                {`${t('taskCenter.progress', null, '进度')} ${done}/${total}`}
                            </Text>
                            <Progress percent={percent} size="small" className="chat-task-dispatch-progress-bar" />
                        </span>
                    )}
                    {(Number(current.total_vuln_count) > 0 || Number(current.high_vuln_count) > 0) && (
                        <Tag size="small" color={Number(current.high_vuln_count) > 0 ? 'red' : 'orange'}>
                            {t(
                                'taskCenter.vulnSummary',
                                { total: current.total_vuln_count || 0, high: current.high_vuln_count || 0 },
                                `发现漏洞 ${current.total_vuln_count || 0}（高危/严重 ${current.high_vuln_count || 0}）`
                            )}
                        </Tag>
                    )}
                    {Number(current.pending_hitl_count) > 0 && (
                        <Tag size="small" color="orange">
                            {t('chat.pendingApprovals', { count: current.pending_hitl_count }, `待审批 ${current.pending_hitl_count}`)}
                        </Tag>
                    )}
                    {current.agent_profile && (
                        <Tag size="small" color="grey">{current.agent_profile}</Tag>
                    )}
                </div>

                <div className="chat-task-dispatch-actions">
                    {isStartable && (
                        <Button
                            size="small"
                            theme="solid"
                            type="primary"
                            icon={<IconPlay />}
                            loading={busyAction === 'start'}
                            onClick={() => steer('start')}
                        >
                            {status === 'draft'
                                ? t('taskCenter.confirmAndStart', null, '确认并启动任务')
                                : t('taskCenter.resumeTask', null, '继续执行')}
                        </Button>
                    )}
                    {isRunning && (kind === 'deep_assessment' || kind === 'batch_queue') && (
                        <Button
                            size="small"
                            type="warning"
                            theme="light"
                            icon={<IconPause />}
                            loading={busyAction === 'pause'}
                            onClick={() => steer('pause')}
                        >
                            {t('taskCenter.pauseTask', null, '暂停任务')}
                        </Button>
                    )}
                    {kind === 'deep_assessment' && status !== 'completed' && status !== 'cancelled' && (
                        <div className="chat-task-dispatch-guidance">
                            <Input
                                size="small"
                                value={guidance}
                                onChange={setGuidance}
                                placeholder={t('taskCenter.guidancePlaceholder', null, '输入补充线索、测试重点或范围调整，实时同步至后台引擎…')}
                                onEnterPress={() => guidance.trim() && steer('guidance', guidance.trim())}
                            />
                            <Button
                                size="small"
                                icon={<IconSend />}
                                disabled={!guidance.trim()}
                                loading={busyAction === 'guidance'}
                                onClick={() => steer('guidance', guidance.trim())}
                            >
                                {t('taskCenter.sendGuidance', null, '补充方向')}
                            </Button>
                        </div>
                    )}
                </div>
            </div>
        </Card>
    );
}
