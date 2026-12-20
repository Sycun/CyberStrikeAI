/** Intent (step) queue: server-side pagination, status filtering, and single-intent details. */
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
            ? t('deepAssessments.intentsTab.retireDownstreamNote', { ids: downstream.join(t('deepAssessments.intentsTab.listSep', null, ', ')) }, ", and remove it from the prerequisite dependencies of downstream pending intents ({{ids}})")
            : '';
        confirmAction({
            title: t('deepAssessments.intentsTab.retireTitle', null, "Retire this intent"),
            content: t('deepAssessments.intentsTab.retireContent', { note: downstreamNote }, "Once retired, this intent no longer participates in scheduling or acceptance blocking (existing evidence, facts, and receipts are all retained){{note}}. Confirm retirement?"),
            okText: t('deepAssessments.intentsTab.confirmRetire', null, "Confirm retirement"),
            danger: false,
            onOk: () => runStepControl('intent-retire', step, t('deepAssessments.intentsTab.retired', null, "This direction was retired"), t('deepAssessments.intentsTab.retireFailed', null, "Failed to retire direction"))
        });
    };

    const reconcileStep = step => {
        confirmAction({
            title: t('deepAssessments.reviewAcknowledge', null, "Confirm reviewed"),
            content: t('deepAssessments.reviewStepHint', null, "This clears review for this step without starting it. Existing progress and evidence are retained."),
            okText: t('deepAssessments.reviewAcknowledge', null, "Confirm reviewed"),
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
                    toastSuccess(t('deepAssessments.reviewSaved', null, "Review recorded; pending-review list updated"));
                    setSelected(null);
                    await resource.reload();
                    onChanged?.();
                } catch (error) {
                    toastError(error, t('deepAssessments.intentsTab.reconcileFailed', null, "Reconciliation failed"));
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
            { value: '', label: `${t('deepAssessments.all', null, "All statuses")} · ${data?.total ?? 0}` },
            ...keys.map(key => ({ value: key, label: `${statusText(t, key)} · ${counts[key]}` }))
        ];
    }, [counts, data?.total, t]);

    const columns = [
        {
            title: t('deepAssessments.status', null, "Status"),
            dataIndex: 'status',
            width: 140,
            render: value => <StatusTag status={value} label={statusText(t, value)} />
        },
        {
            title: t('deepAssessments.intents', null, "Intents"),
            dataIndex: 'title',
            ellipsis: true,
            render: (value, record) => (
                <div className="assessment-list-name">
                    <div className="assessment-intent-title-row">
                        <Text ellipsis={{ showTooltip: true }}>{value || record.id}</Text>
                        {record.status === 'pending' && record.user_paused ? (
                            <Tag size="small" color="amber" className="assessment-finding-tag">{t('deepAssessments.intentsTab.manualPaused', null, "Manually paused")}</Tag>
                        ) : null}
                        {record.status === 'pending' && !record.user_paused && record.dependency_deadlocked && record.unmet_depends_on?.length ? (
                            <Tag size="small" color="orange" className="assessment-finding-tag">
                                {t('deepAssessments.intentsTab.blockedBy', { ids: record.unmet_depends_on.map(u => u.id).join(', ') }, "Blocked by prerequisite: {{ids}}")}
                            </Tag>
                        ) : null}
                        {record.status === 'pending' && !record.user_paused && !record.dependency_deadlocked && !record.ready && record.unmet_depends_on?.length ? (
                            <Tag size="small" color="grey" className="assessment-finding-tag">
                                {t('deepAssessments.intentsTab.waitingFor', { ids: record.unmet_depends_on.map(u => u.id).join(', ') }, "Waiting for prerequisite: {{ids}}")}
                            </Tag>
                        ) : null}
                        {['blocked', 'failed', 'interrupted'].includes(record.status) && record.depended_by?.length ? (
                            <Tag size="small" color="red" className="assessment-finding-tag">
                                {t('deepAssessments.intentsTab.blockingDownstream', { ids: record.depended_by.join(', ') }, "Blocking downstream: {{ids}}")}
                            </Tag>
                        ) : null}
                    </div>
                    {record.summary ? <Text type="tertiary" size="small" className="assessment-ellipsis">{truncateText(record.summary, 120)}</Text> : null}
                </div>
            )
        },
        {
            title: t('deepAssessments.priority', null, "Priority"),
            dataIndex: 'priority',
            width: 90,
            render: value => value || 100
        },
        {
            title: t('deepAssessments.assets', null, "Linked assets"),
            dataIndex: 'asset_ids',
            width: 100,
            render: value => (value || []).length || '—'
        },
        {
            title: t('deepAssessments.evidence', null, "Execution receipts"),
            dataIndex: 'evidence',
            width: 100,
            render: value => (value || []).length || '—'
        },
        {
            title: t('deepAssessments.segments', null, "Segments"),
            dataIndex: 'attempts',
            width: 90,
            render: value => formatNumber(value || 0)
        },
        {
            title: t('deepAssessments.workbench.recent', null, "Recent progress"),
            dataIndex: 'last_progress',
            width: 220,
            ellipsis: true,
            render: value => value ? <Text type="tertiary" ellipsis={{ showTooltip: true }}>{value}</Text> : '—'
        }
    ];

    return (
        <div className="assessment-tab">
            <SectionCard
                title={t('deepAssessments.plan', null, "Intent queue")}
                description={t('deepAssessments.intentsTab.description', null, "The queue is sorted by priority; status only reflects execution and does not represent vulnerability or completion conclusions.")}
                extra={<Button size="small" onClick={() => resource.reload()} loading={resource.loading}>{t('deepAssessments.refresh', null, "Refresh")}</Button>}
            >
                <div className="assessment-toolbar">
                    <Select
                        value={status}
                        onChange={value => onStatusChange?.(value || '')}
                        optionList={statusOptions}
                        style={{ width: 200 }}
                    />
                    <Text type="tertiary">{t('deepAssessments.intentsTab.totalIntents', { count: data?.total ?? 0 }, "{{count}} intents in total")}</Text>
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
                    emptyText={t('deepAssessments.noIntents', null, "No planned items yet.")}
                />
                <div className="assessment-pager">
                    <Space>
                        <Button size="small" disabled={offset === 0} onClick={() => setOffset(value => Math.max(0, value - 20))}>
                            {t('deepAssessments.previous', null, "Previous")}
                        </Button>
                        <Text type="tertiary">{intents.length ? `${offset + 1} - ${offset + intents.length}` : '0'}</Text>
                        <Button size="small" disabled={!data?.has_more} onClick={() => setOffset(value => value + 20)}>
                            {t('deepAssessments.next', null, "Next")}
                        </Button>
                    </Space>
                </div>
            </SectionCard>

            <Drawer
                visible={Boolean(selectedEnriched)}
                onCancel={() => setSelected(null)}
                title={selectedEnriched?.title || t('deepAssessments.intentsTab.detailTitle', null, "Intent details")}
                width={560}
                footer={null}
            >
                {selectedEnriched ? (
                    <div className="assessment-drawer">
                        {canWrite && !archived && !isTaskTerminal ? (
                            <Space wrap>
                                {taskStatus === 'running' && ['pending', 'running'].includes(selectedEnriched.status) && !selectedEnriched.user_paused ? (
                                    <Button
                                        onClick={() => runStepControl('intent-pause', selectedEnriched, t('deepAssessments.intentsTab.pauseRequested', null, "Pause request submitted for this direction"), t('deepAssessments.intentsTab.pauseFailed', null, "Failed to pause direction"))}
                                        loading={actionBusy === 'intent-pause'}
                                        disabled={Boolean(actionBusy)}
                                    >
                                        {t('deepAssessments.intentsTab.pauseAction', null, "Pause this direction")}
                                    </Button>
                                ) : null}
                                {selectedEnriched.status === 'paused' ? (
                                    <Button
                                        theme="solid"
                                        type="primary"
                                        onClick={() => runStepControl('intent-resume', selectedEnriched, t('deepAssessments.intentsTab.resumeQueued', null, "This direction was re-queued"), t('deepAssessments.intentsTab.resumeFailed', null, "Failed to resume direction"))}
                                        loading={actionBusy === 'intent-resume'}
                                        disabled={Boolean(actionBusy)}
                                    >
                                        {t('deepAssessments.intentsTab.resumeAction', null, "Resume this direction")}
                                    </Button>
                                ) : null}
                                {selectedEnriched.status === 'pending' && !selectedEnriched.user_paused && selectedEnriched.direct_dead_depends_on?.length > 0 ? (
                                    <Button
                                        theme="solid"
                                        type="primary"
                                        onClick={() => runStepControl('intent-unblock', selectedEnriched, t('deepAssessments.intentsTab.unblocked', null, "Blocked prerequisites cleared"), t('deepAssessments.intentsTab.unblockFailed', null, "Failed to clear blocked prerequisites"))}
                                        loading={actionBusy === 'intent-unblock'}
                                        disabled={Boolean(actionBusy)}
                                    >
                                        {t('deepAssessments.intentsTab.unblockAction', null, "Clear blocked prerequisites")}
                                    </Button>
                                ) : null}
                                {['blocked', 'failed', 'interrupted'].includes(selectedEnriched.status) && !isTaskActive && canExecute ? (
                                    <Button
                                        onClick={() => runStepControl('retry', selectedEnriched, t('deepAssessments.intentsTab.retried', null, "This direction was re-queued for execution"), t('deepAssessments.intentsTab.retryFailed', null, "Failed to retry direction"), { reconciled: true, cleanup_confirmed: true })}
                                        loading={actionBusy === 'retry'}
                                        disabled={Boolean(actionBusy)}
                                    >
                                        {t('deepAssessments.intentsTab.retryAction', null, "Retry this direction")}
                                    </Button>
                                ) : null}
                                {['blocked', 'failed', 'interrupted', 'pending'].includes(selectedEnriched.status) && !selectedEnriched.user_paused ? (
                                    <Button
                                        onClick={() => retireIntent(selectedEnriched)}
                                        loading={actionBusy === 'intent-retire'}
                                        disabled={Boolean(actionBusy)}
                                    >
                                        {t('deepAssessments.intentsTab.retireAction', null, "Retire this direction")}
                                    </Button>
                                ) : null}
                            </Space>
                        ) : null}
                        <KeyValueList
                            columns={2}
                            items={[
                                { label: t('deepAssessments.status', null, "Status"), value: <StatusTag status={selectedEnriched.status} label={statusText(t, selectedEnriched.status)} /> },
                                { label: t('deepAssessments.intentsTab.intentId', null, "Intent ID"), value: selectedEnriched.id },
                                { label: t('deepAssessments.priority', null, "Priority"), value: selectedEnriched.priority || 100 },
                                { label: t('deepAssessments.segments', null, "Segments"), value: selectedEnriched.attempts || 0 },
                                { label: t('deepAssessments.intentsTab.manualPaused', null, "Manually paused"), value: selectedEnriched.user_paused ? t('common.yes', null, "Yes") : t('common.no', null, "No") },
                                { label: t('deepAssessments.workbench.conversation', null, "Execution session"), value: selectedEnriched.conversation_id || '—' },
                                { label: t('deepAssessments.assets', null, "Linked assets"), value: (selectedEnriched.asset_ids || []).join(', ') || '—' },
                                { label: t('deepAssessments.intentSources', null, "Source nodes"), value: (selectedEnriched.source_ids || []).join(', ') || '—' },
                                {
                                    label: t('deepAssessments.intentsTab.predecessorIntents', null, "Prerequisite intents"),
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
                                    label: t('deepAssessments.intentsTab.downstreamDependents', null, "Downstream depends on this"),
                                    value: selectedEnriched.depended_by?.length ? selectedEnriched.depended_by.join(', ') : '—'
                                },
                                { label: t('deepAssessments.evidenceIDs', null, "Evidence references"), value: (selectedEnriched.evidence || []).join(', ') || '—' }
                            ]}
                        />
                        <section className="assessment-section">
                            <Text strong>{t('deepAssessments.nodeReader.instruction', null, "Instructions")}</Text>
                            <Paragraph className="assessment-pre">{selectedEnriched.instruction || '—'}</Paragraph>
                        </section>
                        <section className="assessment-section">
                            <Text strong>{t('deepAssessments.nodeReader.summary', null, "Result summary")}</Text>
                            <Paragraph className="assessment-pre">{selectedEnriched.summary || '—'}</Paragraph>
                        </section>
                        {selectedEnriched.last_progress ? (
                            <section className="assessment-section">
                                <Text strong>{t('deepAssessments.workbench.recent', null, "Recent progress")}</Text>
                                <Paragraph className="assessment-pre">{selectedEnriched.last_progress}</Paragraph>
                            </section>
                        ) : null}
                        {Array.isArray(selectedEnriched.guidance) && selectedEnriched.guidance.length ? (
                            <section className="assessment-section">
                                <Text strong>{t('deepAssessments.intentsTab.targetedGuidance', null, "Targeted follow-up")}</Text>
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
                                <Text strong>{t('deepAssessments.states.needs_review', null, "Needs reconciliation")}</Text>
                                <Paragraph type="tertiary" className="assessment-hint">
                                    {t('deepAssessments.intentsTab.reviewHintStopped', null, "Confirmation only clears the pending-review state of this step and does not start it; keep the task stopped if calls with unknown results remain.")}
                                </Paragraph>
                                <Button
                                    size="small"
                                    theme="solid"
                                    type="primary"
                                    disabled={!canWrite || archived}
                                    loading={reconciling}
                                    onClick={() => reconcileStep(selectedEnriched)}
                                >
                                    {t('deepAssessments.reviewAcknowledge', null, "Confirm reviewed")}
                                </Button>
                            </section>
                        ) : null}
                        {selectedEnriched.conversations?.length ? (
                            <section className="assessment-section">
                                <Text strong>{t('deepAssessments.intentsTab.historyConversations', null, "Past execution sessions")}</Text>
                                <Paragraph className="assessment-pre">{selectedEnriched.conversations.join('\n')}</Paragraph>
                            </section>
                        ) : null}
                    </div>
                ) : null}
            </Drawer>
        </div>
    );
}
