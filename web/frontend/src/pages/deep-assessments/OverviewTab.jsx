/** Overview: stats, objective and acceptance requirements, and event timeline. */
import { useEffect, useState } from 'react';
import { api } from '../../lib/http';
import { Button, Empty, Space, Switch, Tag, Timeline, Typography } from '@douyinfe/semi-ui';
import { useT } from '../../lib/i18n';
import { useInterval } from '../../components/hooks';
import { SectionCard, StatGrid, ErrorBanner, KeyValueList } from '../../components/ui';
import { formatDateTime, formatNumber } from '../../lib/format';
import { countsProgress, eventText, formatElapsed, isActive, statusText } from './labels';
import CoverageLedger from './CoverageLedger';
import PlannerLedgerCard from './PlannerLedgerCard';

const { Text, Paragraph } = Typography;

const TIMELINE_TYPE = {
    blocked: 'error',
    waiting_input: 'warning',
    completed: 'success',
    stop_requested: 'warning',
    stopped_no_yield: 'warning',
    model_failover: 'warning',
    retry: 'warning'
};

function ActiveElapsed({ startedAt, seconds }) {
    const t = useT();
    const [now, setNow] = useState(Date.now);
    useInterval(() => setNow(Date.now()), 1000);
    const currentRunSeconds = Math.max(0, Math.floor((now - startedAt) / 1000));
    return formatElapsed(seconds + currentRunSeconds, t);
}

function CollectionNote({ id }) {
    const t = useT();
    const [info, setInfo] = useState(null);
    useEffect(() => {
        let cancelled = false;
        api.get(`/assets/collections/${id}`)
            .then(data => { if (!cancelled) setInfo(data?.collection || null); })
            .catch(() => { if (!cancelled) setInfo(null); });
        return () => { cancelled = true; };
    }, [id]);
    if (!info) return null;
    const total = info.member_count || 0;
    const observed = info.observed || 0;
    return (
        <Text type="tertiary">
            {t('deepAssessments.overviewTab.collectionNote', { name: info.name, total, observed }, "Scope {{name}}: {{total}} visible assets, {{observed}} with confirmed observations. Project history observations and item-by-item acceptance are counted separately; mandatory items missing evidence stay incomplete.")}
        </Text>
    );
}

