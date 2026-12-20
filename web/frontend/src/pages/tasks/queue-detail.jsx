/** 队列详情抽屉：进度、子任务表格、启动/暂停/重跑、单条执行与结果查看。 */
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
import { agentProfileOptions, useAgentProfiles } from '../../lib/agent-profiles';
import {
    durationText, errorProp, errText, taskStatusView, agentModeLabel, queueStats, queueStatusView,
    hitlPolicyLabel, hitlPolicyOptions, agentModeOptions, scheduleModeOptions
} from './helpers';

const { Text } = Typography;

const CRON_PATTERN = /^(\S+\s+\S+\s+\S+\s+\S+\s+\S+|@\w+)$/;
const CRON_PRESETS = [
    { key: 'tasks.cronPresetHourly', fallback: '每小时', expr: '0 * * * *' },
    { key: 'tasks.cronPresetEvery2Hours', fallback: '每 2 小时', expr: '0 */2 * * *' },
    { key: 'tasks.cronPresetDaily2', fallback: '每天 02:00', expr: '0 2 * * *' },
    { key: 'tasks.cronPresetWeeklyMonday2', fallback: '每周一 02:00', expr: '0 2 * * 1' }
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
        visible: false, title: '', role: '', agentMode: 'single', agentProfile: '', hitlPolicy: '', concurrency: 1, saving: false
    });
    const [roles, setRoles] = useState([]);
    const agentProfiles = useAgentProfiles();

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
            toastError(errText(error, t('batchQueueDetailModal.scheduleToggleFailed', null, '更新调度开关失败')));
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
                toastError(t('batchImportModal.cronExprRequired', null, '请选择 Cron 调度后填写 Cron 表达式'));
                return;
            }
            if (!CRON_PATTERN.test(cronExpr)) {
                toastError(t('batchImportModal.cronExprInvalid', null, 'Cron 表达式格式错误，需要 5 段（分 时 日 月 周）'));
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
            toastSuccess(t('batchQueueDetailModal.editScheduleSuccess', null, '调度配置已更新'));
            setScheduleModal(prev => ({ ...prev, visible: false, saving: false }));
            refresh();
        } catch (error) {
            setScheduleModal(prev => ({ ...prev, saving: false }));
            toastError(errText(error, t('batchQueueDetailModal.editScheduleError', null, '更新调度配置失败')));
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
            agentProfile: queue.agentProfile || '',
            hitlPolicy: queue.hitlPolicy || '',
            concurrency: queue.concurrency || 1,
            saving: false
        });
    };

    const saveMeta = async () => {
        const concurrency = Number(metaModal.concurrency);
        if (!Number.isInteger(concurrency) || concurrency < 1 || concurrency > 8) {
            toastError(t('batchQueueDetailModal.concurrencyInvalid', null, '并发数必须为 1–8'));
            return;
        }
        setMetaModal(prev => ({ ...prev, saving: true }));
        try {
            await api.put('/batch-tasks/' + encodeURIComponent(queueId) + '/metadata', {
                title: metaModal.title.trim(),
                role: metaModal.role || '',
                agentMode: metaModal.agentMode || 'single',
                ...(agentProfiles.ready && (agentProfiles.profiles.length > 0 || queue?.agentProfile)
                    ? { agentProfile: metaModal.agentMode !== 'single' ? metaModal.agentProfile || '' : '' } : {}),
                hitlPolicy: metaModal.hitlPolicy || '',
                concurrency
            });
            toastSuccess(t('common.save', null, '保存'));
            setMetaModal(prev => ({ ...prev, visible: false, saving: false }));
            refresh();
        } catch (error) {
            setMetaModal(prev => ({ ...prev, saving: false }));
            toastError(errText(error, t('tasks.updateTaskFailed', null, '更新队列信息失败')));
        }
    };

    const start = async () => {
        try {
            await api.post(`/batch-tasks/${queueId}/start`);
            toastSuccess(t('tasks.startExecuteSuccess', null, '已开始执行'));
            refresh();
        } catch (error) {
            toastError(errText(error, t('tasks.startExecuteFailed', null, '已开始执行失败')));
        }
    };
    const pause = () => confirmAction({
        title: t('tasks.statusPaused', null, '已暂停'),
        content: t('tasks.pauseQueueConfirm', null, '确定要暂停这个批量任务队列吗？当前正在执行的任务将被停止，后续任务将保留待执行状态。'),
        okText: t('common.confirm', null, '确认'),
        onOk: async () => {
            try {
                await api.post(`/batch-tasks/${queueId}/pause`);
                toastSuccess(t('tasks.statusPaused', null, '已暂停'));
                refresh();
            } catch (error) {
                toastError(errText(error, t('tasks.pauseQueueFailed', null, '暂停批量任务失败')));
            }
        }
    });
    const rerun = () => confirmAction({
        title: t('tasks.retry', null, '重试'),
        content: t('tasks.rerunQueueConfirm', null, '确定要重跑一轮吗？所有子任务将被重置为待执行状态并重新开始执行。'),
        okText: t('common.confirm', null, '确认'),
        onOk: async () => {
            try {
                await api.post(`/batch-tasks/${queueId}/rerun`);
                toastSuccess(t('tasks.statusRunning', null, '执行中'));
                refresh();
            } catch (error) {
                toastError(errText(error, t('tasks.rerunQueueFailed', null, '重跑批量任务失败')));
            }
        }
    });
    const removeQueue = () => confirmAction({
        title: t('tasks.deleteQueue', null, '删除队列'),
        content: t('tasks.deleteQueueConfirm', null, '确定要删除这个批量任务队列吗？此操作不可恢复。'),
        okText: t('common.delete', null, '删除'),
        onOk: async () => {
            try {
                await api.del(`/batch-tasks/${queueId}`);
                toastSuccess(t('tasks.deleteQueue', null, '删除队列'));
                onChanged?.();
                onClose?.();
            } catch (error) {
                toastError(errText(error, t('tasks.deleteQueueFailed', null, '删除批量任务队列失败')));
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
            toastError(t('tasks.taskMessageRequired', null, '任务消息不能为空'));
            return;
        }
        try {
            if (taskModal.taskId) {
                await api.put(`/batch-tasks/${queueId}/tasks/${taskModal.taskId}`, { message });
            } else {
                await api.post(`/batch-tasks/${queueId}/tasks`, { message });
            }
            toastSuccess(t('common.save', null, '保存'));
            setTaskModal({ visible: false, taskId: '', message: '' });
            refresh();
        } catch (error) {
            toastError(errText(error, taskModal.taskId
                ? t('tasks.saveTaskFailed', null, '保存任务失败')
                : t('tasks.addTaskFailed', null, '添加任务失败')));
        }
    };

    const runSingle = (record) => confirmAction({
        title: t('tasks.runSingleTask', null, '单条执行'),
        content: t('tasks.confirmRunSingleTask', null, '确定执行该任务？仅运行这一条，完成后队列会自动暂停，不会继续执行其他待执行项。'),
        okText: t('common.confirm', null, '确认'),
        danger: false,
        onOk: async () => {
            try {
                await api.post(`/batch-tasks/${queueId}/tasks/${record.id}/run`);
                toastSuccess(t('tasks.runSingleTask', null, '单条执行'));
                refresh();
            } catch (error) {
                toastError(errText(error, t('tasks.runSingleTaskFailed', null, '单条执行失败')));
            }
        }
    });

    const removeTask = (record) => confirmAction({
        title: t('common.delete', null, '删除'),
        content: t('tasks.confirmDeleteTask', null, '确定要删除这个任务吗？'),
        okText: t('common.delete', null, '删除'),
        onOk: async () => {
            try {
                await api.del(`/batch-tasks/${queueId}/tasks/${record.id}`);
                toastSuccess(t('common.delete', null, '删除'));
                refresh();
            } catch (error) {
                toastError(errText(error, t('tasks.deleteTaskFailed', null, '删除任务失败')));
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
            title: t('tasks.title', null, '任务'),
            dataIndex: 'message',
            render: (value, record) => (
                <span className="task-cell-message" title={value}>{value || t('tasks.taskIncomplete', null, '任务信息不完整')}</span>
            )
        },
        {
            title: t('projects.status', null, '状态'),
            dataIndex: 'status',
            width: 96,
            render: value => <TaskStatusTag status={value} />
        },
        {
            title: t('tasks.duration', null, '执行时长'),
            dataIndex: 'startedAt',
            width: 110,
            render: (value, record) => (
                <Text size="small">{value ? durationText(value, record.completedAt, t) : '—'}</Text>
            )
        },
        {
            title: t('common.actions', null, '操作'),
            dataIndex: 'id',
            width: 210,
            render: (value, record) => (
                <Space spacing={2} wrap>
                    <Button
                        size="small"
                        theme="borderless"
                        onClick={() => setResultModal({ visible: true, task: record })}
                    >
                        {t('batchQueueDetailModal.resultLabel', null, '结果')}
                    </Button>
                    {hasPermission('vulnerability:read') && <Button size="small" theme="borderless"
                        onClick={() => navigate('/vulnerabilities?task_id=' + encodeURIComponent(record.id))}>{t('tasks.viewVulnerabilities')}</Button>}
                    <Button size="small" theme="borderless" disabled={!canWrite} onClick={() => openTaskModal(record)}>
                        {t('common.edit', null, '编辑')}
                    </Button>
                    <Button
                        size="small"
                        theme="borderless"
                        disabled={!canRunSingle(record)}
                        title={t('tasks.runSingleTaskUnavailable', null, '队列或任务执行中，暂无法单条执行')}
                        onClick={() => runSingle(record)}
                    >
                        {t('tasks.runSingleTask', null, '单条执行')}
                    </Button>
                    <Button size="small" theme="borderless" type="danger" disabled={!canDelete} onClick={() => removeTask(record)}>
                        {t('common.delete', null, '删除')}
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
            title={queue ? (queue.title || queue.id) : t('tasks.batchQueueTitle', null, '批量任务队列')}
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
                                {t('batchQueueDetailModal.startExecute', null, '开始执行')}
                            </Button>
                            <Button disabled={!canWrite || queue.status !== 'running'} onClick={pause}>
                                {t('tasks.pauseLabel', null, '暂停')}
                            </Button>
                            <Button
                                disabled={!canWrite || !['completed', 'cancelled'].includes(queue.status)}
                                onClick={rerun}
                            >
                                {t('tasks.retry', null, '重试')}
                            </Button>
                            {queue.scheduleMode === 'cron' && canWrite && (
                                cronOn ? (
                                    <Button onClick={() => setScheduleEnabled(false)}>
                                        {t('tasks.disableSchedule', null, '关闭定时调度')}
                                    </Button>
                                ) : (
                                    <Button onClick={() => setScheduleEnabled(true)}>
                                        {t('tasks.enableSchedule', null, '开启定时调度')}
                                    </Button>
                                )
                            )}
                            {canWrite && (
                                <Button disabled={queue.status === 'running'} onClick={openScheduleModal}>
                                    {t('batchQueueDetailModal.editSchedule', null, '修改调度')}
                                </Button>
                            )}
                            {canWrite && (
                                <Button disabled={queue.status === 'running'} onClick={openMetaModal}>
                                    {t('batchQueueDetailModal.editMetadata', null, '编辑信息')}
                                </Button>
                            )}
                            <Button icon={<IconRefresh />} theme="borderless" onClick={() => detail.reload()} />
                        </Space>
                        <Space>
                            <Button icon={<IconPlus />} disabled={!canWrite} onClick={() => openTaskModal(null)}>
                                {t('batchQueueDetailModal.addTask', null, '添加任务')}
                            </Button>
                            <Button type="danger" disabled={!canDelete} onClick={removeQueue}>
                                {t('tasks.deleteQueue', null, '删除队列')}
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
                            <span>{t('tasks.totalLabel', null, '总计')} {stats.total}</span>
                            <span>{t('tasks.pendingLabel', null, '待执行')} {stats.pending}</span>
                            <span>{t('tasks.runningLabel', null, '执行中')} {stats.running}</span>
                            <span>{t('tasks.completedLabel', null, '已完成')} {stats.completed}</span>
                            <span>{t('tasks.failedLabel', null, '失败')} {stats.failed}</span>
                            <span>{t('tasks.cancelledLabel', null, '已取消')} {stats.cancelled}</span>
                            <span>{t('deepAssessments.states.blocked', null, '受阻')} {stats.blocked}</span>
                        </div>
                        <Text type="tertiary" size="small">
                            {cronOn
                                ? t('tasks.cronRunningProgressHint', null, '本轮执行中；下一整轮仍按 Cron 与「下次执行时间」排程')
                                : t('tasks.finishedProgressHint', null, '进度表示已结束的任务比例，包含失败和取消，不表示成功率。')}
                        </Text>
                    </div>

                    <KeyValueList
                        columns={3}
                        items={[
                            { label: t('tasks.queueIdLabel', null, '队列ID'), value: <code>{queue.id}</code> },
                            { label: t('tasks.createdTimeLabel', null, '创建时间'), value: formatDateTime(queue.createdAt) },
                            { label: t('batchImportModal.agentMode', null, '代理模式'), value: agentModeLabel(queue.agentMode, t) },
                            queue.agentProfile
                                ? { label: t('agentProfiles.label', null, '编排配置'), value: (agentProfiles.profiles.find(item => item.id === queue.agentProfile)?.name) || queue.agentProfile }
                                : null,
                            { label: t('batchQueueDetailModal.role', null, '角色'), value: queue.role || t('batchImportModal.defaultRole', null, '默认') },
                            { label: t('tasks.projectLabel', null, '项目'), value: queue.projectId || '—' },
                            {
                                label: t('batchImportModal.hitlPolicy', null, '工具审批'),
                                value: hitlPolicyLabel(queue.hitlPolicy || '', t)
                            },
                            { label: t('batchImportModal.concurrency', null, '并发数'), value: queue.concurrency || 1 },
                            {
                                label: t('batchImportModal.scheduleMode', null, '调度方式'),
                                value: queue.scheduleMode === 'cron'
                                    ? `Cron ${queue.cronExpr || ''}${cronOn ? '' : t('tasks.cronDisabledSuffix', null, '（已关闭）')}`
                                    : t('batchImportModal.scheduleModeManual', null, '手工执行')
                            },
                            { label: t('tasks.nextRunLabel', null, '下一次执行'), value: queue.nextRunAt ? formatDateTime(queue.nextRunAt) : '—' },
                            queue.lastScheduleTriggerAt
                                ? { label: t('batchQueueDetailModal.lastScheduleTriggerAt', null, '最近调度触发时间'), value: formatDateTime(queue.lastScheduleTriggerAt) }
                                : null,
                            queue.lastScheduleError
                                ? { label: t('batchQueueDetailModal.lastScheduleError', null, '最近调度失败原因'), value: <Text type="danger" size="small">{queue.lastScheduleError}</Text> }
                                : null,
                            queue.lastRunError ? { label: t('tasks.lastErrorLabel', null, '最近错误'), value: <Text type="danger" size="small">{queue.lastRunError}</Text> } : null
                        ]}
                    />

                    <DataTable
                        columns={columns}
                        dataSource={queue.tasks || []}
                        rowKey="id"
                        size="small"
                        pagination={{ pageSize: 10 }}
                        emptyText={t('tasks.noValidTask', null, '没有有效的任务')}
                    />
                </div>
            ) : null}

            <Drawer
                visible={taskModal.visible}
                title={taskModal.taskId ? t('common.edit', null, '编辑') : t('batchQueueDetailModal.addTask', null, '添加任务')}
                onCancel={() => setTaskModal({ visible: false, taskId: '', message: '' })}
                onOk={saveTask}
                okText={t('common.save', null, '保存')}
                cancelText={t('common.cancel', null, '取消')}
                width={620}
            >
                <TextArea
                    value={taskModal.message}
                    rows={5}
                    placeholder={t('batchImportModal.tasksListPlaceholder', null, '请输入任务列表，每行一个任务')}
                    onChange={value => setTaskModal(prev => ({ ...prev, message: value }))}
                />
            </Drawer>

            <Drawer
                visible={scheduleModal.visible}
                title={t('batchQueueDetailModal.editScheduleTitle', null, '修改调度配置')}
                onCancel={() => !scheduleModal.saving && setScheduleModal(prev => ({ ...prev, visible: false }))}
                onOk={saveSchedule}
                confirmLoading={scheduleModal.saving}
                okText={t('common.save', null, '保存')}
                cancelText={t('common.cancel', null, '取消')}
                width={560}
            >
                <div className="task-form-field">
                    <Text strong size="small">{t('batchImportModal.scheduleMode', null, '调度方式')}</Text>
                    <Select
                        aria-label={t('batchImportModal.scheduleMode', null, '调度方式')}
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
                            <Text strong size="small">{t('batchImportModal.cronExpr', null, 'Cron 表达式')}</Text>
                            <Input
                                aria-label={t('batchImportModal.cronExpr', null, 'Cron 表达式')}
                                value={scheduleModal.cronExpr}
                                placeholder={t('batchImportModal.cronExprPlaceholder', null, '例如：0 */2 * * *（每2小时执行一次）')}
                                onChange={value => setScheduleModal(prev => ({ ...prev, cronExpr: value }))}
                            />
                            <Text type="tertiary" size="small">{t('batchImportModal.cronExprHint', null, '采用标准 5 段 Cron：分 时 日 月 周。')}</Text>
                            <Space wrap>
                                {CRON_PRESETS.map(preset => (
                                    <Button
                                        key={preset.expr}
                                        size="small"
                                        onClick={() => setScheduleModal(prev => ({ ...prev, cronExpr: preset.expr }))}
                                    >
                                        {t(preset.key, null, preset.fallback)}（{preset.expr}）
                                    </Button>
                                ))}
                            </Space>
                        </div>
                        <div className="task-form-field">
                            <Checkbox
                                checked={scheduleModal.scheduleEnabled}
                                onChange={e => setScheduleModal(prev => ({ ...prev, scheduleEnabled: e.target.checked }))}
                            >
                                {t('batchQueueDetailModal.scheduleCronAuto', null, '允许 Cron 自动调度')}
                            </Checkbox>
                            <Text type="tertiary" size="small">
                                {t('batchQueueDetailModal.scheduleCronAutoHint', null, '关闭后仅保留表达式配置，不会按时间自动跑；可随时手工点「开始执行」。')}
                            </Text>
                        </div>
                    </>
                ) : null}
            </Drawer>

            <Drawer
                visible={metaModal.visible}
                title={t('batchQueueDetailModal.editMetadata', null, '编辑信息')}
                onCancel={() => !metaModal.saving && setMetaModal(prev => ({ ...prev, visible: false }))}
                onOk={saveMeta}
                confirmLoading={metaModal.saving}
                okText={t('common.save', null, '保存')}
                cancelText={t('common.cancel', null, '取消')}
                width={620}
            >
                <div className="task-form-grid">
                    <div className="task-form-field">
                        <Text strong size="small">{t('batchImportModal.queueTitle', null, '任务标题')}</Text>
                        <Input
                            aria-label={t('batchImportModal.queueTitle', null, '任务标题')}
                            value={metaModal.title}
                            maxLength={200}
                            onChange={value => setMetaModal(prev => ({ ...prev, title: value }))}
                        />
                    </div>
                    <div className="task-form-field">
                        <Text strong size="small">{t('batchImportModal.role', null, '角色')}</Text>
                        <Select
                            aria-label={t('batchImportModal.role', null, '角色')}
                            value={metaModal.role}
                            style={{ width: '100%' }}
                            optionList={[
                                { value: '', label: t('batchImportModal.defaultRole', null, '默认') },
                                ...Array.from(new Set([...roles.map(r => r.name), metaModal.role].filter(Boolean)))
                                    .map(name => ({ value: name, label: name }))
                            ]}
                            onChange={value => setMetaModal(prev => ({ ...prev, role: value || '' }))}
                        />
                    </div>
                </div>
                <div className="task-form-grid">
                    <div className="task-form-field">
                        <Text strong size="small">{t('batchImportModal.agentMode', null, '代理模式')}</Text>
                        <Select
                            aria-label={t('batchImportModal.agentMode', null, '代理模式')}
                            value={metaModal.agentMode}
                            style={{ width: '100%' }}
                            optionList={agentModeOptions(t)}
                            onChange={value => setMetaModal(prev => ({ ...prev, agentMode: value, agentProfile: '' }))}
                        />
                    </div>
                    {metaModal.agentMode !== 'single' && agentProfiles.profiles.some(item => item.mode === metaModal.agentMode) && (
                        <div className="task-form-field">
                            <Text strong size="small">{t('agentProfiles.label', null, '编排配置')}</Text>
                            <Select
                                aria-label={t('agentProfiles.label', null, '编排配置')}
                                value={metaModal.agentProfile}
                                style={{ width: '100%' }}
                                optionList={agentProfileOptions(agentProfiles.profiles, t, { mode: metaModal.agentMode, currentId: metaModal.agentProfile })}
                                onChange={value => setMetaModal(prev => ({ ...prev, agentProfile: value || '' }))}
                            />
                        </div>
                    )}
                    <div className="task-form-field">
                        <Text strong size="small">{t('batchImportModal.hitlPolicy', null, '工具审批')}</Text>
                        <Select
                            aria-label={t('batchImportModal.hitlPolicy', null, '工具审批')}
                            value={metaModal.hitlPolicy}
                            style={{ width: '100%' }}
                            optionList={hitlPolicyOptions(t)}
                            onChange={value => setMetaModal(prev => ({ ...prev, hitlPolicy: value || '' }))}
                        />
                    </div>
                </div>
                <div className="task-form-field">
                    <Text strong size="small">{t('batchImportModal.concurrency', null, '并发数')}</Text>
                    <Input
                        aria-label={t('batchImportModal.concurrency', null, '并发数')}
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
                title={resultModal.task ? resultModal.task.message : t('batchQueueDetailModal.resultLabel', null, '结果')}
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
                                {t('tasks.viewConversation', null, '查看对话')}
                            </Button>
                        ) : null}
                        <Button onClick={() => setResultModal({ visible: false, task: null })}>
                            {t('common.close', null, '关闭')}
                        </Button>
                    </Space>
                )}
                width={720}
            >
                <div className="task-detail-stack">
                    <KeyValueList
                        columns={2}
                        items={[
                            { label: t('projects.status', null, '状态'), value: <TaskStatusTag status={resultModal.task?.status} /> },
                            { label: t('tasks.startedAt', null, '开始时间'), value: formatDateTime(resultModal.task?.startedAt) },
                            { label: t('tasks.completedAt', null, '完成时间'), value: formatDateTime(resultModal.task?.completedAt) },
                            { label: t('tasks.duration', null, '执行时长'), value: durationText(resultModal.task?.startedAt, resultModal.task?.completedAt, t) },
                            resultModal.task?.conversationId
                                ? { label: t('tasks.conversationIdLabel', null, '对话ID'), value: <code>{resultModal.task.conversationId}</code> }
                                : null
                        ]}
                    />
                    {resultModal.task?.error ? (
                        <div>
                            <Text strong type="danger">
                                {resultModal.task.status === 'blocked' ? t('tasks.blockedReason', null, '受阻原因') : t('tasks.statusFailed', null, '执行失败')}
                            </Text>
                            <pre className="task-result-pre">{resultModal.task.error}</pre>
                        </div>
                    ) : null}
                    {resultModal.task?.result
                        ? <MarkdownView content={resultModal.task.result} />
                        : <Text type="tertiary">{t('infoCollect.noResults', null, '暂无结果')}</Text>}
                </div>
            </Drawer>
        </SideSheet>
    );
}
