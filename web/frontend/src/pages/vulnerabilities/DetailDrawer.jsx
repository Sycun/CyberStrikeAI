/** 漏洞详情抽屉：概览 / 复现与证据 / 关联 / 下载报告（GET /:id/context 提供上下文）。 */
import { useEffect, useState } from 'react';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { useNavigate } from 'react-router-dom';
import { Button, Collapse, Input, Radio, RadioGroup, SideSheet, Space, Spin, Tabs, Tag, Timeline, Typography } from '@douyinfe/semi-ui';
import { IconChevronDown, IconChevronUp, IconDelete, IconDownload, IconEdit, IconPlay, IconRefresh } from '@douyinfe/semi-icons';
import { api, downloadFile } from '../../lib/http';
import { formatDateTime } from '../../lib/format';
import { DURATION, EASE_OUT, motion } from '../../lib/motion';
import { useResource } from '../../components/hooks';
import {
    CopyButton, ErrorBanner, KeyValueList, MarkdownView, SeverityTag, StatusTag, toastError, toastSuccess
} from '../../components/ui';
import { historyText, hostPortText, hostText, shortId, statusText } from './shared';
import { EvidencePanel } from '../evidence';
import RetestModal from './RetestModal';

const { Text, Paragraph } = Typography;

function Section({ title, extra, children }) {
    return (
        <section className="vulnerability-section">
            <div className="vulnerability-section-head">
                <span className="vulnerability-section-title">{title}</span>
                {extra}
            </div>
            <div className="vulnerability-section-body">{children}</div>
        </section>
    );
}

function RelatedFacts({ vulnerability }) {
    const t = useT();
    const navigate = useNavigate();
    const { hasPermission } = useAuth();
    const canFlywheelWrite = hasPermission('flywheel:write');
    const [facts, setFacts] = useState([]);
    useEffect(() => {
        if (!vulnerability?.project_id || !vulnerability?.id) {
            setFacts([]);
            return undefined;
        }
        let cancelled = false;
        api.get(`/projects/${vulnerability.project_id}/facts`, { related_vulnerability_id: vulnerability.id, limit: 20 })
            .then(data => { if (!cancelled) setFacts(Array.isArray(data) ? data : []); })
            .catch(() => { if (!cancelled) setFacts([]); });
        return () => { cancelled = true; };
    }, [vulnerability?.project_id, vulnerability?.id]);
    if (!facts.length) return null;
    return (
        <Section title={t('projects.sameProjectFacts')}>
            {facts.map(fact => (
                <div key={fact.id} className="vulnerability-history-item">
                    <Text>{fact.summary || fact.fact_key}</Text>
                    {fact.source_conversation_id ? (
                        <Button
                            size="small"
                            theme="borderless"
                            onClick={() => navigate(`/chat?conversation=${encodeURIComponent(fact.source_conversation_id)}`)}
                        >
                            {t('projects.originConversation')}
                        </Button>
                    ) : null}
                </div>
            ))}
        </Section>
    );
}

function Narrative({ title, content, code }) {
    const text = String(content ?? '').trim();
    if (!text) return null;
    if (code) {
        return (
            <Section title={title} extra={<CopyButton text={text} size="small" />}>
                <pre className="vulnerability-code">{text}</pre>
            </Section>
        );
    }
    return (
        <Section title={title}>
            <MarkdownView content={text} />
        </Section>
    );
}

