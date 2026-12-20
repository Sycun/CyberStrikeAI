/**
 * Asset CSV/JSON import parsing and CSV export.
 */
import {
    IMPORT_COLUMNS, IMPORT_HEADER_ALIASES, MAX_IMPORT_ROWS,
    criticalityLabel, environmentLabel, exportColumns, riskLabel, statusLabel
} from './assetConstants';
import {
    assetDedupKey, assetTargetLabel, isIPv4, isIPv6, normalizeDomain, parseAssetTarget,
    splitTags, validateAssetPayload
} from './assetTarget';

import { matrixToCsv } from '../../../lib/table-files';
import { translate } from '../../../lib/messages.js';

const FIELD_LIMITS = {
    host: 500, title: 500, domain: 253, protocol: 32, server: 255, country: 255,
    province: 255, city: 255, responsible_person: 255, department: 255, business_system: 255
};

function normalizeHeader(value) {
    return String(value ?? '')
        .replace(/^\uFEFF/, '')
        .trim()
        .toLowerCase()
        .replace(/[\s_\-/.（）()]+/g, '');
}

export function columnForHeader(value) {
    const normalized = normalizeHeader(value);
    if (!normalized) return '';
    return IMPORT_COLUMNS.find(column => (IMPORT_HEADER_ALIASES[column] || [])
        .some(alias => normalizeHeader(alias) === normalized)) || '';
}

/** RFC 4180-style CSV parser (supports quotes, escaped quotes, CRLF, and BOM). */
export function parseCsv(text) {
    const source = String(text ?? '').replace(/^\uFEFF/, '');
    const rows = [];
    let row = [];
    let field = '';
    let quoted = false;
    for (let index = 0; index < source.length; index += 1) {
        const char = source[index];
        if (quoted) {
            if (char === '"') {
                if (source[index + 1] === '"') {
                    field += '"';
                    index += 1;
                } else {
                    quoted = false;
                }
            } else {
                field += char;
            }
            continue;
        }
        if (char === '"') {
            quoted = true;
        } else if (char === ',') {
            row.push(field);
            field = '';
        } else if (char === '\n') {
            row.push(field);
            rows.push(row);
            row = [];
            field = '';
        } else if (char !== '\r') {
            field += char;
        }
    }
    if (field !== '' || row.length) {
        row.push(field);
        rows.push(row);
    }
    return rows.filter(columns => columns.some(value => String(value ?? '').trim() !== ''));
}

function localizedEnum(value, values, labelOf, fallback = '') {
    const raw = String(value ?? '').trim();
    if (!raw) return fallback;
    const lower = raw.toLowerCase();
    if (values.includes(lower)) return lower;
    const matched = values.find(item => labelOf(item) === raw);
    return matched || null;
}

function resolveProject(value, projects) {
    const raw = String(value ?? '').trim();
    if (!raw) return { projectId: '', projectName: '', error: '' };
    const lower = raw.toLowerCase();
    const project = (projects || []).find(item => String(item.id).toLowerCase() === lower
        || String(item.name || '').trim().toLowerCase() === lower);
    if (!project) {
        return {
            projectId: '',
            projectName: '',
            error: translate('assets.importProjectNotFound', { project: raw }, "Project does not exist or is not accessible: {{project}}")
        };
    }
    return { projectId: project.id, projectName: project.name, error: '' };
}

function buildRecord(values, rowNumber, { projects, projectId, source }) {
    const fail = message => ({ rowNumber, values, asset: null, error: message });
    const target = values.target || values.host || values.domain || values.ip || '';
    if (!target) return fail(translate('assets.importTargetRequired', null, "Target address is missing"));
    let parsed;
    try {
        parsed = parseAssetTarget(target);
    } catch (error) {
        return fail(error.message);
    }
    const rawPort = String(values.port ?? '').trim();
    const port = rawPort === '' ? Number(parsed.port || 0) : Number(rawPort);
    if (!Number.isInteger(port) || port < 0 || port > 65535) {
        return fail(translate('assets.portRangeInvalid', null, "Port must be between 0 and 65535"));
    }
    const ip = String(values.ip || parsed.ip || '').trim().toLowerCase();
    if (ip && !isIPv4(ip) && !isIPv6(ip)) return fail(translate('assets.ipInvalid', null, "Invalid IP address"));
    const rawDomain = String(values.domain || parsed.domain || '').trim();
    const domain = rawDomain ? normalizeDomain(rawDomain) : '';
    if (rawDomain && !domain) return fail(translate('assets.domainInvalid', null, "Invalid domain"));
    const protocol = String(values.protocol || parsed.protocol || '').trim().toLowerCase();
    if (protocol && !/^[a-z][a-z0-9+.-]{0,31}$/.test(protocol)) {
        return fail(translate('assets.protocolInvalid', null, "Invalid protocol"));
    }
    const status = localizedEnum(values.status, ['active', 'inactive'], statusLabel, 'active');
    if (!status) return fail(translate('assets.importStatusInvalid', null, "Status must be active or inactive"));
    const environment = localizedEnum(
        values.environment, ['production', 'staging', 'testing', 'development', 'other'], environmentLabel, ''
    );
    if (environment === null) return fail(translate('assets.environmentInvalid', null, "Invalid environment value"));
    const criticality = localizedEnum(values.criticality, ['critical', 'high', 'medium', 'low'], criticalityLabel, '');
    if (criticality === null) return fail(translate('assets.criticalityInvalid', null, "Invalid criticality value"));
    const project = resolveProject(values.project || projectId, projects);
    if (project.error) return fail(project.error);
    if (projectId !== undefined && project.projectId !== projectId) {
        return fail(translate('assets.projectScopeMismatch', null, "The row's project does not match the current asset scope"));
    }
    const tags = splitTags(values.tags);
    if (tags.length > 30) return fail(translate('assets.tagsTooMany', null, "At most 30 tags are allowed"));
    if (tags.some(tag => Array.from(tag).length > 64)) {
        return fail(translate('assets.tagTooLong', null, "Each tag can be at most 64 characters"));
    }
    const asset = {
        host: String(values.host || parsed.host || '').trim(),
        ip,
        domain,
        port,
        protocol,
        title: String(values.title || '').trim(),
        server: String(values.server || '').trim(),
        country: String(values.country || '').trim(),
        province: String(values.province || '').trim(),
        city: String(values.city || '').trim(),
        responsible_person: String(values.responsible_person || '').trim(),
        department: String(values.department || '').trim(),
        business_system: String(values.business_system || '').trim(),
        environment,
        criticality,
        status,
        tags,
        project_id: project.projectId,
        source: source || 'manual-import'
    };
    const oversized = Object.keys(FIELD_LIMITS)
        .find(key => Array.from(String(asset[key] || '')).length > FIELD_LIMITS[key]);
    if (oversized) {
        return fail(translate('assets.importFieldTooLong', { field: oversized }, "Field {{field}} is too long"));
    }
    const invalid = validateAssetPayload(asset);
    if (invalid) return fail(invalid);
    return { rowNumber, values, asset, projectName: project.projectName, error: '' };
}

