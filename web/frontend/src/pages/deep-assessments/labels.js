/** Shared status labels, progress conversion, and action availability checks for deep assessment pages. */
import { translate } from '../../lib/messages.js';

export const PAGE_SIZE = 20;

export const STATUS_LABEL = {
    draft: 'Draft',
    running: 'Running',
    pending: 'Pending',
    completed: 'Completed',
    blocked: 'Blocked',
    failed: 'Failed',
    paused: 'Paused',
    pausing: 'Pausing',
    cancelling: 'Stopping',
    cancelled: 'Stopped',
    stopped_no_yield: 'Stopped due to inactivity',
    recovering: 'Awaiting recovery',
    waiting_retry: 'Waiting for model recovery',
    waiting_input: 'Awaiting input',
    waiting_progress: 'Waiting for progress',
    needs_review: 'Needs reconciliation',
    uncertain: 'Outcome unknown',
    interrupted: 'Interrupted',
    cleanup_unconfirmed: 'Cleanup unconfirmed',
    retired: 'Retired',
    reconciled: 'Reconciled',
    yielded: 'Segment saved',
    archived: 'Archived'
};

export const ACTIVE_STATUSES = ['running', 'pausing', 'cancelling'];
export const TERMINAL_STATUSES = ['completed', 'cancelled', 'stopped_no_yield'];
export const REVIEW_STATUSES = ['needs_review', 'uncertain', 'cleanup_unconfirmed'];

export const KIND_LABEL = {
    goal: 'Goal',
    step: 'Exploration intent',
    observation: 'Observation',
    receipt: 'Receipt',
    memory: 'Pi summary',
    digest: 'Archive',
    guidance: 'User guidance',
    fact: 'Facts',
    finding: 'Finding',
    hypothesis: 'Hypothesis',
    capability: 'Capability'
};

export const STATE_LABEL = {
    observed: 'Observed',
    inferred: 'Inferred',
    reported: 'Awaiting independent review',
    confirmed: 'Confirmed',
    refuted: 'Refuted',
    inconclusive: 'Inconclusive',
    unreviewed: 'Unreviewed record',
    summary: 'Compaction summary',
    note: 'Recorded observation',
    user: 'User supplied',
    folded: 'Folded',
    superseded: 'Superseded archive',
    completed: 'Completed',
    running: 'Running',
    failed: 'Failed',
    uncertain: 'Outcome unknown',
    cancelled: 'Cancelled',
    reconciled: 'Reconciled',
    interrupted: 'Interrupted',
    error: 'Execution failed',
    missing: 'Missing evidence',
    needs_review: 'Needs review',
    has_evidence: 'Evidence available',
    open: 'Open',
    closed: 'Closed',
    held: 'Held',
    required: 'Required',
    unverified: 'Unverified'
};

export const EVENT_LABEL = {
    started: 'Assessment started / continued',
    reopened: 'Stopped assessment continued',
    runtime_config: 'Hot-update runtime config',
    model_failover: 'Switch to backup model channel',
    stopped_no_yield: 'Triggered no-yield stop',
    intent_added: 'Inject new exploration intent',
    step_started: 'Intent started',
    planning: 'Updating plan',
    plan_updated: 'Plan updated',
    checkpoint: 'Progress saved',
    step_result: 'Intent result',
    settled: 'Scheduling settled',
    stop_requested: 'Pause / stop requested',
    intent_pause: 'Intent pause requested',
    intent_resume: 'Intent returned to queue',
    intent_priority: 'Priority changed',
    intent_guidance: 'Targeted direction received',
    intent_unblock: 'Blocked prerequisite detached',
    intent_retire: 'Intent retired',
    intent_unblocked: 'Deadlock resolved and blocked branches retired',
    waiting_progress: 'Waiting for new progress',
    waiting_retry: 'Waiting for model recovery',
    waiting_input: 'Waiting for an answer',
    blocked: 'Execution blocked',
    guidance: 'Direction received',
    retry_scheduled: 'Model retry scheduled',
    review_gap: 'Acceptance gaps remain',
    shutdown: 'Saving progress and shutting down',
    retry: 'Step requeued',
    reconciled: 'Review acknowledged'
};

export const CONFIDENCE_LABEL = { observed: 'Observed', inferred: 'Inferred' };
export const CONFIDENCE_COLOR = { observed: 'green', inferred: 'amber' };

export const ACCEPTANCE_LABEL = {
    has_evidence: 'Has evidence',
    missing: 'Missing evidence',
    needs_review: 'Needs manual review'
};
export const ACCEPTANCE_COLOR = {
    has_evidence: 'green',
    missing: 'red',
    needs_review: 'amber'
};

