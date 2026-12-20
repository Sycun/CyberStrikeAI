import { useEffect, useMemo, useRef, useState } from 'react';
import {
    Banner, Button, Checkbox, Input, InputNumber, Radio, RadioGroup, Select, Space, Spin, Tabs, TabPane, Tag, TextArea, Typography
} from '@douyinfe/semi-ui';
import { IconBolt, IconCheckCircleStroked, IconExternalOpen, IconPlay, IconRefresh, IconStop } from '@douyinfe/semi-icons';
import { useT } from '../../lib/i18n';
import { CopyButton, Drawer, ErrorBanner, JsonViewer, KeyValueList, toastError, toastSuccess } from '../../components/ui';
import {
    driverLabel, pluginApi, pluginErrorText, starterManifestTemplate, stateColor, stateLabel, streamPluginLogs
} from './api';

const { Text, Paragraph } = Typography;

export function PlanApprovalDrawer({
    planResponse, reviewEntry, reviewError, onRetry, channels, visible, canUseAgent, onCancel, onConfirmed, onAskAgentDriverFix
}) {
    const t = useT();
    const [autoBindLLM, setAutoBindLLM] = useState(true);
    const [submitting, setSubmitting] = useState(false);
    const [liveProbe, setLiveProbe] = useState(null);
    const [reprobing, setReprobing] = useState(false);

    useEffect(() => {
        if (visible) {
            setAutoBindLLM(true);
            setLiveProbe(planResponse?.driver_probe || null);
        }
    }, [visible, planResponse?.plan?.id, planResponse?.driver_probe]);

    const plan = planResponse?.plan;
    const manifest = planResponse?.manifest;
    const artifact = plan?.artifact;
    const effectiveProbe = liveProbe || planResponse?.driver_probe || null;
    const driverUnavailable = Boolean(effectiveProbe && !effectiveProbe.available);
    const canConfirm = Boolean(plan?.id && planResponse?.plan_digest && planResponse.can_confirm && !driverUnavailable);
    const llmDeclared = Boolean(manifest?.llm?.bindings?.length);
    const defaultChannel = useMemo(
        () => (channels || []).find(ch => ch.is_default) || (channels || [])[0] || null,
        [channels]
    );
    const matchingDefault = useMemo(() => {
        if (!llmDeclared || !defaultChannel) return false;
        return manifest.llm.bindings.some(b => b.protocol === defaultChannel.protocol);
    }, [llmDeclared, defaultChannel, manifest]);

    const handleReprobe = async () => {
        if (!plan || !artifact?.driver) return;
        setReprobing(true);
        try {
            const res = await pluginApi.probes(plan.isolation || 'standard');
            const isCompose = (manifest?.distribution || []).some(
                d => d.type === artifact.driver && d.mode === 'compose'
            );
            const key = artifact.driver === 'container' && isCompose ? 'compose' : artifact.driver;
            const nextProbe = res?.drivers?.[key] || res?.drivers?.[artifact.driver];
            if (nextProbe) {
                setLiveProbe(nextProbe);
                if (nextProbe.available) {
                    toastSuccess(t('pluginHub.driverNowReady', null, "Driver is now ready; you can proceed with one-click install"));
                }
            }
        } catch (err) {
            toastError(pluginErrorText(t, err));
        } finally {
            setReprobing(false);
        }
    };

    const handleConfirm = async () => {
        if (!canConfirm || submitting) return;
        setSubmitting(true);
        try {
            const op = await pluginApi.install({
                planId: plan.id,
                planDigest: planResponse.plan_digest,
                autoBindLLM: llmDeclared ? autoBindLLM : undefined
            });
            toastSuccess(t('pluginHub.installQueued', null, "Install queued; preparing and starting in background"));
            onConfirmed?.(op);
        } catch (err) {
            toastError(pluginErrorText(t, err, t('pluginHub.installFailed', null, "Failed to queue install")));
        } finally {
            setSubmitting(false);
        }
    };

    return (
        <Drawer
            title={t('pluginHub.planApprovalTitle', null, "Review & Approve Install Plan")}
            visible={visible}
            onCancel={onCancel}
            width={680}
            footer={
                <Space>
                    <Button onClick={onCancel}>{t('common.cancel', null, "Cancel")}</Button>
                    <Button
                        theme="solid"
                        type="primary"
                        loading={submitting}
                        disabled={!canConfirm}
                        onClick={handleConfirm}
                    >
                        {driverUnavailable
                            ? t('pluginHub.driverMissingBtn', null, "Required driver missing — install dependency first")
                            : t('pluginHub.confirmInstall', null, "Confirm & Install")}
                    </Button>
                </Space>
            }
        >
            {reviewEntry && (
                <div className="cs-ph-drawer-stack">
                    <KeyValueList columns={2} items={[
                        { label: t('pluginHub.pluginTitle', null, "Plugin App"), value: reviewEntry.title || reviewEntry.id },
                        { label: t('pluginHub.repository', null, "Repository"), value: <span className="cs-ph-mono">{reviewEntry.repository}</span> }
                    ]} />
                    {reviewError ? (
                        <ErrorBanner error={reviewError} onRetry={onRetry} />
                    ) : (
                        <div role="status">
                            <Space><Spin size="small" />{t('pluginHub.preparingReview', null, "Preparing install plan…")}</Space>
                        </div>
                    )}
                </div>
            )}
            {plan && manifest && (
                <div className="cs-ph-drawer-stack">
                    {driverUnavailable && (
                        <Banner
                            type="danger"
                            bordered
                            closeIcon={null}
                            title={t('pluginHub.driverMissingTitle', { driver: driverLabel(t, artifact?.driver) }, "Host is missing required driver: {driver}")}
                            description={
                                <div style={{ display: 'flex', flexDirection: 'column', gap: 8, marginTop: 4 }}>
                                    <Text size="small">
                                        {pluginErrorText(t, effectiveProbe.code, effectiveProbe.guidance)}
                                    </Text>
                                    {effectiveProbe.install_command && (
                                        <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                                            <code className="cs-ph-mono" style={{ fontSize: 12, padding: '4px 8px', borderRadius: 4, background: 'var(--semi-color-fill-1)', wordBreak: 'break-all' }}>
                                                {effectiveProbe.install_command}
                                            </code>
                                            <CopyButton text={effectiveProbe.install_command} label={t('common.copy', null, "Copy")} />
                                        </div>
                                    )}
                                    <Space wrap>
                                        {canUseAgent && onAskAgentDriverFix && (
                                            <Button
                                                size="small"
                                                theme="solid"
                                                type="primary"
                                                icon={<IconBolt />}
                                                onClick={() => onAskAgentDriverFix({
                                                    driver: artifact?.driver,
                                                    probe: effectiveProbe,
                                                    hostOS: planResponse.host_os,
                                                    hostArch: planResponse.host_arch,
                                                    pluginTitle: manifest.metadata?.title || manifest.metadata?.id
                                                })}
                                            >
                                                {t('pluginHub.askAgentInstallDriver', null, "Let CSAI Agent Install & Configure")}
                                            </Button>
                                        )}
                                        {effectiveProbe.download_url && (
                                            <Button
                                                size="small"
                                                icon={<IconExternalOpen />}
                                                onClick={() => window.open(effectiveProbe.download_url, '_blank', 'noopener,noreferrer')}
                                            >
                                                {t('pluginHub.officialDownload', null, "Official Download")}
                                            </Button>
                                        )}
                                        <Button size="small" icon={<IconRefresh />} loading={reprobing} onClick={handleReprobe}>
                                            {t('pluginHub.recheckDriver', null, "Re-check")}
                                        </Button>
                                    </Space>
                                </div>
                            }
                        />
                    )}
                    {!planResponse.can_confirm && (
                        <Banner
                            type="warning"
                            bordered
                            closeIcon={null}
                            description={t('pluginHub.hostApprovalRequiredBanner', null, "Host policy is host_config_only. Add the Manifest and Artifact SHA-256 digests below to plugins.approved_artifacts in config.yaml first.")}
                        />
                    )}
                    <KeyValueList columns={2} items={[
                        { label: t('pluginHub.pluginTitle', null, "Plugin App"), value: `${manifest.metadata?.title || manifest.metadata?.id} (${manifest.metadata?.version || '—'})` },
                        { label: t('pluginHub.repository', null, "Repository"), value: <span className="cs-ph-mono">{manifest.metadata?.repository}</span> },
                        { label: t('pluginHub.driver', null, "Driver"), value: driverLabel(t, artifact?.driver) },
                        { label: t('pluginHub.isolation', null, "Isolation"), value: plan.isolation },
                        { label: t('pluginHub.platform', null, "Platform"), value: `${plan.platform?.os}/${plan.platform?.arch}` },
                        { label: t('pluginHub.approvalPolicy', null, "Approval Policy"), value: planResponse.approval_policy || 'admin_confirm' },
                        { label: 'Manifest SHA-256', value: <span className="cs-ph-mono">{plan.manifestSha256}</span> },
                        { label: t('pluginHub.artifactDigest', null, "Locked Artifact Digest"), value: <span className="cs-ph-mono">{planResponse.artifact_digest}</span> }
                    ]} />

                    {artifact?.driver === 'git' && (
                        <KeyValueList columns={1} items={[
                            { label: t('pluginHub.lockedCommit', null, "Locked Git Commit"), value: <span className="cs-ph-mono">{artifact.commit} ({artifact.requestedRef})</span> }
                        ]} />
                    )}
                    {artifact?.driver === 'release' && (
                        <KeyValueList columns={1} items={[
                            { label: t('pluginHub.lockedReleaseAsset', null, "Locked Release Asset"), value: <span className="cs-ph-mono">{artifact.assetURL}</span> },
                            { label: 'SHA-256', value: <span className="cs-ph-mono">{artifact.sha256} ({artifact.verification})</span> }
                        ]} />
                    )}
                    {artifact?.driver === 'container' && Array.isArray(artifact.services) && (
                        <div>
                            <Text strong>{t('pluginHub.lockedImages', null, "Locked Container Image Digests")}</Text>
                            <div style={{ display: 'flex', flexDirection: 'column', gap: 6, marginTop: 6 }}>
                                {artifact.services.map(svc => (
                                    <div key={svc.name} className="cs-ph-probe-card">
                                        <Space>
                                            <Tag color="blue" size="small">{svc.name}</Tag>
                                            <Text size="small" className="cs-ph-mono">{svc.requestedImage}</Text>
                                        </Space>
                                        <Text type="tertiary" size="small" className="cs-ph-mono">
                                            {svc.repository}@{svc.manifestDigest}
                                        </Text>
                                    </div>
                                ))}
                            </div>
                        </div>
                    )}

                    <div className="cs-ph-probe-card">
                        <Text strong>{t('pluginHub.declaredPermissions', null, "Declared Permissions")}</Text>
                        <Space wrap>
                            <Tag color={manifest.permissions?.persistentData ? 'amber' : 'grey'}>
                                {t('pluginHub.permPersistentData', null, "Persistent Data")}: {manifest.permissions?.persistentData ? 'Yes' : 'No'}
                            </Tag>
                            <Tag color={manifest.permissions?.modelGateway ? 'blue' : 'grey'}>
                                {t('pluginHub.permModelGateway', null, "CSAI LLM Gateway")}: {manifest.permissions?.modelGateway ? 'Yes' : 'No'}
                            </Tag>
                            {(manifest.permissions?.egress || []).map(item => (
                                <Tag key={item} color="purple">{item}</Tag>
                            ))}
                        </Space>
                    </div>

                    {llmDeclared && (
                        <div className="cs-ph-probe-card">
                            <Checkbox checked={autoBindLLM} onChange={e => setAutoBindLLM(Boolean(e.target.checked))}>
                                {t('pluginHub.autoBindDefaultLLM', null, "Auto-bind CSAI default LLM channel on install (ready out of the box, real API keys never exposed)")}
                            </Checkbox>
                            {defaultChannel ? (
                                <Text type="tertiary" size="small">
                                    {matchingDefault
                                        ? t('pluginHub.defaultChannelMatch', { name: `${defaultChannel.name} (${defaultChannel.model})` }, "Default channel: {{name}} — protocol matched, will be injected automatically.")
                                        : t('pluginHub.defaultChannelMismatch', { name: `${defaultChannel.name} (${defaultChannel.protocol})` }, "Default channel {{name}} uses a different protocol; you can bind a compatible channel after install.")}
                                </Text>
                            ) : (
                                <Text type="tertiary" size="small">
                                    {t('pluginHub.noDefaultChannelHint', null, "No LLM channel configured in CSAI Settings yet; you can bind one later.")}
                                </Text>
                            )}
                        </div>
                    )}

                    <JsonViewer value={manifest} collapsed title="Manifest" />
                </div>
            )}
        </Drawer>
    );
}

