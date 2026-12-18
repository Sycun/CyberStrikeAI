/**
 * 项目页私有工具：分类/置信度字典、错误文本归一化、图谱配色。
 * 仅本项目目录内使用，不进入公共模块。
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
        case 'target': return t('projects.graphNodeTypes.target', null, '目标');
        case 'auth': return t('projects.graphNodeTypes.auth', null, '认证');
        case 'infra': return t('projects.graphNodeTypes.infra', null, '基础设施');
        case 'business': return t('projects.graphNodeTypes.business', null, '业务');
        case 'finding': return t('projects.graphNodeTypes.finding', null, '发现');
        case 'chain': return t('projects.graphNodeTypes.chain', null, '攻击链');
        case 'exploit': return t('projects.graphNodeTypes.exploit', null, '利用');
        case 'poc': return 'POC';
        case 'note': return t('projects.graphNodeTypes.note', null, '备注');
        case 'vuln': return t('projects.graphNodeTypes.vulnerability', null, '漏洞');
        case 'missing': return t('projects.graphNodeTypes.missing', null, '缺失');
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
        case 'confirmed': return t('projects.graphConfidence.confirmed', null, '已确认');
        case 'tentative': return t('projects.graphConfidence.tentative', null, '待确认');
        case 'deprecated': return t('projects.graphConfidence.deprecated', null, '已废弃');
        default: return value || '—';
    }
}

export function confidenceOptionsFor(t) {
    return CONFIDENCE_OPTIONS.map(({ value }) => ({ value, label: confidenceLabel(t, value) }));
}

export function projectStatusOptions(t) {
    return [
        { value: 'active', label: t('projects.statusActive', null, '进行中') },
        { value: 'archived', label: t('projects.statusArchived', null, '已归档') }
    ];
}

/** 图谱节点配色：与后端 GraphNodeType 对齐。 */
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
        case 'target': return t('projects.graphNodeTypes.target', null, '目标');
        case 'auth': return t('projects.graphNodeTypes.auth', null, '认证');
        case 'infra': return t('projects.graphNodeTypes.infra', null, '基础设施');
        case 'business': return t('projects.graphNodeTypes.business', null, '业务');
        case 'finding': return t('projects.graphNodeTypes.finding', null, '发现');
        case 'chain': return t('projects.graphNodeTypes.chain', null, '攻击链');
        case 'exploit': return t('projects.graphNodeTypes.exploit', null, '利用');
        case 'poc': return t('projects.graphNodeTypes.poc', null, '验证');
        case 'vulnerability': return t('projects.graphNodeTypes.vulnerability', null, '漏洞');
        case 'note': return t('projects.graphNodeTypes.note', null, '备注');
        case 'missing': return t('projects.graphNodeTypes.missing', null, '缺失');
        default: return type || '';
    }
}

export const EDGE_TYPE_HINTS = ['discovered_on', 'depends_on', 'leads_to', 'enables', 'exploits'];

/**
 * ApiError 的 message 可能是对象（工作流包等接口返回 {error:{code,message}}）。
 * 统一压成可展示字符串，避免把对象塞进 Banner/Toast。
 */
export function errText(error, fallback = translate('projects.operationFailed', null, '操作失败')) {
    if (!error) return fallback;
    if (typeof error === 'string') return error;
    const payload = error.payload;
    if (payload && typeof payload === 'object') {
        const body = payload.error;
        if (typeof body === 'string' && body) return body;
        if (body && typeof body === 'object') {
            const message = typeof body.message === 'string' ? body.message : '';
            const code = typeof body.code === 'string' ? body.code : '';
            if (message) return code ? translate('projects.errorWithCode', { message, code }, '{{message}}（{{code}}）') : message;
        }
        if (typeof payload.message === 'string' && payload.message) return payload.message;
    }
    if (typeof error.message === 'string' && error.message && error.message !== '[object Object]') return error.message;
    return fallback;
}

/** ErrorBanner 只接受带 message 的错误对象。 */
export function errorProp(error, fallback = translate('common.loadFailed', null, '加载失败')) {
    if (!error) return null;
    return { message: errText(error, fallback) };
}

export function factKeyOf(record) {
    return record?.fact_key || record?.key || record?.id || '';
}

export function isDeprecated(record) {
    return String(record?.confidence || '').toLowerCase() === 'deprecated';
}

/** 关系边（入边）文本框：每行 `type: source_fact_key`。 */
export function formatIncomingLinks(links) {
    if (!Array.isArray(links) || !links.length) return '';
    return links
        .map(edge => `${edge.edge_type || edge.type || ''}: ${edge.source_fact_key || edge.from || ''}`.trim())
        .join('\n');
}
