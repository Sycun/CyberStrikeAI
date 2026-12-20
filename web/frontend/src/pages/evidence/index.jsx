import { useEffect, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { Banner, Button, Input, InputNumber, Select, SideSheet, Space, Switch, Table, Tabs, Tag, TextArea, Typography } from '@douyinfe/semi-ui';
import './page.css';
import { api, downloadFile } from '../../lib/http';
import { formatDateTime } from '../../lib/format';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { useResource } from '../../components/hooks';
import { ErrorBanner, PageHeader, SectionCard, toastSuccess } from '../../components/ui';

const ROLE_COLORS = { baseline: 'grey', proof: 'red', verification: 'green', supporting: 'blue' };
const CAPTURE_MODE_COLORS = {
    direct_http: 'green',
    tool_stdout_bridge: 'orange',
    external_import: 'purple',
    web_fetch: 'cyan',
    pi_provider_hook: 'blue',
    go_http_transport: 'indigo'
};

export function EvidencePanel({ vulnerabilityId = '', conversationId = '', assessmentId = '', executionId = '' }) {
    const t = useT();
    const { hasPermission } = useAuth();
    const [kind, setKind] = useState('http');
    const [offset, setOffset] = useState(0);
    const [selected, setSelected] = useState(null);
    const [error, setError] = useState(null);
    const [busy, setBusy] = useState(false);
    const [role, setRole] = useState('supporting');
    const [note, setNote] = useState('');
    const [vuln, setVuln] = useState(vulnerabilityId);
    const [draft, setDraft] = useState(null);
    const [projects, setProjects] = useState([]);
    const [vulnOptions, setVulnOptions] = useState([]);

    useEffect(() => { setVuln(vulnerabilityId); }, [vulnerabilityId]);
    useEffect(() => { setOffset(0); }, [conversationId, vulnerabilityId, assessmentId, executionId]);

    useEffect(() => {
        if (!draft || draft.replay_of || !hasPermission('project:read')) return;
        let active = true;
        api.get('/projects', { limit: 100 })
            .then(data => { if (active) setProjects(Array.isArray(data) ? data : (data.projects || data.items || [])); })
            .catch(() => {});
        return () => { active = false; };
    }, [!!draft, draft?.replay_of, hasPermission]);

    useEffect(() => {
        if (!selected || selected.record?.kind !== 'http' || !hasPermission('vulnerability:read')) return;
        let active = true;
        const query = { limit: 100 };
        if (selected.record.project_id) query.project_id = selected.record.project_id;
        else if (selected.record.conversation_id) query.conversation_id = selected.record.conversation_id;
        api.get('/vulnerabilities', query)
            .then(data => {
                if (!active) return;
                const list = Array.isArray(data) ? data : (data?.vulnerabilities || data?.items || []);
                setVulnOptions(list.filter(item => item?.id && !item.archived).map(item => ({
                    value: item.id,
                    label: `${item.title || item.id} (${item.id.slice(0, 8)})`
                })));
            })
            .catch(() => {});
        return () => { active = false; };
    }, [selected?.record?.id, hasPermission]);

    const resource = useResource(
        () => {
            if (kind === 'review' && conversationId) {
                return api.get('/evidence/review', { conversation_id: conversationId, limit: 150 });
            }
            return api.get('/evidence', {
                kind,
                conversation_id: conversationId,
                vulnerability_id: vulnerabilityId,
                assessment_id: assessmentId,
                execution_id: executionId,
                offset,
                limit: 30
            });
        },
        [kind, conversationId, vulnerabilityId, assessmentId, executionId, offset]
    );

    const roleLabel = value => ({
        baseline: t('evidence.roleBaseline', null, "Baseline"),
        proof: t('evidence.roleProof', null, "Proof"),
        verification: t('evidence.roleVerification', null, "Verification"),
        supporting: t('evidence.roleSupporting', null, "Supporting")
    }[value] || value);

    const captureModeLabel = value => ({
        direct_http: t('evidence.captureDirect', null, "Direct capture"),
        tool_stdout_bridge: t('evidence.captureStdoutBridge', null, "Parsed tool output"),
        external_import: t('evidence.captureExternalImport', null, "External import"),
        web_fetch: t('evidence.captureWebFetch', null, "Public web content"),
        pi_provider_hook: t('evidence.capturePiHook', null, "Pi callback"),
        go_http_transport: t('evidence.captureGoTransport', null, "Go HTTP transport")
    }[value] || value || '-');

    const open = async id => {
        setError(null);
        try {
            const detail = await api.get(`/evidence/${id}`);
            setSelected(detail);
            if (!vulnerabilityId) setVuln('');
            setRole(detail?.record?.source === 'web_fetch' ? 'supporting' : 'proof');
            setNote('');
        } catch (e) {
            setError(e);
        }
    };

    const startReplay = () => {
        const r = selected.record;
        const headers = Object.fromEntries(
            Object.entries(r.payload?.request_headers || {})
                .filter(([, v]) => !v.join('').includes('[REDACTED]'))
                .map(([k, v]) => [k, v.join(', ')])
        );
        setDraft({
            url: r.url,
            method: r.method,
            headers: JSON.stringify(headers, null, 2),
            body: selected.request_text || '',
            timeout_seconds: 30,
            insecure: false,
            conversation_id: r.conversation_id,
            project_id: r.project_id,
            replay_of: r.id
        });
        setSelected(null);
    };

    const send = async () => {
        setBusy(true);
        setError(null);
        try {
            const raw = JSON.parse(draft.headers || '{}');
            const headers = {};
            for (const [key, value] of Object.entries(raw)) {
                headers[key] = Array.isArray(value) ? value : [String(value)];
            }
            const payload = {
                url: draft.url,
                method: draft.method,
                headers,
                body: draft.body || '',
                ...(draft.timeout_seconds ? { timeout_seconds: Number(draft.timeout_seconds) } : {}),
                ...(draft.insecure ? { insecure: true } : {}),
                ...(draft.conversation_id ? { conversation_id: draft.conversation_id } : {}),
                ...(draft.project_id ? { project_id: draft.project_id } : {}),
                ...(draft.replay_of ? { replay_of: draft.replay_of } : {})
            };
            const response = await api.post('/evidence/request', payload);
            toastSuccess(`HTTP ${response.status} · ${response.duration_ms} ms`);
            setDraft(null);
            await resource.reload();
            if (response.evidence_id) await open(response.evidence_id);
        } catch (e) {
            setError(e);
        } finally {
            setBusy(false);
        }
    };

    const columns = [
        {
            title: t('evidence.colSource', null, "Source"),
            dataIndex: 'source',
            width: 210,
            render: (v, r) => (
                <Space wrap spacing={4}>
                    <span>{v}</span>
                    {r.provenance?.capture_mode && (
                        <Tag size="small" color={CAPTURE_MODE_COLORS[r.provenance.capture_mode] || 'grey'}>
                            {captureModeLabel(r.provenance.capture_mode)}
                        </Tag>
                    )}
                    {r.truncated && (
                        <Tag size="small" color="amber">
                            {t('evidence.tagTruncated', null, "Truncated")}
                        </Tag>
                    )}
                </Space>
            )
        },
        {
            title: t('evidence.colTarget', null, "Target"),
            dataIndex: 'url',
            render: (v, r) => (
                <Space wrap spacing={6}>
                    <Button theme="borderless" onClick={() => open(r.id)} style={{ maxWidth: '100%', whiteSpace: 'normal', overflowWrap: 'anywhere' }}>
                        {r.method} {v}
                    </Button>
                    {Array.isArray(r.bindings) && r.bindings.map(b => (
                        <Tag key={b.role} size="small" color={ROLE_COLORS[b.role] || 'blue'} title={b.note || undefined}>
                            {roleLabel(b.role)}
                        </Tag>
                    ))}
                </Space>
            )
        },
        { title: t('evidence.colStatus', null, "Status"), dataIndex: 'status', width: 80 },
        { title: t('evidence.colDuration', null, "Duration (ms)"), dataIndex: 'duration_ms', width: 100 },
        { title: t('evidence.colTime', null, "Timestamp"), dataIndex: 'created_at', width: 180, render: v => formatDateTime(v) }
    ];

    const reviewCategoryLabel = value => ({
        tool_execution: t('evidence.catTool', null, "Tool activity"),
        hitl_approval: t('evidence.catHitl', null, "Human review"),
        http_evidence: t('evidence.catHttp', null, "HTTP evidence"),
        vulnerability: t('evidence.catVuln', null, "Finding")
    }[value] || value);

    const reviewCategoryColor = {
        tool_execution: 'blue',
        hitl_approval: 'amber',
        http_evidence: 'green',
        vulnerability: 'red'
    };

    const reviewColumns = [
        {
            title: t('evidence.colCategory', null, "Category"),
            dataIndex: 'category',
            width: 110,
            render: v => <Tag size="small" color={reviewCategoryColor[v] || 'grey'}>{reviewCategoryLabel(v)}</Tag>
        },
        {
            title: t('evidence.colEvent', null, "Event"),
            dataIndex: 'title',
            render: (v, r) => (
                r.category === 'http_evidence' && r.detail?.evidence_id ? (
                    <Button theme="borderless" onClick={() => open(r.detail.evidence_id)} style={{ maxWidth: '100%', whiteSpace: 'normal', overflowWrap: 'anywhere' }}>
                        {v}
                    </Button>
                ) : (
                    <span style={{ overflowWrap: 'anywhere' }}>{v}</span>
                )
            )
        },
        { title: t('evidence.colStatus', null, "Status"), dataIndex: 'status', width: 120 },
        { title: t('evidence.colSummary', null, "Summary"), dataIndex: 'summary', width: 220 },
        { title: t('evidence.colTime', null, "Timestamp"), dataIndex: 'timestamp', width: 180, render: v => v ? formatDateTime(v) : '-' }
    ];

    const roleOptions = [
        { value: 'baseline', label: roleLabel('baseline'), disabled: selected?.record?.source === 'web_fetch' },
        { value: 'proof', label: roleLabel('proof'), disabled: selected?.record?.source === 'web_fetch' },
        { value: 'verification', label: roleLabel('verification'), disabled: selected?.record?.source === 'web_fetch' },
        { value: 'supporting', label: roleLabel('supporting') }
    ];

    return <>
        <Space wrap style={{ marginBottom: 16 }}>
            {!vulnerabilityId && (
                <Select
                    aria-label={t('evidence.kindLabel', null, "Record kind")}
                    value={kind}
                    onChange={v => { setKind(v); setOffset(0); }}
                    optionList={[
                        { value: 'http', label: t('evidence.kindHttp', null, "HTTP Evidence") },
                        { value: 'llm', label: t('evidence.kindLlm', null, "Model Diagnostics") },
                        ...(conversationId ? [{ value: 'review', label: t('evidence.kindReview', null, "Conversation timeline") }] : [])
                    ]}
                />
            )}
            <Button onClick={() => resource.reload()}>{t('common.refresh', null, "Refresh")}</Button>
            {hasPermission('agent:execute') && (
                <Button onClick={() => setDraft({ url: '', method: 'GET', headers: '{}', body: '', timeout_seconds: 30, insecure: false, conversation_id: conversationId })}>
                    {t('evidence.newRequest', null, "New HTTP Request")}
                </Button>
            )}
        </Space>
        <ErrorBanner error={error || resource.error} />
        {kind === 'review' && conversationId ? (
            <>
                {resource.data?.summary && (
                    <Space wrap style={{ marginBottom: 12 }}>
                        <Tag color={resource.data.summary.all_stopped ? 'green' : 'amber'}>
                            {resource.data.summary.all_stopped ? t('evidence.reviewClosed') : t('evidence.reviewOpen')}
                        </Tag>
                        <Tag color="blue">{t('evidence.reviewTotals', {
                            total: resource.data.summary.tool_executions || 0,
                            blocked: resource.data.summary.blocked_tools || 0,
                            failed: resource.data.summary.failed_tools || 0
                        })}</Tag>
                        <Tag color="amber">{t('evidence.reviewDecisions', {
                            total: resource.data.summary.hitl_total || 0,
                            pending: resource.data.summary.hitl_pending || 0,
                            rejected: resource.data.summary.hitl_rejected || 0
                        })}</Tag>
                        <Tag color="green">{t('evidence.kindHttp')} {resource.data.summary.http_evidence_count || 0}</Tag>
                        <Tag color="red">{t('nav.vulnerabilities')} {resource.data.summary.vulnerabilities_count || 0}</Tag>
                    </Space>
                )}
                <Table size="small" scroll={{ x: 820 }} loading={resource.loading} pagination={false} dataSource={resource.data?.events || []} rowKey="id" columns={reviewColumns} />
            </>
        ) : (
            <>
                <Table size="small" scroll={{ x: 820 }} loading={resource.loading} pagination={false} dataSource={resource.data?.items || []} rowKey="id" columns={columns} />
                <Space style={{ marginTop: 12 }}>
                    <Button disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 30))}>{t('common.previousPage', null, "Previous page")}</Button>
                    <Button disabled={!resource.data?.has_more} onClick={() => setOffset(resource.data.next_offset)}>{t('common.nextPage', null, "Next page")}</Button>
                </Space>
            </>
        )}

        <SideSheet visible={!!selected} title={t('evidence.detailTitle', null, "Record Detail")} width="min(850px, 100vw)" onCancel={() => setSelected(null)}>
            {selected && <>
                <Typography.Paragraph style={{ overflowWrap: 'anywhere' }}>
                    {selected.record.id} · {selected.record.source}
                    {selected.record.provenance?.capture_mode ? ` · ${captureModeLabel(selected.record.provenance.capture_mode)}` : ''}<br />
                    {selected.record.url}<br />
                    SHA-256：{selected.record.sha256}
                    {selected.record.provenance?.transforms?.length > 0 && (
                        <><br />{t('evidence.transformsLabel', null, "Collection and redaction")}：{selected.record.provenance.transforms.join(', ')}</>
                    )}
                    {selected.record.provenance?.note && (
                        <><br />{t('evidence.provenanceNote', null, "Source notes")}：{selected.record.provenance.note}</>
                    )}
                </Typography.Paragraph>
                {selected.record.provenance?.capture_mode === 'tool_stdout_bridge' && (
                    <Banner type="info" closeIcon={null} description={t('evidence.stdoutBridgeHint', null, "This record comes from tool output. It may omit details from the original network traffic.")} />
                )}
                {selected.record.provenance?.capture_mode === 'external_import' && (
                    <Banner type="info" closeIcon={null} description={t('evidence.externalImportHint', null, "An external source supplied this record. Verify its origin before treating it as evidence.")} />
                )}
                {selected.record.truncated && (
                    <Banner type="warning" closeIcon={null} description={t('evidence.truncatedHint', null, "Payload reached max body limit and is marked truncated.")} />
                )}
                {selected.record.source === 'pi_native_provider' && (
                    <Banner type="info" closeIcon={null} description={t('evidence.piNativeHint', null, "Captured via Pi native callbacks: request payload, status, provider stream events, and final session message.")} />
                )}
                <Space wrap>
                    <Button onClick={() => downloadFile(`/evidence/${selected.record.id}/export`)}>{t('evidence.exportRedacted', null, "Export redacted JSON")}</Button>
                    {selected.record.kind === 'http' && hasPermission('agent:execute') && (
                        <Button onClick={startReplay}>{t('evidence.editAndReplay', null, "Edit & Replay")}</Button>
                    )}
                </Space>
                <Tabs>
                    <Tabs.TabPane itemKey="request" tab={t('evidence.tabRequest', null, "Request")}>
                        <pre style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>
                            {JSON.stringify(selected.record.payload?.request_headers, null, 2)}{'\n\n'}{selected.request_text}
                        </pre>
                    </Tabs.TabPane>
                    <Tabs.TabPane itemKey="response" tab={t('evidence.tabResponse', null, "Response")}>
                        <pre style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>
                            {JSON.stringify(selected.record.payload?.response_headers, null, 2)}{'\n\n'}{selected.response_text}
                        </pre>
                    </Tabs.TabPane>
                </Tabs>
                {selected.record.kind === 'http' && hasPermission('vulnerability:write') && (
                    <SectionCard title={t('evidence.bindTitle', null, "Link Vulnerability Evidence")}>
                        <div className="evidence-form">
                            <label>
                                {t('evidence.vulnLabel', null, "Target vulnerability")}
                                {vulnOptions.length > 0 ? (
                                    <Select
                                        filter
                                        allowCreate
                                        showClear
                                        placeholder={t('evidence.vulnSelectPlaceholder', null, "Select finding in scope or type vulnerability ID")}
                                        value={vuln || undefined}
                                        onChange={v => setVuln(v || '')}
                                        optionList={vulnOptions}
                                    />
                                ) : (
                                    <Input value={vuln} onChange={setVuln} placeholder={t('evidence.vulnInputPlaceholder', null, "Enter vulnerability ID")} />
                                )}
                            </label>
                            <label>
                                {t('evidence.roleLabel', null, "Evidence role")}
                                <Select aria-label={t('evidence.roleLabel', null, "Evidence role")} value={role} onChange={setRole} optionList={roleOptions} />
                            </label>
                            <label>
                                {t('evidence.noteLabel', null, "Note (optional)")}
                                <Input value={note} onChange={setNote} placeholder={t('evidence.notePlaceholder', null, "e.g., Auth bypass PoC packet / post-fix retest")} />
                            </label>
                            <Button
                                theme="solid"
                                disabled={!vuln}
                                onClick={async () => {
                                    try {
                                        await api.post(`/evidence/${selected.record.id}/bind`, { vulnerability_id: vuln, role, note });
                                        toastSuccess(t('evidence.bindSuccess', null, "Evidence linked"));
                                        resource.reload();
                                    } catch (e) {
                                        setError(e);
                                    }
                                }}
                            >
                                {t('evidence.bindAction', null, "Link")}
                            </Button>
                        </div>
                    </SectionCard>
                )}
            </>}
        </SideSheet>

        <SideSheet visible={!!draft} title={t('evidence.repeaterTitle', null, "HTTP Repeater")} width="min(850px, 100vw)" onCancel={() => !busy && setDraft(null)}>
            {draft && <>
                <Banner type="info" closeIcon={null} description={t('evidence.repeaterHint', null, "Sends once without following redirects using current global test proxy settings. Re-enter redacted credentials if needed.")} />
                <div className="evidence-form">
                    <label>
                        {t('evidence.projectLabel', null, "Project")}
                        <Select
                            aria-label={t('evidence.projectLabel', null, "Project")}
                            placeholder={t('evidence.noProject', null, "Unassigned")}
                            showClear
                            disabled={!!draft.replay_of || !!draft.conversation_id}
                            value={draft.project_id || undefined}
                            onChange={v => setDraft({ ...draft, project_id: v || '' })}
                            optionList={projects.map(p => ({ value: p.id, label: p.name }))}
                        />
                    </label>
                    <label>
                        {t('evidence.methodLabel', null, "Method")}
                        <Select value={draft.method} onChange={v => setDraft({ ...draft, method: v })} optionList={['GET', 'HEAD', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS'].map(v => ({ value: v, label: v }))} />
                    </label>
                    <label>
                        URL
                        <Input value={draft.url} onChange={v => setDraft({ ...draft, url: v })} />
                    </label>
                    <Space wrap spacing={16}>
                        <label style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                            <span>{t('evidence.timeoutLabel', null, "Timeout (s)")}</span>
                            <InputNumber min={1} max={120} value={draft.timeout_seconds ?? 30} onChange={v => setDraft({ ...draft, timeout_seconds: Number(v) || 30 })} style={{ width: 110 }} />
                        </label>
                        <Space>
                            <Switch aria-label={t('evidence.insecureLabel', null, "Allow self-signed certs / legacy TLS")} checked={!!draft.insecure} onChange={v => setDraft({ ...draft, insecure: v })} />
                            <Typography.Text>{t('evidence.insecureLabel', null, "Allow self-signed certs / legacy TLS")}</Typography.Text>
                        </Space>
                    </Space>
                    <label>
                        {t('evidence.headersLabel', null, "Request headers JSON")}
                        <TextArea value={draft.headers} onChange={v => setDraft({ ...draft, headers: v })} rows={5} />
                    </label>
                    <label>
                        {t('evidence.bodyLabel', null, "Body")}
                        <TextArea value={draft.body} onChange={v => setDraft({ ...draft, body: v })} rows={8} />
                    </label>
                    <ErrorBanner error={error} />
                    <Button theme="solid" loading={busy} disabled={!draft.url || busy} onClick={send}>{t('evidence.sendOnce', null, "Send Once")}</Button>
                </div>
            </>}
        </SideSheet>
    </>;
}

export default function EvidencePage() {
    const t = useT();
    const [params] = useSearchParams();
    return <>
        <PageHeader
            title={t('evidence.pageTitle', null, "Evidence & Diagnostics")}
            description={t('evidence.pageDesc', null, "Trace HTTP packets, vulnerability proof, and model calls across the unified runtime.")}
        />
        <SectionCard>
            <EvidencePanel
                conversationId={params.get('conversation') || ''}
                vulnerabilityId={params.get('vulnerability') || ''}
                assessmentId={params.get('assessment') || ''}
                executionId={params.get('execution') || ''}
            />
        </SectionCard>
    </>;
}
