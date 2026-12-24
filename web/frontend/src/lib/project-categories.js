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
