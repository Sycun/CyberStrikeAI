import { useEffect, useState } from 'react';
import { Banner, Button, Checkbox, Input, Modal, Select, Space, Switch, Table, Tag, Typography } from '@douyinfe/semi-ui';
import { api } from '../../../lib/http';
import { formatDateTime } from '../../../lib/format';
import { useAuth } from '../../../lib/auth';
import { useT } from '../../../lib/i18n';
import { useResource } from '../../../components/hooks';
import { ErrorBanner, SectionCard, toastError, toastSuccess } from '../../../components/ui';
import { LoadingBlock, PermissionBanner } from './common';

export default function OperationsSection() {
    const t = useT();
    const { hasPermission, hasGlobalPermission } = useAuth();
    const canRead = hasPermission('config:read'), canWrite = hasGlobalPermission('config:write');
    const resource = useResource(() => api.get('/config/operations'), [], { skip: !canRead });
    const redlineRes = useResource(() => api.get('/config/compliance/redline'), [], { skip: !canRead });
    const [form, setForm] = useState(null), [busy, setBusy] = useState(false), [error, setError] = useState(null), [status, setStatus] = useState(null), [health, setHealth] = useState(null), [healthBusy, setHealthBusy] = useState(false), [customNetOpen, setCustomNetOpen] = useState(false);
    const [redlineBusy, setRedlineBusy] = useState(false);
    const [redlineModalOpen, setRedlineModalOpen] = useState(false);
    const [legalChecks, setLegalChecks] = useState({ laws: false, auth: false, liability: false });
    const [oobStatus, setOobStatus] = useState(null);
    const [oobBusy, setOobBusy] = useState(false);
    useEffect(() => { if (resource.data) setForm(resource.data); }, [resource.data]);
    if (!canRead) return <PermissionBanner permission="config:read" />;
    if (resource.loading) return <LoadingBlock />;
    if (!form) return <ErrorBanner error={resource.error} />;
    const locked = busy || !canWrite;
    const update = (key, value) => setForm(prev => {
        const next = { ...prev, [key]: value };
        // Enabling HTTP request or web_fetch turns on HTTP evidence persistence by default
        // when neither was previously active, avoiding empty evidence_id confusion.
        if ((key === 'http_enabled' || key === 'fetch_enabled') && value && !prev.http_enabled && !prev.fetch_enabled && !prev.record_http) {
            next.record_http = true;
        }
        return next;
    });
    const sandbox = (key, value) => setForm(prev => ({ ...prev, sandbox: { ...prev.sandbox, [key]: value } }));
    const updateOob = (key, value) => setForm(prev => ({ ...prev, oob: { ...(prev.oob || {}), [key]: value } }));
    const updatePurple = (key, value) => setForm(prev => ({ ...prev, purple_team: { ...(prev.purple_team || {}), [key]: value } }));
    const save = async () => {
        setBusy(true); setError(null);
        try {
            const saved = await api.put('/config/operations', form);
            resource.setData(saved);
            toastSuccess(t('operations.saved', null, '全局能力配置已保存'));
        } catch (e) { setError(e); } finally { setBusy(false); }
    };
    const switches = [
        ['fetch_enabled', t('operations.fetchEnabled', null, '启用网页正文读取 web_fetch')],
        ['http_enabled', t('operations.httpEnabled', null, '启用 HTTP 请求与重发工具')],
        ['record_http', t('operations.recordHttp', null, '保存 HTTP 证据')],
        ['record_llm', t('operations.recordLlm', null, '保存模型请求诊断')],
        ['script_review', t('operations.scriptReview', null, '审批时审查脚本快照')],
        ['allow_private_http', t('operations.allowPrivateHttp', null, '允许 HTTP 请求工具访问私网目标')],
        ['asset_enrich_enabled', t('operations.assetEnrichEnabled')],
        ['asset_enrich_http_probe', t('operations.assetEnrichHttpProbe')],
        ['clean_room_retest', t('operations.cleanRoomRetest', null, '默认采用净室盲测复验（剥离历史推理偏见）')]
    ];
    const redlineEnabled = redlineRes.data ? Boolean(redlineRes.data.enabled) : true;
    const handleToggleRedline = async nextEnabled => {
        if (!canWrite || redlineBusy) return;
        if (!nextEnabled) {
            setLegalChecks({ laws: false, auth: false, liability: false });
            setRedlineModalOpen(true);
            return;
        }
        setRedlineBusy(true);
        try {
            const updated = await api.put('/config/compliance/redline', { enabled: true });
            redlineRes.setData(updated);
            toastSuccess(t('complianceRedline.enabledToast'));
        } catch (e) {
            toastError(e);
        } finally {
            setRedlineBusy(false);
        }
    };
    const confirmDisableRedline = async () => {
        setRedlineBusy(true);
        try {
            const updated = await api.put('/config/compliance/redline', {
                enabled: false,
                confirm_laws: legalChecks.laws,
                confirm_written_authorization: legalChecks.auth,
                confirm_operator_liability: legalChecks.liability
            });
            redlineRes.setData(updated);
            setRedlineModalOpen(false);
            toastSuccess(t('complianceRedline.disabledToast'));
        } catch (e) {
            toastError(e);
        } finally {
            setRedlineBusy(false);
        }
    };
    return <>
        <SectionCard
            title={t('complianceRedline.title')}
            description={t('complianceRedline.description')}
        >
            <Space wrap align="center" style={{ marginBottom: 12 }}>
                <Switch
                    aria-label={t('complianceRedline.switchLabel')}
                    checked={redlineEnabled}
                    disabled={locked || redlineBusy || redlineRes.loading}
                    onChange={handleToggleRedline}
                />
                <Typography.Text strong>{t('complianceRedline.switchLabel')}</Typography.Text>
                <Tag color={redlineEnabled ? 'green' : 'red'}>
                    {redlineEnabled ? t('complianceRedline.statusOn') : t('complianceRedline.statusOff')}
                </Tag>
            </Space>
            {!redlineEnabled && redlineRes.data?.legal_confirmed_at && (
                <Typography.Paragraph type="tertiary" size="small" style={{ marginBottom: 12 }}>
                    {t('complianceRedline.confirmedMeta', {
                        actor: redlineRes.data.confirmed_by || 'admin',
                        time: formatDateTime(redlineRes.data.legal_confirmed_at)
                    })}
                </Typography.Paragraph>
            )}
            <Banner
                type={redlineEnabled ? 'info' : 'warning'}
                closeIcon={null}
                description={redlineEnabled ? t('complianceRedline.bannerOn') : t('complianceRedline.bannerOff')}
            />
            <Modal
                visible={redlineModalOpen}
                title={t('complianceRedline.modalTitle')}
                width={580}
                onCancel={() => !redlineBusy && setRedlineModalOpen(false)}
                onOk={confirmDisableRedline}
                confirmLoading={redlineBusy}
                okText={t('complianceRedline.confirmDisableBtn')}
                okButtonProps={{
                    type: 'danger',
                    disabled: !(legalChecks.laws && legalChecks.auth && legalChecks.liability)
                }}
            >
                <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
                    <Banner type="danger" bordered closeIcon={null} description={t('complianceRedline.modalWarning')} />
                    <Checkbox
                        checked={legalChecks.laws}
                        onChange={e => setLegalChecks(prev => ({ ...prev, laws: Boolean(e.target.checked) }))}
                    >
                        {t('complianceRedline.checkLaws')}
                    </Checkbox>
                    <Checkbox
                        checked={legalChecks.auth}
                        onChange={e => setLegalChecks(prev => ({ ...prev, auth: Boolean(e.target.checked) }))}
                    >
                        {t('complianceRedline.checkAuthorization')}
                    </Checkbox>
                    <Checkbox
                        checked={legalChecks.liability}
                        onChange={e => setLegalChecks(prev => ({ ...prev, liability: Boolean(e.target.checked) }))}
                    >
                        {t('complianceRedline.checkLiability')}
                    </Checkbox>
                </div>
            </Modal>
        </SectionCard>
        <SectionCard
            title={t('operations.researchTitle', null, '全局研究与证据')}
            description={t('operations.researchDesc', null, '普通对话、Pi 多代理、批量任务和深度测评共用。')}
        >
            {switches.map(([key, label]) => (
                <div key={key} style={{ marginBottom: 16 }}>
                    <Space>
                        <Switch aria-label={label} checked={!!form[key]} disabled={locked} onChange={v => update(key, v)} />
                        <Typography.Text>{label}</Typography.Text>
                    </Space>
                </div>
            ))}
            <Banner
                type="info"
                closeIcon={null}
                description={t('operations.researchBanner', null, '网页读取只访问公开地址。HTTP 请求不会自动重试或跟随重定向；保存 HTTP 证据同时覆盖 http_request、http-framework-test 与网页读取。模型诊断使用 Pi 原生 provider 回调；正文加密保存，模型凭据脱敏。')}
            />
            <div className="settings-vision-grid" style={{ marginTop: 16 }}>
                <label className="settings-field">
                    {t('operations.retentionDays', null, '记录保留天数')}
                    <Input type="number" min={1} max={365} value={String(form.retention_days)} disabled={locked} onChange={v => update('retention_days', Number(v))} />
                </label>
                <label className="settings-field">
                    {t('operations.maxBodyBytes', null, '每份正文最大字节数')}
                    <Input type="number" min={4096} max={2097152} value={String(form.max_body_bytes)} disabled={locked} onChange={v => update('max_body_bytes', Number(v))} />
                </label>
            </div>
            <Typography.Paragraph type="tertiary">
                {t('operations.retentionHint', null, '已绑定漏洞的证据不随记录保留期删除。开启模型诊断会保存会话上下文，仅具备全局配置与监控查看权限的账号可查看。可在对话顶栏、深度测评证据页、漏洞详情抽屉或「MCP → 证据与诊断」中统一查询、导出和重发。')}
            </Typography.Paragraph>
        </SectionCard>
        <SectionCard
            title={t('operations.phase3Title', null, '被动流量情报、带外回调（OOB）与紫队遥测')}
            description={t('operations.phase3Desc', null, '所有执行入口共享：被动流量线索提取与登录锁定熔断、双模带外验证监听器，以及 SIEM/WAF 告警回流关联。')}
        >
            <Space wrap spacing={24}>
                <Space>
                    <Switch
                        aria-label={t('operations.trafficIntelEnabled', null, '启用被动流量情报提取与登录熔断')}
                        checked={form.traffic_intel_enabled !== false}
                        disabled={locked}
                        onChange={v => update('traffic_intel_enabled', Boolean(v))}
                    />
                    <Typography.Text>{t('operations.trafficIntelEnabled', null, '启用被动流量情报提取与登录熔断')}</Typography.Text>
                </Space>
                <Space>
                    <Switch
                        aria-label={t('operations.oobEnabled', null, '启用带外回调验证引擎（OOB）')}
                        checked={Boolean(form.oob?.enabled)}
                        disabled={locked}
                        onChange={v => updateOob('enabled', Boolean(v))}
                    />
                    <Typography.Text>{t('operations.oobEnabled', null, '启用带外回调验证引擎（OOB）')}</Typography.Text>
                </Space>
                <Space>
                    <Switch
                        aria-label={t('operations.purpleTeamEnabled', null, '启用紫队防御告警关联')}
                        checked={Boolean(form.purple_team?.enabled)}
                        disabled={locked}
                        onChange={v => updatePurple('enabled', Boolean(v))}
                    />
                    <Typography.Text>{t('operations.purpleTeamEnabled', null, '启用紫队防御告警关联')}</Typography.Text>
                </Space>
            </Space>

            <div className="settings-vision-grid" style={{ marginTop: 16 }}>
                <label className="settings-field">
                    {t('operations.loginGuardMaxFailures', null, '同端点连续登录失败熔断阈值')}
                    <Input
                        type="number"
                        min={1}
                        max={50}
                        value={String(form.login_guard_max_failures || 5)}
                        disabled={locked}
                        onChange={v => update('login_guard_max_failures', Number(v))}
                    />
                </label>
                <label className="settings-field">
                    {t('operations.oobHttpAddr', null, '内置 OOB HTTP 监听地址')}
                    <Input
                        value={form.oob?.http_listen_addr || ''}
                        disabled={locked}
                        placeholder="0.0.0.0:8998"
                        onChange={v => updateOob('http_listen_addr', v)}
                    />
                </label>
                <label className="settings-field">
                    {t('operations.oobDnsAddr', null, '内置 OOB DNS 监听地址')}
                    <Input
                        value={form.oob?.dns_listen_addr || ''}
                        disabled={locked}
                        placeholder="0.0.0.0:8853"
                        onChange={v => updateOob('dns_listen_addr', v)}
                    />
                </label>
                <label className="settings-field">
                    {t('operations.oobPublicDomain', null, 'OOB 公网回调域名')}
                    <Input
                        value={form.oob?.public_domain || ''}
                        disabled={locked}
                        placeholder="oob.example.com"
                        onChange={v => updateOob('public_domain', v)}
                    />
                </label>
                <label className="settings-field">
                    {t('operations.oobPublicHttpUrl', null, 'OOB 公网 HTTP 基址')}
                    <Input
                        value={form.oob?.public_http_base_url || ''}
                        disabled={locked}
                        placeholder="http://oob.example.com:8998"
                        onChange={v => updateOob('public_http_base_url', v)}
                    />
                </label>
                <label className="settings-field">
                    {t('operations.oobInteractshUrl', null, '外部自建 Interactsh 服务地址（可选）')}
                    <Input
                        value={form.oob?.interactsh_server_url || ''}
                        disabled={locked}
                        placeholder="https://oast.internal.example"
                        onChange={v => updateOob('interactsh_server_url', v)}
                    />
                </label>
                <label className="settings-field">
                    {t('operations.oobInteractshToken', null, 'Interactsh 访问凭据（可选）')}
                    <Input
                        mode="password"
                        autoComplete="new-password"
                        value={form.oob?.interactsh_token || ''}
                        disabled={locked}
                        onChange={v => updateOob('interactsh_token', v)}
                    />
                </label>
                <label className="settings-field">
                    {t('operations.purpleWindowSec', null, '紫队告警关联时间窗（秒）')}
                    <Input
                        type="number"
                        min={10}
                        max={3600}
                        value={String(form.purple_team?.correlation_window_seconds || 180)}
                        disabled={locked}
                        onChange={v => updatePurple('correlation_window_seconds', Number(v))}
                    />
                </label>
                <label className="settings-field">
                    {t('operations.otelEndpoint', null, 'OpenTelemetry OTLP 导出端点（可选）')}
                    <Input
                        value={form.otel_endpoint || ''}
                        disabled={locked}
                        placeholder="http://127.0.0.1:4318/v1/traces"
                        onChange={v => update('otel_endpoint', v)}
                    />
                </label>
            </div>

            <Space wrap style={{ marginTop: 12 }}>
                <Button
                    loading={oobBusy}
                    onClick={async () => {
                        setOobBusy(true);
                        setError(null);
                        try {
                            setOobStatus(await api.get('/oob/status'));
                        } catch (e) {
                            setError(e);
                        } finally {
                            setOobBusy(false);
                        }
                    }}
                >
                    {t('operations.checkOobStatus', null, '检查 OOB 回调监听器状态')}
                </Button>
                {oobStatus && (
                    <Space wrap spacing={6}>
                        <Tag color={oobStatus.enabled ? 'green' : 'grey'}>
                            {oobStatus.enabled
                                ? t('operations.oobStateActive', null, 'OOB 已启用')
                                : t('operations.oobStateDisabled', null, 'OOB 未启用')}
                        </Tag>
                        {oobStatus.http_listen_addr && (
                            <Tag color="cyan">{`HTTP: ${oobStatus.http_listen_addr}`}</Tag>
                        )}
                        {oobStatus.dns_listen_addr && (
                            <Tag color="purple">{`DNS: ${oobStatus.dns_listen_addr}`}</Tag>
                        )}
                        {oobStatus.interactsh_configured && (
                            <Tag color="blue">{t('operations.oobInteractshReady', null, '外部 Interactsh 已配置')}</Tag>
                        )}
                    </Space>
                )}
            </Space>
        </SectionCard>
        <SectionCard
            title={t('operations.sandboxTitle', null, '任务容器')}
            description={t('operations.sandboxDesc', null, 'Pi 使用原生工具及 operations 接口；命令在独立非 root Docker 容器内执行，关闭后沿用现有进程治理。')}
        >
            <Space wrap spacing={20}>
                <Space>
                    <Switch aria-label={t('operations.sandboxEnabled', null, '启用任务容器')} checked={!!form.sandbox?.enabled} disabled={locked} onChange={v => sandbox('enabled', v)} />
                    <Typography.Text>{t('operations.sandboxEnabled', null, '启用任务容器')}</Typography.Text>
                </Space>
                <Space>
                    <Switch
                        aria-label={t('operations.sandboxMitmEnabled')}
                        checked={!!form.sandbox?.egress_mitm_enabled}
                        disabled={locked || !form.sandbox?.enabled}
                        onChange={v => sandbox('egress_mitm_enabled', v)}
                    />
                    <Typography.Text>{t('operations.sandboxMitmEnabled')}</Typography.Text>
                </Space>
                <Space>
                    <Switch
                        aria-label={t('operations.sandboxLandlockEnabled', null, '启用 Linux Landlock 最小文件系统基线')}
                        checked={!!form.sandbox?.landlock_enabled}
                        disabled={locked}
                        onChange={v => sandbox('landlock_enabled', v)}
                    />
                    <Typography.Text>{t('operations.sandboxLandlockEnabled', null, '启用 Linux Landlock 最小文件系统基线')}</Typography.Text>
                </Space>
            </Space>
            {form.sandbox?.egress_mitm_enabled && (
                <Typography.Paragraph type="tertiary" size="small" style={{ marginTop: 8, marginBottom: 0 }}>
                    {t('operations.sandboxMitmHint')}
                </Typography.Paragraph>
            )}
            <div className="settings-vision-grid" style={{ marginTop: 16 }}>
                <label className="settings-field settings-field-wide">
                    {t('operations.sandboxImage', null, '工具镜像')}
                    <Input value={form.sandbox?.image || ''} disabled={locked} onChange={v => sandbox('image', v)} />
                </label>
                <label className="settings-field">
                    {t('operations.sandboxNetwork', null, 'Docker 网络')}
                    {(() => {
                        const presetNetworks = ['none', 'egress_enforced', 'bridge'];
                        const currentNet = form.sandbox?.network || 'none';
                        const isCustom = customNetOpen || !presetNetworks.includes(currentNet);
                        return (
                            <>
                                <Select
                                    value={isCustom ? '__custom__' : currentNet}
                                    disabled={locked}
                                    style={{ width: '100%' }}
                                    optionList={[
                                        { value: 'none', label: 'none' },
                                        { value: 'egress_enforced', label: t('operations.networkEgressEnforced') },
                                        { value: 'bridge', label: 'bridge' },
                                        { value: '__custom__', label: t('operations.networkCustom') }
                                    ]}
                                    onChange={v => {
                                        if (v === '__custom__') {
                                            setCustomNetOpen(true);
                                        } else {
                                            setCustomNetOpen(false);
                                            sandbox('network', v);
                                        }
                                    }}
                                />
                                {isCustom && (
                                    <Input
                                        style={{ marginTop: 8 }}
                                        value={currentNet}
                                        disabled={locked}
                                        onChange={v => sandbox('network', v)}
                                    />
                                )}
                            </>
                        );
                    })()}
                </label>
                {[
                    ['memory_mib', t('operations.sandboxMemory', null, '内存上限 MiB')],
                    ['cpus', t('operations.sandboxCpus', null, 'CPU 上限')],
                    ['pids', t('operations.sandboxPids', null, '进程数上限')]
                ].map(([key, label]) => (
                    <label className="settings-field" key={key}>
                        {label}
                        <Input type="number" value={String(form.sandbox?.[key] ?? '')} disabled={locked} onChange={v => sandbox(key, Number(v))} />
                    </label>
                ))}
            </div>
            <Banner
                type="info"
                closeIcon={null}
                description={t('operations.sandboxBanner', null, '默认 none 禁止联网；bridge 使用容器网络，自定义网络需由管理员预先配置。容器不共享宿主文件系统，只挂载本会话工作区（技能目录仅只读加载）。镜像需包含任务所用工具，Docker 不可用时明确失败，不回退到宿主执行。')}
            />
            <Button style={{ marginTop: 12 }} onClick={async () => { setError(null); try { setStatus(await api.get('/config/operations/sandbox')); } catch (e) { setError(e); } }}>
                {t('operations.checkSandbox', null, '检查 Docker 与运行容器')}
            </Button>
            {status && (
                <Typography.Paragraph>
                    {status.available ? t('operations.dockerAvailable', null, 'Docker 可用') : t('operations.dockerUnavailable', null, 'Docker 不可用')}
                    {' · '}
                    {t('operations.managedContainers', { count: status.instances?.length || 0 }, `当前受管容器 ${status.instances?.length || 0} 个`)}
                </Typography.Paragraph>
            )}
        </SectionCard>
        <SectionCard
            title={t('operations.healthTitle', null, '跨入口能力与边界巡检')}
            description={t('operations.healthDesc', null, '核查当前开关、备份加密姿态、运行时限速器状态，以及各执行入口实际落地的安全与证据控制边界。')}
        >
            <Button
                loading={healthBusy}
                onClick={async () => {
                    setHealthBusy(true);
                    setError(null);
                    try {
                        setHealth(await api.get('/config/operations/health'));
                    } catch (e) {
                        setError(e);
                    } finally {
                        setHealthBusy(false);
                    }
                }}
            >
                {t('operations.runHealthCheck', null, '运行能力与边界巡检')}
            </Button>
            {health && (
                <div style={{ marginTop: 16 }}>
                    <Space wrap style={{ marginBottom: 12 }}>
                        <Tag color="green">{t('operations.healthBackupEnc', null, '备份强制口令加密')}</Tag>
                        <Tag color="green">{t('operations.healthKeyExcluded', null, '备份排除 secret.key')}</Tag>
                        <Tag color={health.backup_posture?.external_secret_key ? 'blue' : 'amber'}>
                            {health.backup_posture?.external_secret_key
                                ? t('operations.healthExtKey', null, '使用外部 CSAI_SECRET_KEY')
                                : t('operations.healthLocalKey', null, '使用本地 data/secret.key')}
                        </Tag>
                        <Tag color={health.sandbox?.available ? 'green' : 'grey'}>
                            {health.sandbox?.available ? t('operations.dockerAvailable') : t('operations.dockerUnavailable')} ({health.sandbox?.network_mode || 'none'})
                        </Tag>
                        {health.egress_gateway && (
                            <Tag color={health.egress_gateway.listening ? 'cyan' : 'grey'}>
                                {t('operations.healthEgressGw', {
                                    addr: health.egress_gateway.listening ? `127.0.0.1:${health.egress_gateway.listen_port}` : 'idle',
                                    tokens: health.egress_gateway.active_tokens || 0
                                })}
                            </Tag>
                        )}
                        {health.pty_sessions && (
                            <Tag color="purple">
                                {t('operations.healthPtySessions', { count: health.pty_sessions.active_sessions || 0 })}
                            </Tag>
                        )}
                        <Tag color="indigo">
                            {t('operations.healthNoise', {
                                hosts: health.noise_governor?.active_hosts || 0,
                                backoffs: health.noise_governor?.active_backoffs || 0,
                                total: health.noise_governor?.total_throttled || 0
                            })}
                        </Tag>
                        {health.external_mcp_trust && (
                            <Tag color={(health.external_mcp_trust.drifted || 0) > 0 ? 'red' : 'blue'}>
                                {t('operations.healthExtMCP', {
                                    trusted: health.external_mcp_trust.trusted || 0,
                                    drifted: health.external_mcp_trust.drifted || 0,
                                    pending: health.external_mcp_trust.unreviewed || 0
                                })}
                            </Tag>
                        )}
                    </Space>
                    {(health.external_mcp_trust?.drifted || 0) > 0 && (
                        <Banner
                            type="danger"
                            closeIcon={null}
                            style={{ marginBottom: 12 }}
                            description={t('operations.reviewChanges', { servers: (health.external_mcp_trust.drifted_servers || []).join(', ') })}
                        />
                    )}
                    {health.sandbox?.host_bypass_note && (
                        <Banner type="warning" closeIcon={null} style={{ marginBottom: 12 }} description={health.sandbox.host_bypass_note} />
                    )}
                    <Table
                        size="small"
                        pagination={false}
                        scroll={{ x: 960 }}
                        rowKey="entry"
                        dataSource={health.entry_matrix || []}
                        columns={[
                            { title: t('operations.entryColumn'), dataIndex: 'label', width: 130 },
                            { title: 'RBAC', dataIndex: 'rbac', width: 110 },
                            { title: t('operations.scopeColumn'), dataIndex: 'scope_exclude', width: 150 },
                            { title: t('operations.allowColumn'), dataIndex: 'strict_targets', width: 130 },
                            { title: t('operations.rateColumn'), dataIndex: 'noise_governor', width: 170 },
                            { title: t('evidence.kindHttp'), dataIndex: 'http_evidence', width: 170 },
                            { title: t('operations.isolationColumn'), dataIndex: 'sandbox', width: 150 }
                        ]}
                    />
                </div>
            )}
        </SectionCard>
        <ErrorBanner error={error} />
        <Button theme="solid" disabled={locked} loading={busy} onClick={save}>{t('operations.save', null, '保存全局能力配置')}</Button>
    </>;
}
