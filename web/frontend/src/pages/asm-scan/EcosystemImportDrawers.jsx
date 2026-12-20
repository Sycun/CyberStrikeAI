import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Banner, Button, Checkbox, Input, Select, Space, Switch, Tag, Typography } from '@douyinfe/semi-ui';
import { IconExternalOpen } from '@douyinfe/semi-icons';
import { useT } from '../../lib/i18n';
import { activeProjectOptions } from '../../lib/project-options';
import { Drawer, KeyValueList, toastError, toastSuccess } from '../../components/ui';
import { asmApi, providerMeta } from './api';

const { Text } = Typography;

function buildAssetTypeOptions(t) {
    return [
        { value: 'site', label: t('asmScan.ecosystem.assetSite', null, "Sites / web assets (site)") },
        { value: 'service', label: t('asmScan.ecosystem.assetService', null, "Port services (service)") },
        { value: 'ip', label: t('asmScan.ecosystem.assetIp', null, "IP host and port details (ip)") },
        { value: 'domain', label: t('asmScan.ecosystem.assetDomain', null, "Subdomain records (domain)") }
    ];
}

function buildVulnTypeOptions(t) {
    return [
        { value: 'vulnerability', label: t('asmScan.ecosystem.vulnVulnerability', null, "Vulnerability finding (vulnerability)") },
        { value: 'nuclei_result', label: t('asmScan.ecosystem.vulnNuclei', null, "Nuclei POC hit (nuclei_result)") },
        { value: 'takeover', label: t('asmScan.ecosystem.vulnTakeover', null, "Subdomain takeover risk (takeover)") },
        { value: 'fileleak', label: t('asmScan.ecosystem.vulnFileleak', null, "Sensitive file leak (fileleak)") },
        { value: 'sensitive', label: t('asmScan.ecosystem.vulnSensitive', null, "Sensitive information exposure (sensitive)") }
    ];
}

function buildSeverityOptions(t) {
    return [
        { value: 'info', label: t('asmScan.ecosystem.sevAll', null, "All severities (including Info)") },
        { value: 'low', label: t('asmScan.ecosystem.sevLow', null, "Low and above (Low+)") },
        { value: 'medium', label: t('asmScan.ecosystem.sevMedium', null, "Medium and above (Medium+)") },
        { value: 'high', label: t('asmScan.ecosystem.sevHigh', null, "High and above (High+)") },
        { value: 'critical', label: t('asmScan.ecosystem.sevCritical', null, "Critical only") }
    ];
}

