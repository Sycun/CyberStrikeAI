/**
 * Shared asset constants: enum labels, filter options, and import header aliases.
 * Only referenced by the asset-overview, asset-library, and info-collect page directories.
 */
import { translate } from '../../../lib/messages.js';

export const ASSET_PAGE_SIZE_OPTIONS = [10, 20, 50, 100];
export const ASSET_DEFAULT_PAGE_SIZE = 20;

const STATUS_VALUES = ['active', 'inactive'];
const ENVIRONMENT_VALUES = ['production', 'staging', 'testing', 'development', 'other'];
const CRITICALITY_VALUES = ['critical', 'high', 'medium', 'low'];
const RISK_VALUES = ['critical', 'high', 'medium', 'low', 'info', 'normal', 'unassessed'];
const PRODUCT_SOURCE_LABELS = {
    'asm:scopesentry': 'ASM · ScopeSentry',
    fofa: 'FOFA',
    quake: 'Quake',
    zoomeye: 'ZoomEye',
    shodan: 'Shodan'
};

export function statusLabel(value, t = translate) {
    if (value === 'active') return t('assets.statusActive', null, "Active");
    if (value === 'inactive') return t('assets.statusInactive', null, "Inactive");
    return value || '';
}

export function statusOptions(t = translate) {
    return STATUS_VALUES.map(value => ({ value, label: statusLabel(value, t) }));
}

export function environmentLabel(value, t = translate) {
    if (value === 'production') return t('assets.environmentProduction', null, "Production");
    if (value === 'staging') return t('assets.environmentStaging', null, "Staging");
    if (value === 'testing') return t('assets.environmentTesting', null, "Testing");
    if (value === 'development') return t('assets.environmentDevelopment', null, "Development");
    if (value === 'other') return t('assets.environmentOther', null, "Other");
    return value || '';
}

export function environmentOptions(t = translate) {
    return ENVIRONMENT_VALUES.map(value => ({ value, label: environmentLabel(value, t) }));
}

export function criticalityLabel(value, t = translate) {
    if (value === 'critical') return t('assets.criticalityCritical', null, "Mission critical");
    if (value === 'high') return t('assets.criticalityHigh', null, "High");
    if (value === 'medium') return t('assets.criticalityMedium', null, "Medium");
    if (value === 'low') return t('assets.criticalityLow', null, "Low");
    return value || '';
}

export function criticalityOptions(t = translate) {
    return CRITICALITY_VALUES.map(value => ({ value, label: criticalityLabel(value, t) }));
}

export const RISK_COLORS = {
    critical: 'red',
    high: 'orange',
    medium: 'amber',
    low: 'blue',
    info: 'grey',
    normal: 'green',
    unassessed: 'grey'
};

export function riskLevelOf(asset) {
    const level = String(asset?.risk_level || '').toLowerCase();
    return RISK_VALUES.includes(level) ? level : 'unassessed';
}

export function riskLabel(level, t = translate) {
    const key = String(level || '').toLowerCase();
    if (key === 'critical') return t('assets.riskCritical', null, "Critical");
    if (key === 'high') return t('assets.riskHigh', null, "High");
    if (key === 'medium') return t('assets.riskMedium', null, "Medium");
    if (key === 'low') return t('assets.riskLow', null, "Low");
    if (key === 'info') return t('assets.riskInfo', null, "Info");
    if (key === 'normal') return t('assets.riskNormal', null, "Clear");
    return t('assets.riskUnassessed', null, "Unassessed");
}

export function riskOptions(t = translate) {
    return RISK_VALUES.map(value => ({ value, label: riskLabel(value, t) }));
}

/** Common protocols (protocol field values in FOFA and the asset library). */
export const PROTOCOL_OPTIONS = [
    'http', 'https', 'ssh', 'ftp', 'smtp', 'dns', 'ldap', 'smb',
    'telnet', 'rdp', 'mysql', 'postgresql', 'mssql', 'redis', 'mongodb'
].map(value => ({ value, label: value }));

export function sortOptions(t = translate) {
    return [
        { value: 'last_seen_at:desc', label: t('assets.sortLastSeenDesc', null, "Last seen (newest)") },
        { value: 'last_seen_at:asc', label: t('assets.sortLastSeenAsc', null, "Last seen (oldest)") },
        { value: 'last_scan_at:asc', label: t('assets.sortLastScanAsc', null, "Most overdue scan") },
        { value: 'last_scan_at:desc', label: t('assets.sortLastScanDesc', null, "Most recently scanned") },
        { value: 'risk_level:desc', label: t('assets.sortRiskDesc', null, "Risk (high to low)") },
        { value: 'vulnerability_count:desc', label: t('assets.sortVulnerabilityDesc', null, "Findings (most first)") },
        { value: 'first_seen_at:desc', label: t('assets.sortFirstSeenDesc', null, "First seen (newest)") },
        { value: 'host:asc', label: t('assets.sortHostAsc', null, "Target name") },
        { value: 'port:asc', label: t('assets.sortPortAsc', null, "Port") }
    ];
}

