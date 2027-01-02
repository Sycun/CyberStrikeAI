/** 概览：统计、目标与验收要求、事件时间线。 */
import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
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
    waiting_window: 'warning',
    window_resumed: 'success',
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
            {t('deepAssessments.overviewTab.collectionNote', { name: info.name, total, observed }, `本次范围 ${info.name}：可见资产 ${total} 个，已确认观察 ${observed} 个。项目历史观察和逐项验收分开统计，缺证据的必验项保持未完成。`)}
        </Text>
    );
}

function TriggeredConversationsCard({ taskId }) {
    const t = useT();
    const navigate = useNavigate();
    const [items, setItems] = useState([]);
    useEffect(() => {
        if (!taskId) return undefined;
        let cancelled = false;
        api.get(`/tasks/deep_assessment/${encodeURIComponent(taskId)}/conversations`)
            .then(res => { if (!cancelled) setItems(Array.isArray(res?.items) ? res.items : []); })
            .catch(() => { if (!cancelled) setItems([]); });
        return () => { cancelled = true; };
    }, [taskId]);
    if (!items.length) return null;
    return (
        <SectionCard title={`${t('deepAssessments.linkedConversationsTitle', null, '关联执行子会话')} (${items.length})`}>
            <Space wrap spacing={8}>
                {items.slice(0, 20).map(conv => (
                    <Button
                        key={conv.id}
                        size="small"
                        theme="light"
                        onClick={() => navigate(`/chat?conversation=${encodeURIComponent(conv.id)}`)}
                    >
                        {conv.title || conv.id.slice(0, 8)}
                    </Button>
                ))}
            </Space>
        </SectionCard>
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
        statusDetail = t('deepAssessments.states.archived', null, '已归档');
    } else if (Number.isFinite(startedAt)) {
        statusDetail = <ActiveElapsed key={startedAt} startedAt={startedAt} seconds={activeSeconds} />;
    }
    const metrics = [
        {
            id: 'status',
            label: t('deepAssessments.status', null, '状态'),
            value: <span className="assessment-status-value">{statusText(t, task.status)}</span>,
            detail: statusDetail
        },
        {
            id: 'progress',
            label: t('deepAssessments.overviewTab.progressLabel', null, '意图完成度'),
            value: `${progress.percent}%`,
            detail: t('deepAssessments.overviewTab.progressDetail', { done: progress.done, total: progress.total }, `${progress.done} / ${progress.total} 已结束`)
        },
        {
            id: 'rounds',
            label: t('deepAssessments.rounds', null, '规划轮次'),
            value: formatNumber(task.rounds || 0)
        },
        {
            id: 'tokens',
            label: t('deepAssessments.tokens', null, '累计 Token'),
            value: formatNumber(task.tokens_used || 0)
        },
        {
            id: 'review',
            label: t('deepAssessments.overviewTab.reviewLabel', null, '待核对'),
            value: formatNumber(reviewCount),
            detail: reviewCount
                ? t('deepAssessments.overviewTab.reviewNeeded', null, '需要人工确认工具结果')
                : t('deepAssessments.overviewTab.reviewNone', null, '无待核对记录')
        }
    ];

    const briefItems = [
        {
            label: t('deepAssessments.objective', null, '目标'),
            value: <Paragraph className="assessment-pre">{task.objective || '—'}</Paragraph>
        },
        {
            label: t('deepAssessments.scope', null, '补充限制与排除项'),
            value: (
                <Paragraph className="assessment-pre">
                    {task.scope && task.scope.trim() !== (task.objective || '').trim() ? task.scope : '—'}
                </Paragraph>
            )
        },
        {
            label: t('deepAssessments.criteria', null, '验收条件'),
            value: <Paragraph className="assessment-pre">{task.criteria || '—'}</Paragraph>
        },
        {
            label: t('deepAssessments.strategy', null, '最近规划路线'),
            value: <Paragraph className="assessment-pre">{task.strategy || '—'}</Paragraph>
        },
        {
            label: t('deepAssessments.summary', null, '当前结论 / 缺口'),
            value: <Paragraph className="assessment-pre">{task.summary || '—'}</Paragraph>
        }
    ];
    if (task.question) {
        briefItems.push({
            label: t('deepAssessments.question', null, '待补充信息'),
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
                title={t('deepAssessments.workbench.brief', null, '目标与测评要求')}
                extra={(
                    <Space>
                        {canWrite && !task.archived && task.status !== 'completed' && task.status !== 'cancelled' ? (
                            <Button size="small" onClick={onGuidance}>{t('deepAssessments.workbenchPage.guidance', null, '补充方向')}</Button>
                        ) : null}
                        {task.question ? <Button size="small" theme="solid" type="primary" onClick={onAnswer}>{t('deepAssessments.overviewTab.answer', null, '答复')}</Button> : null}
                        <Button size="small" onClick={() => onGoTab?.('intents')}>{t('deepAssessments.overviewTab.viewIntents', null, '查看意图')}</Button>
                    </Space>
                )}
            >
                <KeyValueList items={briefItems} columns={1} />
                <div className="assessment-facts-row">
                    <Text type="tertiary">{t('deepAssessments.overviewTab.autoResume', null, '自动续跑')}：{task.auto_resume ? t('deepAssessments.enabled', null, '已开启') : t('deepAssessments.disabled', null, '已关闭')}</Text>
                    <Text type="tertiary">{t('deepAssessments.concurrency', null, '并行步骤')}：{task.concurrency || '—'}</Text>
                    <Text type="tertiary">{t('deepAssessments.overviewTab.humanApproval', null, '人工审批')}：{task.hitl_policy || t('deepAssessments.default', null, '系统默认')}</Text>
                    {task.noise_profile ? <Text type="tertiary">{t('projects.noiseProfile', null, '噪音档位')}：{task.noise_profile}</Text> : null}
                    {task.model_profile ? <Text type="tertiary">{`${t('deepAssessments.modelProfile.label')}: ${t(`deepAssessments.modelProfile.${task.model_profile}`)}`}</Text> : null}
                    {task.pinned_playbook?.sha256 ? (
                        <Tag size="small" color="purple">
                            {`${task.pinned_playbook.name || task.agent_profile || 'playbook'} · SHA ${String(task.pinned_playbook.sha256).slice(0, 10)}`}
                        </Tag>
                    ) : null}
                    <Text type="tertiary">{t('deepAssessments.overviewTab.lastUpdated', null, '最近更新')}：{formatDateTime(task.updated_at)}</Text>
                </div>
                {Array.isArray(task.guidance) && task.guidance.length ? (
                    <div className="assessment-guidance">
                        <Text strong>{t('deepAssessments.overviewTab.humanNotes', null, '人工补充')}</Text>
                        {task.guidance.map((note, index) => (
                            <div key={`${index}-${note.slice(0, 8)}`} className="assessment-guidance-item">
                                <Text type="tertiary">#{index + 1}</Text>
                                <Paragraph className="assessment-pre">{note}</Paragraph>
                            </div>
                        ))}
                    </div>
                ) : null}
                <Paragraph type="tertiary" className="assessment-hint">
                    {t('deepAssessments.overviewTab.autoResumeHint', null, '打开页面不会自动启动任务；自动续跑只针对服务重启前的执行，草稿、手动暂停和待核对任务不会自动开始。')}
                </Paragraph>
            </SectionCard>

            <PlannerLedgerCard key={`ledger-${task.id}`} id={task.id} reloadToken={reloadToken} />

            <TriggeredConversationsCard taskId={task.id} />

            <CoverageLedger key={task.id} id={task.id} reloadToken={reloadToken} onView={() => onGoTab?.('acceptance')} />

            <SectionCard
                title={t('deepAssessments.activity', null, '运行记录')}
                description={t('deepAssessments.overviewTab.activityDescription', null, '事件按时间倒序展示；运行中每 10 秒自动拉取，页面隐藏时跳过。')}
                extra={(
                    <Space>
                        <Text type="tertiary" size="small">{t('deepAssessments.graphPanel.autoRefresh', null, '自动刷新')}</Text>
                        <Switch size="small" checked={autoRefresh} onChange={value => onAutoRefreshChange?.(Boolean(value))} />
                        <Button size="small" onClick={onRefreshEvents}>{t('deepAssessments.overviewTab.refreshNow', null, '立即刷新')}</Button>
                    </Space>
                )}
            >
                <ErrorBanner error={eventsError} onRetry={onRefreshEvents} />
                {shown.length === 0 ? (
                    <Empty title={t('deepAssessments.overviewTab.noEventsTitle', null, '暂无运行记录')} description={t('deepAssessments.overviewTab.noEventsDesc', null, '开始测评后，规划、执行与核对事件会显示在这里。')} style={{ padding: 32 }} />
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