export const PERM_READ = 'assessments:read';
export const PERM_WRITE = 'assessments:write';
export const PERM_DELETE = 'assessments:delete';

export function statusText(t, status) {
    if (!status) return '—';
    return t(`deepAssessments.states.${status}`, null, STATUS_LABEL[status] || status);
}

export function kindText(t, kind) {
    return t(`deepAssessments.graphKinds.${kind}`, null, KIND_LABEL[kind] || kind || 'Node');
}

export function stateText(t, state) {
    if (!state) return '—';
    return t(`deepAssessments.graphStates.${state}`, null, STATE_LABEL[state] || statusText(t, state));
}

export function eventText(t, kind) {
    if (!kind) return t('deepAssessments.workbench.eventFallback', null, "Event");
    return t(`deepAssessments.workbench.events.${kind}`, null, EVENT_LABEL[kind] || kind);
}

export function confidenceText(t, value) {
    return t(`deepAssessments.confidence.${value}`, null, CONFIDENCE_LABEL[value] || value || '—');
}

export function acceptanceText(t, value) {
    return t(`deepAssessments.acceptanceStatus.${value}`, null, ACCEPTANCE_LABEL[value] || value || '—');
}

export function isActive(task) {
    return ACTIVE_STATUSES.includes(task?.status);
}

export function isTerminal(task) {
    return TERMINAL_STATUSES.includes(task?.status);
}

export function needsReview(task) {
    if (!task) return false;
    if (Number(task.review_count) > 0) return true;
    if (REVIEW_STATUSES.includes(task.status)) return true;
    return (task.steps || []).some(step => REVIEW_STATUSES.includes(step.status));
}

export function canStart(task) {
    return Boolean(task) && !task.archived && !isTerminal(task) && !isActive(task)
        && !task.question && task.status !== 'waiting_input';
}

export function canPause(task) {
    return Boolean(task) && !task.archived
        && ['running', 'recovering', 'waiting_retry', 'waiting_progress'].includes(task.status);
}

export function canCancel(task) {
    return Boolean(task) && !task.archived && !isTerminal(task);
}

export function canContinueStopped(task) {
    return Boolean(task) && ['cancelled', 'stopped_no_yield'].includes(task.status) && !task.archived;
}

export function canReopen(task) {
    return Boolean(task) && ['completed', 'cancelled', 'stopped_no_yield'].includes(task.status) && !task.archived;
}

export function canArchive(task) {
    return Boolean(task) && !task.archived && !isActive(task) && !needsReview(task)
        && !['recovering', 'needs_review', 'uncertain', 'cleanup_unconfirmed'].includes(task.status);
}

export function canRestore(task) {
    return Boolean(task?.archived);
}

export function canDeleteTask(task) {
    return Boolean(task) && !isActive(task);
}

/** Convert step status counts into completion progress; retired means withdrawn and also no longer occupies progress. */
export function countsProgress(counts, total) {
    const safeCounts = counts || {};
    const done = (safeCounts.completed || 0) + (safeCounts.retired || 0);
    const size = Number.isFinite(total) && total > 0 ? total : Object.values(safeCounts).reduce((sum, value) => sum + Number(value || 0), 0);
    const percent = size > 0 ? Math.round((done / size) * 100) : 0;
    return { done, total: size, percent: Math.min(100, Math.max(0, percent)) };
}

export function stepsProgress(task) {
    const counts = {};
    (task?.steps || []).forEach(step => {
        counts[step.status] = (counts[step.status] || 0) + 1;
    });
    return countsProgress(counts, (task?.steps || []).length);
}

export function formatElapsed(seconds, t) {
    if (typeof t !== 'function') t = translate;
    const value = Math.floor(Number(seconds));
    if (!Number.isFinite(value) || value < 0) return '—';
    if (value < 60) return t('deepAssessments.elapsedFormat.seconds', { value }, "{{value}}s");
    const minutes = Math.floor(value / 60) % 60;
    const rest = value % 60;
    const remainder = t('deepAssessments.elapsedFormat.minutes', { minutes, seconds: rest }, "{{minutes}}m {{seconds}}s");
    if (value < 3600) return remainder;
    const hours = Math.floor(value / 3600);
    return t('deepAssessments.elapsedFormat.hours', { hours, minutes, seconds: rest }, "{{hours}}h {{minutes}}m {{seconds}}s");
}

export function truncateText(value, max = 80) {
    const text = String(value ?? '');
    return text.length > max ? `${text.slice(0, max)}…` : text;
}