export function AddCatalogDrawer({ visible, onCancel, onSaved }) {
    const t = useT();
    const [repository, setRepository] = useState('');
    const [revision, setRevision] = useState('');
    const [id, setId] = useState('');
    const [title, setTitle] = useState('');
    const [summary, setSummary] = useState('');
    const [manifestText, setManifestText] = useState('');
    const [inspecting, setInspecting] = useState(false);
    const [saving, setSaving] = useState(false);

    useEffect(() => {
        if (visible) {
            setRepository('');
            setRevision('');
            setId('');
            setTitle('');
            setSummary('');
            setManifestText('');
        }
    }, [visible]);

    const inferFromRepo = repoValue => {
        const cleaned = String(repoValue || '').trim().replace(/\.git$/i, '').replace(/\/+$/, '');
        const seg = cleaned.split('/').pop() || '';
        const slug = seg.toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '');
        return { seg, slug };
    };

    const handleRepoChange = value => {
        setRepository(value);
        const { seg, slug } = inferFromRepo(value);
        if (!id && slug && /^[a-z]/.test(slug)) setId(slug);
        if (!title && seg) setTitle(seg);
    };

    const handleProbe = async () => {
        if (!repository.trim()) return;
        setInspecting(true);
        try {
            const res = await pluginApi.inspectGit(repository, revision);
            const info = res?.inspection;
            if (info?.repository) setRepository(info.repository);
            if (info?.manifest) {
                const m = info.manifest;
                if (m.metadata?.id) setId(m.metadata.id);
                if (m.metadata?.title) setTitle(m.metadata.title);
                if (m.metadata?.summary) setSummary(m.metadata.summary);
                setManifestText(JSON.stringify(m, null, 2));
                toastSuccess(t('pluginHub.catalogProbeWithManifest', null, "Detected repository Manifest; one-click install will be enabled after saving"));
            } else {
                const { seg, slug } = inferFromRepo(info?.repository || repository);
                if (!id && slug && /^[a-z]/.test(slug)) setId(slug);
                if (!title && seg) setTitle(seg);
                toastSuccess(t('pluginHub.catalogProbeSuccess', null, "Read-only repository probe completed; basic fields auto-filled"));
            }
        } catch (err) {
            toastError(pluginErrorText(t, err, t('pluginHub.inspectFailed', null, "Repository inspection failed")));
        } finally {
            setInspecting(false);
        }
    };

    const handleSave = async () => {
        if (!repository.trim() && !manifestText.trim()) {
            toastError(t('pluginHub.catalogRepoRequired', null, "Enter a GitHub repository URL or provide a Manifest"));
            return;
        }
        setSaving(true);
        try {
            const res = await pluginApi.saveCatalog({
                id: id.trim(),
                title: title.trim(),
                repository: repository.trim(),
                revision: revision.trim(),
                summary: summary.trim(),
                manifest: manifestText.trim()
            });
            toastSuccess(t('pluginHub.catalogSaved', null, "Saved to Capability Market"));
            onSaved?.(res?.item);
        } catch (err) {
            toastError(pluginErrorText(t, err, t('pluginHub.catalogSaveFailed', null, "Failed to save to Capability Market")));
        } finally {
            setSaving(false);
        }
    };

    return (
        <Drawer
            title={t('pluginHub.addCatalogTitle', null, "Add Plugin to Market")}
            visible={visible}
            onCancel={onCancel}
            width={680}
            footer={
                <Space>
                    <Button onClick={onCancel}>{t('common.cancel', null, "Cancel")}</Button>
                    <Button theme="solid" type="primary" loading={saving} onClick={handleSave}>
                        {t('pluginHub.saveToMarket', null, "Save to Market")}
                    </Button>
                </Space>
            }
        >
            <div className="cs-ph-drawer-stack">
                <Paragraph type="tertiary" style={{ margin: 0 }}>
                    {t('pluginHub.addCatalogDesc', null, "Register a public GitHub repository into the local Capability Market. Leave Manifest blank for inspect-and-import mode, or provide a valid YAML/JSON Manifest to enable one-click install.")}
                </Paragraph>
                <Space style={{ width: '100%' }} align="end" wrap>
                    <div style={{ flex: 2, minWidth: 260 }}>
                        <Text strong size="small">{t('pluginHub.repositoryURL', null, "GitHub Repository URL")}</Text>
                        <Input
                            value={repository}
                            onChange={handleRepoChange}
                            placeholder="https://github.com/owner/repo"
                            style={{ marginTop: 4 }}
                        />
                    </div>
                    <div style={{ flex: 1, minWidth: 130 }}>
                        <Text strong size="small">{t('pluginHub.revisionOptional', null, "Branch / Tag / Commit (Optional)")}</Text>
                        <Input
                            value={revision}
                            onChange={setRevision}
                            placeholder="main / v1.0.0"
                            style={{ marginTop: 4 }}
                        />
                    </div>
                    <Button loading={inspecting} onClick={handleProbe} disabled={!repository.trim()}>
                        {t('pluginHub.probeAndFill', null, "Probe & Auto-Fill")}
                    </Button>
                </Space>

                <Space style={{ width: '100%' }} wrap>
                    <div style={{ flex: 1, minWidth: 220 }}>
                        <Text strong size="small">{t('pluginHub.pluginId', null, "Plugin ID")}</Text>
                        <Input
                            value={id}
                            onChange={setId}
                            placeholder="my-security-tool"
                            style={{ marginTop: 4 }}
                        />
                    </div>
                    <div style={{ flex: 1, minWidth: 220 }}>
                        <Text strong size="small">{t('pluginHub.pluginTitle', null, "Plugin App")}</Text>
                        <Input
                            value={title}
                            onChange={setTitle}
                            placeholder="My Security Tool"
                            style={{ marginTop: 4 }}
                        />
                    </div>
                </Space>

                <div>
                    <Text strong size="small">{t('pluginHub.catalogSummaryLabel', null, "Summary")}</Text>
                    <Input
                        value={summary}
                        onChange={setSummary}
                        placeholder={t('pluginHub.catalogSummaryPlaceholder', null, "Briefly describe the security tool's purpose or architecture")}
                        style={{ marginTop: 4 }}
                    />
                </div>

                <div>
                    <Text strong size="small">{t('pluginHub.catalogManifestOptional', null, "Plugin Manifest (optional, YAML or JSON)")}</Text>
                    <TextArea
                        className="cs-ph-code-editor"
                        value={manifestText}
                        onChange={setManifestText}
                        placeholder={t('pluginHub.catalogManifestPlaceholder', null, "Optional: paste csai-plugin.yaml or JSON declaration; click Probe & Auto-Fill above to read csai-plugin.yaml from the repo root")}
                        autosize={{ minRows: 8, maxRows: 18 }}
                        style={{ marginTop: 4 }}
                    />
                </div>
            </div>
        </Drawer>
    );
}

