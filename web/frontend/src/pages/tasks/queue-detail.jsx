/** Queue detail drawer: progress, subtask table, start/pause/rerun, single-task execution, and result viewing. */
import { useEffect, useMemo, useState } from 'react';
import { useAuth } from '../../lib/auth';
import { useNavigate } from 'react-router-dom';
import {
    Button, Checkbox, Input, Progress, Select, SideSheet, Space, Tag, TextArea, Typography
} from '@douyinfe/semi-ui';
import { IconPlus, IconRefresh } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { useInterval, useResource } from '../../components/hooks';
import {
    Drawer, DataTable, ErrorBanner, KeyValueList, MarkdownView, confirmAction, toastError, toastSuccess
} from '../../components/ui';
import { formatDateTime } from '../../lib/format';
import {
    durationText, errorProp, errText, taskStatusView, agentModeLabel, queueStats, queueStatusView,
    hitlPolicyLabel, hitlPolicyOptions, agentModeOptions, scheduleModeOptions
} from './helpers';

const { Text } = Typography;

const CRON_PATTERN = /^(\S+\s+\S+\s+\S+\s+\S+\s+\S+|@\w+)$/;
const CRON_PRESETS = [
    { key: 'tasks.cronPresetHourly', fallback: "Hourly", expr: '0 * * * *' },
    { key: 'tasks.cronPresetEvery2Hours', fallback: "Every 2 hours", expr: '0 */2 * * *' },
    { key: 'tasks.cronPresetDaily2', fallback: "Daily at 02:00", expr: '0 2 * * *' },
    { key: 'tasks.cronPresetWeeklyMonday2', fallback: "Mondays at 02:00", expr: '0 2 * * 1' }
];

function TaskStatusTag({ status }) {
    const t = useT();
    const meta = taskStatusView(status, t);
    return <Tag size="small" color={meta.color}>{meta.label}</Tag>;
}