function markDuplicates(records) {
    const seen = new Map();
    return records.map(record => {
        if (record.error || !record.asset) return record;
        const key = assetDedupKey(record.asset);
        if (seen.has(key)) {
            return {
                ...record,
                error: translate('assets.duplicateFileRow', { row: seen.get(key) }, "Duplicates row {{row}}")
            };
        }
        seen.set(key, record.rowNumber);
        return record;
    });
}

/** CSV text → import rows (with per-row validation). */
export function recordsFromCsv(text, options = {}) {
    const matrix = parseCsv(text);
    if (matrix.length < 2) throw new Error(translate('assets.fileHasNoData', null, "The file has no rows to import"));
    const headers = matrix[0].map(columnForHeader);
    if (!headers.some(Boolean)) {
        throw new Error(translate('assets.importHeaderInvalid', null, "No template columns recognized; check the header row"));
    }
    const dataRows = matrix.slice(1);
    if (dataRows.length > MAX_IMPORT_ROWS) {
        throw new Error(translate('assets.tooManyRows', { count: MAX_IMPORT_ROWS }, "Data must not exceed {{count}} rows"));
    }
    const records = dataRows.map((row, index) => {
        const values = {};
        headers.forEach((column, columnIndex) => {
            if (column && values[column] == null) values[column] = String(row[columnIndex] ?? '').trim();
        });
        return buildRecord(values, index + 2, options);
    });
    return markDuplicates(records);
}

/** JSON text → import rows; supports {assets:[...]}, arrays, and a single object. */
export function recordsFromJson(text, options = {}) {
    let parsed;
    try {
        parsed = JSON.parse(String(text ?? ''));
    } catch (error) {
        throw new Error(translate('assets.jsonParseFailed', { message: error.message }, "Failed to parse JSON: {{message}}"));
    }
    const list = Array.isArray(parsed) ? parsed : (Array.isArray(parsed?.assets) ? parsed.assets : [parsed]);
    const items = list.filter(item => item && typeof item === 'object');
    if (!items.length) throw new Error(translate('assets.fileHasNoData', null, "The file has no rows to import"));
    if (items.length > MAX_IMPORT_ROWS) {
        throw new Error(translate('assets.tooManyRows', { count: MAX_IMPORT_ROWS }, "Data must not exceed {{count}} rows"));
    }
    const records = items.map((item, index) => {
        const values = {
            target: item.target || item.host || item.domain || item.ip || '',
            host: item.host, ip: item.ip, domain: item.domain, port: item.port,
            protocol: item.protocol, title: item.title, server: item.server,
            country: item.country, province: item.province, city: item.city,
            responsible_person: item.responsible_person, department: item.department,
            business_system: item.business_system, environment: item.environment,
            criticality: item.criticality, status: item.status,
            tags: Array.isArray(item.tags) ? item.tags.join(',') : item.tags,
            project: item.project_id || item.project || item.project_name
        };
        return buildRecord(values, index + 1, options);
    });
    return markDuplicates(records);
}

export function csvTemplate() {
    return `${IMPORT_COLUMNS.join(',')}\r\n`;
}

function exportValue(asset, key, t) {
    if (key === 'target') return assetTargetLabel(asset);
    if (key === 'project') return asset.project_name || asset.project_id || '';
    if (key === 'tags') return (asset.tags || []).join(',');
    if (key === 'status') return statusLabel(asset.status, t);
    if (key === 'environment') return environmentLabel(asset.environment, t);
    if (key === 'criticality') return criticalityLabel(asset.criticality, t);
    if (key === 'risk_level') return riskLabel(asset.risk_level, t);
    if (key === 'vulnerability_count') return Number(asset.vulnerability_count || 0);
    return asset[key] ?? '';
}

export function assetExportRows(assets, t = translate) {
    const columns = exportColumns(t);
    return [
        columns.map(([, label]) => label),
        ...assets.map(asset => columns.map(([key]) => exportValue(asset, key, t)))
    ];
}

export function assetsToCsv(assets, t = translate) {
    return matrixToCsv(assetExportRows(assets || [], t));
}

export { downloadTextFile } from '../../../lib/table-files';
