/**
 * Project page-scoped helpers: category/confidence dictionaries, error text normalization, and graph colors.
 * Used only within this project directory; not promoted to shared modules.
 */
import { translate } from '../../lib/messages.js';

export const FACT_CATEGORIES = [
    { value: 'target' },
    { value: 'auth' },
    { value: 'infra' },
    { value: 'business' },
    { value: 'finding' },
    { value: 'chain' },
    { value: 'exploit' },
    { value: 'poc' },
    { value: 'note' }
];

const CATEGORY_IDS = new Set([
    'target', 'auth', 'infra', 'business', 'finding', 'chain', 'exploit', 'poc', 'note', 'vuln', 'missing'
]);

export const CONFIDENCE_OPTIONS = [
    { value: 'tentative' },
    { value: 'confirmed' },
    { value: 'deprecated' }
];

export const CONFIDENCE_META = {
    confirmed: { color: 'green' },
    tentative: { color: 'amber' },
    deprecated: { color: 'grey' }
};

export function categoryLabel(t, value) {
    const id = String(value || '').toLowerCase();
    switch (id) {
        case 'target': return t('projects.graphNodeTypes.target', null, "Target");
        case 'auth': return t('projects.graphNodeTypes.auth', null, "Authentication");
        case 'infra': return t('projects.graphNodeTypes.infra', null, "Infrastructure");
        case 'business': return t('projects.graphNodeTypes.business', null, "Business");
        case 'finding': return t('projects.graphNodeTypes.finding', null, "Finding");
        case 'chain': return t('projects.graphNodeTypes.chain', null, "Attack chain");
        case 'exploit': return t('projects.graphNodeTypes.exploit', null, "Exploit");
        case 'poc': return 'POC';
        case 'note': return t('projects.graphNodeTypes.note', null, "Note");
        case 'vuln': return t('projects.graphNodeTypes.vulnerability', null, "Vulnerability");
        case 'missing': return t('projects.graphNodeTypes.missing', null, "Missing");
        default: return value || '—';
    }
}

export function categoryOptionsFor(t, options = FACT_CATEGORIES) {
    return options.map(({ value }) => ({
        value,
        label: CATEGORY_IDS.has(value)
            ? t('projects.categoryWithCode', { code: value, label: categoryLabel(t, value) })
            : t('projects.customCategory', { category: value })
    }));
}

export function confidenceLabel(t, value) {
    const id = String(value || '').toLowerCase();
    switch (id) {
        case 'confirmed': return t('projects.graphConfidence.confirmed', null, "Confirmed");
        case 'tentative': return t('projects.graphConfidence.tentative', null, "Tentative");
        case 'deprecated': return t('projects.graphConfidence.deprecated', null, "Deprecated");
        default: return value || '—';
    }
}

export function confidenceOptionsFor(t) {
    return CONFIDENCE_OPTIONS.map(({ value }) => ({ value, label: confidenceLabel(t, value) }));
}

export function projectStatusOptions(t) {
    return [
        { value: 'active', label: t('projects.statusActive', null, "Active") },
        { value: 'archived', label: t('projects.statusArchived', null, "Archived") }
    ];
}

/** Graph node colors, aligned with the backend GraphNodeType. */
export const NODE_COLORS = {
    target: '#2563eb',
    auth: '#0891b2',
    infra: '#0d9488',
    finding: '#d97706',
    chain: '#db2777',
    exploit: '#7c3aed',
    poc: '#7c3aed',
    vulnerability: '#dc2626',
    note: '#64748b',
    missing: '#94a3b8'
};

export function nodeTypeLabel(t, type) {
    switch (type) {
        case 'target': return t('projects.graphNodeTypes.target', null, "Target");
        case 'auth': return t('projects.graphNodeTypes.auth', null, "Authentication");
        case 'infra': return t('projects.graphNodeTypes.infra', null, "Infrastructure");
        case 'business': return t('projects.graphNodeTypes.business', null, "Business");
        case 'finding': return t('projects.graphNodeTypes.finding', null, "Finding");
        case 'chain': return t('projects.graphNodeTypes.chain', null, "Attack chain");
        case 'exploit': return t('projects.graphNodeTypes.exploit', null, "Exploit");
        case 'poc': return t('projects.graphNodeTypes.poc', null, "Validation");
        case 'vulnerability': return t('projects.graphNodeTypes.vulnerability', null, "Vulnerability");
        case 'note': return t('projects.graphNodeTypes.note', null, "Note");
        case 'missing': return t('projects.graphNodeTypes.missing', null, "Missing");
        default: return type || '';
    }
}

export const EDGE_TYPE_HINTS = ['discovered_on', 'depends_on', 'leads_to', 'enables', 'exploits'];

/**
 * ApiError.message may be an object (workflow package endpoints return {error:{code,message}}, etc.).
 * Flatten it into a displayable string so objects are never passed to Banner/Toast.
 */
export function errText(error, fallback = translate('projects.operationFailed', null, "Operation failed")) {
    if (!error) return fallback;
    if (typeof error === 'string') return error;
    const payload = error.payload;
    if (payload && typeof payload === 'object') {
        const body = payload.error;
        if (typeof body === 'string' && body) return body;
        if (body && typeof body === 'object') {
            const message = typeof body.message === 'string' ? body.message : '';
            const code = typeof body.code === 'string' ? body.code : '';
            if (message) return code ? translate('projects.errorWithCode', { message, code }, '{{message}} ({{code}})') : message;
        }
        if (typeof payload.message === 'string' && payload.message) return payload.message;
    }
    if (typeof error.message === 'string' && error.message && error.message !== '[object Object]') return error.message;
    return fallback;
}

/** ErrorBanner only accepts error objects with a message. */
export function errorProp(error, fallback = translate('common.loadFailed', null, "Load failed")) {
    if (!error) return null;
    return { message: errText(error, fallback) };
}

export function factKeyOf(record) {
    return record?.fact_key || record?.key || record?.id || '';
}

export function isDeprecated(record) {
    return String(record?.confidence || '').toLowerCase() === 'deprecated';
}

/** Incoming edge text field: one `type: source_fact_key` per line. */
export function formatIncomingLinks(links) {
    if (!Array.isArray(links) || !links.length) return '';
    return links
        .map(edge => `${edge.edge_type || edge.type || ''}: ${edge.source_fact_key || edge.from || ''}`.trim())
        .join('\n');
}