export default function OverviewTab({
    task, canWrite, events, eventsError, autoRefresh, onAutoRefreshChange,
    onRefreshEvents, onGoTab, onGuidance, onAnswer, reloadToken
}) {
    const t = useT();
    const counts = {};
    (task.steps || []).forEach(step => {
        counts[step.status] = (counts[step.status] || 0) + 1;
    });
    const progress = countsProgress(counts, (task.steps || []).length);
    const reviewCount = task.review_count
        || (task.steps || []).filter(step => ['uncertain', 'cleanup_unconfirmed'].includes(step.status)).length;
    const activeSeconds = task.active_seconds ?? 0;
    const startedAt = isActive(task) ? Date.parse(task.run_started_at) : NaN;
    let statusDetail = formatElapsed(activeSeconds, t);
    if (task.archived) {
        statusDetail = t('deepAssessments.states.archived', null, "Archived");
    } else if (Number.isFinite(startedAt)) {
        statusDetail = <ActiveElapsed key={startedAt} startedAt={startedAt} seconds={activeSeconds} />;
    }
    const metrics = [
        {
            id: 'status',
            label: t('deepAssessments.status', null, "Status"),
            value: <span className="assessment-status-value">{statusText(t, task.status)}</span>,
            detail: statusDetail
        },
        {
            id: 'progress',
            label: t('deepAssessments.overviewTab.progressLabel', null, "Intent completion"),
            value: `${progress.percent}%`,
            detail: t('deepAssessments.overviewTab.progressDetail', { done: progress.done, total: progress.total }, "{{done}} / {{total}} finished")
        },
        {
            id: 'rounds',
            label: t('deepAssessments.rounds', null, "Planning rounds"),
            value: formatNumber(task.rounds || 0)
        },
        {
            id: 'tokens',
            label: t('deepAssessments.tokens', null, "Tokens used"),
            value: formatNumber(task.tokens_used || 0)
        },
        {
            id: 'review',
            label: t('deepAssessments.overviewTab.reviewLabel', null, "Pending reconciliation"),
            value: formatNumber(reviewCount),
            detail: reviewCount
                ? t('deepAssessments.overviewTab.reviewNeeded', null, "Manual confirmation of tool results required")
                : t('deepAssessments.overviewTab.reviewNone', null, "No pending reconciliation records")
        }
    ];

    const briefItems = [
        {
            label: t('deepAssessments.objective', null, "Objective"),
            value: <Paragraph className="assessment-pre">{task.objective || '—'}</Paragraph>
        },
        {
            label: t('deepAssessments.scope', null, "Additional restrictions and exclusions"),
            value: (
                <Paragraph className="assessment-pre">
                    {task.scope && task.scope.trim() !== (task.objective || '').trim() ? task.scope : '—'}
                </Paragraph>
            )
        },
        {
            label: t('deepAssessments.criteria', null, "Acceptance criteria"),
            value: <Paragraph className="assessment-pre">{task.criteria || '—'}</Paragraph>
        },
        {
            label: t('deepAssessments.strategy', null, "Last planned approach"),
            value: <Paragraph className="assessment-pre">{task.strategy || '—'}</Paragraph>
        },
        {
            label: t('deepAssessments.summary', null, "Current findings / gaps"),
            value: <Paragraph className="assessment-pre">{task.summary || '—'}</Paragraph>
        }
    ];
    if (task.question) {
        briefItems.push({
            label: t('deepAssessments.question', null, "Information needed"),
            value: <Paragraph className="assessment-pre">{task.question}</Paragraph>
        });
    }

    const ordered = events.slice().reverse();
    const shown = ordered.slice(0, 120);

    return (
        <div className="assessment-tab">
            <StatGrid metrics={metrics} columns={5} />
            {task.collection_id ? <CollectionNote id={task.collection_id} /> : null}

            <SectionCard
                title={t('deepAssessments.workbench.brief', null, "Objective and assessment requirements")}
                extra={(
                    <Space>
                        {canWrite && !task.archived && task.status !== 'completed' && task.status !== 'cancelled' ? (
                            <Button size="small" onClick={onGuidance}>{t('deepAssessments.workbenchPage.guidance', null, "Add guidance")}</Button>
                        ) : null}
                        {task.question ? <Button size="small" theme="solid" type="primary" onClick={onAnswer}>{t('deepAssessments.overviewTab.answer', null, "Answer")}</Button> : null}
                        <Button size="small" onClick={() => onGoTab?.('intents')}>{t('deepAssessments.overviewTab.viewIntents', null, "View intents")}</Button>
                    </Space>
                )}
            >
                <KeyValueList items={briefItems} columns={1} />
                <div className="assessment-facts-row">
                    <Text type="tertiary">{t('deepAssessments.overviewTab.autoResume', null, "Auto-resume")}: {task.auto_resume ? t('deepAssessments.enabled', null, "Enabled") : t('deepAssessments.disabled', null, "Disabled")}</Text>
                    <Text type="tertiary">{t('deepAssessments.concurrency', null, "Parallel steps")}: {task.concurrency || '—'}</Text>
                    <Text type="tertiary">{t('deepAssessments.overviewTab.humanApproval', null, "Human approval")}: {task.hitl_policy || t('deepAssessments.default', null, "System default")}</Text>
                    {task.noise_profile ? <Text type="tertiary">{t('projects.noiseProfile', null, "Noise profile")}: {task.noise_profile}</Text> : null}
                    <Text type="tertiary">{t('deepAssessments.overviewTab.lastUpdated', null, "Last updated")}: {formatDateTime(task.updated_at)}</Text>
                </div>
                {Array.isArray(task.guidance) && task.guidance.length ? (
                    <div className="assessment-guidance">
                        <Text strong>{t('deepAssessments.overviewTab.humanNotes', null, "Human notes")}</Text>
                        {task.guidance.map((note, index) => (
                            <div key={`${index}-${note.slice(0, 8)}`} className="assessment-guidance-item">
                                <Text type="tertiary">#{index + 1}</Text>
                                <Paragraph className="assessment-pre">{note}</Paragraph>
                            </div>
                        ))}
                    </div>
                ) : null}
                <Paragraph type="tertiary" className="assessment-hint">
                    {t('deepAssessments.overviewTab.autoResumeHint', null, "Opening the page does not start the task automatically; auto-resume only applies to runs from before a service restart, while drafts, manually paused, and pending-review tasks do not start automatically.")}
                </Paragraph>
            </SectionCard>

            <PlannerLedgerCard key={`ledger-${task.id}`} id={task.id} reloadToken={reloadToken} />

            <CoverageLedger key={task.id} id={task.id} reloadToken={reloadToken} onView={() => onGoTab?.('acceptance')} />

            <SectionCard
                title={t('deepAssessments.activity', null, "Activity")}
                description={t('deepAssessments.overviewTab.activityDescription', null, "Events are shown in reverse chronological order; while running they are fetched every 10 seconds, skipped when the page is hidden.")}
                extra={(
                    <Space>
                        <Text type="tertiary" size="small">{t('deepAssessments.graphPanel.autoRefresh', null, "Auto refresh")}</Text>
                        <Switch size="small" checked={autoRefresh} onChange={value => onAutoRefreshChange?.(Boolean(value))} />
                        <Button size="small" onClick={onRefreshEvents}>{t('deepAssessments.overviewTab.refreshNow', null, "Refresh now")}</Button>
                    </Space>
                )}
            >
                <ErrorBanner error={eventsError} onRetry={onRefreshEvents} />
                {shown.length === 0 ? (
                    <Empty title={t('deepAssessments.overviewTab.noEventsTitle', null, "No activity records yet")} description={t('deepAssessments.overviewTab.noEventsDesc', null, "Once the assessment starts, planning, execution, and reconciliation events will appear here.")} style={{ padding: 32 }} />
                ) : (
                    <div className="assessment-timeline">
                        <Timeline>
                            {shown.map(event => (
                                <Timeline.Item
                                    key={event.id}
                                    time={formatDateTime(event.created_at)}
                                    type={TIMELINE_TYPE[event.kind] || 'default'}
                                >
                                    <div className="assessment-event-head">
                                        <Text strong>{eventText(t, event.kind)}</Text>
                                        {event.step_id ? <Tag size="small" color="grey">{event.step_id}</Tag> : null}
                                    </div>
                                    {event.message ? <div className="assessment-event-message">{t.stored('deepAssessments.eventMessages', event.message, event.kind || '')}</div> : null}
                                </Timeline.Item>
                            ))}
                        </Timeline>
                    </div>
                )}
            </SectionCard>
        </div>
    );
}