/** Scan status filters: never / scanned / overdue:N, mapped to the handler's scan_state and scan_overdue_days. */
export function scanStateOptions(t = translate) {
    return [
        { value: '', label: t('assets.allScanStates', null, "All") },
        { value: 'never', label: t('assets.neverScannedFilter', null, "Never scanned") },
        { value: 'scanned', label: t('assets.scannedFilter', null, "Scanned") },
        { value: 'overdue:30', label: t('assets.overdue30', null, "Not scanned for 30 days") },
        { value: 'overdue:60', label: t('assets.overdue60', null, "Not scanned for 60 days") },
        { value: 'overdue:90', label: t('assets.overdue90', null, "Not scanned for 90 days") }
    ];
}

export function applyScanStateParam(query, value) {
    const raw = String(value || '');
    if (!raw) return query;
    const overdue = raw.match(/^overdue:(\d+)$/);
    if (overdue) return { ...query, scan_overdue_days: overdue[1] };
    return { ...query, scan_state: raw };
}

/** Bulk import columns (consistent with the legacy template). */
export const IMPORT_COLUMNS = [
    'target', 'project', 'tags', 'host', 'ip', 'domain', 'port', 'protocol', 'title',
    'server', 'country', 'province', 'city', 'responsible_person', 'department',
    'business_system', 'environment', 'criticality', 'status'
];

export const IMPORT_HEADER_ALIASES = {
    target: ['target', 'asset', 'assetaddress', 'target', 'asset', 'asset address'],
    project: ['project', 'projectname', 'projectid', 'project', 'project name', 'project id', 'owning project'],
    tags: ['tags', 'tag', 'tags'],
    host: ['host', 'url', 'full url', 'full url host', 'host'],
    ip: ['ip', 'ipaddress', 'ip address'],
    domain: ['domain', 'domain'],
    port: ['port', 'port'],
    protocol: ['protocol', 'scheme', 'protocol'],
    title: ['title', 'pagetitle', 'title', 'page title', 'title fingerprint'],
    server: ['server', 'service', 'product', 'service', 'product', 'service fingerprint'],
    country: ['country', 'countryregion', 'country', 'country region'],
    province: ['province', 'state', 'province', 'province state', 'state'],
    city: ['city', 'city'],
    responsible_person: ['responsibleperson', 'owner', 'owner', 'responsible person'],
    department: ['department', 'department'],
    business_system: ['businesssystem', 'system', 'business system', 'system'],
    environment: ['environment', 'env', 'environment'],
    source: ['source', 'source'],
    criticality: ['criticality', 'importance', 'importance', 'criticality level'],
    status: ['status', 'status']
};

export const MAX_IMPORT_ROWS = 100000;

/** Export columns (all CSV fields); exportColumns generates localized header labels. */
export const EXPORT_COLUMNS = [
    'target', 'host', 'ip', 'domain', 'port', 'protocol', 'title', 'server',
    'project', 'responsible_person', 'department', 'business_system', 'environment',
    'criticality', 'country', 'province', 'city', 'source', 'status', 'tags',
    'risk_level', 'vulnerability_count', 'first_seen_at', 'last_seen_at', 'last_scan_at'
];

export function exportColumns(t = translate) {
    return [
        ['target', t('assets.target', null, "Target")],
        ['host', t('assets.hostUrl', null, "Full URL / Host")],
        ['ip', t('assets.exportIP', null, "IP address")],
        ['domain', t('assets.domain', null, "Domain")],
        ['port', t('assets.port', null, "Port")],
        ['protocol', t('assets.protocol', null, "Protocol")],
        ['title', t('assets.title', null, "Title / fingerprint")],
        ['server', t('assets.server', null, "Server fingerprint")],
        ['project', t('assets.project', null, "Project")],
        ['responsible_person', t('assets.responsiblePerson', null, "Owner")],
        ['department', t('assets.department', null, "Department")],
        ['business_system', t('assets.businessSystem', null, "Business system")],
        ['environment', t('assets.environment', null, "Environment")],
        ['criticality', t('assets.criticality', null, "Criticality")],
        ['country', t('assets.country', null, "Country / region")],
        ['province', t('assets.province', null, "Province / state")],
        ['city', t('assets.city', null, "City")],
        ['source', t('assets.source', null, "Source")],
        ['status', t('assets.status', null, "Status")],
        ['tags', t('assets.tagsLabel', null, "Tags")],
        ['risk_level', t('assets.riskLevel', null, "Risk")],
        ['vulnerability_count', t('assets.exportVulnerabilityCount', null, "Vulnerability count")],
        ['first_seen_at', t('assets.firstSeen', null, "First seen")],
        ['last_seen_at', t('assets.lastSeen', null, "Last seen")],
        ['last_scan_at', t('assets.lastScan', null, "Last scan")]
    ];
}

export function sourceLabel(value, t = translate) {
    const raw = String(value || '').trim();
    if (!raw) return '';
    const key = raw.toLowerCase();
    if (key === 'asm:arl') return t('assets.sourceAsmArl', null, "ASM · ARL");
    if (key === 'asm:xingrin') return t('assets.sourceAsmXingrin', null, "ASM · Xingrin");
    if (key === 'manual') return t('assets.sourceManual', null, "Manual entry");
    return PRODUCT_SOURCE_LABELS[key] || raw;
}