export function ImportGitDrawer({ visible, initialEntry, onCancel, onPlanReady, onCatalogSaved }) {
    const t = useT();
    const [repository, setRepository] = useState('');
    const [revision, setRevision] = useState('');
    const [inspecting, setInspecting] = useState(false);
    const [inspected, setInspected] = useState(null);
    const [manifestText, setManifestText] = useState('');
    const [driver, setDriver] = useState('auto');
    const [isolation, setIsolation] = useState('standard');
    const [planning, setPlanning] = useState(false);
    const [savingCatalog, setSavingCatalog] = useState(false);

    useEffect(() => {
        if (visible && initialEntry?.repository) {
            setRepository(initialEntry.repository);
            setRevision(initialEntry.revision || '');
            setInspected(null);
            setManifestText('');
        }
    }, [visible, initialEntry]);

    const handleInspect = async () => {
        if (!repository.trim()) return;
        setInspecting(true);
        setInspected(null);
        try {
            const res = await pluginApi.inspectGit(repository, revision);
            setInspected(res);
            if (res?.inspection?.manifest) {
                setManifestText(JSON.stringify(res.inspection.manifest, null, 2));
            } else {
                setManifestText(starterManifestTemplate(res?.inspection));
            }
            toastSuccess(t('pluginHub.inspectSucceeded', null, "Repository inspected"));
        } catch (err) {
            toastError(pluginErrorText(t, err, t('pluginHub.inspectFailed', null, "Repository inspection failed")));
        } finally {
            setInspecting(false);
        }
    };

    const handleGeneratePlan = async () => {
        if (!inspected?.id) return;
        let parsedManifest;
        try {
            parsedManifest = JSON.parse(manifestText);
        } catch {
            toastError(t('pluginHub.manifestJsonInvalid', null, "Manifest draft must be valid JSON"));
            return;
        }
        setPlanning(true);
        try {
            const planRes = await pluginApi.createPlan({
                inspection_id: inspected.id,
                manifest: parsedManifest,
                driver,
                isolation
            });
            onPlanReady?.(planRes);
        } catch (err) {
            toastError(pluginErrorText(t, err, t('pluginHub.createPlanFailed', null, "Failed to generate locked install plan")));
        } finally {
            setPlanning(false);
        }
    };

    const handleSaveToCatalog = async () => {
        if (!inspected?.inspection) return;
        setSavingCatalog(true);
        try {
            await pluginApi.saveCatalog({
                repository: inspected.inspection.repository || repository.trim(),
                revision: revision.trim(),
                manifest: manifestText.trim()
            });
            toastSuccess(t('pluginHub.catalogSaved', null, "Saved to Capability Market"));
            onCatalogSaved?.();
        } catch (err) {
            toastError(pluginErrorText(t, err, t('pluginHub.catalogSaveFailed', null, "Failed to save to Capability Market")));
        } finally {
            setSavingCatalog(false);
        }
    };

    const info = inspected?.inspection;

    return (
        <Drawer
            title={t('pluginHub.importTitle', null, "Import Plugin from Git Repository")}
            visible={visible}
            onCancel={onCancel}
            width={720}
            footer={
                <Space>
                    <Button onClick={onCancel}>{t('common.cancel', null, "Cancel")}</Button>
                    <Button
                        loading={savingCatalog}
                        disabled={!inspected?.inspection || !manifestText.trim()}
                        onClick={handleSaveToCatalog}
                    >
                        {t('pluginHub.saveToMarket', null, "Save to Market")}
                    </Button>
                    <Button
                        theme="solid"
                        type="primary"
                        loading={planning}
                        disabled={!inspected?.id || !manifestText.trim()}
                        onClick={handleGeneratePlan}
                    >
                        {t('pluginHub.generatePlan', null, "Generate Locked Plan")}
                    </Button>
                </Space>
            }
        >
            <div className="cs-ph-drawer-stack">
                <Paragraph type="tertiary" style={{ margin: 0 }}>
                    {t('pluginHub.importDesc', null, "Enter a public GitHub HTTPS URL. CSAI inspects commit metadata, csai-plugin.yaml, and build/container hints read-only without executing third-party code.")}
                </Paragraph>
                <Space style={{ width: '100%' }} align="end" wrap>
                    <div style={{ flex: 2, minWidth: 280 }}>
                        <Text strong size="small">{t('pluginHub.repositoryURL', null, "GitHub Repository URL")}</Text>
                        <Input
                            value={repository}
                            onChange={setRepository}
                            placeholder="https://github.com/owner/repo"
                            style={{ marginTop: 4 }}
                        />
                    </div>
                    <div style={{ flex: 1, minWidth: 140 }}>
                        <Text strong size="small">{t('pluginHub.revisionOptional', null, "Branch / Tag / Commit (Optional)")}</Text>
                        <Input
                            value={revision}
                            onChange={setRevision}
                            placeholder="main / v1.0.0"
                            style={{ marginTop: 4 }}
                        />
                    </div>
                    <Button theme="solid" type="primary" loading={inspecting} onClick={handleInspect}>
                        {t('pluginHub.inspectRepo', null, "Inspect")}
                    </Button>
                </Space>

                {info && (
                    <>
                        <div className="cs-ph-probe-card">
                            <KeyValueList columns={2} items={[
                                { label: t('pluginHub.repository', null, "Repository"), value: <span className="cs-ph-mono">{info.repository}</span> },
                                { label: t('pluginHub.resolvedRef', null, "Resolved Ref"), value: <span className="cs-ph-mono">{info.resolved_ref}</span> },
                                { label: 'Commit', value: <span className="cs-ph-mono">{info.commit}</span> },
                                { label: t('pluginHub.detectedCandidates', null, "Candidate Drivers"), value: (info.candidates || []).map(c => <Tag key={c} size="small" style={{ marginInlineEnd: 4 }}>{c}</Tag>) }
                            ]} />
                            {info.evidence?.length > 0 && (
                                <Space wrap style={{ marginTop: 6 }}>
                                    <Text size="small" type="tertiary">{t('pluginHub.detectedFiles', null, "Detected Files")}:</Text>
                                    {info.evidence.map(file => <Tag key={file} size="small" color="cyan">{file}</Tag>)}
                                </Space>
                            )}
                            {info.release?.tag && (
                                <Text size="small" type="tertiary">
                                    Release {info.release.tag}: {(info.release.assets || []).slice(0, 6).join(', ') || '—'}
                                </Text>
                            )}
                        </div>

                        <Space wrap>
                            <div>
                                <Text strong size="small">{t('pluginHub.driver', null, "Driver")}</Text>
                                <Select
                                    value={driver}
                                    onChange={setDriver}
                                    style={{ width: 240, display: 'block', marginTop: 4 }}
                                    optionList={[
                                        { value: 'auto', label: driverLabel(t, 'auto') },
                                        { value: 'release', label: driverLabel(t, 'release') },
                                        { value: 'git', label: driverLabel(t, 'git') },
                                        { value: 'container', label: driverLabel(t, 'container') }
                                    ]}
                                />
                            </div>
                            <div>
                                <Text strong size="small">{t('pluginHub.isolation', null, "Isolation")}</Text>
                                <Select
                                    value={isolation}
                                    onChange={setIsolation}
                                    style={{ width: 200, display: 'block', marginTop: 4 }}
                                    optionList={[
                                        { value: 'standard', label: t('pluginHub.isolationStandard', null, "standard (non-root workstation default)") },
                                        { value: 'strict', label: t('pluginHub.isolationStrict', null, "strict (container isolation required)") }
                                    ]}
                                />
                            </div>
                        </Space>

                        <div>
                            <Space style={{ justifyContent: 'space-between', width: '100%', marginBottom: 4 }}>
                                <Text strong size="small">
                                    {info.manifest
                                        ? t('pluginHub.manifestFromRepo', null, "Loaded csai-plugin.yaml from repository (reviewable)")
                                        : t('pluginHub.manifestDraftLabel', null, "No repository manifest found — edit draft JSON below")}
                                </Text>
                            </Space>
                            <TextArea
                                className="cs-ph-code-editor"
                                value={manifestText}
                                onChange={setManifestText}
                                autosize={{ minRows: 12, maxRows: 22 }}
                            />
                        </div>
                    </>
                )}
            </div>
        </Drawer>
    );
}

