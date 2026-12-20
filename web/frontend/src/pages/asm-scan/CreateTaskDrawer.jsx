import { useEffect, useMemo, useState } from 'react';
import {
    Banner, Button, Input, InputNumber, Radio, RadioGroup, Select, Space, Spin, Switch, Tag, TextArea, Typography
} from '@douyinfe/semi-ui';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { activeProjectOptions } from '../../lib/project-options';
import { Drawer, KeyValueList, toastError, toastSuccess } from '../../components/ui';
import { asmApi, defaultTaskCenterPrompt, providerMeta } from './api';

const { Text } = Typography;

const ARL_DIRECT_FLAGS = [
    { key: 'domain_brute', i18nKey: 'asmScan.create.flagDomainBrute', fallback: 'Subdomain brute force' },
    { key: 'alt_dns', i18nKey: 'asmScan.create.flagAltDns', fallback: 'Smart DNS dictionary' },
    { key: 'dns_query_plugin', i18nKey: 'asmScan.create.flagDnsQueryPlugin', fallback: 'DNS query plugin' },
    { key: 'search_engines', i18nKey: 'asmScan.create.flagSearchEngines', fallback: 'Search engine collection' },
    { key: 'port_scan', i18nKey: 'asmScan.create.flagPortScan', fallback: 'Port scan' },
    { key: 'service_detection', i18nKey: 'asmScan.create.flagServiceDetection', fallback: 'Service detection' },
    { key: 'os_detection', i18nKey: 'asmScan.create.flagOsDetection', fallback: 'OS detection' },
    { key: 'skip_scan_cdn_ip', i18nKey: 'asmScan.create.flagSkipScanCdnIp', fallback: 'Skip CDN IPs' },
    { key: 'site_identify', i18nKey: 'asmScan.create.flagSiteIdentify', fallback: 'Site identification' },
    { key: 'site_capture', i18nKey: 'asmScan.create.flagSiteCapture', fallback: 'Site screenshots' },
    { key: 'site_spider', i18nKey: 'asmScan.create.flagSiteSpider', fallback: 'Site crawler' },
    { key: 'file_leak', i18nKey: 'asmScan.create.flagFileLeak', fallback: 'File leak detection' },
    { key: 'ssl_cert', i18nKey: 'asmScan.create.flagSslCert', fallback: 'SSL certificate fetch' },
    { key: 'nuclei_scan', i18nKey: 'asmScan.create.flagNucleiScan', fallback: 'Nuclei vulnerability scan' },
    { key: 'web_info_hunter', i18nKey: null, fallback: 'WebInfoHunter (WIH)' }
];

const DEFAULT_ARL_OPTIONS = {
    task_mode: 'direct',
    policy_id: '',
    port_scan_type: 'top100',
    domain_brute_type: 'test',
    domain_brute: false,
    alt_dns: false,
    dns_query_plugin: false,
    search_engines: false,
    port_scan: true,
    service_detection: true,
    os_detection: false,
    skip_scan_cdn_ip: true,
    site_identify: true,
    site_capture: false,
    site_spider: false,
    file_leak: false,
    ssl_cert: false,
    nuclei_scan: false,
    web_info_hunter: false
};

const DEFAULT_XINGRIN_OPTIONS = {
    port_scan: true,
    site_identify: true,
    site_capture: false,
    nuclei_scan: false,
    subdomain_discovery: false,
    directory_scan: false,
    url_fetch: false,
    ports: '80,443,8080,8083',
    rate_limit: 20,
    concurrency: 5,
    engine_ids: []
};

const DEFAULT_SCOPESENTRY_OPTIONS = {
    mode: 'low_load',
    template_id: '',
    template_verification_token: '',
    port_scan: true,
    site_identify: true,
    site_capture: false,
    tls_probe: false,
    ports: '80,443,8080,8082',
    concurrency: 20,
    all_nodes: true,
    node_names: []
};

