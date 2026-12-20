/** Workflow page-scoped helpers: graph parsing, node dictionaries, run statuses, and workflow package error-code mappings. */

import { translate } from '../../lib/messages.js';

const NODE_TYPE_VALUES = ['start', 'tool', 'agent', 'condition', 'hitl', 'output', 'end'];

export function nodeTypeLabel(type, t = translate) {
    switch (String(type || '')) {
        case 'start': return t('workflows.nodes.start', null, "Start");
        case 'tool': return t('workflows.nodes.tool', null, "Tool");
        case 'agent': return t('workflows.nodes.agent', null, 'Agent');
        case 'condition': return t('workflows.nodes.condition', null, "Condition");
        case 'hitl': return t('workflows.nodes.hitl', null, "Approval");
        case 'output': return t('workflows.nodes.output', null, "Output");
        case 'end': return t('workflows.nodes.end', null, "End");
        default: return '';
    }
}

export function nodeTypeOptions(t = translate) {
    return NODE_TYPE_VALUES.map(value => ({ value, label: nodeTypeLabel(value, t) }));
}

export const RUN_STATUS = {
    running: { color: 'blue' },
    awaiting_hitl: { color: 'amber' },
    completed: { color: 'green' },
    failed: { color: 'red' },
    cancelled: { color: 'grey' },
    pending: { color: 'amber' }
};

export function runStatusLabel(status, t = translate) {
    switch (String(status || '')) {
        case 'running': return t('tasks.statusRunning', null, "Running");
        case 'awaiting_hitl': return t('workflows.run.statusAwaitingHitl', null, "Awaiting approval");
        case 'completed': return t('tasks.statusCompleted', null, "Completed");
        case 'failed': return t('tasks.failedLabel', null, "Failed");
        case 'cancelled': return t('tasks.statusCancelled', null, "Cancelled");
        case 'pending': return t('tasks.statusPending', null, "Pending");
        default: return status || '—';
    }
}

export function runStatusView(status, t = translate) {
    const meta = RUN_STATUS[String(status || '')];
    return { label: runStatusLabel(status, t), color: meta ? meta.color : 'grey' };
}

export function graphTemplate(t = translate) {
    return {
        nodes: [
            { id: 'start', type: 'start', label: t('workflows.nodes.start', null, "Start"), position: { x: 80, y: 140 }, config: {} },
            { id: 'out', type: 'output', label: t('workflows.nodes.output', null, "Output"), position: { x: 380, y: 140 }, config: { output_key: 'result' } }
        ],
        edges: [{ id: 'e1', source: 'start', target: 'out', label: '' }],
        config: {}
    };
}

export const PACKAGE_ERROR_KEYS = {
    WFPKG_FILE_REQUIRED: 'workflows.package.errors.fileRequired',
    WFPKG_FILE_TOO_LARGE: 'workflows.package.errors.fileTooLarge',
    WFPKG_UNSUPPORTED_FORMAT: 'workflows.package.errors.unsupportedFormat',
    WFPKG_INVALID_ARCHIVE: 'workflows.package.errors.invalidArchive',
    WFPKG_INVALID_MANIFEST: 'workflows.package.errors.invalidManifest',
    WFPKG_CHECKSUM_MISMATCH: 'workflows.package.errors.checksumMismatch',
    WFPKG_MULTIPLE_WORKFLOWS: 'workflows.package.errors.multipleWorkflows',
    WFPKG_WORKFLOW_INVALID: 'workflows.package.errors.workflowInvalid',
    WFPKG_INSPECTION_NOT_FOUND: 'workflows.package.errors.inspectionNotFound',
    WFPKG_INSPECTION_EXPIRED: 'workflows.package.errors.inspectionExpired',
    WFPKG_INSPECTION_CONSUMED: 'workflows.package.errors.inspectionConsumed',
    WFPKG_CONFLICT_CHANGED: 'workflows.package.errors.conflictChanged',
    WFPKG_ID_CONFLICT: 'workflows.package.errors.idConflict',
    WFPKG_INVALID_ACTION: 'workflows.package.errors.invalidAction',
    WFPKG_INVALID_RENAME_ID: 'workflows.package.errors.invalidRenameId',
    WFPKG_OVERWRITE_CONFIRMATION_REQUIRED: 'workflows.package.errors.overwriteConfirmationRequired',
    WFPKG_IDEMPOTENCY_KEY_REQUIRED: 'workflows.package.errors.idempotencyKeyRequired',
    WFPKG_IDEMPOTENCY_KEY_REUSED: 'workflows.package.errors.idempotencyKeyReused',
    WFPKG_IMPORT_FAILED: 'workflows.package.errors.importFailed'
};