export function PluginDetailDrawer({
    installId, initialTab = 'overview', visible, canManage, canUseAgent, channels,
    onCancel, onRestartRequested, onChanged, onAskAgentTroubleshoot
}) {
    const t = useT();
    const [activeTab, setActiveTab] = useState(initialTab);
    const [detail, setDetail] = useState(null);
    const [loading, setLoading] = useState(false);

    // LLM form state
    const [llmMode, setLlmMode] = useState('follow_default');
    const [channelId, setChannelId] = useState('');
    const [concurrency, setConcurrency] = useState(4);
    const [rpm, setRpm] = useState(60);
    const [tokenBudget, setTokenBudget] = useState(2000000);
    const [savingLLM, setSavingLLM] = useState(false);
    const [restartBanner, setRestartBanner] = useState(false);

    // Log stream state
    const [logs, setLogs] = useState([]);
    const [streaming, setStreaming] = useState(false);
    const logBoxRef = useRef(null);
    const abortRef = useRef(null);

    useEffect(() => {
        if (visible) setActiveTab(initialTab || 'overview');
    }, [visible, initialTab, installId]);

    const loadDetail = async () => {
        if (!installId) return;
        setLoading(true);
        try {
            const data = await pluginApi.getInstall(installId);
            setDetail(data);
            const first = Array.isArray(data?.llm_bindings) ? data.llm_bindings[0] : null;
            if (first) {
                setLlmMode(first.mode || 'follow_default');
                setChannelId(first.channel_id || '');
                setConcurrency(first.concurrency || 4);
                setRpm(first.rpm || 60);
                setTokenBudget(first.token_budget || 2000000);
            } else {
                setLlmMode('follow_default');
                setChannelId('');
            }
            setRestartBanner(false);
        } catch (err) {
            toastError(pluginErrorText(t, err));
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        if (visible && installId) loadDetail();
    }, [visible, installId]); // eslint-disable-line react-hooks/exhaustive-deps

    useEffect(() => {
        if (!visible || !installId || activeTab !== 'logs' || !canManage) {
            abortRef.current?.();
            abortRef.current = null;
            setStreaming(false);
            return undefined;
        }
        let active = true;
        setLogs([]);
        (async () => {
            try {
                const initial = await pluginApi.readLogs(installId, 0, 200);
                if (!active) return;
                const items = Array.isArray(initial?.items) ? initial.items : [];
                setLogs(items);
                setStreaming(true);
                abortRef.current = streamPluginLogs(installId, {
                    after: initial?.next_cursor || 0,
                    onEntry: entry => {
                        setLogs(prev => [...prev.slice(-499), entry]);
                    },
                    onClose: () => setStreaming(false),
                    onError: () => setStreaming(false)
                });
            } catch (err) {
                if (active) toastError(pluginErrorText(t, err));
            }
        })();
        return () => {
            active = false;
            abortRef.current?.();
            abortRef.current = null;
            setStreaming(false);
        };
    }, [visible, installId, activeTab, canManage]); // eslint-disable-line react-hooks/exhaustive-deps

    useEffect(() => {
        if (logBoxRef.current) {
            logBoxRef.current.scrollTop = logBoxRef.current.scrollHeight;
        }
    }, [logs]);

    const saveLLM = async () => {
        if (!installId) return;
        setSavingLLM(true);
        try {
            const body = {
                mode: llmMode,
                channel_id: llmMode === 'channel' ? channelId : '',
                limits: {
                    concurrency: Number(concurrency) || 4,
                    rpm: Number(rpm) || 60,
                    token_budget: Number(tokenBudget) || 2000000
                }
            };
            const res = await pluginApi.patchLLM(installId, body);
            toastSuccess(t('pluginHub.llmSaved', null, "LLM binding updated"));
            setRestartBanner(Boolean(res?.restart_required));
            await loadDetail();
            onChanged?.();
        } catch (err) {
            toastError(pluginErrorText(t, err, t('pluginHub.llmSaveFailed', null, "Failed to update LLM binding")));
        } finally {
            setSavingLLM(false);
        }
    };

    const declaredProtocols = useMemo(
        () => new Set((detail?.llm_declared?.bindings || []).map(b => b.protocol)),
        [detail]
    );
    const compatibleChannels = useMemo(
        () => (channels || []).filter(ch => declaredProtocols.size === 0 || declaredProtocols.has(ch.protocol)),
        [channels, declaredProtocols]
    );

    const logText = useMemo(
        () => logs.map(item => `[${item.created_at || ''}] ${item.line}`).join('\n'),
        [logs]
    );

    return (
        <Drawer
            title={detail?.title || detail?.plugin_id || t('pluginHub.detailTitle', null, "Plugin Details")}
            visible={visible}
            onCancel={onCancel}
            width={760}
        >
            <Tabs activeKey={activeTab} onChange={setActiveTab}>
                <TabPane tab={t('pluginHub.tabOverview', null, "Overview & Permissions")} itemKey="overview">
                    {detail && (
                        <div className="cs-ph-drawer-stack" style={{ marginTop: 12 }}>
                            {(detail.observed_state === 'failed' || detail.observed_state === 'degraded') && (
                                <Banner
                                    type="danger"
                                    bordered
                                    closeIcon={null}
                                    title={pluginErrorText(t, detail.last_error_code, t('pluginHub.errorInstallFailed', null, "Plugin installation failed; inspect logs or hand off to CSAI Agent to diagnose"))}
                                    description={
                                        <Space wrap style={{ marginTop: 4 }}>
                                            {canUseAgent && onAskAgentTroubleshoot && (
                                                <Button
                                                    size="small"
                                                    theme="solid"
                                                    type="primary"
                                                    icon={<IconBolt />}
                                                    onClick={() => onAskAgentTroubleshoot(detail)}
                                                >
                                                    {t('pluginHub.askAgentTroubleshoot', null, "Let CSAI Agent Diagnose & Fix")}
                                                </Button>
                                            )}
                                            {canManage && (
                                                <Button size="small" onClick={() => setActiveTab('logs')}>
                                                    {t('pluginHub.viewLogs', null, "View Logs")}
                                                </Button>
                                            )}
                                        </Space>
                                    }
                                />
                            )}
                            <KeyValueList columns={2} items={[
                                { label: t('pluginHub.installId', null, "Install ID"), value: <span className="cs-ph-mono">{detail.id}</span> },
                                { label: t('pluginHub.pluginId', null, "Plugin ID"), value: detail.plugin_id },
                                { label: t('pluginHub.version', null, "Version"), value: detail.version || '—' },
                                { label: t('pluginHub.driver', null, "Driver"), value: driverLabel(t, detail.driver) },
                                { label: t('pluginHub.observedState', null, "State"), value: <Tag color={stateColor(detail.observed_state)}>{stateLabel(t, detail.observed_state)}</Tag> },
                                { label: t('pluginHub.proxyMode', null, "Proxy Isolation Mode"), value: detail.proxy_mode || 'port' },
                                { label: t('pluginHub.repository', null, "Repository"), value: detail.repository ? <span className="cs-ph-mono">{detail.repository}</span> : '—' },
                                { label: t('pluginHub.lastError', null, "Last Error"), value: detail.last_error_code || '—' }
                            ]} />
                            {detail.summary && <Paragraph type="tertiary">{detail.summary}</Paragraph>}
                            {detail.permissions && (
                                <div className="cs-ph-probe-card">
                                    <Text strong>{t('pluginHub.declaredPermissions', null, "Declared Permissions")}</Text>
                                    <Space wrap>
                                        <Tag>{t('pluginHub.permPersistentData', null, "Persistent Data")}: {detail.permissions.persistentData ? 'Yes' : 'No'}</Tag>
                                        <Tag>{t('pluginHub.permModelGateway', null, "CSAI LLM Gateway")}: {detail.permissions.modelGateway ? 'Yes' : 'No'}</Tag>
                                        {(detail.permissions.egress || []).map(e => <Tag key={e} color="purple">{e}</Tag>)}
                                    </Space>
                                </div>
                            )}
                            {detail.extensions?.capabilities?.length > 0 && (
                                <div className="cs-ph-probe-card">
                                    <Text strong>{t('pluginHub.declaredExtensions', null, "Declared Extensions (MCP / OpenAPI)")}</Text>
                                    <Space wrap>
                                        {detail.extensions.capabilities.map(cap => (
                                            <Tag key={cap.id} color="cyan">{cap.id} ({cap.transport} {cap.path})</Tag>
                                        ))}
                                    </Space>
                                </div>
                            )}
                        </div>
                    )}
                </TabPane>

                {detail?.llm_declared && (
                    <TabPane tab={t('pluginHub.tabLLM', null, "CSAI LLM Binding")} itemKey="llm">
                        <div className="cs-ph-drawer-stack" style={{ marginTop: 12 }}>
                            {restartBanner && (
                                <Banner
                                    type="info"
                                    bordered
                                    closeIcon={null}
                                    description={
                                        <Space wrap>
                                            <span>{t('pluginHub.restartRequiredForLLM', null, "LLM binding updated. Restart the plugin to inject the new gateway credentials.")}</span>
                                            {canManage && onRestartRequested && (
                                                <Button size="small" theme="solid" type="primary" onClick={() => onRestartRequested(detail)}>
                                                    {t('pluginHub.restartNow', null, "Restart Now")}
                                                </Button>
                                            )}
                                        </Space>
                                    }
                                />
                            )}
                            <Paragraph type="tertiary" style={{ margin: 0 }}>
                                {t('pluginHub.llmBindingDesc', null, "CSAI injects isolated scoped gateway tokens into the plugin so your upstream API keys are never exposed.")}
                            </Paragraph>
                            <RadioGroup value={llmMode} onChange={e => setLlmMode(e.target.value)} disabled={!canManage}>
                                <Radio value="follow_default">{t('pluginHub.llmModeFollowDefault', null, "Follow CSAI Default Channel")}</Radio>
                                <Radio value="channel">{t('pluginHub.llmModeChannel', null, "Bind Specific Channel")}</Radio>
                                <Radio value="disabled">{t('pluginHub.llmModeDisabled', null, "Disable Managed LLM")}</Radio>
                            </RadioGroup>

                            {llmMode === 'channel' && (
                                <div>
                                    <Text strong size="small">{t('pluginHub.selectChannel', null, "Select Compatible Channel")}</Text>
                                    <Select
                                        value={channelId}
                                        onChange={setChannelId}
                                        disabled={!canManage}
                                        style={{ width: '100%', marginTop: 4 }}
                                        placeholder={t('pluginHub.selectChannelPlaceholder', null, "Choose a channel configured in CSAI Settings")}
                                        optionList={compatibleChannels.map(ch => ({
                                            value: ch.id,
                                            label: `${ch.name} (${ch.model} · ${ch.provider})${ch.is_default ? ' [Default]' : ''}`
                                        }))}
                                    />
                                </div>
                            )}

                            {llmMode !== 'disabled' && (
                                <Space wrap>
                                    <div>
                                        <Text size="small" type="tertiary">{t('pluginHub.limitConcurrency', null, "Concurrency Limit")}</Text>
                                        <InputNumber value={concurrency} onChange={setConcurrency} min={1} max={32} disabled={!canManage} style={{ display: 'block', marginTop: 4 }} />
                                    </div>
                                    <div>
                                        <Text size="small" type="tertiary">{t('pluginHub.limitRPM', null, "Requests / Minute (RPM)")}</Text>
                                        <InputNumber value={rpm} onChange={setRpm} min={1} max={1000} disabled={!canManage} style={{ display: 'block', marginTop: 4 }} />
                                    </div>
                                    <div>
                                        <Text size="small" type="tertiary">{t('pluginHub.limitTokenBudget', null, "Daily Token Budget")}</Text>
                                        <InputNumber value={tokenBudget} onChange={setTokenBudget} min={1000} step={100000} disabled={!canManage} style={{ display: 'block', marginTop: 4, width: 180 }} />
                                    </div>
                                </Space>
                            )}

                            {canManage && (
                                <div>
                                    <Button theme="solid" type="primary" loading={savingLLM} onClick={saveLLM}>
                                        {t('pluginHub.saveLLM', null, "Save LLM Binding")}
                                    </Button>
                                </div>
                            )}
                        </div>
                    </TabPane>
                )}

                {canManage && (
                    <TabPane tab={t('pluginHub.logs', null, "Logs")} itemKey="logs">
                        <div className="cs-ph-drawer-stack" style={{ marginTop: 12 }}>
                            <Space style={{ justifyContent: 'space-between', width: '100%' }}>
                                <Space>
                                    <Tag color={streaming ? 'green' : 'grey'}>
                                        {streaming ? t('pluginHub.logStreaming', null, "SSE Live Streaming") : t('pluginHub.logPaused', null, "Stream Stopped")}
                                    </Tag>
                                    <Text size="small" type="tertiary">{logs.length} lines</Text>
                                </Space>
                                <Space>
                                    <CopyButton text={logText} label={t('common.copy', null, "Copy")} />
                                    <Button size="small" icon={<IconRefresh />} onClick={() => setActiveTab('overview') || setTimeout(() => setActiveTab('logs'), 0)}>
                                        {t('common.refresh', null, "Refresh")}
                                    </Button>
                                </Space>
                            </Space>
                            <pre ref={logBoxRef} className="cs-ph-log-box">
                                {logText || t('pluginHub.noLogs', null, "No logs available")}
                            </pre>
                        </div>
                    </TabPane>
                )}
            </Tabs>
            {loading && !detail && <Text type="tertiary">{t('common.loading', null, "Loading…")}</Text>}
        </Drawer>
    );
}

