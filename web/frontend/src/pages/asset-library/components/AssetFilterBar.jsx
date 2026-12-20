/** Asset library filter bar: common conditions are visible inline; the rest are grouped under "Advanced filters". */
import { useEffect, useId, useState } from 'react';
import { Button, Collapse, Input, Select } from '@douyinfe/semi-ui';
import { IconSearch } from '@douyinfe/semi-icons';
import { useT } from '../../../lib/i18n';
import {
    PROTOCOL_OPTIONS, criticalityOptions, environmentOptions, riskOptions,
    scanStateOptions, sortOptions, statusOptions
} from './assetConstants';

export const additionalFilters = {
    country: 'country', province: 'province', city: 'city', responsible_person: 'responsiblePerson', department: 'department',
    business_system: 'businessSystem', min_vulnerabilities: 'minVulnerabilityCount', first_seen_after: 'firstSeenStart',
    first_seen_before: 'firstSeenEnd', last_seen_after: 'lastSeenStart', last_seen_before: 'lastSeenEnd'
};

const EMPTY_FILTERS = {
    q: '', protocol: '', source: '', tag: '',
    status: '', risk_level: '', environment: '', criticality: '',
    ...Object.fromEntries(Object.keys(additionalFilters).map(key => [key, ''])),
    ip: '', domain: '', port: '', scan: '', sort: 'last_seen_at:desc'
};

export function emptyAssetFilters() {
    return { ...EMPTY_FILTERS };
}

export default function AssetFilterBar({ scope, filters, onChange, onReset, disabled }) {
    const t = useT();
    const scopeLabelId = useId();
    const [keyword, setKeyword] = useState(filters.q || '');

    useEffect(() => { setKeyword(filters.q || ''); }, [filters.q]);

    const advancedCount = ['status', 'risk_level', 'environment', 'criticality', 'ip', 'domain', 'port', 'scan', ...Object.keys(additionalFilters)]
        .filter(key => filters[key]).length;

    return (
        <div className="asset-library-filters">
            <div className="asset-library-filter-row">
                <span id={scopeLabelId} hidden>{t('assets.scopeLabel', null, "Asset scope")}</span>
                <Select
                    aria-labelledby={scopeLabelId}
                    value={scope.value}
                    optionList={scope.options}
                    loading={scope.loading}
                    disabled={disabled}
                    onChange={scope.onChange}
                    filter
                />
                <Input
                    className="asset-library-filter-search"
                    prefix={<IconSearch />}
                    value={keyword}
                    disabled={disabled}
                    placeholder={t('assets.searchPlaceholder', null, "Search host, IP, domain, title, service, or tag")}
                    onChange={value => { setKeyword(value); onChange({ q: value }); }}
                    showClear
                />
                <Select
                    value={filters.protocol || undefined}
                    placeholder={t('assets.assetType', null, "Type / protocol")}
                    optionList={PROTOCOL_OPTIONS}
                    filter
                    allowCreate
                    showClear
                    disabled={disabled}
                    onChange={value => onChange({ protocol: value || '' })}
                />
                <Input
                    value={filters.source}
                    placeholder={t('assets.source', null, "Source")}
                    disabled={disabled}
                    onChange={value => onChange({ source: value })}
                    showClear
                />
                <Input
                    value={filters.tag}
                    placeholder={t('assets.tagsLabel', null, "Tags")}
                    disabled={disabled}
                    onChange={value => onChange({ tag: value })}
                    showClear
                />
                <Button onClick={onReset} disabled={disabled}>
                    {t('assets.resetFilters', null, "Reset")}
                </Button>
            </div>

            <Collapse className="asset-library-filter-advanced" keepDOM={false}>
                <Collapse.Panel
                    itemKey="advanced"
                    header={`${t('assets.advancedFilters', null, "Advanced filters")}${advancedCount ? `（${advancedCount}）` : ''}`}
                >
                    <div className="asset-library-filter-grid">
                        {Object.entries(additionalFilters).map(([key, label]) => (
                            <Input key={key} value={filters[key]} aria-label={t('assets.' + label)} placeholder={t('assets.' + label)}
                                type={key.includes('_seen_') ? 'date' : 'text'} disabled={disabled}
                                onChange={value => onChange({ [key]: value })} />
                        ))}
                        <Select
                            value={filters.status || undefined}
                            placeholder={t('assets.allStatuses', null, "All statuses")}
                            optionList={statusOptions(t)}
                            showClear
                            disabled={disabled}
                            onChange={value => onChange({ status: value || '' })}
                        />
                        <Select
                            value={filters.risk_level || undefined}
                            placeholder={t('assets.allRisks', null, "All risk levels")}
                            optionList={riskOptions(t)}
                            showClear
                            disabled={disabled}
                            onChange={value => onChange({ risk_level: value || '' })}
                        />
                        <Select
                            value={filters.environment || undefined}
                            placeholder={t('assets.allEnvironments', null, "All environments")}
                            optionList={environmentOptions(t)}
                            showClear
                            disabled={disabled}
                            onChange={value => onChange({ environment: value || '' })}
                        />
                        <Select
                            value={filters.criticality || undefined}
                            placeholder={t('assets.allCriticalities', null, "All criticalities")}
                            optionList={criticalityOptions(t)}
                            showClear
                            disabled={disabled}
                            onChange={value => onChange({ criticality: value || '' })}
                        />
                        <Input
                            value={filters.ip}
                            placeholder="IP"
                            disabled={disabled}
                            onChange={value => onChange({ ip: value })}
                            showClear
                        />
                        <Input
                            value={filters.domain}
                            placeholder={t('assets.domain', null, "Domain")}
                            disabled={disabled}
                            onChange={value => onChange({ domain: value })}
                            showClear
                        />
                        <Input
                            value={filters.port}
                            placeholder={t('assets.port', null, "Port")}
                            disabled={disabled}
                            onChange={value => onChange({ port: String(value || '').replace(/[^\d]/g, '') })}
                            showClear
                        />
                        <Select
                            value={filters.scan || ''}
                            placeholder={t('assets.scanState', null, "Scan status")}
                            optionList={scanStateOptions(t)}
                            disabled={disabled}
                            onChange={value => onChange({ scan: value || '' })}
                        />
                        <Select
                            value={filters.sort || 'last_seen_at:desc'}
                            optionList={sortOptions(t)}
                            disabled={disabled}
                            onChange={value => onChange({ sort: value || 'last_seen_at:desc' })}
                        />
                    </div>
                </Collapse.Panel>
            </Collapse>
        </div>
    );
}