export default function DetailDrawer({
    visible, vulnId, prevId = '', nextId = '', positionLabel = '', refreshKey, onClose, onEdit, onArchive, onDelete, onOpenVuln,
    canWrite, canDelete, t, projectNames
}) {
    const navigate = useNavigate();
    const { hasPermission } = useAuth();
    const canFlywheelWrite = hasPermission('flywheel:write');
    const [tab, setTab] = useState('overview');
    const [format, setFormat] = useState('docx');
    const [downloading, setDownloading] = useState(false);
    const [retestOpen, setRetestOpen] = useState(false);
    const [flywheelBusy, setFlywheelBusy] = useState('');
    const [pocBusy, setPocBusy] = useState('');
    const [replayParams, setReplayParams] = useState({});
    const [requiredPocParams, setRequiredPocParams] = useState([]);
    const [replayResult, setReplayResult] = useState(null);

    const context = useResource(
        () => api.get(`/vulnerabilities/${encodeURIComponent(vulnId)}/context`),
        [vulnId, refreshKey, visible],
        { skip: !visible || !vulnId }
    );

    useEffect(() => {
        setTab('overview');
        setFormat('docx');
        setReplayResult(null);
        setReplayParams({});
        setRequiredPocParams([]);
    }, [vulnId]);

    const handleDownloadPocBundle = async bundleFormat => {
        if (!vuln || pocBusy) return;
        setPocBusy(`dl-${bundleFormat}`);
        try {
            const name = await downloadFile(`/vulnerabilities/${encodeURIComponent(vuln.id)}/poc-bundle`, {
                query: { format: bundleFormat }
            });
            toastSuccess(`${t('vulnerabilityPage.pocDownloadOk', null, 'PoC 证据包下载成功')}${name ? ` · ${name}` : ''}`);
        } catch (err) {
            toastError(err, t('vulnerabilityPage.pocDownloadFailed', null, '暂无已绑定的可重放 HTTP 证据包'));
        } finally {
            setPocBusy('');
        }
    };

    const handleVerifyReplay = async () => {
        if (!vuln || pocBusy) return;
        setPocBusy('replay');
        try {
            if (requiredPocParams.length === 0) {
                const bundleRes = await api.get(`/vulnerabilities/${encodeURIComponent(vuln.id)}/poc-bundle`, { format: 'json' }).catch(() => null);
                const paramsList = Array.isArray(bundleRes?.parameters) ? bundleRes.parameters : [];
                const missing = paramsList.filter(p => p?.required && !String(replayParams[p.name] || '').trim());
                if (missing.length > 0) {
                    setRequiredPocParams(paramsList);
                    setPocBusy('');
                    return;
                }
            }
            const res = await api.post(`/vulnerabilities/${encodeURIComponent(vuln.id)}/verify-replay`, {
                parameters: replayParams,
                update_status: false
            });
            setReplayResult(res);
            const verdictLabel = t(`vulnerabilityPage.replayVerdict_${res?.verdict}`, null, res?.verdict || '');
            toastSuccess(t('vulnerabilityPage.verifyReplayDoneToast', { verdict: verdictLabel }, `确定性报文复验完成：${verdictLabel}`));
        } catch (err) {
            toastError(err, t('vulnerabilityPage.verifyReplayFailed', null, '执行确定性报文复验失败'));
        } finally {
            setPocBusy('');
        }
    };

    // 只接受与当前 id 匹配的载荷，避免切换记录时闪现上一条详情。
    const payload = context.data?.vulnerability?.id === vulnId ? context.data : null;
    const vuln = payload?.vulnerability || null;
    const history = Array.isArray(payload?.history) ? payload.history : [];
    const members = Array.isArray(payload?.members) ? payload.members : [];
    const assets = Array.isArray(payload?.assets) ? payload.assets : [];
    const projectName = vuln?.project_id ? (projectNames?.[vuln.project_id] || vuln.project_id) : '';

    const openConversation = conversationId => {
        if (!conversationId) return;
        navigate(`/chat?conversation=${encodeURIComponent(conversationId)}`);
    };

    const canFlywheel = Boolean(vuln && ['confirmed', 'fixed', 'false_positive'].includes(vuln.status));

    const handleDistillFlywheel = async () => {
        if (!vuln || flywheelBusy) return;
        setFlywheelBusy('distill');
        try {
            await api.post('/flywheel/distill', { vulnerability_id: vuln.id });
            toastSuccess(t('flywheel.distilledToast', null, '已生成脱敏飞轮候选草稿，请前往「数据飞轮」审核发布'));
        } catch (err) {
            toastError(err);
        } finally {
            setFlywheelBusy('');
        }
    };

    const handleSaveEvalCase = async () => {
        if (!vuln || flywheelBusy) return;
        setFlywheelBusy('eval');
        try {
            await api.post('/flywheel/eval/cases', { vulnerability_id: vuln.id });
            toastSuccess(t('flywheel.evalCaseSavedToast', null, '已沉淀为零网络离线回归评测用例'));
        } catch (err) {
            toastError(err);
        } finally {
            setFlywheelBusy('');
        }
    };

    const handleDownload = async () => {
        if (!vuln || downloading) return;
        setDownloading(true);
        try {
            const name = await downloadFile(`/vulnerabilities/${encodeURIComponent(vuln.id)}/download`, { query: { format } });
            toastSuccess(`${t('vulnerabilityPage.downloadOkTitle', null, '下载成功')}${name ? ` · ${name}` : ''}`);
        } catch (error) {
            toastError(error, t('vulnerabilityPage.downloadFailed', null, '下载失败'));
        } finally {
            setDownloading(false);
        }
    };

    const overviewItems = vuln ? [
        {
            label: t('vulnerabilityPage.detailVulnId', null, '漏洞ID'),
            value: <span className="vulnerability-inline-code">{vuln.id}</span>
        },
        {
            label: t('vulnerabilityPage.tableSeverity', null, '严重度'),
            value: <SeverityTag severity={vuln.severity} />
        },
        {
            label: t('vulnerabilityPage.status', null, '状态'),
            value: <StatusTag status={vuln.status} label={statusText(t, vuln.status)} />
        },
        vuln.type ? { label: t('vulnerabilityPage.detailType', null, '类型'), value: vuln.type } : null,
        vuln.cwe_id ? { label: t('vulnerabilityPage.cweLabel', null, 'CWE 分类'), value: <Tag size="small" color="indigo">{vuln.cwe_id}</Tag> } : null,
        Number(vuln.cvss_score) > 0 ? {
            label: t('vulnerabilityPage.cvssLabel', null, 'CVSS 3.1'),
            value: (
                <Space spacing={6} wrap>
                    <Tag size="small" color={Number(vuln.cvss_score) >= 7 ? 'red' : 'orange'}>{Number(vuln.cvss_score).toFixed(1)}</Tag>
                    {vuln.cvss_vector ? <span className="vulnerability-inline-code">{vuln.cvss_vector}</span> : null}
                </Space>
            )
        } : null,
        vuln.evidence_grade ? {
            label: t('vulnerabilityPage.evidenceGradeLabel', null, '证据等级'),
            value: (
                <Tag size="small" color={vuln.evidence_grade === 'oob_or_replay_confirmed' || vuln.evidence_grade === 'http_proof' ? 'green' : 'grey'}>
                    {t(`vulnerabilityPage.evidenceGrade_${vuln.evidence_grade}`, null, vuln.evidence_grade)}
                </Tag>
            )
        } : null,
        vuln.target ? { label: t('vulnerabilityPage.detailTarget', null, '目标'), value: <span className="vulnerability-inline-code">{vuln.target}</span> } : null,
        hostText(vuln) && hostText(vuln) !== vuln.target
            ? { label: t('vulnerabilityPage.detailHost', null, '宿主'), value: <span className="vulnerability-inline-code">{hostText(vuln)}</span> }
            : null,
        {
            label: t('vulnerabilityPage.detailProject', null, '所属项目'),
            value: projectName || t('vulnerabilityPage.projectUnbound', null, '未绑定项目')
        },
        vuln.conversation_tag ? { label: t('vulnerabilityPage.detailConversationTag', null, '对话标签'), value: vuln.conversation_tag } : null,
        vuln.conversation_id ? {
            label: t('vulnerabilityPage.detailConversationId', null, '会话ID'),
            value: <span className="vulnerability-inline-code">{vuln.conversation_id}</span>
        } : null,
        vuln.task_tag ? { label: t('vulnerabilityPage.detailTaskTag', null, '任务标签'), value: vuln.task_tag } : null,
        vuln.task_id ? { label: t('vulnerabilityPage.detailTaskId', null, '任务ID'), value: <span className="vulnerability-inline-code">{vuln.task_id}</span> } : null,
        vuln.task_queue_id ? { label: t('vulnerabilityPage.detailTaskQueueId', null, '任务队列ID'), value: <span className="vulnerability-inline-code">{vuln.task_queue_id}</span> } : null,
        vuln.case_id ? { label: t('vulnerabilityPage.mergedRecord', null, '已归并'), value: vuln.case_title || shortId(vuln.case_id, 12) } : null,
        vuln.assessment_id ? {
            label: t('vulnerabilityPage.assessmentTask', null, '深度测评'),
            value: vuln.assessment_name || shortId(vuln.assessment_id, 12)
        } : null,
        { label: t('vulnerabilityMd.labelCreated', null, '创建时间'), value: formatDateTime(vuln.created_at) },
        { label: t('vulnerabilityMd.labelUpdated', null, '更新时间'), value: formatDateTime(vuln.updated_at) }
    ].filter(Boolean) : [];

    const targetList = Array.isArray(vuln?.targets) ? vuln.targets : [];

    return (
        <SideSheet
            className="vulnerability-detail-drawer"
            visible={visible}
            onCancel={onClose}
            width={720}
            title={(
                <div className="vulnerability-drawer-title">
                    <span className="vulnerability-drawer-title-row">
                        <span className="vulnerability-drawer-title-text" title={vuln?.title}>
                            {vuln?.title || t('vulnerabilityPage.inspectorTitle', null, '漏洞工作台')}
                        </span>
                        {(prevId || nextId || positionLabel) && (
                            <span className="vulnerability-drawer-stepper">
                                {positionLabel && <Text type="tertiary" size="small">{positionLabel}</Text>}
                                <Button
                                    size="small"
                                    theme="borderless"
                                    icon={<IconChevronUp />}
                                    disabled={!prevId}
                                    aria-label={t('common.prevRecord', null, '上一条')}
                                    title={t('common.prevRecord', null, '上一条')}
                                    onClick={() => prevId && onOpenVuln(prevId)}
                                />
                                <Button
                                    size="small"
                                    theme="borderless"
                                    icon={<IconChevronDown />}
                                    disabled={!nextId}
                                    aria-label={t('common.nextRecord', null, '下一条')}
                                    title={t('common.nextRecord', null, '下一条')}
                                    onClick={() => nextId && onOpenVuln(nextId)}
                                />
                            </span>
                        )}
                    </span>
                    {vuln && (
                        <span className="vulnerability-drawer-meta">
                            <SeverityTag severity={vuln.severity} />
                            <StatusTag status={vuln.status} label={statusText(t, vuln.status)} />
                            {vuln.cwe_id ? <Tag size="small" color="indigo">{vuln.cwe_id}</Tag> : null}
                            {Number(vuln.cvss_score) > 0 ? <Tag size="small" color={Number(vuln.cvss_score) >= 7 ? 'red' : 'orange'}>{`CVSS ${Number(vuln.cvss_score).toFixed(1)}`}</Tag> : null}
                            {vuln.evidence_grade ? (
                                <Tag size="small" color={vuln.evidence_grade === 'oob_or_replay_confirmed' || vuln.evidence_grade === 'http_proof' ? 'green' : 'grey'}>
                                    {t(`vulnerabilityPage.evidenceGrade_${vuln.evidence_grade}`, null, vuln.evidence_grade)}
                                </Tag>
                            ) : null}
                            {vuln.archived && (
                                <Tag size="small" color="grey">
                                    {vuln.project_archived
                                        ? t('vulnerabilityPage.archivedWithProject', null, '随项目归档')
                                        : t('projects.statusArchived', null, '已归档')}
                                </Tag>
                            )}
                            {vuln.type ? <Text type="tertiary">{vuln.type}</Text> : null}
                        </span>
                    )}
                </div>
            )}
            footer={(
                <Space wrap>
                    <Button onClick={onClose}>{t('common.close', null, '关闭')}</Button>
                    <Button icon={<IconRefresh />} onClick={() => context.reload()} loading={context.loading}>
                        {t('common.refresh', null, '刷新')}
                    </Button>
                    {canWrite && (
                        <Button
                            theme="solid"
                            type="primary"
                            icon={<IconPlay />}
                            disabled={!vuln || !vuln.conversation_id}
                            onClick={() => setRetestOpen(true)}
                        >
                            {t('vulnerabilityRetest.button', null, '复测')}
                        </Button>
                    )}
                    {canFlywheelWrite && canFlywheel && (
                        <Button
                            loading={flywheelBusy === 'distill'}
                            disabled={Boolean(flywheelBusy)}
                            onClick={handleDistillFlywheel}
                        >
                            {t('flywheel.distillAction', null, '提炼入飞轮')}
                        </Button>
                    )}
                    {canFlywheelWrite && canFlywheel && (
                        <Button
                            loading={flywheelBusy === 'eval'}
                            disabled={Boolean(flywheelBusy)}
                            onClick={handleSaveEvalCase}
                        >
                            {t('flywheel.saveEvalCaseAction', null, '沉淀评测用例')}
                        </Button>
                    )}
                    {canWrite && (
                        <Button icon={<IconEdit />} disabled={!vuln} onClick={() => onEdit(vuln)}>
                            {t('common.edit', null, '编辑')}
                        </Button>
                    )}
                    {canWrite && vuln && !vuln.project_archived && (
                        <Button onClick={() => onArchive(vuln)}>
                            {vuln.archived ? t('projects.restore', null, '恢复') : t('projects.archiveProject', null, '归档')}
                        </Button>
                    )}
                    {canDelete && (
                        <Button type="danger" icon={<IconDelete />} disabled={!vuln} onClick={() => onDelete(vuln)}>
                            {t('common.delete', null, '删除')}
                        </Button>
                    )}
                </Space>
            )}
        >
            <ErrorBanner error={context.error} onRetry={context.reload} />
            {!context.error && !vuln && (
                <div className="vulnerability-drawer-loading"><Spin size="large" /></div>
            )}
            {vuln && (
                <motion.div
                    key={vuln.id || vulnId}
                    initial={{ opacity: 0, y: 6 }}
                    animate={{ opacity: 1, y: 0 }}
                    transition={{ duration: DURATION.fast, ease: EASE_OUT }}
                >
                    <Tabs type="line" activeKey={tab} onChange={key => setTab(key)}>
                    <Tabs.TabPane tab={t('vulnerabilityPage.inspector_overview', null, '概览')} itemKey="overview">
                        <KeyValueList items={overviewItems} columns={2} />
                        {vuln.fingerprint ? (
                            <Narrative title={t('vulnerabilityPage.fingerprint', null, '确定性指纹')} content={vuln.fingerprint} code />
                        ) : null}
                        {vuln.quality ? (
                            <Narrative
                                title={t('vulnerabilityPage.qualityReview', null, '五维对抗复核')}
                                content={[
                                    t('vulnerabilityPage.qualityLineReachability', { value: vuln.quality.reachability || '—' }, `可达性：${vuln.quality.reachability || '—'}`),
                                    t('vulnerabilityPage.qualityLinePreconditions', { value: vuln.quality.preconditions || '—' }, `前置条件：${vuln.quality.preconditions || '—'}`),
                                    t('vulnerabilityPage.qualityLineReproducibility', { value: vuln.quality.reproducibility || '—' }, `可复现性：${vuln.quality.reproducibility || '—'}`),
                                    t('vulnerabilityPage.qualityLineScope', { value: vuln.quality.scope || '—' }, `范围：${vuln.quality.scope || '—'}`),
                                    t('vulnerabilityPage.qualityLineImpact', { value: vuln.quality.impact || '—' }, `影响：${vuln.quality.impact || '—'}`),
                                    t('vulnerabilityPage.qualityLineControlReachable', { value: vuln.quality.control_reachable ? t('common.yes', null, '是') : t('common.no', null, '否') }, `对照组可达：${vuln.quality.control_reachable ? '是' : '否'}`),
                                    t('vulnerabilityPage.qualityLineMechanismInvalid', { value: vuln.quality.mechanism_invalid ? t('common.yes', null, '是') : t('common.no', null, '否') }, `机理已失效：${vuln.quality.mechanism_invalid ? '是' : '否'}`),
                                    vuln.quality.blocked_by ? t('vulnerabilityPage.qualityLineBlockedBy', { value: vuln.quality.blocked_by }, `受阻：${vuln.quality.blocked_by}`) : ''
                                ].filter(Boolean).join('\n')}
                            />
                        ) : null}
                        <Narrative title={t('vulnerabilityMd.headingDescription', null, '描述')} content={vuln.description} />
                        <Narrative title={t('vulnerabilityPage.detailImpact', null, '影响')} content={vuln.impact} />
                        <Narrative title={t('vulnerabilityPage.detailRecommendation', null, '修复建议')} content={vuln.recommendation} />
                    </Tabs.TabPane>

                    <Tabs.TabPane tab={t('vulnerabilityPage.inspector_evidence', null, '复现与证据')} itemKey="evidence">
                        <Section
                            title={t('vulnerabilityPage.pocBundleTitle', null, 'PoC 证据包与确定性报文复验')}
                            extra={<Text type="tertiary" size="small">{t('vulnerabilityPage.verifyReplayHint', null, '按原始证据基线与断言重放，不消耗模型 Token')}</Text>}
                        >
                            <div className="vulnerability-poc-panel">
                                <Space wrap spacing={8}>
                                    <Button
                                        size="small"
                                        theme="solid"
                                        type="primary"
                                        icon={<IconPlay />}
                                        loading={pocBusy === 'replay'}
                                        onClick={handleVerifyReplay}
                                    >
                                        {t('vulnerabilityPage.verifyReplayBtn', null, '确定性报文复验')}
                                    </Button>
                                    <Button size="small" icon={<IconDownload />} loading={pocBusy === 'dl-py'} onClick={() => handleDownloadPocBundle('py')}>
                                        repro.py
                                    </Button>
                                    <Button size="small" icon={<IconDownload />} loading={pocBusy === 'dl-sh'} onClick={() => handleDownloadPocBundle('sh')}>
                                        repro.sh
                                    </Button>
                                    <Button size="small" icon={<IconDownload />} loading={pocBusy === 'dl-zip'} onClick={() => handleDownloadPocBundle('zip')}>
                                        {t('vulnerabilityPage.pocZipBtn', null, 'PoC 完整包 (.zip)')}
                                    </Button>
                                </Space>
                                {requiredPocParams.length > 0 && (
                                    <div className="vulnerability-poc-params">
                                        <Text type="warning" size="small">
                                            {t('vulnerabilityPage.pocParamsPrompt', null, '该证据包已参数化脱敏鉴权凭据，请在下方临时填入（仅用于当次内存重放，不落盘）：')}
                                        </Text>
                                        {requiredPocParams.map(param => (
                                            <Input
                                                key={param.name}
                                                size="small"
                                                mode="password"
                                                addonBefore={param.name}
                                                placeholder={param.description || param.location || param.name}
                                                value={replayParams[param.name] || ''}
                                                onChange={val => setReplayParams(prev => ({ ...prev, [param.name]: val }))}
                                            />
                                        ))}
                                    </div>
                                )}
                                {replayResult && (
                                    <div className="vulnerability-replay-verdict">
                                        <Space spacing={8} wrap>
                                            <Tag color={replayResult.verdict === 'reproduced' ? 'red' : replayResult.verdict === 'not_reproduced' ? 'green' : 'amber'}>
                                                {t(`vulnerabilityPage.replayVerdict_${replayResult.verdict}`, null, replayResult.verdict)}
                                            </Tag>
                                            {replayResult.probe_status ? <Text size="small">{`HTTP ${replayResult.probe_status}`}</Text> : null}
                                            {replayResult.duration_ms ? <Text type="tertiary" size="small">{`${replayResult.duration_ms} ms`}</Text> : null}
                                        </Space>
                                        {replayResult.summary ? <pre className="vulnerability-code vulnerability-replay-code">{replayResult.summary}</pre> : null}
                                    </div>
                                )}
                            </div>
                        </Section>
                        <Narrative title={t('vulnerabilityPage.detailPreconditions', null, '前置条件')} content={vuln.preconditions} />
                        <Narrative title={t('vulnerabilityPage.detailReproductionSteps', null, '复现步骤')} content={vuln.reproduction_steps} />
                        <Narrative title={t('vulnerabilityPage.detailEvidence', null, '证据 / POC')} content={vuln.evidence} code />
                        <Narrative title={t('vulnerabilityPage.detailRetestNotes', null, '复测方式')} content={vuln.retest_notes} />
                        <Narrative title={t('vulnerabilityPage.detailRetestLog', null, '复测记录')} content={vuln.retest_log} code />
                        <RelatedFacts vulnerability={vuln} />
                        <Section title={t('vulnerabilityPage.inspector_history', null, '处置历史')}>
                            {history.length ? (
                                <Timeline>
                                    {history.map((item, index) => (
                                        <Timeline.Item
                                            key={`${item.kind}-${item.created_at}-${index}`}
                                            time={formatDateTime(item.created_at)}
                                            type={item.kind === 'retest' ? 'success' : 'default'}
                                        >
                                            <div className="vulnerability-history-item">
                                                <div className="vulnerability-history-head">
                                                    <Text strong>{historyText(t, item.kind)}</Text>
                                                    {item.status ? <StatusTag status={item.status} label={statusText(t, item.status)} /> : null}
                                                    {item.actor ? <Text type="tertiary">{item.actor}</Text> : null}
                                                </div>
                                                {item.evidence ? <pre className="vulnerability-code">{item.evidence}</pre> : null}
                                                {item.snapshot ? (
                                                    <Collapse className="vulnerability-snapshot">
                                                        <Collapse.Panel header={t('vulnerabilityPage.retestSnapshot', null, '复测时的证据快照')} itemKey="snapshot">
                                                            <Narrative title={t('vulnerabilityPage.detailReproductionSteps', null, '复现步骤')} content={item.snapshot.reproduction_steps} />
                                                            <Narrative title={t('vulnerabilityPage.detailEvidence', null, '证据 / POC')} content={item.snapshot.evidence} code />
                                                        </Collapse.Panel>
                                                    </Collapse>
                                                ) : null}
                                                {item.conversation_id ? (
                                                    <Button size="small" theme="borderless" onClick={() => openConversation(item.conversation_id)}>
                                                        {t('vulnerabilityPage.openRetestChat', null, '打开复测对话')}
                                                    </Button>
                                                ) : null}
                                            </div>
                                        </Timeline.Item>
                                    ))}
                                </Timeline>
                            ) : (
                                <Paragraph type="tertiary">{t('vulnerabilityPage.noHistory', null, '暂无结构化处置记录')}</Paragraph>
                            )}
                        </Section>
                    </Tabs.TabPane>

                    <Tabs.TabPane tab={t('evidence.httpRawTab', null, 'HTTP 原始证据')} itemKey="http-evidence">{tab === 'http-evidence' && <EvidencePanel vulnerabilityId={vulnId} />}</Tabs.TabPane>
                    <Tabs.TabPane tab={t('vulnerabilityPage.detailRelations', null, '关联')} itemKey="relations">
                        <Section title={t('vulnerabilityPage.detailProject', null, '所属项目')}>
                            {vuln.project_id ? (
                                <div className="vulnerability-related-row">
                                    <Text>{projectName}</Text>
                                    <Text type="tertiary" className="vulnerability-inline-code">{vuln.project_id}</Text>
                                </div>
                            ) : (
                                <Paragraph type="tertiary">{t('vulnerabilityPage.projectUnbound', null, '未绑定项目')}</Paragraph>
                            )}
                        </Section>

                        <Section title={t('vulnerabilityPage.affectedTargets', null, '受影响目标')}>
                            {targetList.length ? (
                                <ul className="vulnerability-related-list">
                                    {targetList.map(target => (
                                        <li key={`${target.raw}-${target.host}`} className="vulnerability-related-item">
                                            <Text strong>{target.host || target.domain || target.raw}</Text>
                                            {target.raw && target.raw !== target.host ? (
                                                <span className="vulnerability-inline-code">{target.raw}</span>
                                            ) : null}
                                        </li>
                                    ))}
                                </ul>
                            ) : (
                                <Paragraph type="tertiary">{vuln.target || '—'}</Paragraph>
                            )}
                        </Section>

                        <Section title={t('vulnerabilityPage.linkedAssets', null, '资产库匹配')}>
                            {assets.length ? (
                                <ul className="vulnerability-related-list">
                                    {assets.map(asset => (
                                        <li key={asset.id || `${asset.host}-${asset.port}`} className="vulnerability-related-item">
                                            <Text strong>{hostPortText(asset)}</Text>
                                            <Text type="tertiary" className="vulnerability-inline-code">{shortId(asset.id, 12)}</Text>
                                        </li>
                                    ))}
                                </ul>
                            ) : (
                                <Paragraph type="tertiary">{t('vulnerabilityPage.noLinkedAssets', null, '未匹配到资产库记录')}</Paragraph>
                            )}
                        </Section>

                        <Section title={t('vulnerabilityPage.detailConversationId', null, '会话')}>
                            {vuln.conversation_id ? (
                                <div className="vulnerability-related-row">
                                    <span className="vulnerability-inline-code">{vuln.conversation_id}</span>
                                    <Button size="small" theme="borderless" onClick={() => openConversation(vuln.conversation_id)}>
                                        {t('vulnerabilityPage.openConversation', null, '查看对话')}
                                    </Button>
                                </div>
                            ) : (
                                <Paragraph type="tertiary">{t('vulnerabilityPage.standaloneRecord', null, '独立记录（无关联会话）')}</Paragraph>
                            )}
                            {vuln.task_id || vuln.task_queue_id ? (
                                <div className="vulnerability-related-row">
                                    <Text type="tertiary">{t('vulnerabilityPage.detailTaskId', null, '任务ID')}</Text>
                                    <span className="vulnerability-inline-code">{vuln.task_id || vuln.task_queue_id}</span>
                                </div>
                            ) : null}
                        </Section>

                        {vuln.assessment_id ? (
                            <Section title={t('vulnerabilityPage.assessmentTask', null, '深度测评')}>
                                <div className="vulnerability-related-row">
                                    <Text>{vuln.assessment_name || shortId(vuln.assessment_id, 12)}</Text>
                                    {vuln.assessment_step_title ? <Text type="tertiary">{vuln.assessment_step_title}</Text> : null}
                                </div>
                            </Section>
                        ) : null}

                        {members.length ? (
                            <Section title={vuln.case_title || t('vulnerabilityPage.mergedRecord', null, '已归并')}>
                                <div className="vulnerability-member-list">
                                    {members.map(member => (
                                        <Button
                                            key={member.id}
                                            size="small"
                                            theme="borderless"
                                            disabled={member.id === vuln.id}
                                            onClick={() => onOpenVuln(member.id)}
                                        >
                                            {member.title} · {statusText(t, member.status)}
                                        </Button>
                                    ))}
                                </div>
                            </Section>
                        ) : null}
                    </Tabs.TabPane>

                    <Tabs.TabPane tab={t('vulnerabilityDownload.title', null, '下载报告')} itemKey="download">
                        <div className="vulnerability-download-panel">
                            <Paragraph type="tertiary">
                                {t('vulnerabilityDownload.hint', null, '请选择下载格式')}
                            </Paragraph>
                            <RadioGroup value={format} onChange={event => setFormat(event.target.value)}>
                                <Radio value="docx">{t('vulnerabilityDownload.word', null, 'Word（.docx）')}</Radio>
                                <Radio value="md">{t('vulnerabilityDownload.markdown', null, 'Markdown（.md）')}</Radio>
                            </RadioGroup>
                            <Button theme="solid" type="primary" loading={downloading} onClick={handleDownload}>
                                {t('vulnerabilityDownload.download', null, '下载漏洞报告')}
                            </Button>
                            <Text type="tertiary">
                                {t('vulnerabilityPage.downloadHint', null, '报告由服务端按当前记录生成，包含描述、证据与修复建议。')}
                            </Text>
                        </div>
                    </Tabs.TabPane>
                </Tabs>
                </motion.div>
            )}
            <RetestModal visible={retestOpen} vuln={vuln} onClose={() => setRetestOpen(false)} />
        </SideSheet>
    );
}
