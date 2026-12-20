/** Shared HITL page helpers: decision/reviewer mappings, payload parsing, and approval deadline text. */
import { translate } from '../../lib/messages.js';
import { formatDateTime } from '../../lib/format';

export const HITL_MODES = [
    { value: 'off', label: 'Off', hint: 'Review is off' },
    { value: 'approval', label: 'Approval', hint: 'Decisions are limited to approval or rejection.' },
    { value: 'review_edit', label: 'Review and edit', hint: 'The reviewer may narrow the request.' }
];

const DECISION_LABEL = { approve: 'hitl.decisionApprove', reject: 'hitl.decisionReject' };
const DECISION_COLOR = { approve: 'green', reject: 'red' };
const DECIDED_BY_LABEL = {
    human: 'hitl.reviewerHuman',
    audit_agent: 'hitl.reviewerAgent',
    system: 'hitl.reviewerSystem',
    manual: 'hitl.reviewerManual'
};

export function normalizeMode(mode) {
    const value = String(mode || '').trim().toLowerCase().replace(/-/g, '_');
    if (value === 'feedback' || value === 'followup') return 'approval';
    return ['off', 'approval', 'review_edit'].includes(value) ? value : 'off';
}

export function modeLabel(mode) {
    const value = normalizeMode(mode);
    const found = HITL_MODES.find(item => item.value === value);
    return found ? translate(`hitl.review.modeName.${value}`, null, found.label) : value;
}

export function reviewerValue(reviewer) {
    const value = String(reviewer || '').trim().toLowerCase();
    return value === 'audit_agent' || value === 'agent' || value === 'ai' ? 'audit_agent' : 'human';
}

export function reviewerLabel(reviewer) {
    return reviewerValue(reviewer) === 'audit_agent' ? translate('hitl.reviewerAgent') : translate('hitl.review.human');
}

export function decisionLabel(decision) {
    const value = String(decision || '').trim().toLowerCase();
    return DECISION_LABEL[value] ? translate(DECISION_LABEL[value]) : value || '—';
}

export function decisionColor(decision) {
    return DECISION_COLOR[String(decision || '').toLowerCase()] || 'grey';
}

export function decidedByLabel(value) {
    const key = String(value || '').trim().toLowerCase();
    return DECIDED_BY_LABEL[key] ? translate(DECIDED_BY_LABEL[key]) : value || '—';
}

export function decisionStatusLabel(status) {
    const key = String(status || '').trim().toLowerCase();
    if (key === 'pending') return translate('hitl.review.pending');
    if (key === 'decided') return translate('hitl.review.decided');
    if (key === 'timeout') return translate('hitl.review.timeout');
    if (key === 'cancelled') return translate('tasks.statusCancelled');
    return status || '—';
}

/** Stored payload is a JSON string; older sessions may also store an object. */
export function parsePayload(raw) {
    if (!raw) return {};
    if (typeof raw === 'object') return raw;
    try {
        const parsed = JSON.parse(String(raw));
        return parsed && typeof parsed === 'object' ? parsed : {};
    } catch (error) {
        return {};
    }
}

/** Prefer structured argumentsObj; otherwise parse the arguments string. */
export function payloadArguments(payload) {
    if (!payload || typeof payload !== 'object') return null;
    if (payload.argumentsObj && typeof payload.argumentsObj === 'object') return payload.argumentsObj;
    if (typeof payload.arguments === 'string' && payload.arguments.trim()) {
        try {
            const parsed = JSON.parse(payload.arguments);
            if (parsed && typeof parsed === 'object') return parsed;
        } catch (error) {
            return { raw: payload.arguments };
        }
    }
    if (payload.arguments && typeof payload.arguments === 'object') return payload.arguments;
    return null;
}

export function contextBlocks(payload) {
    if (!payload || typeof payload !== 'object') return [];
    return [
        { key: 'userMessage', label: translate('hitl.review.context.userMessage'), value: payload.userMessage },
        { key: 'thinking', label: translate('hitl.review.context.thinking'), value: payload.thinking },
        { key: 'reasoningChain', label: translate('hitl.review.context.reasoningChain'), value: payload.reasoningChain },
        { key: 'planning', label: translate('hitl.review.context.planning'), value: payload.planning }
    ].filter(item => String(item.value || '').trim());
}

export function executionResult(payload) {
    const result = payload?.executionResult;
    if (!result || typeof result !== 'object') return null;
    const text = String(result.result || '').trim();
    if (!text) return null;
    return { success: result.success === true, text };
}

export function approvalDeadlineText(payload) {
    const approval = payload?.hitlApproval;
    if (!approval || typeof approval !== 'object') return '';
    const timeoutSeconds = Number(approval.timeoutSeconds) || 0;
    if (timeoutSeconds <= 0) return translate('hitl.review.noLimit');
    const expiresAt = approval.expiresAt ? new Date(approval.expiresAt) : null;
    if (expiresAt && Number.isFinite(expiresAt.getTime())) {
        if (expiresAt.getTime() <= Date.now()) return translate('hitl.review.expired', { date: formatDateTime(expiresAt) });
        return translate('hitl.review.due', { date: formatDateTime(expiresAt) });
    }
    return translate('hitl.review.wait', { seconds: timeoutSeconds });
}

export function formatHitlTime(value) {
    return value ? formatDateTime(value) : '—';
}

export function parseToolTokens(text) {
    return String(text || '')
        .split(/[\n,，;；]/)
        .map(item => item.trim())
        .filter(Boolean)
        .filter((item, index, list) => list.indexOf(item) === index);
}

export function summarizePayload(payload) {
    const parts = [];
    if (payload?.userMessage) parts.push(translate('hitl.review.context.userMessage'));
    if (payload?.thinking) parts.push(translate('hitl.review.context.thinking'));
    if (payload?.executionResult) parts.push(translate('hitl.review.execution'));
    return parts.length ? parts.join(' · ') : '—';
}
