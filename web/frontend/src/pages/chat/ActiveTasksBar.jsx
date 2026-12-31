import { useMemo } from 'react';
import { Button, Tag } from '@douyinfe/semi-ui';
import { formatTime } from '../../lib/format';
import { useI18n } from '../../lib/i18n';
import { AnimatePresence, DURATION, SPRING_PANEL, motion } from '../../lib/motion';

export const FINAL_TASK_STATUSES = new Set([
    'failed',
    'timeout',
    'cancelled',
    'completed',
    'cleanup_unconfirmed'
]);

const TASK_STATUS_META = {
    running: { key: 'tasks.statusRunning', fallback: '执行中', color: 'blue' },
    cancelling: { key: 'tasks.statusCancelling', fallback: '取消中', color: 'amber' },
    cleaning: { key: 'tasks.statusCleaning', fallback: '清理中', color: 'amber' },
    cleanup_failed: { key: 'tasks.statusCleanupFailed', fallback: '清理异常（自动重试）', color: 'orange' },
    cleanup_unconfirmed: { key: 'tasks.statusCleanupUnconfirmed', fallback: '远端停止状态待确认', color: 'amber' },
    failed: { key: 'tasks.statusFailed', fallback: '执行失败', color: 'red' },
    timeout: { key: 'tasks.statusTimeout', fallback: '执行超时', color: 'red' },
    cancelled: { key: 'tasks.statusCancelled', fallback: '已取消', color: 'grey' },
    completed: { key: 'tasks.statusCompleted', fallback: '已完成', color: 'green' }
};

function sortActiveTasks(tasks) {
    return (Array.isArray(tasks) ? tasks : [])
        .filter(Boolean)
        .slice()
        .sort((a, b) => {
            const aParsed = Date.parse(a?.startedAt || '');
            const bParsed = Date.parse(b?.startedAt || '');
            const aTime = Number.isFinite(aParsed) ? aParsed : Number.MAX_SAFE_INTEGER;
            const bTime = Number.isFinite(bParsed) ? bParsed : Number.MAX_SAFE_INTEGER;
            if (aTime !== bTime) return aTime - bTime;
            const convDiff = String(a?.conversationId || '').localeCompare(String(b?.conversationId || ''));
            if (convDiff !== 0) return convDiff;
            return String(a?.runId || '').localeCompare(String(b?.runId || ''));
        });
}

function resolveTaskTitle(task, currentConversationId, currentConversationTitle, t) {
    const taskConvId = String(task?.conversationId || '').trim();
    if (taskConvId && taskConvId === currentConversationId && String(currentConversationTitle || '').trim()) {
        return String(currentConversationTitle).trim();
    }
    const title = String(task?.title || '').trim();
    if (title) return title;
    const message = String(task?.message || '').trim();
    if (message) return message;
    return t('tasks.unnamedTask', null, '未命名任务');
}

export default function ActiveTasksBar({
    tasks,
    currentConversationId = '',
    currentConversationTitle = '',
    canStop = false,
    stoppingIds,
    onSelect,
    onStop
}) {
    const { lang, t } = useI18n();
    const sortedTasks = useMemo(() => sortActiveTasks(tasks), [tasks]);

    if (!sortedTasks.length) return null;

    return (
        <div
            className="chat-active-tasks"
            role="region"
            aria-label={t('dashboard.runningTasks', null, '运行中任务')}
        >
            <AnimatePresence initial={false}>
                {sortedTasks.map((task, index) => {
                    const taskConvId = String(task?.conversationId || '').trim();
                    const statusKey = String(task?.status || 'running').toLowerCase();
                    const statusMeta = TASK_STATUS_META[statusKey] || TASK_STATUS_META.running;
                    const statusLabel = t(statusMeta.key, null, statusMeta.fallback);
                    const isFinal = FINAL_TASK_STATUSES.has(statusKey);
                    const isCancelling = statusKey === 'cancelling' || Boolean(taskConvId && stoppingIds?.has(taskConvId));
                    const isCurrent = Boolean(taskConvId && taskConvId === currentConversationId);
                    const displayTitle = resolveTaskTitle(task, currentConversationId, currentConversationTitle, t);
                    const formattedTime = formatTime(task?.startedAt, lang);
                    const timeLabel = formattedTime === '—' ? '' : formattedTime;
                    const viewHint = taskConvId
                        ? `${t('tasks.viewConversation', null, '查看对话')}：${displayTitle}`
                        : displayTitle;

                    return (
                        <motion.div
                            layout="position"
                            initial={{ opacity: 0, y: -4, scale: 0.98 }}
                            animate={{ opacity: 1, y: 0, scale: 1 }}
                            exit={{ opacity: 0, scale: 0.96, transition: { duration: DURATION.fast } }}
                            transition={SPRING_PANEL}
                            key={task?.runId || `${taskConvId || 'task'}-${index}`}
                            className={`chat-active-task${isCurrent ? ' is-current' : ''}${taskConvId ? ' is-clickable' : ''}`}
                            data-conversation-id={taskConvId || undefined}
                            onClick={event => {
                                if (!taskConvId) return;
                                if (event.target.closest('.chat-active-task-stop') || event.target.closest('.chat-active-task-main')) {
                                    return;
                                }
                                onSelect?.(taskConvId);
                            }}
                        >
                            <button
                                type="button"
                                className="chat-active-task-main"
                                disabled={!taskConvId}
                                title={viewHint}
                                onClick={() => taskConvId && onSelect?.(taskConvId)}
                            >
                                <Tag
                                    size="small"
                                    shape="circle"
                                    color={statusMeta.color}
                                    type="light"
                                    className="chat-active-task-status"
                                >
                                    {statusLabel}
                                </Tag>
                                <span className="chat-active-task-title">{displayTitle}</span>
                            </button>
                            <div className="chat-active-task-actions">
                                {timeLabel ? <span className="chat-active-task-time">{timeLabel}</span> : null}
                                {!isFinal && (
                                    <Button
                                        size="small"
                                        type="danger"
                                        theme="light"
                                        className="chat-active-task-stop"
                                        disabled={!canStop || !taskConvId || isCancelling}
                                        onClick={() => taskConvId && onStop?.(taskConvId)}
                                    >
                                        {isCancelling
                                            ? t('tasks.cancelling', null, '取消中...')
                                            : t('tasks.stopTask', null, '停止任务')}
                                    </Button>
                                )}
                            </div>
                        </motion.div>
                    );
                })}
            </AnimatePresence>
        </div>
    );
}
