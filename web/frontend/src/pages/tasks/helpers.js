/** 任务页私有工具：状态字典、进度计算、错误文本归一化。 */

export const QUEUE_STATUS = {
    pending: { labelKey: 'tasks.statusPending', color: 'amber' },
    running: { labelKey: 'tasks.statusRunning', color: 'blue' },
    paused: { labelKey: 'tasks.statusPaused', color: 'grey' },
    completed: { labelKey: 'tasks.statusCompleted', color: 'green' },
    cancelled: { labelKey: 'tasks.statusCancelled', color: 'grey' }
};

export const TASK_STATUS = {
    pending: { labelKey: 'tasks.statusPending', color: 'amber' },
    running: { labelKey: 'tasks.statusRunning', color: 'blue' },
    completed: { labelKey: 'tasks.statusCompleted', color: 'green' },
    failed: { labelKey: 'tasks.statusFailed', color: 'red' },
    cancelled: { labelKey: 'tasks.statusCancelled', color: 'grey' },
    blocked: { labelKey: 'tasks.blockedLabel', color: 'orange' }
};

export const AGENT_MODES = [
    { value: 'single', labelKey: 'tasks.agentModeSingle' },
    { value: 'deep', labelKey: 'tasks.agentModeDeep' },
    { value: 'plan_execute', labelKey: 'tasks.agentModePlanExecute' },
    { value: 'supervisor', labelKey: 'tasks.agentModeSupervisor' }
];

export const HITL_POLICIES = [
    { value: '', labelKey: 'tasks.hitlPolicyGlobal' },
    { value: 'off', labelKey: 'tasks.hitlPolicyOff' },
    { value: 'human', labelKey: 'tasks.hitlPolicyHuman' },
    { value: 'audit_agent', labelKey: 'tasks.hitlPolicyAuditAgent' },
    { value: 'review_edit', labelKey: 'tasks.hitlPolicyReviewEdit' }
];

export const SCHEDULE_MODES = [
    { value: 'manual', labelKey: 'tasks.scheduleModeManual' },
    { value: 'cron', labelKey: 'tasks.scheduleModeCron' }
];

export const QUEUE_STATUS_FILTERS = [
    { value: 'all', labelKey: 'tasks.filterAllStatuses' },
    { value: 'pending', labelKey: 'tasks.statusPending' },
    { value: 'running', labelKey: 'tasks.statusRunning' },
    { value: 'paused', labelKey: 'tasks.statusPaused' },
    { value: 'completed', labelKey: 'tasks.statusCompleted' },
    { value: 'cancelled', labelKey: 'tasks.statusCancelled' }
];

export function queueStats(queue) {
    const tasks = Array.isArray(queue?.tasks) ? queue.tasks : [];
    const total = tasks.length;
    const completed = tasks.filter(task => task.status === 'completed').length;
    const failed = tasks.filter(task => task.status === 'failed').length;
    const cancelled = tasks.filter(task => task.status === 'cancelled').length;
    const blocked = tasks.filter(task => task.status === 'blocked').length;
    const running = tasks.filter(task => task.status === 'running').length;
    const pending = tasks.filter(task => task.status === 'pending').length;
    const done = completed + failed + cancelled + blocked;
    const percent = total ? Math.round((done / total) * 100) : 0;
    return { total, completed, failed, cancelled, blocked, running, pending, done, percent };
}

export function agentModeLabel(mode, t) {
    const item = AGENT_MODES.find(option => option.value === String(mode || 'single')) || AGENT_MODES[0];
    return t ? t(item.labelKey) : item.value;
}

/** 状态展示：Cron 队列在「本轮完成」时强调循环调度，底层 status 不变。 */
export function queueStatusView(queue, t) {
    const found = QUEUE_STATUS[String(queue?.status || '')];
    const base = found
        ? { ...found, label: t(found.labelKey) }
        : { label: queue?.status || '—', color: 'grey' };
    const cronOn = queue?.scheduleMode === 'cron' && queue?.scheduleEnabled !== false;
    const nextRun = queue?.nextRunAt ? new Date(queue.nextRunAt) : null;
    const nextText = nextRun && Number.isFinite(nextRun.getTime()) ? nextRun.toLocaleString('ru-RU', { hour12: false }) : '';
    const stats = queueStats(queue);
    const blockedNote = stats.blocked > 0 ? (queue?.lastRunError || t('tasks.blockedCount', { count: stats.blocked })) : '';
    if (stats.blocked > 0 && stats.completed === 0 && stats.failed === 0) {
        return { ...base, label: t('tasks.blockedState', { count: stats.blocked }), color: 'orange', sublabel: blockedNote };
    }
    if (cronOn && queue?.status === 'completed') {
        const unfinished = stats.failed > 0 || stats.blocked > 0;
        return {
            ...base,
            label: unfinished ? t('tasks.cronRoundEnded') : t('tasks.cronRoundCompleted'),
            color: stats.failed > 0 ? 'red' : (stats.blocked > 0 ? 'orange' : base.color),
            sublabel: blockedNote || (nextText ? t('tasks.nextRunAt', { time: nextText }) : ''),
            note: t('tasks.cronQueueNote')
        };
    }
    if (cronOn && queue?.status === 'pending' && nextText) {
        return { ...base, sublabel: t('tasks.cronScheduledNext', { time: nextText }) };
    }
    if (queue?.status === 'completed' && stats.failed > 0) {
        const blockedText = stats.blocked > 0 ? t('tasks.blockedSuffix', { count: stats.blocked }) : '';
        return { ...base, label: t('tasks.endedWithFailures', { failed: stats.failed, blocked: blockedText }), color: 'red', sublabel: blockedNote };
    }
    if (queue?.status === 'completed' && stats.blocked > 0) {
        return { ...base, label: t('tasks.endedWithBlocked', { count: stats.blocked }), color: 'orange', sublabel: blockedNote };
    }
    return { ...base, sublabel: '' };
}

export function durationText(start, end, t) {
    if (!start) return '—';
    const from = new Date(start).getTime();
    const to = end ? new Date(end).getTime() : Date.now();
    if (!Number.isFinite(from) || !Number.isFinite(to) || to < from) return '—';
    const seconds = Math.round((to - from) / 1000);
    if (!t) return `${seconds}s`;
    if (seconds < 60) return t('tasks.durationFullSeconds', { n: seconds });
    if (seconds < 3600) return t('tasks.durationFullMinutes', { m: Math.floor(seconds / 60), s: seconds % 60 });
    return t('tasks.durationFullHours', { h: Math.floor(seconds / 3600), m: Math.floor((seconds % 3600) / 60) });
}

export function errText(error, fallback) {
    if (!error) return fallback ?? '';
    if (typeof error === 'string') return error;
    const payload = error.payload;
    if (payload && typeof payload === 'object') {
        const body = payload.error;
        if (typeof body === 'string' && body) return body;
        if (body && typeof body === 'object') {
            const message = typeof body.message === 'string' ? body.message : '';
            const code = typeof body.code === 'string' ? body.code : '';
            if (message) return code ? `${message}（${code}）` : message;
        }
        if (typeof payload.message === 'string' && payload.message) return payload.message;
    }
    if (typeof error.message === 'string' && error.message && error.message !== '[object Object]') return error.message;
    return fallback ?? '';
}

export function errorProp(error, fallback) {
    if (!error) return null;
    return { message: errText(error, fallback) || '—' };
}