/** Receipt arguments and results are JSON strings; show raw text if parsing fails. */
export function parseMaybeJson(value) {
    if (typeof value !== 'string') return value;
    const text = value.trim();
    if (!text || (text[0] !== '{' && text[0] !== '[')) return value;
    try {
        return JSON.parse(text);
    } catch (error) {
        return value;
    }
}

export const GRAPH_KIND_COLOR = {
    goal: '#0066ff',
    step: '#13a8a8',
    fact: '#00b42a',
    finding: '#f53f3f',
    observation: '#722ed1',
    receipt: '#86909c',
    memory: '#ff7d00',
    digest: '#c9cdd4',
    guidance: '#eb2f96',
    hypothesis: '#3491fa',
    capability: '#9fdb1d'
};

const DIRECT_DEADLOCK_STATUSES = new Set(['blocked', 'failed', 'retired', 'interrupted']);

function computeStepDeadlocked(stepMap, id, memo = new Map()) {
    if (memo.has(id)) return memo.get(id) === 'dead';
    const st = stepMap.get(id);
    if (!st) {
        memo.set(id, 'dead');
        return true;
    }
    if (st.status === 'completed') {
        memo.set(id, 'ok');
        return false;
    }
    if (DIRECT_DEADLOCK_STATUSES.has(st.status)) {
        memo.set(id, 'dead');
        return true;
    }
    if (st.status !== 'pending' || st.user_paused) {
        memo.set(id, 'ok');
        return false;
    }
    memo.set(id, 'dead'); // cycle guard
    const deps = Array.isArray(st.depends_on) ? st.depends_on : [];
    for (const dep of deps) {
        if (computeStepDeadlocked(stepMap, dep, memo)) {
            memo.set(id, 'dead');
            return true;
        }
    }
    memo.set(id, 'ok');
    return false;
}

/** Fill in readiness, unmet prerequisites, and blocking downstream list for a single intent (reuse server-provided values when present). */
export function enrichIntentRecord(record, allSteps = []) {
    if (!record) return record;
    const steps = Array.isArray(allSteps) && allSteps.length ? allSteps : [];
    const stepMap = new Map(steps.map(s => [s.id, s]));
    if (!stepMap.has(record.id)) stepMap.set(record.id, record);

    const hasServerFields = typeof record.ready === 'boolean'
        && (record.status !== 'pending' || Array.isArray(record.unmet_depends_on) || !(record.depends_on || []).length);
    let ready = Boolean(record.ready);
    let unmet = Array.isArray(record.unmet_depends_on) ? record.unmet_depends_on : [];
    let deadlocked = Boolean(record.dependency_deadlocked);

    if (!hasServerFields && steps.length) {
        if (record.status === 'pending' && !record.user_paused) {
            const deps = Array.isArray(record.depends_on) ? record.depends_on : [];
            const memo = new Map();
            unmet = [];
            deadlocked = false;
            for (const depId of deps) {
                const parent = stepMap.get(depId);
                if (parent && parent.status === 'completed') continue;
                const depDead = computeStepDeadlocked(stepMap, depId, memo);
                if (depDead) deadlocked = true;
                unmet.push({ id: depId, status: parent ? parent.status : 'missing', deadlocked: depDead });
            }
            ready = unmet.length === 0;
        } else {
            ready = false;
        }
    }

    let dependedBy = Array.isArray(record.depended_by) ? record.depended_by : null;
    if (!dependedBy && steps.length) {
        dependedBy = steps
            .filter(s => s.status === 'pending' && Array.isArray(s.depends_on) && s.depends_on.includes(record.id))
            .map(s => s.id);
    }

    const directDeadDeps = unmet.filter(u => u.status === 'missing' || DIRECT_DEADLOCK_STATUSES.has(u.status));
    return {
        ...record,
        ready,
        unmet_depends_on: unmet,
        dependency_deadlocked: deadlocked,
        direct_dead_depends_on: directDeadDeps,
        depended_by: dependedBy || []
    };
}