export function packageActionLabel(action, t = translate) {
    switch (String(action || '')) {
        case 'create': return t('workflows.package.action.create', null, "Create import");
        case 'keep_existing': return t('workflows.package.resolution.keepExisting', null, "Keep local version");
        case 'overwrite': return t('workflows.package.resolution.overwrite', null, "Overwrite local version");
        case 'rename': return t('workflows.package.resolution.rename', null, "Save under a new ID");
        default: return action || '';
    }
}

export function packageActionHint(action, t = translate) {
    switch (String(action || '')) {
        case 'create': return t('workflows.package.resolution.createHint', null, "Import will create a new local workflow.");
        case 'keep_existing': return t('workflows.package.resolution.keepExistingHint', null, "Do not change the current local workflow; the import record is retained.");
        case 'overwrite': return t('workflows.package.resolution.overwriteHint', null, "Replace the name, description, graph, and enabled state; a second confirmation is required.");
        case 'rename': return t('workflows.package.resolution.renameHint', null, "Keep the current local workflow and create a copy under a new ID.");
        default: return '';
    }
}

export const CONFLICT_ACTIONS = {
    none: ['create'],
    identical: ['keep_existing'],
    id_conflict: ['keep_existing', 'overwrite', 'rename']
};

export function allowedActions(conflictState) {
    return (CONFLICT_ACTIONS[conflictState] || []).slice();
}

export function parseGraph(raw) {
    if (!raw || !String(raw).trim()) {
        return { graph: null, error: translate('workflows.graph.empty', null, "Graph definition cannot be empty") };
    }
    try {
        const parsed = JSON.parse(raw);
        if (!parsed || typeof parsed !== 'object') {
            return { graph: null, error: translate('workflows.graph.notObject', null, "Graph definition must be a JSON object") };
        }
        return {
            graph: {
                nodes: Array.isArray(parsed.nodes) ? parsed.nodes : [],
                edges: Array.isArray(parsed.edges) ? parsed.edges : [],
                config: parsed.config || {}
            },
            error: null
        };
    } catch (error) {
        return { graph: null, error: error.message || translate('workflows.graph.parseFailed', null, "JSON parse failed") };
    }
}

export function graphSummary(raw) {
    const { graph, error } = parseGraph(raw);
    if (!graph) return { nodes: [], edges: [], error };
    return { nodes: graph.nodes, edges: graph.edges, error: null };
}

export function shortHash(value, size = 12) {
    const text = String(value || '');
    if (!text) return '—';
    const body = text.startsWith('sha256:') ? text.slice(7) : text;
    return body.length > size ? `${body.slice(0, size)}…` : body;
}

export function errText(error, fallback = translate('common.failed', null, "Operation failed")) {
    if (!error) return fallback;
    if (typeof error === 'string') return error;
    const payload = error.payload;
    if (payload && typeof payload === 'object') {
        const body = payload.error;
        if (typeof body === 'string' && body) return body;
        if (body && typeof body === 'object') {
            const message = typeof body.message === 'string' ? body.message : '';
            const code = typeof body.code === 'string' ? body.code : '';
            if (message) return code ? `${message} (${code})` : message;
        }
        if (typeof payload.message === 'string' && payload.message) return payload.message;
    }
    if (typeof error.message === 'string' && error.message && error.message !== '[object Object]') return error.message;
    return fallback;
}

export function errorProp(error, fallback = translate('common.loadFailed', null, "Load failed")) {
    if (!error) return null;
    return { message: errText(error, fallback) };
}

export function packageErrorCode(error) {
    const body = error?.payload?.error;
    if (body && typeof body === 'object' && typeof body.code === 'string') return body.code;
    return '';
}

/** Workflow package APIs use {error:{code,message}}; prefer the localized message by code. */
export function packageErrorText(error, t) {
    const code = packageErrorCode(error);
    if (code && PACKAGE_ERROR_KEYS[code]) {
        const text = t?.(PACKAGE_ERROR_KEYS[code], null, '');
        if (text) return text;
    }
    return errText(error, translate('workflows.package.errors.generic', null, "The operation was not completed. Try again later."));
}

export function createIdempotencyKey() {
    const cryptoApi = typeof globalThis !== 'undefined' ? globalThis.crypto : null;
    if (!cryptoApi || typeof cryptoApi.randomUUID !== 'function') return '';
    return cryptoApi.randomUUID();
}