export function ImportAssetsDrawer({ visible, task, projects, itemKeys = [], onCancel, onSuccess }) {
    const t = useT();
    const navigate = useNavigate();
    const [projectId, setProjectId] = useState('');
    const [createCollection, setCreateCollection] = useState(true);
    const [collectionName, setCollectionName] = useState('');
    const [assetTypes, setAssetTypes] = useState(['site', 'service', 'ip', 'domain']);
    const [submitting, setSubmitting] = useState(false);
    const [lastResult, setLastResult] = useState(null);

    useEffect(() => {
        if (!visible || !task) return;
        setLastResult(null);
        setProjectId(task.project_id || '');
        const providerLabel = providerMeta(task.provider).label;
        const title = task.name || task.target || task.id;
        setCollectionName(`ASM · ${providerLabel} · ${title}`);
    }, [visible, task]);

    const projectOptions = activeProjectOptions(projects, t);

    const handleSubmit = async () => {
        if (!task?.id) return;
        setSubmitting(true);
        try {
            const payload = await asmApi.importTaskAssets(task.id, {
                project_id: projectId,
                create_collection: Boolean(projectId && createCollection),
                collection_name: projectId && createCollection ? collectionName.trim() : '',
                asset_types: assetTypes,
                item_keys: itemKeys
            });
            setLastResult(payload);
            toastSuccess(t('asmScan.ecosystem.assetsImported', { created: payload.created || 0, updated: payload.updated || 0 }, "Import complete: {{created}} created, {{updated}} updated"));
            onSuccess?.(payload);
        } catch (err) {
            toastError(err, t('asmScan.ecosystem.importAssetsFailed', null, "Failed to import into asset library"));
        } finally {
            setSubmitting(false);
        }
    };

    return (
        <Drawer
            title={t('asmScan.ecosystem.importAssetsTitle', null, "Import into unified asset library")}
            visible={visible}
            onCancel={onCancel}
            width={560}
            confirmLoading={submitting}
            onOk={handleSubmit}
            okText={t('asmScan.ecosystem.importAssetsOk', null, "Start importing into asset library")}
        >
            {task && (
                <div className="asm-form-stack">
                    <Banner
                        type="info"
                        bordered
                        closeIcon={null}
                        description={t('asmScan.ecosystem.importAssetsBanner', null, "Automatically deduplicate and merge localized sites, IPs, subdomains and port services from the ASM task by target+port+protocol into the unified platform \"asset library\", ready for batch scanning and deep assessments.")}
                    />
                    <KeyValueList
                        columns={1}
                        items={[
                            { label: t('asmScan.common.sourceTask', null, "Source task"), value: `${task.name || t('tasks.unnamedTask', null, "Unnamed task")} (${task.id})` },
                            { label: t('asmScan.common.platform', null, "ASM platform"), value: `${providerMeta(task.provider).label} · ${task.resource_name || ''}` },
                            { label: t('asmScan.common.scanTarget', null, "Scan target"), value: task.target || '—' },
                            itemKeys.length > 0 ? { label: t('asmScan.common.selectionScope', null, "Selection scope"), value: t('asmScan.common.importSelected', { count: itemKeys.length }, "Import only the {{count}} currently selected records") } : null
                        ]}
                    />

                    <div className="asm-form-field">
                        <Text strong>{t('asmScan.ecosystem.projectOptional', null, "Owner project (optional)")}</Text>
                        <Select
                            placeholder={t('asmScan.ecosystem.projectPlaceholderGlobal', null, "No project (write to global/personal asset library)")}
                            optionList={projectOptions}
                            value={projectId}
                            onChange={val => setProjectId(val || '')}
                            showClear
                            filter
                            style={{ width: '100%' }}
                        />
                    </div>

                    {projectId && (
                        <div className="asm-subcard">
                            <div className="asm-switch-item">
                                <Text strong>{t('asmScan.ecosystem.createCollectionLabel', null, "Also create a project asset collection (directly selectable in deep assessments)")}</Text>
                                <Switch checked={createCollection} onChange={setCreateCollection} />
                            </div>
                            {createCollection && (
                                <Input
                                    value={collectionName}
                                    onChange={setCollectionName}
                                    placeholder={t('asmScan.ecosystem.collectionNamePlaceholder', null, "Enter asset collection name")}
                                />
                            )}
                        </div>
                    )}

                    <div className="asm-form-field">
                        <Text strong>{t('asmScan.ecosystem.assetTypesLabel', null, "Data types to import")}</Text>
                        <Checkbox.Group
                            value={assetTypes}
                            onChange={vals => setAssetTypes(vals)}
                            options={buildAssetTypeOptions(t)}
                            direction="vertical"
                        />
                    </div>

                    {lastResult && (
                        <div className="asm-subcard">
                            <Space wrap>
                                <Tag color="green">{t('asmScan.ecosystem.createdTag', { count: lastResult.created || 0 }, "Created {{count}}")}</Tag>
                                <Tag color="blue">{t('asmScan.ecosystem.updatedTag', { count: lastResult.updated || 0 }, "Updated {{count}}")}</Tag>
                                <Tag color="grey">{t('asmScan.ecosystem.skippedTag', { count: lastResult.skipped || 0 }, "Skipped {{count}}")}</Tag>
                                {lastResult.collection?.name && <Tag color="purple">{t('asmScan.ecosystem.collectionTag', { name: lastResult.collection.name }, "Collection: {{name}}")}</Tag>}
                            </Space>
                            <Space>
                                <Button
                                    size="small"
                                    icon={<IconExternalOpen />}
                                    onClick={() => navigate(projectId ? `/asset-library?project_id=${encodeURIComponent(projectId)}` : '/asset-library')}
                                >
                                    {t('asmScan.ecosystem.goAssetLibrary', null, "View in asset library")}
                                </Button>
                                {projectId && (
                                    <Button
                                        size="small"
                                        type="tertiary"
                                        icon={<IconExternalOpen />}
                                        onClick={() => navigate(`/deep-assessments?project_id=${encodeURIComponent(projectId)}`)}
                                    >
                                        {t('asmScan.ecosystem.goAssessments', null, "Go to deep assessments")}
                                    </Button>
                                )}
                            </Space>
                        </div>
                    )}
                </div>
            )}
        </Drawer>
    );
}