/** Summarize task stall and prerequisite deadlock diagnostics (prefer backend stall field; fall back to frontend step derivation). */
export function analyzeTaskStall(task, serverStall, t) {
    if (serverStall && typeof serverStall === 'object') return serverStall;
    if (typeof t !== 'function') t = translate;
    const steps = Array.isArray(task?.steps) ? task.steps : [];
    if (!steps.length) return null;

    let readyCount = 0;
    let runningCount = 0;
    let completedCount = 0;
    const blockedIds = [];
    const failedIds = [];
    const interruptedIds = [];
    const pausedIds = [];
    const reviewIds = [];
    const deadlockedPending = [];
    const waitingPending = [];

    for (const raw of steps) {
        const st = enrichIntentRecord(raw, steps);
        if (st.status === 'completed') completedCount += 1;
        else if (st.status === 'running' || st.status === 'pausing') runningCount += 1;
        else if (st.status === 'blocked') blockedIds.push(st.id);
        else if (st.status === 'failed') failedIds.push(st.id);
        else if (st.status === 'interrupted') interruptedIds.push(st.id);
        else if (st.status === 'paused') pausedIds.push(st.id);
        else if (st.status === 'uncertain' || st.status === 'cleanup_unconfirmed') reviewIds.push(st.id);
        else if (st.status === 'pending') {
            if (st.user_paused) {
                pausedIds.push(st.id);
            } else if (st.ready) {
                readyCount += 1;
            } else if (st.dependency_deadlocked) {
                deadlockedPending.push({ id: st.id, title: st.title, unmet_depends_on: st.unmet_depends_on, deadlocked: true });
            } else if (st.unmet_depends_on.length) {
                waitingPending.push({ id: st.id, title: st.title, unmet_depends_on: st.unmet_depends_on, deadlocked: false });
            }
        }
    }

    const unretiredDead = blockedIds.length + failedIds.length + interruptedIds.length;
    const canAutoResolve = deadlockedPending.length > 0
        || (runningCount === 0 && unretiredDead > 0 && (completedCount > 0 || readyCount > 0) && reviewIds.length === 0);

    const listSep = t('deepAssessments.stall.listSep', null, ', ');
    let summary = '';
    if (runningCount === 0 && readyCount > 0 && unretiredDead > 0) {
        summary = t('deepAssessments.stall.readySummary', { ready: readyCount, dead: unretiredDead }, "{{ready}} pending intents already have their prerequisites met; the queue also holds {{dead}} blocked/failed intents that were not retired. Clear blocked branches in one click and continue immediately.");
    } else if (runningCount === 0 && readyCount === 0) {
        const parts = [];
        if (deadlockedPending.length) {
            const previews = deadlockedPending.slice(0, 3).map(item => {
                const deps = (item.unmet_depends_on || []).map(u => `${u.id}:${statusText(t, u.status)}`).join(', ');
                return t('deepAssessments.stall.deadlockedPreview', { id: item.id, deps }, "{{id}} (waiting for {{deps}})");
            }).join(listSep);
            const suffix = deadlockedPending.length > 3
                ? t('deepAssessments.stall.moreCount', { count: deadlockedPending.length }, " and {{count}} more")
                : '';
            parts.push(t('deepAssessments.stall.deadlockedPart', { previews, suffix }, "Pending intents {{previews}}{{suffix}} cannot start because prerequisites are incomplete"));
        }
        if (blockedIds.length) {
            const preview = blockedIds.length <= 3
                ? blockedIds.join(listSep)
                : t('deepAssessments.stall.previewMore', { first: blockedIds.slice(0, 3).join(listSep), count: blockedIds.length }, "{{first}} and {{count}} items in total");
            parts.push(t('deepAssessments.stall.blockedPart', { count: blockedIds.length, preview }, "{{count}} blocked intents ({{preview}}) were not retired"));
        }
        if (failedIds.length) {
            const preview = failedIds.length <= 3
                ? failedIds.join(listSep)
                : t('deepAssessments.stall.previewMore', { first: failedIds.slice(0, 3).join(listSep), count: failedIds.length }, "{{first}} and {{count}} items in total");
            parts.push(t('deepAssessments.stall.failedPart', { count: failedIds.length, preview }, "{{count}} failed intents ({{preview}}) are unhandled"));
        }
        if (pausedIds.length) {
            parts.push(t('deepAssessments.stall.pausedPart', { ids: pausedIds.slice(0, 3).join(listSep) }, "Manually paused intents exist ({{ids}})"));
        }
        if (parts.length) {
            const hint = canAutoResolve
                ? t('deepAssessments.stall.hintAuto', null, "You can clear the blocks in one click and continue, or handle each item in the intent queue.")
                : t('deepAssessments.stall.hintManual', null, "Adjust statuses in the intent queue, or add a new direction and continue.");
            summary = t('deepAssessments.stall.noReady', { parts: parts.join(t('deepAssessments.stall.sentenceSep', null, '; ')), hint }, "No ready intents to execute right now: {{parts}}. {{hint}}");
        }
    }

    return {
        ready_count: readyCount,
        running_count: runningCount,
        completed_count: completedCount,
        deadlocked_pending: deadlockedPending,
        waiting_pending: waitingPending,
        blocked_ids: blockedIds,
        failed_ids: failedIds,
        interrupted_ids: interruptedIds,
        paused_ids: pausedIds,
        review_ids: reviewIds,
        can_auto_resolve: canAutoResolve,
        summary
    };
}
