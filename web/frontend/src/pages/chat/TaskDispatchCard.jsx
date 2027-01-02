/**
 * 统一任务派单与实时操控卡片（支持草稿一键确认启动、实时进度/漏洞统计、对话内补充纠偏、一键跳转任务工作台）。
 */
import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Button, Card, Input, Progress, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { IconExternalOpen, IconPause, IconPlay, IconRefresh, IconSend } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { toastError, toastSuccess } from '../../components/ui';

const { Text } = Typography;

const KIND_META = {
    deep_assessment: { key: 'taskCenter.kindDeepAssessment', fallback: '自主深度测评', color: 'purple' },
    batch_queue: { key: 'taskCenter.kindBatchQueue', fallback: '批量任务队列', color: 'blue' },
    workflow: { key: 'taskCenter.kindWorkflow', fallback: '编排工作流', color: 'cyan' },
    asm_scan: { key: 'taskCenter.kindAsmScan', fallback: 'ASM 资产测绘', color: 'teal' }
};

const STATUS_COLOR = {
    draft: 'amber',
    paused: 'amber',
    pending: 'amber',
    running: 'blue',
    planning: 'blue',
    reviewing: 'cyan',
    waiting_progress: 'orange',
    waiting_input: 'orange',
    blocked: 'red',
    failed: 'red',
    completed: 'green',
    cancelled: 'grey'
};

export function resolveTaskWorkbenchRoute(kind, taskId) {
    const id = encodeURIComponent(String(taskId || '').trim());
    switch (kind) {
        case 'deep_assessment':
            return id ? `/deep-assessments?id=${id}` : '/deep-assessments';
        case 'batch_queue':
            return '/batch-tasks';
        case 'workflow':
            return '/workflows';
        case 'asm_scan':
            return '/asm';
        default:
            return '/deep-assessments';
    }
}

export default function TaskDispatchCard({ task: initialTask, conversationId = '', onUpdated }) {
    const t = useT();
    const navigate = useNavigate();
    const [task, setTask] = useState(initialTask || null);
    const [busyAction, setBusyAction] = useState('');
    const [guidance, setGuidance] = useState('');

    const current = task && initialTask && task.task_id === initialTask.task_id
        ? (initialTask.updated_at && task.updated_at && initialTask.updated_at > task.updated_at ? initialTask : task)
        : (initialTask || task);

    if (!current || !current.task_id) return null;

    const kind = String(current.task_kind || 'deep_assessment');
    const kindMeta = KIND_META[kind] || KIND_META.deep_assessment;
    const status = String(current.status || 'draft').toLowerCase();
    const statusColor = STATUS_COLOR[status] || 'blue';
    const isStartable = ['draft', 'paused', 'pending', 'cancelled', 'stopped_no_yield', 'waiting_progress'].includes(status);
    const isRunning = ['running', 'planning', 'reviewing'].includes(status);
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
                toastSuccess(t('taskCenter.guidanceSentToast', null, '补充方向已实时下发至任务引擎'));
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
            className="chat-task-dispatch-card"
            style={{ margin: '8px 0', background: 'var(--semi-color-fill-0)' }}
            title={(
                <Space spacing={8} wrap>
                    <Tag size="small" color={kindMeta.color}>
                        {t(kindMeta.key, null, kindMeta.fallback)}
                    </Tag>
                    <Text strong>{current.title || current.task_id}</Text>
                    <Tag size="small" color={statusColor} shape="circle">
                        {t(`taskCenter.status_${status}`, null, status)}
                    </Tag>
                    {current.promoted_from_direct && (
                        <Tag size="small" color="cyan">
                            {t('taskCenter.promotedBadge', null, '对话升级任务')}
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
                            title={t('common.refresh', null, '刷新')}
                        />
                    )}
                    <Button
                        size="small"
                        theme="light"
                        icon={<IconExternalOpen />}
                        onClick={() => navigate(resolveTaskWorkbenchRoute(kind, current.task_id))}
                    >
                        {t('taskCenter.openWorkbench', null, '进入任务工作台')}
                    </Button>
                </Space>
            )}
        >
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                {current.phase && (
                    <Text type="secondary" size="small">
                        {current.phase}
                    </Text>
                )}
                {current.draft_payload?.objective && status === 'draft' && (
                    <Text type="tertiary" size="small">
                        {`${t('deepAssessments.objective', null, '目标')}: ${String(current.draft_payload.objective).slice(0, 240)}`}
                    </Text>
                )}
                <Space spacing={12} wrap>
                    {total > 0 && (
                        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8, minWidth: 180 }}>
                            <Text type="tertiary" size="small">
                                {`${t('taskCenter.progress', null, '进度')} ${done}/${total}`}
                            </Text>
                            <Progress percent={percent} size="small" style={{ width: 100 }} />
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
                    {current.agent_profile && (
                        <Tag size="small" color="grey">{current.agent_profile}</Tag>
                    )}
                </Space>

                <Space spacing={8} wrap style={{ marginTop: 4 }}>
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
                                ? t('taskCenter.confirmAndStart', null, '确认立项并启动后台执行')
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
                        <div style={{ display: 'flex', gap: 6, flex: 1, minWidth: 240 }}>
                            <Input
                                size="small"
                                value={guidance}
                                onChange={setGuidance}
                                placeholder={t('taskCenter.guidancePlaceholder', null, '随时输入补充线索、测试重点或纠偏指令…')}
                                onEnterPress={() => guidance.trim() && steer('guidance', guidance.trim())}
                            />
                            <Button
                                size="small"
                                icon={<IconSend />}
                                disabled={!guidance.trim()}
                                loading={busyAction === 'guidance'}
                                onClick={() => steer('guidance', guidance.trim())}
                            >
                                {t('taskCenter.sendGuidance', null, '下发纠偏')}
                            </Button>
                        </div>
                    )}
                </Space>
            </div>
        </Card>
    );
}
