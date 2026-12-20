/** Run detail: run + nodeRuns, replay trace, and approval/rejection. */
import { useEffect, useState } from 'react';
import { Button, SideSheet, Space, Tag, TextArea, Timeline, Typography } from '@douyinfe/semi-ui';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { useResource } from '../../components/hooks';
import { ErrorBanner, JsonViewer, KeyValueList, confirmAction, toastError, toastSuccess } from '../../components/ui';
import { formatDateTime } from '../../lib/format';
import { runStatusView, errorProp, errText, shortHash } from './helpers';

const { Text } = Typography;

function statusTag(status, t) {
    const meta = runStatusView(status, t);
    return <Tag size="small" color={meta.color}>{meta.label}</Tag>;
}

export default function RunDetailDrawer({ runId, visible, canExecute, onClose, onChanged }) {
    const t = useT();
    const [comment, setComment] = useState('');
    const [busy, setBusy] = useState(false);

    const detail = useResource(
        () => (runId ? api.get(`/workflows/runs/${encodeURIComponent(runId)}`) : Promise.resolve(null)),
        [runId]
    );
    const replay = useResource(
        () => (runId ? api.get(`/workflows/runs/${encodeURIComponent(runId)}/replay`) : Promise.resolve(null)),
        [runId]
    );

    const run = detail.data?.run || null;

    useEffect(() => {
        if (visible && runId) {
            detail.reload({ silent: true });
            replay.reload({ silent: true });
        }
    }, [visible, runId]); // eslint-disable-line react-hooks/exhaustive-deps

    const nodeRuns = detail.data?.nodeRuns || [];
    const steps = replay.data?.steps || [];

    const decide = (approved) => confirmAction({
        title: approved
            ? t('workflows.run.approveTitle', null, "Approve run")
            : t('workflows.run.rejectTitle', null, "Reject run"),
        content: approved
            ? t('workflows.run.approveConfirm', null, "Approve this workflow's approval node and continue execution?")
            : t('workflows.run.rejectConfirm', null, "Reject this workflow's approval node? The run will end as failed."),
        okText: t('common.confirm', null, "Confirm"),
        danger: !approved,
        onOk: async () => {
            setBusy(true);
            try {
                await api.post(`/workflows/runs/${encodeURIComponent(runId)}/resume`, { approved, comment });
                toastSuccess(approved ? t('workflows.run.approved', null, "Approved") : t('workflows.run.rejected', null, "Rejected"));
                setComment('');
                detail.reload({ silent: true });
                replay.reload({ silent: true });
                onChanged?.();
            } catch (error) {
                toastError(errText(error, t('workflows.run.approveFailed', null, "Could not submit the approval")));
            } finally {
                setBusy(false);
            }
        }
    });

    return (
        <SideSheet
            visible={visible}
            width={820}
            title={t('workflows.dryRunTrace', null, "Dry-run trace")}
            onCancel={onClose}
            footer={(
                <Space>
                    {run?.status === 'awaiting_hitl' && canExecute ? (
                        <>
                            <TextArea
                                value={comment}
                                rows={1}
                                placeholder={t('hitl.review.note', null, "Review note (optional)")}
                                onChange={value => setComment(value)}
                                style={{ width: 240 }}
                            />
                            <Button type="primary" loading={busy} onClick={() => decide(true)}>{t('hitl.decisionApprove', null, "Approve")}</Button>
                            <Button type="danger" loading={busy} onClick={() => decide(false)}>{t('hitl.decisionReject', null, "Reject")}</Button>
                        </>
                    ) : null}
                    <Button onClick={onClose}>{t('common.close', null, "Close")}</Button>
                </Space>
            )}
        >
            <ErrorBanner error={errorProp(detail.error)} onRetry={() => detail.reload()} />
            {run ? (
                <div className="workflow-detail-stack">
                    <div className="workflow-detail-tags">
                        {statusTag(run.status, t)}
                        <Text type="tertiary" size="small">
                            {t('workflows.record', null, "Run")} <code>{shortHash(run.id, 16)}</code>
                        </Text>
                    </div>

                    <KeyValueList
                        columns={2}
                        items={[
                            { label: t('workflows.run.workflow', null, "Workflow"), value: <code>{run.workflow_id}</code> },
                            { label: t('common.tableVersion', null, "Version"), value: run.workflow_version ?? '—' },
                            { label: t('common.conversation', null, "Conversation"), value: run.conversation_id || '—' },
                            { label: t('workflows.run.project', null, "Project"), value: run.project_id || '—' },
                            { label: t('workflows.startedAt', null, "Start time"), value: formatDateTime(run.started_at) },
                            { label: t('workflows.run.finishedAt', null, "Finished at"), value: formatDateTime(run.finished_at) },
                            run.pending_hitl_node_id
                                ? { label: t('workflows.pendingNode', null, "Awaiting approval"), value: <code>{run.pending_hitl_node_id}</code> }
                                : null,
                            run.error ? { label: t('workflows.run.error', null, "Error"), value: <Text type="danger" size="small">{run.error}</Text> } : null
                        ]}
                    />

                    <div>
                        <Text strong>{t('workflows.run.nodeRuns', { count: nodeRuns.length }, "Node runs ({{count}})")}</Text>
                        <Timeline className="workflow-timeline">
                            {nodeRuns.length ? nodeRuns.map(node => (
                                <Timeline.Item
                                    key={node.id}
                                    time={formatDateTime(node.started_at)}
                                    type={node.status === 'failed' ? 'error' : node.status === 'completed' ? 'success' : 'ongoing'}
                                >
                                    <div className="workflow-timeline-item">
                                        <div>
                                            <code>{node.node_id}</code> {statusTag(node.status, t)}
                                        </div>
                                        {node.error ? <Text type="danger" size="small">{node.error}</Text> : null}
                                        {node.output_json
                                            ? <JsonViewer value={safeParse(node.output_json)} title="output" collapsed />
                                            : null}
                                    </div>
                                </Timeline.Item>
                            )) : <Text type="tertiary" size="small">{t('workflows.run.noNodeRuns', null, "No node runs yet")}</Text>}
                        </Timeline>
                    </div>

                    <div>
                        <Text strong>{t('workflows.dryRunTrace', null, "Dry-run trace")}{t('workflows.run.stepsCount', { count: steps.length }, " ({{count}} steps)")}</Text>
                        <Timeline className="workflow-timeline">
                            {steps.length ? steps.map(step => (
                                <Timeline.Item
                                    key={step.nodeRunId || `${step.step}-${step.nodeId}`}
                                    time={formatDateTime(step.startedAt)}
                                    type={step.status === 'failed' ? 'error' : step.status === 'completed' ? 'success' : 'ongoing'}
                                >
                                    <div className="workflow-timeline-item">
                                        <div>
                                            <Text strong size="small">#{step.step}</Text> <code>{step.nodeId}</code> {statusTag(step.status, t)}
                                        </div>
                                        {step.error ? <Text type="danger" size="small">{step.error}</Text> : null}
                                        <JsonViewer value={{ input: step.input, output: step.output }} title="step" collapsed />
                                    </div>
                                </Timeline.Item>
                            )) : <Text type="tertiary" size="small">{t('workflows.dryRunNoTrace', null, "No trace")}</Text>}
                        </Timeline>
                    </div>

                    <JsonViewer value={run} title="run" collapsed />
                </div>
            ) : null}
        </SideSheet>
    );
}

function safeParse(raw) {
    try {
        return JSON.parse(raw);
    } catch (error) {
        return { raw };
    }
}
