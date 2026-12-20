import { useMemo } from 'react';
import { Button, Tag } from '@douyinfe/semi-ui';
import { formatTime } from '../../lib/format';
import { useI18n } from '../../lib/i18n';

export const FINAL_TASK_STATUSES = new Set([
    'failed',
    'timeout',
    'cancelled',
    'completed',
    'cleanup_unconfirmed'
]);

const TASK_STATUS_META = {
    running: { key: 'tasks.statusRunning', fallback: "Running", color: 'blue' },
    cancelling: { key: 'tasks.statusCancelling', fallback: "Cancelling", color: 'amber' },
    cleaning: { key: 'tasks.statusCleaning', fallback: "Cleaning up", color: 'amber' },
    cleanup_failed: { key: 'tasks.statusCleanupFailed', fallback: "Cleanup failed (retrying)", color: 'orange' },
    cleanup_unconfirmed: { key: 'tasks.statusCleanupUnconfirmed', fallback: "Remote cancellation unconfirmed", color: 'amber' },
    failed: { key: 'tasks.statusFailed', fallback: "Failed", color: 'red' },
    timeout: { key: 'tasks.statusTimeout', fallback: "Timeout", color: 'red' },
    cancelled: { key: 'tasks.statusCancelled', fallback: "Cancelled", color: 'grey' },
    completed: { key: 'tasks.statusCompleted', fallback: "Completed", color: 'green' }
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
    return t('tasks.unnamedTask', null, "Unnamed task");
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
            aria-label={t('dashboard.runningTasks', null, "Running tasks")}
        >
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
                    ? `${t('tasks.viewConversation', null, "View conversation")}：${displayTitle}`
                    : displayTitle;

                return (
                    <div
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
                                        ? t('tasks.cancelling', null, "Cancelling...")
                                        : t('tasks.stopTask', null, "Stop task")}
                                </Button>
                            )}
                        </div>
                    </div>
                );
            })}
        </div>
    );
}
