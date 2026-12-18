/** 意图（步骤）队列：服务端分页、状态筛选与单条意图详情。 */
import { useEffect, useMemo, useState } from 'react';
import { Button, Select, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { useAuth } from '../../lib/auth';
import { useResource } from '../../components/hooks';
import {
    SectionCard, DataTable, ErrorBanner, StatusTag, KeyValueList, Drawer,
    confirmAction, toastError, toastSuccess
} from '../../components/ui';
import { formatNumber } from '../../lib/format';
import { ACTIVE_STATUSES, PERM_WRITE, TERMINAL_STATUSES, enrichIntentRecord, statusText, truncateText } from './labels';

const { Text, Paragraph } = Typography;

const STATUS_ORDER = [
    'running', 'pending', 'pausing', 'paused', 'completed', 'blocked', 'failed',
    'uncertain', 'cleanup_unconfirmed', 'interrupted', 'retired', 'reconciled'
];

export default function IntentsTab({ id, reloadToken, status, onStatusChange, onChanged, archived, taskStatus, revision, steps = [], canExecute = false }) {
    const t = useT();
    const { hasPermission } = useAuth();
    const canWrite = hasPermission(PERM_WRITE);
    const [actionBusy, setActionBusy] = useState('');
    const [reconciling, setReconciling] = useState(false);
    const [offset, setOffset] = useState(0);
    const [selected, setSelected] = useState(null);

    useEffect(() => { setOffset(0); }, [status]);

    const resource = useResource(
        () => api.get(`/deep-assessments/${id}/intents`, { status, offset }),
        [id, status, offset, reloadToken]
    );
    const data = resource.data;
    const stepMap = useMemo(() => new Map((steps || []).map(s => [s.id, s])), [steps]);
    const intents = useMemo(
        () => (data?.intents || []).map(item => enrichIntentRecord(item, steps)),
        [data?.intents, steps]
    );
    const counts = data?.counts || {};
    const selectedEnriched = useMemo(
        () => (selected ? enrichIntentRecord(selected, steps) : null),
        [selected, steps]
    );
    const isTaskActive = ACTIVE_STATUSES.includes(taskStatus);
    const isTaskTerminal = TERMINAL_STATUSES.includes(taskStatus);

    const runStepControl = async (action, step, successMessage, failMessage, extra = {}) => {
        setActionBusy(action);
        try {
            await api.post(`/deep-assessments/${id}/control/${action}`, {
                revision,
                step_id: step.id,
                ...extra
            });
            toastSuccess(successMessage);
            setSelected(null);
            await resource.reload();
            onChanged?.();
        } catch (error) {
            toastError(error, failMessage);
        } finally {
            setActionBusy('');
        }
    };

    const retireIntent = step => {
        const downstream = step.depended_by || [];
        const downstreamNote = downstream.length
            ? t('deepAssessments.intentsTab.retireDownstreamNote', { ids: downstream.join(t('deepAssessments.intentsTab.listSep', null, '、')) }, `，并自动从下游待执行意图（${downstream.join('、')}）的前置依赖中移除此项`)
            : '';
        confirmAction({
            title: t('deepAssessments.intentsTab.retireTitle', null, '撤下此意图'),
            content: t('deepAssessments.intentsTab.retireContent', { note: downstreamNote }, `撤下后该意图不再参与后续调度与验收阻塞（已有证据、事实与回执全部保留）${downstreamNote}。是否确认撤下？`),
            okText: t('deepAssessments.intentsTab.confirmRetire', null, '确认撤下'),
            danger: false,
            onOk: () => runStepControl('intent-retire', step, t('deepAssessments.intentsTab.retired', null, '已撤下此方向'), t('deepAssessments.intentsTab.retireFailed', null, '撤下方向失败'))
        });
    };

    const reconcileStep = step => {
        confirmAction({
            title: t('deepAssessments.reviewAcknowledge', null, '确认已核对'),
            content: t('deepAssessments.reviewStepHint', null, '确认只解除本步骤的待核对状态，不会自动执行；原有进度和证据保留。'),
            okText: t('deepAssessments.reviewAcknowledge', null, '确认已核对'),
            danger: false,
            onOk: async () => {
                setReconciling(true);
                try {
                    const fresh = await api.get(`/deep-assessments/${id}/steps/${step.id}`);
                    await api.post(`/deep-assessments/${id}/control/reconcile`, {
                        revision: fresh?.revision,
                        step_id: step.id,
                        reconciled: true,
                        cleanup_confirmed: true
                    });
                    toastSuccess(t('deepAssessments.reviewSaved', null, '已记录核对，待核对列表已更新'));
                    setSelected(null);
                    await resource.reload();
                    onChanged?.();
                } catch (error) {
                    toastError(error, t('deepAssessments.intentsTab.reconcileFailed', null, '核对失败'));
                } finally {
                    setReconciling(false);
                }
            }
        });
    };

    const statusOptions = useMemo(() => {
        const keys = STATUS_ORDER.filter(key => counts[key]);
        Object.keys(counts).forEach(key => { if (!keys.includes(key)) keys.push(key); });
        return [
            { value: '', label: `${t('deepAssessments.all', null, '全部状态')} · ${data?.total ?? 0}` },
            ...keys.map(key => ({ value: key, label: `${statusText(t, key)} · ${counts[key]}` }))
        ];
    }, [counts, data?.total, t]);

    const columns = [
        {
            title: t('deepAssessments.status', null, '状态'),
            dataIndex: 'status',
            width: 140,
            render: value => <StatusTag status={value} label={statusText(t, value)} />
        },
        {
            title: t('deepAssessments.intents', null, '意图'),
            dataIndex: 'title',
            ellipsis: true,
            render: (value, record) => (
                <div className="assessment-list-name">
                    <div className="assessment-intent-title-row">
                        <Text ellipsis={{ showTooltip: true }}>{value || record.id}</Text>
                        {record.status === 'pending' && record.user_paused ? (
                            <Tag size="small" color="amber" className="assessment-finding-tag">{t('deepAssessments.intentsTab.manualPaused', null, '手动暂停')}</Tag>
                        ) : null}
                        {record.status === 'pending' && !record.user_paused && record.dependency_deadlocked && record.unmet_depends_on?.length ? (
                            <Tag size="small" color="orange" className="assessment-finding-tag">
                                {t('deepAssessments.intentsTab.blockedBy', { ids: record.unmet_depends_on.map(u => u.id).join(', ') }, `前置受阻: ${record.unmet_depends_on.map(u => u.id).join(', ')}`)}
                            </Tag>
                        ) : null}
                        {record.status === 'pending' && !record.user_paused && !record.dependency_deadlocked && !record.ready && record.unmet_depends_on?.length ? (
                            <Tag size="small" color="grey" className="assessment-finding-tag">
                                {t('deepAssessments.intentsTab.waitingFor', { ids: record.unmet_depends_on.map(u => u.id).join(', ') }, `等待前置: ${record.unmet_depends_on.map(u => u.id).join(', ')}`)}
                            </Tag>
                        ) : null}
                        {['blocked', 'failed', 'interrupted'].includes(record.status) && record.depended_by?.length ? (
                            <Tag size="small" color="red" className="assessment-finding-tag">
                                {t('deepAssessments.intentsTab.blockingDownstream', { ids: record.depended_by.join(', ') }, `阻塞下游: ${record.depended_by.join(', ')}`)}
                            </Tag>
                        ) : null}
                    </div>
                    {record.summary ? <Text type="tertiary" size="small" className="assessment-ellipsis">{truncateText(record.summary, 120)}</Text> : null}
                </div>
            )
        },
        {
            title: t('deepAssessments.priority', null, '优先级'),
            dataIndex: 'priority',
            width: 90,
            render: value => value || 100
        },
        {
            title: t('deepAssessments.assets', null, '关联资产'),
            dataIndex: 'asset_ids',
            width: 100,
            render: value => (value || []).length || '—'
        },
        {
            title: t('deepAssessments.evidence', null, '证据回执'),
            dataIndex: 'evidence',
            width: 100,
            render: value => (value || []).length || '—'
        },
        {
            title: t('deepAssessments.segments', null, '执行分段'),
            dataIndex: 'attempts',
            width: 90,
            render: value => formatNumber(value || 0)
        },
        {
            title: t('deepAssessments.workbench.recent', null, '最近进展'),
            dataIndex: 'last_progress',
            width: 220,
            ellipsis: true,
            render: value => value ? <Text type="tertiary" ellipsis={{ showTooltip: true }}>{value}</Text> : '—'
        }
    ];

    return (
        <div className="assessment-tab">
            <SectionCard
                title={t('deepAssessments.plan', null, '意图队列')}
                description={t('deepAssessments.intentsTab.description', null, '队列按优先级排序；状态只表示执行情况，不代表漏洞或完成结论。')}
                extra={<Button size="small" onClick={() => resource.reload()} loading={resource.loading}>{t('deepAssessments.refresh', null, '刷新')}</Button>}
            >
                <div className="assessment-toolbar">
                    <Select
                        value={status}
                        onChange={value => onStatusChange?.(value || '')}
                        optionList={statusOptions}
                        style={{ width: 200 }}
                    />
                    <Text type="tertiary">{t('deepAssessments.intentsTab.totalIntents', { count: data?.total ?? 0 }, `共 ${data?.total ?? 0} 条意图`)}</Text>
                </div>
                <ErrorBanner error={resource.error} onRetry={() => resource.reload()} />
                <DataTable
                    columns={columns}
                    dataSource={intents}
                    rowKey="id"
                    loading={resource.loading}
                    pagination={false}
                    scroll={{ x: 1040 }}
                    onRow={record => ({
                        onClick: () => setSelected(record),
                        style: { cursor: 'pointer' }
                    })}
                    emptyText={t('deepAssessments.noIntents', null, '暂无意图，开始测评后由规划器逐步生成探索方向。')}
                />
                <div className="assessment-pager">
                    <Space>
                        <Button size="small" disabled={offset === 0} onClick={() => setOffset(value => Math.max(0, value - 20))}>
                            {t('deepAssessments.previous', null, '上一页')}
                        </Button>
                        <Text type="tertiary">{intents.length ? `${offset + 1} - ${offset + intents.length}` : '0'}</Text>
                        <Button size="small" disabled={!data?.has_more} onClick={() => setOffset(value => value + 20)}>
                            {t('deepAssessments.next', null, '下一页')}
                        </Button>
                    </Space>
                </div>
            </SectionCard>

            <Drawer
                visible={Boolean(selectedEnriched)}
                onCancel={() => setSelected(null)}
                title={selectedEnriched?.title || t('deepAssessments.intentsTab.detailTitle', null, '意图详情')}
                width={560}
                footer={null}
            >
                {selectedEnriched ? (
                    <div className="assessment-drawer">
                        {canWrite && !archived && !isTaskTerminal ? (
                            <Space wrap>
                                {taskStatus === 'running' && ['pending', 'running'].includes(selectedEnriched.status) && !selectedEnriched.user_paused ? (
                                    <Button
                                        onClick={() => runStepControl('intent-pause', selectedEnriched, t('deepAssessments.intentsTab.pauseRequested', null, '已提交此方向的暂停请求'), t('deepAssessments.intentsTab.pauseFailed', null, '暂停方向失败'))}
                                        loading={actionBusy === 'intent-pause'}
                                        disabled={Boolean(actionBusy)}
                                    >
                                        {t('deepAssessments.intentsTab.pauseAction', null, '暂停此方向')}
                                    </Button>
                                ) : null}
                                {selectedEnriched.status === 'paused' ? (
                                    <Button
                                        theme="solid"
                                        type="primary"
                                        onClick={() => runStepControl('intent-resume', selectedEnriched, t('deepAssessments.intentsTab.resumeQueued', null, '已恢复此方向排队'), t('deepAssessments.intentsTab.resumeFailed', null, '恢复方向失败'))}
                                        loading={actionBusy === 'intent-resume'}
                                        disabled={Boolean(actionBusy)}
                                    >
                                        {t('deepAssessments.intentsTab.resumeAction', null, '继续此方向')}
                                    </Button>
                                ) : null}
                                {selectedEnriched.status === 'pending' && !selectedEnriched.user_paused && selectedEnriched.direct_dead_depends_on?.length > 0 ? (
                                    <Button
                                        theme="solid"
                                        type="primary"
                                        onClick={() => runStepControl('intent-unblock', selectedEnriched, t('deepAssessments.intentsTab.unblocked', null, '已解除受阻前置依赖'), t('deepAssessments.intentsTab.unblockFailed', null, '解除受阻前置失败'))}
                                        loading={actionBusy === 'intent-unblock'}
                                        disabled={Boolean(actionBusy)}
                                    >
                                        {t('deepAssessments.intentsTab.unblockAction', null, '解除受阻前置')}
                                    </Button>
                                ) : null}
                                {['blocked', 'failed', 'interrupted'].includes(selectedEnriched.status) && !isTaskActive && canExecute ? (
                                    <Button
                                        onClick={() => runStepControl('retry', selectedEnriched, t('deepAssessments.intentsTab.retried', null, '已将此方向重新加入待执行队列'), t('deepAssessments.intentsTab.retryFailed', null, '重试方向失败'), { reconciled: true, cleanup_confirmed: true })}
                                        loading={actionBusy === 'retry'}
                                        disabled={Boolean(actionBusy)}
                                    >
                                        {t('deepAssessments.intentsTab.retryAction', null, '重试此方向')}
                                    </Button>
                                ) : null}
                                {['blocked', 'failed', 'interrupted', 'pending'].includes(selectedEnriched.status) && !selectedEnriched.user_paused ? (
                                    <Button
                                        onClick={() => retireIntent(selectedEnriched)}
                                        loading={actionBusy === 'intent-retire'}
                                        disabled={Boolean(actionBusy)}
                                    >
                                        {t('deepAssessments.intentsTab.retireAction', null, '撤下此方向')}
                                    </Button>
                                ) : null}
                            </Space>
                        ) : null}
                        <KeyValueList
                            columns={2}
                            items={[
                                { label: t('deepAssessments.status', null, '状态'), value: <StatusTag status={selectedEnriched.status} label={statusText(t, selectedEnriched.status)} /> },
                                { label: t('deepAssessments.intentsTab.intentId', null, '意图 ID'), value: selectedEnriched.id },
                                { label: t('deepAssessments.priority', null, '优先级'), value: selectedEnriched.priority || 100 },
                                { label: t('deepAssessments.segments', null, '执行分段'), value: selectedEnriched.attempts || 0 },
                                { label: t('deepAssessments.intentsTab.manualPaused', null, '手动暂停'), value: selectedEnriched.user_paused ? t('common.yes', null, '是') : t('common.no', null, '否') },
                                { label: t('deepAssessments.workbench.conversation', null, '执行会话'), value: selectedEnriched.conversation_id || '—' },
                                { label: t('deepAssessments.assets', null, '关联资产'), value: (selectedEnriched.asset_ids || []).join(', ') || '—' },
                                { label: t('deepAssessments.intentSources', null, '来源节点'), value: (selectedEnriched.source_ids || []).join(', ') || '—' },
                                {
                                    label: t('deepAssessments.intentsTab.predecessorIntents', null, '前置意图'),
                                    value: (selectedEnriched.depends_on || []).length ? (
                                        <Space wrap spacing={4}>
                                            {selectedEnriched.depends_on.map(depId => {
                                                const parent = stepMap.get(depId);
                                                const depStatus = parent?.status || (selectedEnriched.unmet_depends_on || []).find(u => u.id === depId)?.status || 'completed';
                                                const color = depStatus === 'completed' ? 'green'
                                                    : ['blocked', 'failed', 'retired', 'interrupted', 'missing'].includes(depStatus) ? 'orange'
                                                    : 'grey';
                                                return (
                                                    <Tag key={depId} size="small" color={color}>
                                                        {depId} · {statusText(t, depStatus)}
                                                    </Tag>
                                                );
                                            })}
                                        </Space>
                                    ) : '—'
                                },
                                {
                                    label: t('deepAssessments.intentsTab.downstreamDependents', null, '下游依赖此项'),
                                    value: selectedEnriched.depended_by?.length ? selectedEnriched.depended_by.join(', ') : '—'
                                },
                                { label: t('deepAssessments.evidenceIDs', null, '证据引用'), value: (selectedEnriched.evidence || []).join(', ') || '—' }
                            ]}
                        />
                        <section className="assessment-section">
                            <Text strong>{t('deepAssessments.nodeReader.instruction', null, '执行说明')}</Text>
                            <Paragraph className="assessment-pre">{selectedEnriched.instruction || '—'}</Paragraph>
                        </section>
                        <section className="assessment-section">
                            <Text strong>{t('deepAssessments.nodeReader.summary', null, '结果摘要')}</Text>
                            <Paragraph className="assessment-pre">{selectedEnriched.summary || '—'}</Paragraph>
                        </section>
                        {selectedEnriched.last_progress ? (
                            <section className="assessment-section">
                                <Text strong>{t('deepAssessments.workbench.recent', null, '最近进展')}</Text>
                                <Paragraph className="assessment-pre">{selectedEnriched.last_progress}</Paragraph>
                            </section>
                        ) : null}
                        {Array.isArray(selectedEnriched.guidance) && selectedEnriched.guidance.length ? (
                            <section className="assessment-section">
                                <Text strong>{t('deepAssessments.intentsTab.targetedGuidance', null, '定向补充')}</Text>
                                {selectedEnriched.guidance.map((note, index) => (
                                    <div key={`${index}-${note.slice(0, 8)}`} className="assessment-guidance-item">
                                        <Tag size="small" color="grey">#{index + 1}</Tag>
                                        <Paragraph className="assessment-pre">{note}</Paragraph>
                                    </div>
                                ))}
                            </section>
                        ) : null}
                        {['uncertain', 'cleanup_unconfirmed'].includes(selectedEnriched.status) ? (
                            <section className="assessment-section">
                                <Text strong>{t('deepAssessments.states.needs_review', null, '待核对')}</Text>
                                <Paragraph type="tertiary" className="assessment-hint">
                                    {t('deepAssessments.intentsTab.reviewHintStopped', null, '确认只解除本步骤的待核对状态，不会自动执行；仍有结果不明的调用时请保持停止。')}
                                </Paragraph>
                                <Button
                                    size="small"
                                    theme="solid"
                                    type="primary"
                                    disabled={!canWrite || archived}
                                    loading={reconciling}
                                    onClick={() => reconcileStep(selectedEnriched)}
                                >
                                    {t('deepAssessments.reviewAcknowledge', null, '确认已核对')}
                                </Button>
                            </section>
                        ) : null}
                        {selectedEnriched.conversations?.length ? (
                            <section className="assessment-section">
                                <Text strong>{t('deepAssessments.intentsTab.historyConversations', null, '历史执行会话')}</Text>
                                <Paragraph className="assessment-pre">{selectedEnriched.conversations.join('\n')}</Paragraph>
                            </section>
                        ) : null}
                    </div>
                ) : null}
            </Drawer>
        </div>
    );
}