export function RuntimeProbesDrawer({ visible, canUseAgent, onCancel, onAskAgentDriverFix }) {
    const t = useT();
    const [isolation, setIsolation] = useState('standard');
    const [data, setData] = useState(null);
    const [loading, setLoading] = useState(false);

    const load = async (targetIsolation = isolation) => {
        setLoading(true);
        try {
            const res = await pluginApi.probes(targetIsolation);
            setData(res);
        } catch (err) {
            toastError(pluginErrorText(t, err));
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        if (visible) load(isolation);
    }, [visible, isolation]); // eslint-disable-line react-hooks/exhaustive-deps

    return (
        <Drawer
            title={t('pluginHub.runtimeProbesTitle', null, "Host Runtime & Driver Probes")}
            visible={visible}
            onCancel={onCancel}
            width={660}
        >
            <div className="cs-ph-drawer-stack">
                <Space style={{ justifyContent: 'space-between', width: '100%' }} wrap>
                    <RadioGroup type="button" value={isolation} onChange={e => setIsolation(e.target.value)}>
                        <Radio value="standard">standard</Radio>
                        <Radio value="strict">strict</Radio>
                    </RadioGroup>
                    <Button icon={<IconRefresh />} loading={loading} onClick={() => load(isolation)}>
                        {t('common.refresh', null, "Refresh")}
                    </Button>
                </Space>
                {data && (
                    <>
                        <KeyValueList columns={2} items={[
                            { label: t('pluginHub.hostPlatform', null, "Host Platform"), value: `${data.os}/${data.arch}` },
                            {
                                label: t('pluginHub.workerReady', null, "Runtime Worker"),
                                value: (
                                    <Tag color={data.execution_enabled ? 'green' : 'amber'}>
                                        {data.execution_enabled ? t('pluginHub.ready', null, "Ready") : t('pluginHub.notReady', null, "Not Ready")}
                                    </Tag>
                                )
                            }
                        ]} />
                        {Object.entries(data.drivers || {}).map(([name, probe]) => (
                            <div key={name} className="cs-ph-probe-card">
                                <Space style={{ justifyContent: 'space-between', width: '100%' }}>
                                    <Text strong>{driverLabel(t, name)}</Text>
                                    <Tag color={probe.available ? 'green' : 'red'} prefixIcon={probe.available ? <IconCheckCircleStroked /> : <IconStop />}>
                                        {probe.available ? t('pluginHub.available', null, "Available") : (probe.code || t('pluginHub.unavailable', null, "Unavailable"))}
                                    </Tag>
                                </Space>
                                {!probe.available && probe.code && (
                                    <Text type="danger" size="small">{pluginErrorText(t, probe.code, probe.guidance)}</Text>
                                )}
                                {probe.guidance && <Text type="tertiary" size="small">{probe.guidance}</Text>}
                                {!probe.available && probe.install_command && (
                                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap', marginTop: 4 }}>
                                        <code className="cs-ph-mono" style={{ fontSize: 12, padding: '4px 8px', borderRadius: 4, background: 'var(--semi-color-fill-1)', wordBreak: 'break-all' }}>
                                            {probe.install_command}
                                        </code>
                                        <CopyButton text={probe.install_command} label={t('common.copy', null, "Copy")} />
                                    </div>
                                )}
                                {!probe.available && (canUseAgent || probe.download_url) && (
                                    <Space wrap style={{ marginTop: 6 }}>
                                        {canUseAgent && onAskAgentDriverFix && (
                                            <Button
                                                size="small"
                                                theme="solid"
                                                type="primary"
                                                icon={<IconBolt />}
                                                onClick={() => onAskAgentDriverFix({
                                                    driver: name,
                                                    probe,
                                                    hostOS: data.os,
                                                    hostArch: data.arch
                                                })}
                                            >
                                                {t('pluginHub.askAgentInstallDriver', null, "Let CSAI Agent Install & Configure")}
                                            </Button>
                                        )}
                                        {probe.download_url && (
                                            <Button
                                                size="small"
                                                icon={<IconExternalOpen />}
                                                onClick={() => window.open(probe.download_url, '_blank', 'noopener,noreferrer')}
                                            >
                                                {t('pluginHub.officialDownload', null, "Official Download")}
                                            </Button>
                                        )}
                                    </Space>
                                )}
                            </div>
                        ))}
                        {data.drivers?.container && !data.drivers.container.available && (
                            <Banner
                                type="info"
                                bordered
                                closeIcon={null}
                                description={
                                    data.os === 'linux'
                                        ? t('pluginHub.dockerInstallLinuxHint', null, "On Linux / Kali, click \"Let CSAI Agent Install & Configure\" above or install docker.io + docker-compose-plugin and start dockerd, then click Re-check.")
                                        : t('pluginHub.dockerInstallDesktopHint', null, "On macOS / Windows, click Official Download to install Docker Desktop (or let CSAI Agent assist via Homebrew/winget), or choose a Release / Git native driver.")
                                }
                            />
                        )}
                    </>
                )}
            </div>
        </Drawer>
    );
}