export default function CreateTaskDrawer({ visible, resources, initialResourceId, initialPrefill, projects, roles, onGoAddResource, onCancel, onCreated }) {
    const t = useT();
    const { hasPermission } = useAuth();
    const canUseAgent = hasPermission('agent:execute') && hasPermission('chat:write');

    const enabledResources = useMemo(
        () => (Array.isArray(resources) ? resources.filter(r => r.enabled !== false) : []),
        [resources]
    );

    const [resourceId, setResourceId] = useState('');
    const [name, setName] = useState('');
    const [target, setTarget] = useState('');
    const [projectId, setProjectId] = useState('');
    const [autoIngest, setAutoIngest] = useState(true);

    const [arlOpts, setArlOpts] = useState(DEFAULT_ARL_OPTIONS);
    const [xingrinOpts, setXingrinOpts] = useState(DEFAULT_XINGRIN_OPTIONS);
    const [ssOpts, setSsOpts] = useState(DEFAULT_SCOPESENTRY_OPTIONS);

    const [loadingDynamic, setLoadingDynamic] = useState(false);
    const [policies, setPolicies] = useState([]);
    const [engines, setEngines] = useState([]);
    const [templates, setTemplates] = useState([]);
    const [nodes, setNodes] = useState([]);
    const [selectedTemplateDetail, setSelectedTemplateDetail] = useState(null);

    const [agentEnabled, setAgentEnabled] = useState(false);
    const [agentMode, setAgentMode] = useState('single');
    const [roleName, setRoleName] = useState('Default');
    const [reviewMode, setReviewMode] = useState('off');
    const [agentPrompt, setAgentPrompt] = useState(() => defaultTaskCenterPrompt());
    const [submitting, setSubmitting] = useState(false);

    const selectedResource = useMemo(
        () => enabledResources.find(r => r.id === resourceId) || null,
        [enabledResources, resourceId]
    );
    const provider = selectedResource?.provider || '';

    useEffect(() => {
        if (!visible) return;
        setName(initialPrefill?.name || '');
        setTarget(initialPrefill?.targets || '');
        setProjectId(initialPrefill?.projectId || '');
        setAutoIngest(true);
        setSelectedTemplateDetail(null);
    }, [visible, initialPrefill]);

    useEffect(() => {
        if (!visible) return;
        if (initialResourceId && enabledResources.some(r => r.id === initialResourceId)) {
            setResourceId(initialResourceId);
            return;
        }
        setResourceId(prev => (prev && enabledResources.some(r => r.id === prev) ? prev : (enabledResources[0]?.id || '')));
    }, [visible, initialResourceId, enabledResources]);

    useEffect(() => {
        if (!visible || !resourceId || !provider) return;
        let cancelled = false;
        setLoadingDynamic(true);
        setPolicies([]);
        setEngines([]);
        setTemplates([]);
        setNodes([]);
        setSelectedTemplateDetail(null);

        const load = async () => {
            try {
                if (provider === 'arl') {
                    const res = await asmApi.listTaskOptions(resourceId, { kind: 'policies', page: 1, page_size: 100 });
                    if (!cancelled) setPolicies(Array.isArray(res?.items) ? res.items : []);
                } else if (provider === 'xingrin') {
                    const res = await asmApi.listTaskOptions(resourceId, { kind: 'engines', page: 1, page_size: 100 });
                    if (!cancelled) setEngines(Array.isArray(res?.items) ? res.items : []);
                } else if (provider === 'scopesentry') {
                    const [tplRes, nodeRes] = await Promise.all([
                        asmApi.listTaskOptions(resourceId, { kind: 'templates', page: 1, page_size: 100 }),
                        asmApi.listTaskOptions(resourceId, { kind: 'nodes', page: 1, page_size: 100 }).catch(() => ({ items: [] }))
                    ]);
                    if (!cancelled) {
                        setTemplates(Array.isArray(tplRes?.items) ? tplRes.items : []);
                        setNodes(Array.isArray(nodeRes?.items) ? nodeRes.items : []);
                    }
                }
            } catch {
                // Keep manual options usable even if dynamic list fails.
            } finally {
                if (!cancelled) setLoadingDynamic(false);
            }
        };
        load();
        return () => { cancelled = true; };
    }, [visible, resourceId, provider]);

    const handleSelectScopeSentryTemplate = async tplId => {
        setSsOpts(prev => ({ ...prev, template_id: tplId || '', template_verification_token: '' }));
        setSelectedTemplateDetail(null);
        if (!tplId || !resourceId) return;
        try {
            const detail = await asmApi.listTaskOptions(resourceId, { kind: 'template_detail', option_id: tplId });
            setSelectedTemplateDetail(detail);
            if (detail?.verification_token) {
                setSsOpts(prev => ({ ...prev, template_verification_token: detail.verification_token }));
            }
        } catch (err) {
            toastError(err, t('asmScan.create.templateVerifyFailed', null, "Failed to read ScopeSentry template verification info"));
        }
    };

    const buildTaskOptions = () => {
        if (provider === 'arl') {
            if (arlOpts.task_mode === 'policy') {
                if (!arlOpts.policy_id) throw new Error(t('asmScan.create.selectArlPolicy', null, "Select an ARL policy template"));
                return { task_mode: 'policy', policy_id: arlOpts.policy_id };
            }
            const out = { task_mode: 'direct', port_scan_type: arlOpts.port_scan_type, domain_brute_type: arlOpts.domain_brute_type };
            ARL_DIRECT_FLAGS.forEach(({ key }) => { out[key] = Boolean(arlOpts[key]); });
            return out;
        }
        if (provider === 'xingrin') {
            const out = {
                port_scan: Boolean(xingrinOpts.port_scan),
                site_identify: Boolean(xingrinOpts.site_identify),
                site_capture: Boolean(xingrinOpts.site_capture),
                nuclei_scan: Boolean(xingrinOpts.nuclei_scan),
                subdomain_discovery: Boolean(xingrinOpts.subdomain_discovery),
                directory_scan: Boolean(xingrinOpts.directory_scan),
                url_fetch: Boolean(xingrinOpts.url_fetch),
                ports: String(xingrinOpts.ports || '').trim(),
                rate_limit: Number(xingrinOpts.rate_limit || 20),
                concurrency: Number(xingrinOpts.concurrency || 5)
            };
            if (Array.isArray(xingrinOpts.engine_ids) && xingrinOpts.engine_ids.length > 0) {
                out.engine_ids = xingrinOpts.engine_ids.map(Number).filter(n => Number.isFinite(n));
            }
            return out;
        }
        if (provider === 'scopesentry') {
            if (ssOpts.mode === 'template') {
                if (!ssOpts.template_id) throw new Error(t('asmScan.create.selectScopeTemplate', null, "Select an upstream ScopeSentry template"));
                if (!ssOpts.template_verification_token) throw new Error(t('asmScan.create.templateTokenPending', null, "Template verification token is not ready yet. Please reselect the template."));
                return {
                    template_id: ssOpts.template_id,
                    template_verification_token: ssOpts.template_verification_token,
                    all_nodes: Boolean(ssOpts.all_nodes),
                    ...(ssOpts.all_nodes ? {} : { node_names: ssOpts.node_names })
                };
            }
            return {
                port_scan: Boolean(ssOpts.port_scan),
                site_identify: Boolean(ssOpts.site_identify),
                site_capture: Boolean(ssOpts.site_capture),
                tls_probe: Boolean(ssOpts.tls_probe),
                ports: String(ssOpts.ports || '').trim(),
                concurrency: Number(ssOpts.concurrency || 20),
                all_nodes: Boolean(ssOpts.all_nodes),
                ...(ssOpts.all_nodes ? {} : { node_names: ssOpts.node_names })
            };
        }
        return {};
    };

    const submitTask = async () => {
        if (!resourceId) {
            toastError(t('asmScan.create.selectResourceFirst', null, "Select an available ASM resource first"));
            return;
        }
        if (!target.trim()) {
            toastError(t('asmScan.create.targetRequired', null, "Enter authorized scan targets"));
            return;
        }
        let options;
        try {
            options = buildTaskOptions();
        } catch (validationErr) {
            toastError(validationErr);
            return;
        }

        setSubmitting(true);
        try {
            const payload = {
                name: name.trim(),
                target: target.trim(),
                project_id: projectId,
                auto_ingest: autoIngest,
                options,
                agent_trigger: agentEnabled ? {
                    enabled: true,
                    project_id: projectId,
                    agent_mode: agentMode,
                    role_name: roleName,
                    review_mode: reviewMode,
                    prompt: agentPrompt
                } : undefined
            };
            const created = await asmApi.createTask(resourceId, payload);
            toastSuccess(t('asmScan.create.submitted', null, "ASM scan task submitted"));
            onCreated?.(created);
            onCancel?.();
        } catch (err) {
            toastError(err, t('asmScan.create.createFailed', null, "Failed to create ASM scan task"));
        } finally {
            setSubmitting(false);
        }
    };

    const projectOptions = activeProjectOptions(projects, t);
    const roleOptions = useMemo(() => {
        const base = [{ value: 'Default', label: t('asmScan.create.defaultRoleLabel', null, "Default role") }];
        (Array.isArray(roles) ? roles : []).forEach(r => {
            const key = r?.name || r;
            if (key && key !== 'Default') base.push({ value: key, label: key });
        });
        return base;
    }, [roles, t]);

    return (
        <Drawer
            title={t('asmScan.create.title', null, "Create external ASM scan task")}
            visible={visible}
            onCancel={onCancel}
            width={680}
            confirmLoading={submitting}
            onOk={submitTask}
            okText={t('asmScan.create.okText', null, "Submit scan task")}
        >
            <div className="asm-form-stack">
                {enabledResources.length === 0 && (
                    <Banner
                        type="warning"
                        bordered
                        closeIcon={null}
                        description={(
                            <Space wrap align="center" style={{ justifyContent: 'space-between', width: '100%' }}>
                                <span>{t('asmScan.create.noResourcesBanner', null, "No enabled ASM resources. Add an ARL / XingRin / ScopeSentry platform connection first.")}</span>
                                {onGoAddResource && (
                                    <Button size="small" theme="solid" type="primary" onClick={onGoAddResource}>
                                        {t('asmScan.create.addNow', null, "Add ASM resource now")}
                                    </Button>
                                )}
                            </Space>
                        )}
                    />
                )}

                <div className="asm-form-grid-2">
                    <div className="asm-form-field">
                        <Text strong>{t('asmScan.create.selectResource', null, "Select ASM resource")}</Text>
                        <Select
                            value={resourceId}
                            onChange={val => setResourceId(val || '')}
                            optionList={enabledResources.map(r => ({
                                value: r.id,
                                label: `${r.name} (${providerMeta(r.provider).label})`
                            }))}
                            style={{ width: '100%' }}
                        />
                    </div>
                    <div className="asm-form-field">
                        <Text strong>{t('asmScan.create.projectField', null, "Linked project (auto-validates project targets and exclusion scope)")}</Text>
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
                </div>

                <div className="asm-form-field">
                    <Text strong>{t('asmScan.create.nameLabel', null, "Task name (optional)")}</Text>
                    <Input value={name} onChange={setName} placeholder={t('asmScan.create.namePlaceholder', null, "Leave empty to generate a task name from the target")} />
                </div>

                <div className="asm-form-field">
                    <Text strong>{t('asmScan.create.targetLabel', null, "Scan targets (only explicitly authorized domains / IPs / CIDRs, separated by newlines or spaces)")}</Text>
                    <TextArea rows={3} value={target} onChange={setTarget} placeholder="example.com&#10;192.0.2.0/24" className="asm-mono" />
                </div>

                <div className="asm-switch-item">
                    <div>
                        <Text strong size="small">{t('asmScan.create.autoIngestLabel', null, "Automatically ingest into the unified asset library and vulnerability management when finished")}</Text>
                        <div>
                            <Text type="tertiary" size="small">{t('asmScan.create.autoIngestHint', null, "Automatically update global vulnerability statistics, asset scan coverage, asset risk levels and alert notifications")}</Text>
                        </div>
                    </div>
                    <Switch checked={autoIngest} onChange={setAutoIngest} />
                </div>

                {loadingDynamic && <Spin size="small" />}

                {provider === 'arl' && (
                    <div className="asm-subcard">
                        <Space align="center" style={{ justifyContent: 'space-between' }}>
                            <Text strong>{t('asmScan.create.arlModeTitle', null, "ARL 2.6.3 task mode")}</Text>
                            <RadioGroup
                                type="button"
                                value={arlOpts.task_mode}
                                onChange={e => setArlOpts(p => ({ ...p, task_mode: e.target.value }))}
                            >
                                <Radio value="direct">{t('asmScan.create.arlModeDirect', null, "Direct custom scan")}</Radio>
                                <Radio value="policy">{t('asmScan.create.arlModePolicy', null, "Use ARL policy template")}</Radio>
                            </RadioGroup>
                        </Space>

                        {arlOpts.task_mode === 'policy' ? (
                            <div className="asm-form-field">
                                <Text size="small" strong>{t('asmScan.create.arlPolicyLabel', null, "Select upstream ARL policy")}</Text>
                                <Select
                                    placeholder={t('asmScan.create.arlPolicyPlaceholder', null, "Select a created ARL policy (four built-in tiers can be generated in one click on the resources page)")}
                                    value={arlOpts.policy_id}
                                    onChange={v => setArlOpts(p => ({ ...p, policy_id: v || '' }))}
                                    optionList={policies.map(p => ({ value: String(p.id || p._id), label: `${p.name} (${p.id || p._id})` }))}
                                    filter
                                    style={{ width: '100%' }}
                                />
                            </div>
                        ) : (
                            <>
                                <div className="asm-form-grid-2">
                                    <div className="asm-form-field">
                                        <Text size="small" strong>{t('asmScan.create.portScanTypeLabel', null, "Port scan profile")}</Text>
                                        <Select
                                            value={arlOpts.port_scan_type}
                                            onChange={v => setArlOpts(p => ({ ...p, port_scan_type: v }))}
                                            optionList={[
                                                { value: 'test', label: t('asmScan.create.portScanTest', null, "Test port set (test)") },
                                                { value: 'top100', label: t('asmScan.create.portScanTop100', null, "Common TOP 100") },
                                                { value: 'top1000', label: t('asmScan.create.portScanTop1000', null, "Extended TOP 1000") },
                                                { value: 'all', label: t('asmScan.create.portScanAll', null, "All ports 1-65535 (all)") }
                                            ]}
                                            style={{ width: '100%' }}
                                        />
                                    </div>
                                    <div className="asm-form-field">
                                        <Text size="small" strong>{t('asmScan.create.domainBruteLabel', null, "Subdomain dictionary level")}</Text>
                                        <Select
                                            value={arlOpts.domain_brute_type}
                                            onChange={v => setArlOpts(p => ({ ...p, domain_brute_type: v }))}
                                            optionList={[
                                                { value: 'test', label: t('asmScan.create.domainBruteTest', null, "Small dictionary quick test (test)") },
                                                { value: 'big', label: t('asmScan.create.domainBruteBig', null, "Large dictionary deep enumeration (big)") }
                                            ]}
                                            style={{ width: '100%' }}
                                        />
                                    </div>
                                </div>
                                <div className="asm-switch-grid">
                                    {ARL_DIRECT_FLAGS.map(flag => (
                                        <div key={flag.key} className="asm-switch-item">
                                            <span>{flag.i18nKey ? t(flag.i18nKey, null, flag.fallback) : flag.fallback}</span>
                                            <Switch
                                                size="small"
                                                checked={Boolean(arlOpts[flag.key])}
                                                onChange={v => setArlOpts(p => ({ ...p, [flag.key]: v }))}
                                            />
                                        </div>
                                    ))}
                                </div>
                            </>
                        )}
                    </div>
                )}

                {provider === 'xingrin' && (
                    <div className="asm-subcard">
                        <Text strong>{t('asmScan.create.xingrinTitle', null, "XingRin v1.5.8 scan parameters")}</Text>
                        <div className="asm-form-grid-3">
                            <div className="asm-form-field">
                                <Text size="small" strong>{t('asmScan.create.portsLabel', null, "Scan ports")}</Text>
                                <Input value={xingrinOpts.ports} onChange={v => setXingrinOpts(p => ({ ...p, ports: v }))} />
                            </div>
                            <div className="asm-form-field">
                                <Text size="small" strong>{t('asmScan.create.rateLimitLabel', null, "Rate limit (rate_limit)")}</Text>
                                <InputNumber min={1} max={1000} value={xingrinOpts.rate_limit} onChange={v => setXingrinOpts(p => ({ ...p, rate_limit: v }))} style={{ width: '100%' }} />
                            </div>
                            <div className="asm-form-field">
                                <Text size="small" strong>{t('asmScan.create.concurrencyLabel', null, "Concurrency (concurrency)")}</Text>
                                <InputNumber min={1} max={200} value={xingrinOpts.concurrency} onChange={v => setXingrinOpts(p => ({ ...p, concurrency: v }))} style={{ width: '100%' }} />
                            </div>
                        </div>
                        {engines.length > 0 && (
                            <div className="asm-form-field">
                                <Text size="small" strong>{t('asmScan.create.enginesLabel', null, "Select upstream scan engines (optional; leave empty to generate controlled YAML from the switches below)")}</Text>
                                <Select
                                    multiple
                                    value={xingrinOpts.engine_ids}
                                    onChange={vals => setXingrinOpts(p => ({ ...p, engine_ids: vals }))}
                                    optionList={engines.map(e => ({ value: Number(e.id), label: `${e.name} (#${e.id})` }))}
                                    style={{ width: '100%' }}
                                />
                            </div>
                        )}
                        <div className="asm-switch-grid">
                            {[
                                { key: 'port_scan', i18nKey: 'asmScan.create.xrNaabu', fallback: 'Naabu port scan' },
                                { key: 'site_identify', i18nKey: 'asmScan.create.xrHttpx', fallback: 'HTTPX site and fingerprint identification' },
                                { key: 'subdomain_discovery', i18nKey: 'asmScan.create.xrSubdomain', fallback: 'Subdomain enumeration' },
                                { key: 'url_fetch', i18nKey: 'asmScan.create.xrUrlFetch', fallback: 'URL collection and crawling' },
                                { key: 'directory_scan', i18nKey: 'asmScan.create.xrDirScan', fallback: 'Directory scan (FFUF)' },
                                { key: 'site_capture', i18nKey: 'asmScan.create.xrPlaywright', fallback: 'Playwright screenshots' },
                                { key: 'nuclei_scan', i18nKey: 'asmScan.create.xrNuclei', fallback: 'Nuclei vulnerability detection' }
                            ].map(flag => (
                                <div key={flag.key} className="asm-switch-item">
                                    <span>{t(flag.i18nKey, null, flag.fallback)}</span>
                                    <Switch size="small" checked={Boolean(xingrinOpts[flag.key])} onChange={v => setXingrinOpts(p => ({ ...p, [flag.key]: v }))} />
                                </div>
                            ))}
                        </div>
                    </div>
                )}

                {provider === 'scopesentry' && (
                    <div className="asm-subcard">
                        <Space align="center" style={{ justifyContent: 'space-between' }}>
                            <Text strong>{t('asmScan.create.ssTitle', null, "ScopeSentry v1.9.3 template policy")}</Text>
                            <RadioGroup
                                type="button"
                                value={ssOpts.mode}
                                onChange={e => setSsOpts(p => ({ ...p, mode: e.target.value }))}
                            >
                                <Radio value="low_load">{t('asmScan.create.ssModeLowLoad', null, "Fast low-load parameters")}</Radio>
                                <Radio value="template">{t('asmScan.create.ssModeTemplate', null, "Reuse upstream task template")}</Radio>
                            </RadioGroup>
                        </Space>

                        {ssOpts.mode === 'template' ? (
                            <>
                                <div className="asm-form-field">
                                    <Text size="small" strong>{t('asmScan.create.ssTemplateLabel', null, "Select ScopeSentry task template (verification token is fetched automatically)")}</Text>
                                    <Select
                                        placeholder={t('asmScan.create.ssTemplatePlaceholder', null, "Select upstream task template")}
                                        value={ssOpts.template_id}
                                        onChange={handleSelectScopeSentryTemplate}
                                        optionList={templates.map(tpl => ({ value: String(tpl.id || tpl._id), label: `${tpl.name} (${tpl.id || tpl._id})` }))}
                                        filter
                                        style={{ width: '100%' }}
                                    />
                                </div>
                                {selectedTemplateDetail?.capability_summary && (
                                    <KeyValueList
                                        columns={2}
                                        items={[
                                            { label: t('asmScan.create.verifyStatusLabel', null, "Verification status"), value: ssOpts.template_verification_token ? <Tag color="green">{t('asmScan.create.tokenVerified', null, "Token verified")}</Tag> : <Tag color="amber">{t('asmScan.create.tokenPending', null, "Pending verification")}</Tag> },
                                            { label: t('asmScan.create.portScopeLabel', null, "Port range"), value: selectedTemplateDetail.capability_summary.port_scope || '—' },
                                            {
                                                label: t('asmScan.create.capabilitiesLabel', null, "Enabled capabilities"),
                                                value: (selectedTemplateDetail.capability_summary.enabled_capabilities || []).join(', ') || t('asmScan.create.basicProcessing', null, "Basic asset processing")
                                            }
                                        ]}
                                    />
                                )}
                            </>
                        ) : (
                            <>
                                <div className="asm-form-grid-2">
                                    <div className="asm-form-field">
                                        <Text size="small" strong>{t('asmScan.create.portScopeLabel', null, "Port range")}</Text>
                                        <Input value={ssOpts.ports} onChange={v => setSsOpts(p => ({ ...p, ports: v }))} />
                                    </div>
                                    <div className="asm-form-field">
                                        <Text size="small" strong>{t('asmScan.create.portConcurrencyLabel', null, "Port concurrency")}</Text>
                                        <InputNumber min={1} max={200} value={ssOpts.concurrency} onChange={v => setSsOpts(p => ({ ...p, concurrency: v }))} style={{ width: '100%' }} />
                                    </div>
                                </div>
                                <div className="asm-switch-grid">
                                    {[
                                        { key: 'port_scan', i18nKey: 'asmScan.create.ssPortScan', fallback: 'Port and service fingerprinting' },
                                        { key: 'site_identify', i18nKey: 'asmScan.create.ssSiteIdentify', fallback: 'Site and asset mapping' },
                                        { key: 'site_capture', i18nKey: 'asmScan.create.ssSiteCapture', fallback: 'Page screenshots' },
                                        { key: 'tls_probe', i18nKey: 'asmScan.create.ssTlsProbe', fallback: 'TLS certificate probing' }
                                    ].map(flag => (
                                        <div key={flag.key} className="asm-switch-item">
                                            <span>{t(flag.i18nKey, null, flag.fallback)}</span>
                                            <Switch size="small" checked={Boolean(ssOpts[flag.key])} onChange={v => setSsOpts(p => ({ ...p, [flag.key]: v }))} />
                                        </div>
                                    ))}
                                </div>
                            </>
                        )}

                        <div className="asm-switch-item">
                            <Text size="small" strong>{t('asmScan.create.allNodesLabel', null, "Run distributed on all online nodes")}</Text>
                            <Switch size="small" checked={ssOpts.all_nodes} onChange={v => setSsOpts(p => ({ ...p, all_nodes: v }))} />
                        </div>
                        {!ssOpts.all_nodes && nodes.length > 0 && (
                            <Select
                                multiple
                                placeholder={t('asmScan.create.nodesPlaceholder', null, "Select specific scan nodes")}
                                value={ssOpts.node_names}
                                onChange={vals => setSsOpts(p => ({ ...p, node_names: vals }))}
                                optionList={nodes.map(n => ({ value: n.name || n.id, label: n.name || n.id }))}
                                style={{ width: '100%' }}
                            />
                        )}
                    </div>
                )}

                {canUseAgent && (
                    <div className="asm-subcard">
                        <div className="asm-switch-item">
                            <Text strong>{t('asmScan.create.agentAutoLabel', null, "Automatically create a new Agent conversation for deep analysis after scanning and localization complete")}</Text>
                            <Switch checked={agentEnabled} onChange={setAgentEnabled} />
                        </div>
                        {agentEnabled && (
                            <>
                                <div className="asm-form-grid-3">
                                    <div className="asm-form-field">
                                        <Text size="small" strong>{t('asmScan.create.agentModeLabel', null, "Pi Agent mode")}</Text>
                                        <Select
                                            value={agentMode}
                                            onChange={setAgentMode}
                                            optionList={[
                                                { value: 'single', label: t('asmScan.create.modeSingle', null, "Single agent (single)") },
                                                { value: 'plan_execute', label: t('asmScan.create.modePlanExecute', null, "Plan and execute (plan_execute)") },
                                                { value: 'supervisor', label: t('asmScan.create.modeSupervisor', null, "Multi-agent collaboration (supervisor)") },
                                                { value: 'deep', label: t('asmScan.create.modeDeep', null, "Deep exploration (deep)") }
                                            ]}
                                            style={{ width: '100%' }}
                                        />
                                    </div>
                                    <div className="asm-form-field">
                                        <Text size="small" strong>{t('asmScan.create.rolePresetLabel', null, "Role preset")}</Text>
                                        <Select value={roleName} onChange={setRoleName} optionList={roleOptions} style={{ width: '100%' }} />
                                    </div>
                                    <div className="asm-form-field">
                                        <Text size="small" strong>{t('asmScan.create.hitlLabel', null, "Human-in-the-loop approval (HITL)")}</Text>
                                        <Select
                                            value={reviewMode}
                                            onChange={setReviewMode}
                                            optionList={[
                                                { value: 'off', label: t('asmScan.create.reviewOff', null, "Run automatically without approval") },
                                                { value: 'approval', label: t('asmScan.create.reviewApproval', null, "Sensitive operations require approval") }
                                            ]}
                                            style={{ width: '100%' }}
                                        />
                                    </div>
                                </div>
                                <div className="asm-form-field">
                                    <Text size="small" strong>{t('asmScan.create.promptLabel', null, "Auto-analysis prompt")}</Text>
                                    <TextArea rows={4} value={agentPrompt} onChange={setAgentPrompt} />
                                </div>
                            </>
                        )}
                    </div>
                )}
            </div>
        </Drawer>
    );
}