export function ImportVulnerabilitiesDrawer({ visible, task, projects, itemKeys = [], onCancel, onSuccess }) {
    const t = useT();
    const navigate = useNavigate();
    const [projectId, setProjectId] = useState('');
    const [minSeverity, setMinSeverity] = useState('low');
    const [includeExposures, setIncludeExposures] = useState(false);
    const [resultTypes, setResultTypes] = useState(['vulnerability', 'nuclei_result', 'takeover']);
    const [submitting, setSubmitting] = useState(false);
    const [lastResult, setLastResult] = useState(null);

    useEffect(() => {
        if (!visible) return;
        setLastResult(null);
        setProjectId(task?.project_id || '');
    }, [visible, task]);

    const toggleExposures = checked => {
        setIncludeExposures(checked);
        setResultTypes(prev => {
            const set = new Set(prev);
            if (checked) {
                set.add('fileleak');
                set.add('sensitive');
            } else {
                set.delete('fileleak');
                set.delete('sensitive');
            }
            return [...set];
        });
    };

    const projectOptions = activeProjectOptions(projects, t);

    const handleSubmit = async () => {
        if (!task?.id) return;
        setSubmitting(true);
        try {
            const payload = await asmApi.importTaskVulnerabilities(task.id, {
                project_id: projectId,
                min_severity: minSeverity,
                include_exposures: includeExposures,
                result_types: resultTypes,
                item_keys: itemKeys
            });
            setLastResult(payload);
            toastSuccess(t('asmScan.ecosystem.vulnsImported', { created: payload.created || 0, skipped: payload.skipped_duplicate || 0 }, "Vulnerability import complete: {{created}} created, {{skipped}} duplicates skipped"));
            onSuccess?.(payload);
        } catch (err) {
            toastError(err, t('asmScan.ecosystem.importVulnsFailed', null, "Failed to import into vulnerability management"));
        } finally {
            setSubmitting(false);
        }
    };

    return (
        <Drawer
            title={t('asmScan.ecosystem.importVulnsDrawerTitle', null, "Import into vulnerability management (supports retest and deep assessment)")}
            visible={visible}
            onCancel={onCancel}
            width={560}
            confirmLoading={submitting}
            onOk={handleSubmit}
            okText={t('asmScan.ecosystem.importVulnsOk', null, "Start importing into vulnerability management")}
        >
            {task && (
                <div className="asm-form-stack">
                    <Banner
                        type="info"
                        bordered
                        closeIcon={null}
                        description={t('asmScan.ecosystem.importVulnsBanner', null, "Deduplicate ASM findings, Nuclei hits and subdomain takeover risks by vulnerability fingerprint into \"vulnerability management\"; after import you can trigger one-click Agent retests or include them in project security reviews.")}
                    />
                    <KeyValueList
                        columns={1}
                        items={[
                            { label: t('asmScan.common.sourceTask', null, "Source task"), value: `${task.name || t('tasks.unnamedTask', null, "Unnamed task")} (${task.id})` },
                            { label: t('asmScan.common.platform', null, "ASM platform"), value: `${providerMeta(task.provider).label} · ${task.resource_name || ''}` },
                            itemKeys.length > 0 ? { label: t('asmScan.common.selectionScope', null, "Selection scope"), value: t('asmScan.common.importSelected', { count: itemKeys.length }, "Import only the {{count}} currently selected records") } : null
                        ]}
                    />

                    <div className="asm-form-field">
                        <Text strong>{t('asmScan.ecosystem.projectOptional', null, "Owner project (optional)")}</Text>
                        <Select
                            placeholder={t('c2.listeners.projectNone', null, "No project")}
                            optionList={projectOptions}
                            value={projectId}
                            onChange={val => setProjectId(val || '')}
                            showClear
                            filter
                            style={{ width: '100%' }}
                        />
                    </div>

                    <div className="asm-form-field">
                        <Text strong>{t('asmScan.ecosystem.minSeverityLabel', null, "Minimum severity filter")}</Text>
                        <Select
                            optionList={buildSeverityOptions(t)}
                            value={minSeverity}
                            onChange={val => setMinSeverity(val || 'info')}
                            style={{ width: '100%' }}
                        />
                    </div>

                    <div className="asm-switch-item">
                        <Text strong>{t('asmScan.ecosystem.includeExposuresLabel', null, "Also include sensitive file leaks and sensitive information exposure (fileleak / sensitive)")}</Text>
                        <Switch checked={includeExposures} onChange={toggleExposures} />
                    </div>

                    <div className="asm-form-field">
                        <Text strong>{t('asmScan.ecosystem.resultTypesLabel', null, "Risk result source categories")}</Text>
                        <Checkbox.Group
                            value={resultTypes}
                            onChange={vals => setResultTypes(vals)}
                            options={buildVulnTypeOptions(t)}
                            direction="vertical"
                        />
                    </div>

                    {lastResult && (
                        <div className="asm-subcard">
                            <Space wrap>
                                <Tag color="red">{t('asmScan.ecosystem.newVulnTag', { count: lastResult.created || 0 }, "New vulnerabilities {{count}}")}</Tag>
                                <Tag color="grey">{t('asmScan.ecosystem.dupSkippedTag', { count: lastResult.skipped_duplicate || 0 }, "Duplicates skipped {{count}}")}</Tag>
                                <Tag color="amber">{t('asmScan.ecosystem.severitySkippedTag', { count: lastResult.skipped_severity || 0 }, "Low severity filtered {{count}}")}</Tag>
                            </Space>
                            <Space>
                                <Button
                                    size="small"
                                    icon={<IconExternalOpen />}
                                    onClick={() => navigate(projectId ? `/vulnerabilities?project_id=${encodeURIComponent(projectId)}` : '/vulnerabilities')}
                                >
                                    {t('asmScan.ecosystem.goVulnsRetest', null, "Go to vulnerability retest")}
                                </Button>
                            </Space>
                        </div>
                    )}
                </div>
            )}
        </Drawer>
    );
}
