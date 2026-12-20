/** Deep assessment workbench: status controls, event polling, and section tabs. */
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Banner, Button, Space, Tabs, TextArea, Typography } from '@douyinfe/semi-ui';
import { IconDelete, IconRefresh } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { useAuth } from '../../lib/auth';
import { useInterval, useResource } from '../../components/hooks';
import {
    PageHeader, Drawer, ErrorBanner, StatusTag, confirmAction, toastError, toastSuccess, toastWarning
} from '../../components/ui';
import { formatDateTime, formatNumber } from '../../lib/format';
import {
    PERM_DELETE, PERM_WRITE, analyzeTaskStall, canArchive, canCancel, canContinueStopped, canDeleteTask,
    canPause, canReopen, canRestore, canStart, isActive, isTerminal, needsReview, statusText, truncateText
} from './labels';
import { ReopenAssessmentDrawer, RuntimeConfigDrawer } from './RuntimeConfigDrawers';
import OverviewTab from './OverviewTab';
import IntentsTab from './IntentsTab';
import FactsTab from './FactsTab';
import AssetsTab from './AssetsTab';
import GraphTab from './GraphTab';
import FindingsTab from './FindingsTab';
import AcceptanceTab from './AcceptanceTab';
import EvidenceTab from './EvidenceTab';
import ReportTab from './ReportTab';
import ProgressQuestions from './ProgressQuestions';

const { Text } = Typography;

const TABS = [
    { key: 'overview', i18n: 'deepAssessments.overview', fallback: 'Overview' },
    { key: 'intents', i18n: 'deepAssessments.intents', fallback: 'Intents' },
    { key: 'facts', i18n: 'deepAssessments.facts', fallback: 'Facts' },
    { key: 'assets', i18n: 'deepAssessments.attackSurfaceGraph', fallback: 'Attack surface graph', permission: 'asset:read' },
    { key: 'graph', i18n: 'deepAssessments.graph', fallback: 'Exploration graph' },
    { key: 'findings', i18n: 'deepAssessments.findings', fallback: 'Findings', permission: 'vulnerability:read' },
    { key: 'acceptance', i18n: 'deepAssessments.acceptance.title', fallback: 'Acceptance evidence' },
    { key: 'evidence', i18n: 'deepAssessments.evidence', fallback: 'Execution receipts' },
    { key: 'report', i18n: 'deepAssessments.reportTab', fallback: 'Report' }
];