export default function QueueDetailDrawer({ queueId, visible, canWrite, canDelete, onClose, onChanged }) {
    const t = useT();
    const navigate = useNavigate();
    const { hasPermission } = useAuth();
    const [rev, setRev] = useState(0);
    const [taskModal, setTaskModal] = useState({ visible: false, taskId: '', message: '' });
    const [resultModal, setResultModal] = useState({ visible: false, task: null });
    const [scheduleModal, setScheduleModal] = useState({
        visible: false, scheduleMode: 'manual', cronExpr: '', scheduleEnabled: true, saving: false
    });
    const [metaModal, setMetaModal] = useState({
        visible: false, title: '', role: '', agentMode: 'single', hitlPolicy: '', concurrency: 1, saving: false
    });
    const [roles, setRoles] = useState([]);

    const detail = useResource(
        () => (queueId ? api.get(`/batch-tasks/${queueId}`) : Promise.resolve(null)),
        [queueId, rev]
    );
    const queue = detail.data?.queue || null;
    const stats = useMemo(() => queueStats(queue), [queue]);

    useInterval(() => {
        if (visible && queue?.status === 'running') detail.reload({ silent: true });
    }, visible && queue?.status === 'running' ? 4000 : 0);

    useEffect(() => {
        if (visible && queueId) detail.reload({ silent: true });
    }, [visible, queueId]); // eslint-disable-line react-hooks/exhaustive-deps

    useEffect(() => {
        if (!visible) {
            setTaskModal({ visible: false, taskId: '', message: '' });
            setResultModal({ visible: false, task: null });
            setScheduleModal(prev => ({ ...prev, visible: false, saving: false }));
            setMetaModal(prev => ({ ...prev, visible: false, saving: false }));
        }
    }, [visible]);

    const refresh = () => {
        setRev(value => value + 1);
        onChanged?.();
    };

    const setScheduleEnabled = async enabled => {
        try {
            await api.put('/batch-tasks/' + encodeURIComponent(queueId) + '/schedule-enabled', { scheduleEnabled: Boolean(enabled) });
            refresh();
        } catch (error) {
            toastError(errText(error, t('batchQueueDetailModal.scheduleToggleFailed', null, "Failed to update schedule toggle")));
        }
    };

    const openScheduleModal = () => {
        if (!queue) return;
        const isCron = queue.scheduleMode === 'cron';
        setScheduleModal({
            visible: true,
            scheduleMode: isCron ? 'cron' : 'manual',
            cronExpr: queue.cronExpr || '',
            scheduleEnabled: isCron ? queue.scheduleEnabled !== false : true,
            saving: false
        });
    };

    const saveSchedule = async () => {
        const mode = scheduleModal.scheduleMode === 'cron' ? 'cron' : 'manual';
        const cronExpr = scheduleModal.cronExpr.trim();
        if (mode === 'cron') {
            if (!cronExpr) {
                toastError(t('batchImportModal.cronExprRequired', null, "Please fill in a Cron expression when Cron schedule is selected"));
                return;
            }
            if (!CRON_PATTERN.test(cronExpr)) {
                toastError(t('batchImportModal.cronExprInvalid', null, "Invalid Cron expression format. Must have 5 fields (minute hour day month weekday), e.g.: 0 */2 * * *"));
                return;
            }
        }
        setScheduleModal(prev => ({ ...prev, saving: true }));
        try {
            await api.put('/batch-tasks/' + encodeURIComponent(queueId) + '/schedule', {
                scheduleMode: mode,
                cronExpr: mode === 'cron' ? cronExpr : '',
                ...(mode === 'cron' ? { scheduleEnabled: Boolean(scheduleModal.scheduleEnabled) } : {})
            });
            toastSuccess(t('batchQueueDetailModal.editScheduleSuccess', null, "Schedule updated"));
            setScheduleModal(prev => ({ ...prev, visible: false, saving: false }));
            refresh();
        } catch (error) {
            setScheduleModal(prev => ({ ...prev, saving: false }));
            toastError(errText(error, t('batchQueueDetailModal.editScheduleError', null, "Failed to update schedule")));
        }
    };

    const openMetaModal = () => {
        if (!queue) return;
        if (hasPermission('roles:read') && !roles.length) {
            api.get('/roles')
                .then(payload => setRoles(Array.isArray(payload?.roles) ? payload.roles : []))
                .catch(() => setRoles([]));
        }
        setMetaModal({
            visible: true,
            title: queue.title || '',
            role: queue.role || '',
            agentMode: queue.agentMode || 'single',
            hitlPolicy: queue.hitlPolicy || '',
            concurrency: queue.concurrency || 1,
            saving: false
        });
    };

    const saveMeta = async () => {
        const concurrency = Number(metaModal.concurrency);
        if (!Number.isInteger(concurrency) || concurrency < 1 || concurrency > 8) {
            toastError(t('batchQueueDetailModal.concurrencyInvalid', null, "Concurrency must be an integer from 1 to 8"));
            return;
        }
        setMetaModal(prev => ({ ...prev, saving: true }));
        try {
            await api.put('/batch-tasks/' + encodeURIComponent(queueId) + '/metadata', {
                title: metaModal.title.trim(),
                role: metaModal.role || '',
                agentMode: metaModal.agentMode || 'single',
                hitlPolicy: metaModal.hitlPolicy || '',
                concurrency
            });
            toastSuccess(t('common.save', null, "Save"));
            setMetaModal(prev => ({ ...prev, visible: false, saving: false }));
            refresh();
        } catch (error) {
            setMetaModal(prev => ({ ...prev, saving: false }));
            toastError(errText(error, t('tasks.updateTaskFailed', null, "Failed to update task")));
        }
    };

    const start = async () => {
        try {
            await api.post(`/batch-tasks/${queueId}/start`);
            toastSuccess(t('tasks.startExecuteSuccess', null, "Started"));
            refresh();
        } catch (error) {
            toastError(errText(error, t('tasks.startExecuteFailed', null, "Could not start execution")));
        }
    };
    const pause = () => confirmAction({
        title: t('tasks.statusPaused', null, "Paused"),
        content: t('tasks.pauseQueueConfirm', null, "Pause this batch queue? The current task will be stopped; remaining tasks will stay pending."),
        okText: t('common.confirm', null, "Confirm"),
        onOk: async () => {
            try {
                await api.post(`/batch-tasks/${queueId}/pause`);
                toastSuccess(t('tasks.statusPaused', null, "Paused"));
                refresh();
            } catch (error) {
                toastError(errText(error, t('tasks.pauseQueueFailed', null, "Failed to pause queue")));
            }
        }
    });
    const rerun = () => confirmAction({
        title: t('tasks.retry', null, "Retry"),
        content: t('tasks.rerunQueueConfirm', null, "Rerun this batch queue? All tasks will be reset to pending and re-executed."),
        okText: t('common.confirm', null, "Confirm"),
        onOk: async () => {
            try {
                await api.post(`/batch-tasks/${queueId}/rerun`);
                toastSuccess(t('tasks.statusRunning', null, "Running"));
                refresh();
            } catch (error) {
                toastError(errText(error, t('tasks.rerunQueueFailed', null, "Failed to rerun batch queue")));
            }
        }
    });
    const removeQueue = () => confirmAction({
        title: t('tasks.deleteQueue', null, "Delete queue"),
        content: t('tasks.deleteQueueConfirm', null, "Delete this batch queue? This cannot be undone."),
        okText: t('common.delete', null, "Delete"),
        onOk: async () => {
            try {
                await api.del(`/batch-tasks/${queueId}`);
                toastSuccess(t('tasks.deleteQueue', null, "Delete queue"));
                onChanged?.();
                onClose?.();
            } catch (error) {
                toastError(errText(error, t('tasks.deleteQueueFailed', null, "Failed to delete batch queue")));
            }
        }
    });

    const openTaskModal = (record) => setTaskModal({
        visible: true,
        taskId: record?.id || '',
        message: record?.message || ''
    });

    const saveTask = async () => {
        const message = taskModal.message.trim();
        if (!message) {
            toastError(t('tasks.taskMessageRequired', null, "Task message is required"));
            return;
        }
        try {
            if (taskModal.taskId) {
                await api.put(`/batch-tasks/${queueId}/tasks/${taskModal.taskId}`, { message });
            } else {
                await api.post(`/batch-tasks/${queueId}/tasks`, { message });
            }
            toastSuccess(t('common.save', null, "Save"));
            setTaskModal({ visible: false, taskId: '', message: '' });
            refresh();
        } catch (error) {
            toastError(errText(error, taskModal.taskId
                ? t('tasks.saveTaskFailed', null, "Failed to save task")
                : t('tasks.addTaskFailed', null, "Failed to add task")));
        }
    };

    const runSingle = (record) => confirmAction({
        title: t('tasks.runSingleTask', null, "Run task"),
        content: t('tasks.confirmRunSingleTask', null, "Run this task only? The queue will pause when it finishes and will not continue other pending items."),
        okText: t('common.confirm', null, "Confirm"),
        danger: false,
        onOk: async () => {
            try {
                await api.post(`/batch-tasks/${queueId}/tasks/${record.id}/run`);
                toastSuccess(t('tasks.runSingleTask', null, "Run task"));
                refresh();
            } catch (error) {
                toastError(errText(error, t('tasks.runSingleTaskFailed', null, "Failed to run task")));
            }
        }
    });

    const removeTask = (record) => confirmAction({
        title: t('common.delete', null, "Delete"),
        content: t('tasks.confirmDeleteTask', null, "Delete this task?\n\nTask: {{message}}\n\nThis cannot be undone."),
        okText: t('common.delete', null, "Delete"),
        onOk: async () => {
            try {
                await api.del(`/batch-tasks/${queueId}/tasks/${record.id}`);
                toastSuccess(t('common.delete', null, "Delete"));
                refresh();
            } catch (error) {
                toastError(errText(error, t('tasks.deleteTaskFailed', null, "Failed to delete task")));
            }
        }
    });

    const canRunSingle = (record) => Boolean(
        canWrite
        && queue
        && record.status !== 'running'
        && queue.status !== 'running'
        && ['pending', 'paused', 'completed', 'cancelled'].includes(queue.status)
    );

    const columns = [
        {
            title: '#',
            dataIndex: 'id',
            width: 58,
            render: (value, record) => {
                const index = (queue?.tasks || []).findIndex(item => item.id === record.id);
                return <Text type="tertiary" size="small">{index + 1}</Text>;
            }
        },
        {
            title: t('tasks.title', null, "Task Management"),
            dataIndex: 'message',
            render: (value, record) => (
                <span className="task-cell-message" title={value}>{value || t('tasks.taskIncomplete', null, "Task information incomplete")}</span>
            )
        },
        {
            title: t('projects.status', null, "Status"),
            dataIndex: 'status',
            width: 96,
            render: value => <TaskStatusTag status={value} />
        },
        {
            title: t('tasks.duration', null, "Duration"),
            dataIndex: 'startedAt',
            width: 110,
            render: (value, record) => (
                <Text size="small">{value ? durationText(value, record.completedAt, t) : '—'}</Text>
            )
        },
        {
            title: t('common.actions', null, "Actions"),
            dataIndex: 'id',
            width: 210,
            render: (value, record) => (
                <Space spacing={2} wrap>
                    <Button
                        size="small"
                        theme="borderless"
                        onClick={() => setResultModal({ visible: true, task: record })}
                    >
                        {t('batchQueueDetailModal.resultLabel', null, "Result")}
                    </Button>
                    {hasPermission('vulnerability:read') && <Button size="small" theme="borderless"
                        onClick={() => navigate('/vulnerabilities?task_id=' + encodeURIComponent(record.id))}>{t('tasks.viewVulnerabilities')}</Button>}
                    <Button size="small" theme="borderless" disabled={!canWrite} onClick={() => openTaskModal(record)}>
                        {t('common.edit', null, "Edit")}
                    </Button>
                    <Button
                        size="small"
                        theme="borderless"
                        disabled={!canRunSingle(record)}
                        title={t('tasks.runSingleTaskUnavailable', null, "Unavailable while the queue or a task is running")}
                        onClick={() => runSingle(record)}
                    >
                        {t('tasks.runSingleTask', null, "Run task")}
                    </Button>
                    <Button size="small" theme="borderless" type="danger" disabled={!canDelete} onClick={() => removeTask(record)}>
                        {t('common.delete', null, "Delete")}
                    </Button>
                </Space>
            )
        }
    ];

    const statusView = queueStatusView(queue, t);
    const cronOn = queue?.scheduleMode === 'cron' && queue?.scheduleEnabled !== false;

    return (
        <SideSheet
            visible={visible}
            width={900}
            title={queue ? (queue.title || queue.id) : t('tasks.batchQueueTitle', null, "Batch task queue")}
            onCancel={onClose}
        >
            <ErrorBanner error={errorProp(detail.error)} onRetry={() => detail.reload()} />
            {queue ? (
                <div className="task-detail-stack">
                    <div className="task-detail-actions">
                        <Space wrap>
                            <Button
                                type="primary"
                                disabled={!canWrite || queue.status === 'running'}
                                onClick={start}
                            >
                                {t('batchQueueDetailModal.startExecute', null, "Start")}
                            </Button>
                            <Button disabled={!canWrite || queue.status !== 'running'} onClick={pause}>
                                {t('tasks.pauseLabel', null, "Pause")}
                            </Button>
                            <Button
                                disabled={!canWrite || !['completed', 'cancelled'].includes(queue.status)}
                                onClick={rerun}
                            >
                                {t('tasks.retry', null, "Retry")}
                            </Button>
                            {queue.scheduleMode === 'cron' && canWrite && (
                                cronOn ? (
                                    <Button onClick={() => setScheduleEnabled(false)}>
                                        {t('tasks.disableSchedule', null, "Disable schedule")}
                                    </Button>
                                ) : (
                                    <Button onClick={() => setScheduleEnabled(true)}>
                                        {t('tasks.enableSchedule', null, "Enable scheduling")}
                                    </Button>
                                )
                            )}
                            {canWrite && (
                                <Button disabled={queue.status === 'running'} onClick={openScheduleModal}>
                                    {t('batchQueueDetailModal.editSchedule', null, "Edit Schedule")}
                                </Button>
                            )}
                            {canWrite && (
                                <Button disabled={queue.status === 'running'} onClick={openMetaModal}>
                                    {t('batchQueueDetailModal.editMetadata', null, "Edit Info")}
                                </Button>
                            )}
                            <Button icon={<IconRefresh />} theme="borderless" onClick={() => detail.reload()} />
                        </Space>
                        <Space>
                            <Button icon={<IconPlus />} disabled={!canWrite} onClick={() => openTaskModal(null)}>
                                {t('batchQueueDetailModal.addTask', null, "Add task")}
                            </Button>
                            <Button type="danger" disabled={!canDelete} onClick={removeQueue}>
                                {t('tasks.deleteQueue', null, "Delete queue")}
                            </Button>
                        </Space>
                    </div>

                    <div className="task-progress-block">
                        <div className="task-progress-head">
                            <Tag size="small" color={statusView.color}>{statusView.label}</Tag>
                            {statusView.sublabel ? <Text type="tertiary" size="small">{statusView.sublabel}</Text> : null}
                        </div>
                        <Progress percent={stats.percent} showInfo stroke="var(--semi-color-primary)" />
                        <div className="task-progress-legend">
                            <span>{t('tasks.totalLabel', null, "Total")} {stats.total}</span>
                            <span>{t('tasks.pendingLabel', null, "Pending")} {stats.pending}</span>
                            <span>{t('tasks.runningLabel', null, "Running")} {stats.running}</span>
                            <span>{t('tasks.completedLabel', null, "Completed")} {stats.completed}</span>
                            <span>{t('tasks.failedLabel', null, "Failed")} {stats.failed}</span>
                            <span>{t('tasks.cancelledLabel', null, "Cancelled")} {stats.cancelled}</span>
                            <span>{t('deepAssessments.states.blocked', null, "Blocked")} {stats.blocked}</span>
                        </div>
                        <Text type="tertiary" size="small">
                            {cronOn
                                ? t('tasks.cronRunningProgressHint', null, "This round is running; the next full cycle follows Cron / next run time")
                                : t('tasks.finishedProgressHint', null, "Progress counts finished tasks, including failures and cancellations; it is not the success rate.")}
                        </Text>
                    </div>

                    <KeyValueList
                        columns={3}
                        items={[
                            { label: t('tasks.queueIdLabel', null, "Queue ID"), value: <code>{queue.id}</code> },
                            { label: t('tasks.createdTimeLabel', null, "Created at"), value: formatDateTime(queue.createdAt) },
                            { label: t('batchImportModal.agentMode', null, "Agent mode"), value: agentModeLabel(queue.agentMode, t) },
                            { label: t('batchQueueDetailModal.role', null, "Role"), value: queue.role || t('batchImportModal.defaultRole', null, "Default") },
                            { label: t('tasks.projectLabel', null, "Project"), value: queue.projectId || '—' },
                            {
                                label: t('batchImportModal.hitlPolicy', null, "Tool approval"),
                                value: hitlPolicyLabel(queue.hitlPolicy || '', t)
                            },
                            { label: t('batchImportModal.concurrency', null, "Concurrency"), value: queue.concurrency || 1 },
                            {
                                label: t('batchImportModal.scheduleMode', null, "Schedule mode"),
                                value: queue.scheduleMode === 'cron'
                                    ? `Cron ${queue.cronExpr || ''}${cronOn ? '' : t('tasks.cronDisabledSuffix', null, " (off)")}`
                                    : t('batchImportModal.scheduleModeManual', null, "Manual")
                            },
                            { label: t('tasks.nextRunLabel', null, "Next run"), value: queue.nextRunAt ? formatDateTime(queue.nextRunAt) : '—' },
                            queue.lastScheduleTriggerAt
                                ? { label: t('batchQueueDetailModal.lastScheduleTriggerAt', null, "Last scheduled trigger"), value: formatDateTime(queue.lastScheduleTriggerAt) }
                                : null,
                            queue.lastScheduleError
                                ? { label: t('batchQueueDetailModal.lastScheduleError', null, "Last schedule error"), value: <Text type="danger" size="small">{queue.lastScheduleError}</Text> }
                                : null,
                            queue.lastRunError ? { label: t('tasks.lastErrorLabel', null, "Last error"), value: <Text type="danger" size="small">{queue.lastRunError}</Text> } : null
                        ]}
                    />

                    <DataTable
                        columns={columns}
                        dataSource={queue.tasks || []}
                        rowKey="id"
                        size="small"
                        pagination={{ pageSize: 10 }}
                        emptyText={t('tasks.noValidTask', null, "No valid tasks")}
                    />
                </div>
            ) : null}

            <Drawer
                visible={taskModal.visible}
                title={taskModal.taskId ? t('common.edit', null, "Edit") : t('batchQueueDetailModal.addTask', null, "Add task")}
                onCancel={() => setTaskModal({ visible: false, taskId: '', message: '' })}
                onOk={saveTask}
                okText={t('common.save', null, "Save")}
                cancelText={t('common.cancel', null, "Cancel")}
                width={620}
            >
                <TextArea
                    value={taskModal.message}
                    rows={5}
                    placeholder={t('batchImportModal.tasksListPlaceholder', null, "Enter task list, one per line")}
                    onChange={value => setTaskModal(prev => ({ ...prev, message: value }))}
                />
            </Drawer>

            <Drawer
                visible={scheduleModal.visible}
                title={t('batchQueueDetailModal.editScheduleTitle', null, "Edit Schedule Configuration")}
                onCancel={() => !scheduleModal.saving && setScheduleModal(prev => ({ ...prev, visible: false }))}
                onOk={saveSchedule}
                confirmLoading={scheduleModal.saving}
                okText={t('common.save', null, "Save")}
                cancelText={t('common.cancel', null, "Cancel")}
                width={560}
            >
                <div className="task-form-field">
                    <Text strong size="small">{t('batchImportModal.scheduleMode', null, "Schedule mode")}</Text>
                    <Select
                        aria-label={t('batchImportModal.scheduleMode', null, "Schedule mode")}
                        value={scheduleModal.scheduleMode}
                        style={{ width: '100%' }}
                        optionList={scheduleModeOptions(t)}
                        onChange={value => setScheduleModal(prev => ({
                            ...prev,
                            scheduleMode: value,
                            scheduleEnabled: value === 'cron' ? true : prev.scheduleEnabled
                        }))}
                    />
                </div>
                {scheduleModal.scheduleMode === 'cron' ? (
                    <>
                        <div className="task-form-field">
                            <Text strong size="small">{t('batchImportModal.cronExpr', null, "Cron expression")}</Text>
                            <Input
                                aria-label={t('batchImportModal.cronExpr', null, "Cron expression")}
                                value={scheduleModal.cronExpr}
                                placeholder={t('batchImportModal.cronExprPlaceholder', null, "e.g. 0 */2 * * * (run every 2 hours)")}
                                onChange={value => setScheduleModal(prev => ({ ...prev, cronExpr: value }))}
                            />
                            <Text type="tertiary" size="small">{t('batchImportModal.cronExprHint', null, "Use standard 5-field Cron: minute hour day month weekday. Example: `0 2 * * *` runs at 02:00 daily.")}</Text>
                            <Space wrap>
                                {CRON_PRESETS.map(preset => (
                                    <Button
                                        key={preset.expr}
                                        size="small"
                                        onClick={() => setScheduleModal(prev => ({ ...prev, cronExpr: preset.expr }))}
                                    >
                                        {t(preset.key, null, preset.fallback)} ({preset.expr})
                                    </Button>
                                ))}
                            </Space>
                        </div>
                        <div className="task-form-field">
                            <Checkbox
                                checked={scheduleModal.scheduleEnabled}
                                onChange={e => setScheduleModal(prev => ({ ...prev, scheduleEnabled: e.target.checked }))}
                            >
                                {t('batchQueueDetailModal.scheduleCronAuto', null, "Allow Cron auto-run")}
                            </Checkbox>
                            <Text type="tertiary" size="small">
                                {t('batchQueueDetailModal.scheduleCronAutoHint', null, "When off, the cron expression is kept but the queue will not run on schedule; use Start to run manually.")}
                            </Text>
                        </div>
                    </>
                ) : null}
            </Drawer>

            <Drawer
                visible={metaModal.visible}
                title={t('batchQueueDetailModal.editMetadata', null, "Edit Info")}
                onCancel={() => !metaModal.saving && setMetaModal(prev => ({ ...prev, visible: false }))}
                onOk={saveMeta}
                confirmLoading={metaModal.saving}
                okText={t('common.save', null, "Save")}
                cancelText={t('common.cancel', null, "Cancel")}
                width={620}
            >
                <div className="task-form-grid">
                    <div className="task-form-field">
                        <Text strong size="small">{t('batchImportModal.queueTitle', null, "Queue title")}</Text>
                        <Input
                            aria-label={t('batchImportModal.queueTitle', null, "Queue title")}
                            value={metaModal.title}
                            maxLength={200}
                            onChange={value => setMetaModal(prev => ({ ...prev, title: value }))}
                        />
                    </div>
                    <div className="task-form-field">
                        <Text strong size="small">{t('batchImportModal.role', null, "Role")}</Text>
                        <Select
                            aria-label={t('batchImportModal.role', null, "Role")}
                            value={metaModal.role}
                            style={{ width: '100%' }}
                            optionList={[
                                { value: '', label: t('batchImportModal.defaultRole', null, "Default") },
                                ...Array.from(new Set([...roles.map(r => r.name), metaModal.role].filter(Boolean)))
                                    .map(name => ({ value: name, label: name }))
                            ]}
                            onChange={value => setMetaModal(prev => ({ ...prev, role: value || '' }))}
                        />
                    </div>
                </div>
                <div className="task-form-grid">
                    <div className="task-form-field">
                        <Text strong size="small">{t('batchImportModal.agentMode', null, "Agent mode")}</Text>
                        <Select
                            aria-label={t('batchImportModal.agentMode', null, "Agent mode")}
                            value={metaModal.agentMode}
                            style={{ width: '100%' }}
                            optionList={agentModeOptions(t)}
                            onChange={value => setMetaModal(prev => ({ ...prev, agentMode: value }))}
                        />
                    </div>
                    <div className="task-form-field">
                        <Text strong size="small">{t('batchImportModal.hitlPolicy', null, "Tool approval")}</Text>
                        <Select
                            aria-label={t('batchImportModal.hitlPolicy', null, "Tool approval")}
                            value={metaModal.hitlPolicy}
                            style={{ width: '100%' }}
                            optionList={hitlPolicyOptions(t)}
                            onChange={value => setMetaModal(prev => ({ ...prev, hitlPolicy: value || '' }))}
                        />
                    </div>
                </div>
                <div className="task-form-field">
                    <Text strong size="small">{t('batchImportModal.concurrency', null, "Concurrency")}</Text>
                    <Input
                        aria-label={t('batchImportModal.concurrency', null, "Concurrency")}
                        type="number"
                        min={1}
                        max={8}
                        value={String(metaModal.concurrency)}
                        onChange={value => setMetaModal(prev => ({ ...prev, concurrency: value }))}
                    />
                </div>
            </Drawer>

            <Drawer
                visible={resultModal.visible}
                title={resultModal.task ? resultModal.task.message : t('batchQueueDetailModal.resultLabel', null, "Result")}
                onCancel={() => setResultModal({ visible: false, task: null })}
                footer={(
                    <Space>
                        {resultModal.task?.conversationId ? (
                            <Button
                                onClick={() => {
                                    const id = resultModal.task.conversationId;
                                    setResultModal({ visible: false, task: null });
                                    onClose?.();
                                    navigate(`/chat?conversation=${encodeURIComponent(id)}`);
                                }}
                            >
                                {t('tasks.viewConversation', null, "View conversation")}
                            </Button>
                        ) : null}
                        <Button onClick={() => setResultModal({ visible: false, task: null })}>
                            {t('common.close', null, "Close")}
                        </Button>
                    </Space>
                )}
                width={720}
            >
                <div className="task-detail-stack">
                    <KeyValueList
                        columns={2}
                        items={[
                            { label: t('projects.status', null, "Status"), value: <TaskStatusTag status={resultModal.task?.status} /> },
                            { label: t('tasks.startedAt', null, "Started at"), value: formatDateTime(resultModal.task?.startedAt) },
                            { label: t('tasks.completedAt', null, "Completed at"), value: formatDateTime(resultModal.task?.completedAt) },
                            { label: t('tasks.duration', null, "Duration"), value: durationText(resultModal.task?.startedAt, resultModal.task?.completedAt, t) },
                            resultModal.task?.conversationId
                                ? { label: t('tasks.conversationIdLabel', null, "Conversation ID"), value: <code>{resultModal.task.conversationId}</code> }
                                : null
                        ]}
                    />
                    {resultModal.task?.error ? (
                        <div>
                            <Text strong type="danger">
                                {resultModal.task.status === 'blocked' ? t('tasks.blockedReason', null, "Blocked reason") : t('tasks.statusFailed', null, "Failed")}
                            </Text>
                            <pre className="task-result-pre">{resultModal.task.error}</pre>
                        </div>
                    ) : null}
                    {resultModal.task?.result
                        ? <MarkdownView content={resultModal.task.result} />
                        : <Text type="tertiary">{t('infoCollect.noResults', null, "No results")}</Text>}
                </div>
            </Drawer>
        </SideSheet>
    );
}