export default function Workbench({ id, tab, criterion, evidencePath, evidenceStepId, evidenceFactId, observation, onTabChange, onBack, onDeleted }) {
    const t = useT();
    const { hasPermission } = useAuth();
    const resource = useResource(() => api.get(`/deep-assessments/${id}`), [id]);
    const task = resource.data?.task || null;
    const name = task?.name?.trim();
    const objective = task?.objective?.trim();
    const repeatsName = objective === name
        || (name?.length > 1 && name.endsWith('…') && objective?.startsWith(name.slice(0, -1)));
    const [events, setEvents] = useState([]);
    const [eventsError, setEventsError] = useState(null);
    const [autoRefresh, setAutoRefresh] = useState(true);
    const [busy, setBusy] = useState('');
    const [reloadToken, setReloadToken] = useState(0);
    const [intentFilter, setIntentFilter] = useState('');
    const [messageMode, setMessageMode] = useState('');
    const [messageText, setMessageText] = useState('');
    const [configOpen, setConfigOpen] = useState(false);
    const [reopenOpen, setReopenOpen] = useState(false);
    const messageTitle = messageMode === 'answer'
        ? t('deepAssessments.answer', null, "Answer and resume")
        : t('deepAssessments.guidance', null, "Add evidence or adjust direction");
    const lastEventRef = useRef(0);
    const eventsBusyRef = useRef(false);

    const canWrite = hasPermission(PERM_WRITE);
    const canDelete = hasPermission(PERM_DELETE);
    const canExecute = hasPermission('agent:execute');

    const visibleTabs = useMemo(
        () => TABS.filter(item => !item.permission || hasPermission(item.permission)),
        [hasPermission]
    );
    const activeTab = visibleTabs.some(item => item.key === tab) ? tab : 'overview';
    const stall = useMemo(
        () => analyzeTaskStall(task, resource.data?.stall, t),
        [task, resource.data?.stall, t]
    );
    const showStallBanner = Boolean(
        task
        && !task.archived
        && !task.question
        && !needsReview(task)
        && (
            task.status === 'waiting_progress'
            || (!isActive(task) && !isTerminal(task) && stall?.deadlocked_pending?.length > 0)
        )
    );

    const loadEvents = useCallback(async (initial = false) => {
        if (!initial && eventsBusyRef.current) return;
        if (!initial && (document.hidden || !autoRefresh)) return;
        eventsBusyRef.current = true;
        try {
            const data = await api.get(
                `/deep-assessments/${id}/events`,
                initial ? { latest: 'true' } : { after: lastEventRef.current }
            );
            const list = Array.isArray(data?.events) ? data.events : [];
            if (initial) {
                setEvents(list);
                lastEventRef.current = list.length ? Number(list[list.length - 1].id) || 0 : 0;
            } else if (list.length) {
                setEvents(prev => [...prev, ...list].slice(-500));
                lastEventRef.current = Number(list[list.length - 1].id) || lastEventRef.current;
            }
            setEventsError(null);
        } catch (error) {
            if (initial) setEventsError(error);
        } finally {
            eventsBusyRef.current = false;
        }
    }, [id, autoRefresh]);

    useEffect(() => {
        lastEventRef.current = 0;
        setEvents([]);
        setEventsError(null);
        loadEvents(true);
        return () => { lastEventRef.current = 0; };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [id]);

    useEffect(() => {
        if (activeTab === 'overview') loadEvents(false);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [activeTab]);

    // Poll every 10 seconds: incremental events + silent task status refresh; skipped when the page is hidden, auto-refresh is off, or a control request is in progress.
    useInterval(() => {
        if (document.hidden) return;
        loadEvents(false);
        if (!busy) resource.reload({ silent: true });
    }, activeTab === 'overview' && autoRefresh ? 10000 : 0);

    const refreshAll = async () => {
        await resource.reload();
        setReloadToken(value => value + 1);
        loadEvents(true);
    };

    const runControl = async (action, extra = {}) => {
        if (!task || !canWrite) return;
        setBusy(action);
        try {
            const data = await api.post(`/deep-assessments/${id}/control/${action}`, {
                revision: task.revision,
                ...extra
            });
            if (data?.task) resource.setData(previous => ({ ...previous, task: data.task }));
            if (data?.start_error) toastWarning(data.start_error);
            else toastSuccess(t('deepAssessments.updated', null, "Updated"));
            setReloadToken(value => value + 1);
            loadEvents(true);
            resource.reload({ silent: true });
        } catch (error) {
            toastError(error, t('deepAssessments.controlFailed', null, "Operation failed"));
            resource.reload();
        } finally {
            setBusy('');
        }
    };

    const submitMessage = async () => {
        if (!task) return;
        const message = messageText.trim();
        if (!message) {
            toastWarning(t('deepAssessments.workbenchPage.messageRequired', null, "Enter follow-up content"));
            return;
        }
        setBusy('message');
        try {
            const data = await api.post(`/deep-assessments/${id}/control/${messageMode}`, {
                revision: task.revision,
                message
            });
            if (data?.task) resource.setData(previous => ({ ...previous, task: data.task }));
            if (data?.start_error) toastWarning(data.start_error);
            else toastSuccess(messageMode === 'answer'
                ? t('deepAssessments.workbenchPage.answered', null, "Answered and continued")
                : t('deepAssessments.workbenchPage.guidanceSubmitted', null, "Direction submitted"));
            setMessageMode('');
            setMessageText('');
            setReloadToken(value => value + 1);
            loadEvents(true);
            resource.reload({ silent: true });
        } catch (error) {
            toastError(error, t('deepAssessments.workbenchPage.submitFailed', null, "Submission failed"));
        } finally {
            setBusy('');
        }
    };

    const removeTask = () => {
        if (!task) return;
        confirmAction({
            title: t('deepAssessments.delete', null, "Delete"),
            content: t('deepAssessments.confirmDelete', null, "Delete this assessment? Linked execution conversations will remain."),
            okText: t('deepAssessments.delete', null, "Delete"),
            onOk: async () => {
                try {
                    await api.del(`/deep-assessments/${id}`);
                    toastSuccess(t('deepAssessments.deleted', null, "Assessment deleted"));
                    onDeleted?.();
                } catch (error) {
                    toastError(error, t('deepAssessments.deleteFailed', null, "Could not delete assessment"));
                }
            }
        });
    };

    const headerExtra = [
        task && canExecute ? <ProgressQuestions key={id} id={id} /> : null,
        <Button key="back" theme="borderless" onClick={onBack}>{t('deepAssessments.workbenchPage.backToList', null, "Back to list")}</Button>,
        <Button key="refresh" icon={<IconRefresh />} onClick={refreshAll} loading={resource.loading && !busy}>{t('deepAssessments.refresh', null, "Refresh")}</Button>,
        <Button
            key="start"
            theme="solid"
            type="primary"
            disabled={!canWrite || !canExecute || Boolean(busy) || !canStart(task)}
            loading={busy === 'start'}
            onClick={() => runControl('start')}
        >
            {t('deepAssessments.start', null, "Start / resume")}
        </Button>,
        <Button
            key="pause"
            disabled={!canWrite || Boolean(busy) || !canPause(task)}
            loading={busy === 'pause'}
            onClick={() => runControl('pause')}
        >
            {t('deepAssessments.pause', null, "Pause")}
        </Button>,
        <Button
            key="cancel"
            type="danger"
            disabled={!canWrite || Boolean(busy) || !canCancel(task)}
            loading={busy === 'cancel'}
            onClick={() => runControl('cancel')}
        >
            {t('deepAssessments.cancel', null, "Stop")}
        </Button>,
        canContinueStopped(task) ? (
            <Button key="continue" disabled={!canWrite || !canExecute || Boolean(busy)} loading={busy === 'continue-stopped'} onClick={() => runControl('continue-stopped')}>
                {t('deepAssessments.continueStopped', null, "Continue assessment")}
            </Button>
        ) : null,
        canReopen(task) ? (
            <Button key="reopen" theme="light" type="primary" disabled={!canWrite || !canExecute || Boolean(busy)} onClick={() => setReopenOpen(true)}>
                {t('deepAssessments.workbenchPage.reopenAppend', null, "Reopen and append objective")}
            </Button>
        ) : null,
        task && !task.archived ? (
            <Button key="runtime-cfg" disabled={!canWrite || Boolean(busy)} onClick={() => setConfigOpen(true)}>
                {t('deepAssessments.runtime.open', null, "Runtime settings")}
            </Button>
        ) : null,
        <Button
            key="archive"
            disabled={!canWrite || Boolean(busy) || (task?.archived ? !canRestore(task) : !canArchive(task))}
            loading={busy === 'archive' || busy === 'restore'}
            onClick={() => runControl(task?.archived ? 'restore' : 'archive')}
        >
            {task?.archived
                ? t('deepAssessments.restore', null, "Restore to list")
                : t('deepAssessments.archive', null, "Archive")}
        </Button>,
        <Button
            key="delete"
            type="danger"
            theme="borderless"
            icon={<IconDelete />}
            disabled={!canDelete || Boolean(busy) || !canDeleteTask(task)}
            onClick={removeTask}
        >
            {t('deepAssessments.delete', null, "Delete")}
        </Button>
    ];

    return (
        <div className="assessment-page">
            <PageHeader
                title={name || t('deepAssessments.title', null, "Deep assessments")}
                description={objective && !repeatsName ? truncateText(objective, 160) : null}
                extra={headerExtra}
            >
                <Space spacing={8} wrap className="assessment-meta">
                    {task ? <StatusTag status={task.status} label={statusText(t, task.status)} /> : null}
                    {task?.archived ? <StatusTag status="archived" label={statusText(t, 'archived')} /> : null}
                    {task && needsReview(task) ? <StatusTag status="needs_review" label={statusText(t, 'needs_review')} /> : null}
                    {task ? <Text type="tertiary">{t('deepAssessments.workbenchPage.metaModel', null, "Model")} {resource.data?.model_channel_name || task.model || t('deepAssessments.default', null, "System default")}</Text> : null}
                    {task ? <Text type="tertiary">{t('deepAssessments.workbenchPage.metaConcurrency', null, "Concurrency")} {task.concurrency || 2}</Text> : null}
                    {task?.proxy_mode ? <Text type="tertiary">{t('deepAssessments.workbenchPage.metaProxy', null, "Proxy")} {task.proxy_mode}</Text> : null}
                    {task?.role ? <Text type="tertiary">{t('deepAssessments.role', null, "Role")} {task.role}</Text> : null}
                    {task ? <Text type="tertiary">{t('deepAssessments.rounds', null, "Planning rounds")} {formatNumber(task.rounds || 0)}</Text> : null}
                    {task ? <Text type="tertiary">{t('deepAssessments.tokens', null, "Tokens used")} {formatNumber(task.tokens_used || 0)}</Text> : null}
                    {task?.created_at ? <Text type="tertiary">{t('deepAssessments.workbenchPage.createdAt', { time: formatDateTime(task.created_at) }, "Created at {{time}}")}</Text> : null}
                </Space>
            </PageHeader>

            <ErrorBanner error={resource.error} onRetry={refreshAll} />

            {task?.archived ? (
                <Banner
                    type="info"
                    bordered
                    closeIcon={null}
                    description={t('deepAssessments.workbenchPage.archivedBanner', null, "This assessment is archived. Restore it to the list to control it, link assets, or add guidance.")}
                />
            ) : null}
            {task?.status === 'blocked' ? (
                <Banner
                    type="danger"
                    bordered
                    closeIcon={null}
                    className="assessment-banner"
                    description={task.summary || t('deepAssessments.workbenchPage.blockedBanner', null, "The assessment is blocked; check the activity log to find the cause, then continue manually once resolved.")}
                >
                    <Button size="small" onClick={() => onTabChange?.('overview')}>{t('deepAssessments.workbenchPage.viewActivity', null, "View activity log")}</Button>
                </Banner>
            ) : null}
            {task?.question ? (
                <Banner
                    type="warning"
                    bordered
                    closeIcon={null}
                    className="assessment-banner"
                    description={t('deepAssessments.workbenchPage.questionBanner', { question: task.question }, "Execution requires human confirmation: {{question}}")}
                >
                    <Button size="small" theme="solid" type="primary" disabled={!canWrite || !canExecute} onClick={() => { setMessageMode('answer'); setMessageText(''); }}>
                        {t('deepAssessments.answer', null, "Answer and resume")}
                    </Button>
                </Banner>
            ) : null}
            {task && !task.archived && needsReview(task) ? (
                <Banner
                    type="warning"
                    bordered
                    closeIcon={null}
                    className="assessment-banner"
                    description={t('deepAssessments.workbenchPage.reviewBanner', { count: task.review_count || (task.steps || []).filter(step => ['uncertain', 'cleanup_unconfirmed'].includes(step.status)).length }, "{{count}} tool calls with unknown results await reconciliation. Reconciliation only updates records and does not run anything.")}
                >
                    <Button size="small" onClick={() => { setIntentFilter('uncertain'); onTabChange?.('intents'); }}>
                        {t('deepAssessments.review', null, "Review pending results")}
                    </Button>
                </Banner>
            ) : null}
            {showStallBanner ? (
                <Banner
                    type="warning"
                    bordered
                    closeIcon={null}
                    className="assessment-banner"
                    description={stall?.summary || task?.summary || t('deepAssessments.workbenchPage.stallBanner', null, "There are no ready intents to execute right now; clear prerequisite blocks or add a new direction to continue.")}
                >
                    <Space wrap>
                        {stall?.can_auto_resolve && canWrite && canExecute ? (
                            <Button
                                size="small"
                                theme="solid"
                                type="primary"
                                loading={busy === 'resolve-deadlock'}
                                disabled={Boolean(busy)}
                                onClick={() => runControl('resolve-deadlock')}
                            >
                                {t('deepAssessments.workbenchPage.resolveDeadlock', null, "Clear blocks and continue")}
                            </Button>
                        ) : null}
                        {canWrite && canExecute ? (
                            <Button
                                size="small"
                                disabled={Boolean(busy)}
                                onClick={() => { setMessageMode('guidance'); setMessageText(''); }}
                            >
                                {t('deepAssessments.workbenchPage.guidance', null, "Add guidance")}
                            </Button>
                        ) : null}
                        <Button
                            size="small"
                            onClick={() => {
                                const nextFilter = stall?.deadlocked_pending?.length ? 'pending'
                                    : stall?.blocked_ids?.length ? 'blocked'
                                    : stall?.failed_ids?.length ? 'failed'
                                    : stall?.paused_ids?.length ? 'paused'
                                    : '';
                                setIntentFilter(nextFilter);
                                onTabChange?.('intents');
                            }}
                        >
                            {t('deepAssessments.workbenchPage.viewBlocked', null, "View blocked intents")}
                        </Button>
                    </Space>
                </Banner>
            ) : null}

            <Tabs
                type="line"
                activeKey={activeTab}
                onChange={key => onTabChange?.(key)}
                tabList={visibleTabs.map(item => ({ itemKey: item.key, tab: t(item.i18n, null, item.fallback) }))}
                className="assessment-tabs"
            >
                {!task ? null : activeTab === 'overview' ? (
                    <OverviewTab
                        task={task}
                        reloadToken={reloadToken}
                        canWrite={canWrite && canExecute}
                        events={events}
                        eventsError={eventsError}
                        autoRefresh={autoRefresh}
                        onAutoRefreshChange={setAutoRefresh}
                        onRefreshEvents={() => loadEvents(true)}
                        onGoTab={onTabChange}
                        onGuidance={() => { setMessageMode('guidance'); setMessageText(''); }}
                        onAnswer={() => { setMessageMode('answer'); setMessageText(''); }}
                    />
                ) : activeTab === 'intents' ? (
                    <IntentsTab
                        id={id}
                        reloadToken={reloadToken}
                        status={intentFilter}
                        onStatusChange={setIntentFilter}
                        archived={Boolean(task.archived)}
                        taskStatus={task.status}
                        revision={task.revision}
                        steps={task.steps}
                        canExecute={canExecute}
                        onChanged={() => {
                            setReloadToken(value => value + 1);
                            resource.reload({ silent: true });
                        }}
                    />
                ) : activeTab === 'facts' ? (
                    <FactsTab id={id} reloadToken={reloadToken} task={task} />
                ) : activeTab === 'assets' ? (
                    <AssetsTab id={id} task={task} observation={observation} reloadToken={reloadToken} />
                ) : activeTab === 'graph' ? (
                    <GraphTab
                        id={id}
                        task={task}
                        reloadToken={reloadToken}
                        onGoIntents={() => onTabChange?.('intents')}
                        autoRefresh={autoRefresh}
                        onAutoRefreshChange={setAutoRefresh}
                        onRefreshTask={resource.reload}
                        refreshPaused={Boolean(busy) || resource.loading}
                    />
                ) : activeTab === 'findings' ? (
                    <FindingsTab id={id} task={task} reloadToken={reloadToken} />
                ) : activeTab === 'acceptance' ? (
                    <AcceptanceTab id={id} criterion={criterion} canWrite={canWrite && !task.archived} reloadToken={reloadToken} />
                ) : activeTab === 'evidence' ? (
                    <EvidenceTab
                        key={`${evidencePath}-${criterion}-${evidenceStepId}-${evidenceFactId}`}
                        id={id}
                        criterion={evidencePath ? criterion : 0}
                        factId={evidenceFactId}
                        stepId={evidenceStepId}
                        reloadToken={reloadToken}
                    />
                ) : (
                    <ReportTab id={id} task={task} reloadToken={reloadToken} />
                )}
            </Tabs>

            {!task && resource.loading ? <div className="assessment-loading">{t('deepAssessments.loading', null, "Loading assessment…")}</div> : null}

            <Drawer
                visible={Boolean(messageMode)}
                title={messageTitle}
                aria-label={messageTitle}
                onCancel={() => setMessageMode('')}
                width={560}
                closable={busy !== 'message'}
                closeOnEsc={busy !== 'message'}
                maskClosable={busy !== 'message'}
                footer={(
                    <div className="assessment-form-actions">
                        <Button onClick={() => setMessageMode('')} disabled={busy === 'message'}>{t('common.cancel', null, "Cancel")}</Button>
                        <Button theme="solid" onClick={submitMessage} loading={busy === 'message'} disabled={busy === 'message'}>
                            {t('deepAssessments.workbenchPage.submit', null, "Submit")}
                        </Button>
                    </div>
                )}
            >
                <p className="assessment-hint">
                    {messageMode === 'answer'
                        ? t('deepAssessments.workbenchPage.answerHint', null, "The answer is saved to human notes and clears the waiting-for-answer state, then the assessment continues automatically.")
                        : t('deepAssessments.workbenchPage.guidanceHint', null, "The current executing account can submit guidance while the assessment runs; the next planning round will read it.")}
                </p>
                <TextArea
                    value={messageText}
                    onChange={setMessageText}
                    rows={5}
                    maxLength={8000}
                    placeholder={t('deepAssessments.workbenchPage.messagePlaceholder', null, "Example: prioritize verifying authorization risks in the login API and include the raw request receipts.")}
                />
            </Drawer>

            <RuntimeConfigDrawer
                visible={configOpen}
                task={task}
                onCancel={() => setConfigOpen(false)}
                onSaved={updated => {
                    setConfigOpen(false);
                    if (updated) resource.setData(previous => ({ ...previous, task: updated }));
                    setReloadToken(value => value + 1);
                    loadEvents(true);
                    resource.reload({ silent: true });
                }}
            />

            <ReopenAssessmentDrawer
                visible={reopenOpen}
                task={task}
                onCancel={() => setReopenOpen(false)}
                onSaved={updated => {
                    setReopenOpen(false);
                    if (updated) resource.setData(previous => ({ ...previous, task: updated }));
                    setReloadToken(value => value + 1);
                    loadEvents(true);
                    resource.reload({ silent: true });
                }}
            />
        </div>
    );
}
