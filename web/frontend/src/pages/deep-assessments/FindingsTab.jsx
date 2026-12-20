/** Linked findings: registered issues in this assessment, AI same-root-cause auto-merged cases, and single-vulnerability traceability evidence pack export. */
import { useState } from 'react';
import { Button, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { api, downloadFile } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { useAuth } from '../../lib/auth';
import { useResource } from '../../components/hooks';
import {
    SectionCard, DataTable, ErrorBanner, SeverityTag, KeyValueList, JsonViewer,
    MarkdownView, toastError, toastSuccess, Drawer
} from '../../components/ui';
import { formatDateTime } from '../../lib/format';
import { PERM_WRITE, truncateText } from './labels';

const { Text, Paragraph } = Typography;

const VULN_STATUS_KEY = {
    open: 'vulnerabilityPage.statusOpen',
    confirmed: 'vulnerabilityPage.statusConfirmed',
    fixed: 'vulnerabilityPage.statusFixed',
    false_positive: 'vulnerabilityPage.statusFalsePositive',
    ignored: 'vulnerabilityPage.statusIgnored'
};

const vulnStatusText = (t, value) => {
    if (!value) return '—';
    const key = VULN_STATUS_KEY[value];
    return key ? t(key) : value;
};

export default function FindingsTab({ id, task, reloadToken }) {
    const t = useT();
    const { hasPermission } = useAuth();
    const [offset, setOffset] = useState(0);
    const [detail, setDetail] = useState(null);
    const [detailLoading, setDetailLoading] = useState(false);
    const [consolidating, setConsolidating] = useState(false);
    const [exportingId, setExportingId] = useState('');
    const [selectedCase, setSelectedCase] = useState(null);

    const canConsolidate = hasPermission(PERM_WRITE)
        && hasPermission('vulnerability:write')
        && hasPermission('agent:execute')
        && !task?.archived;

    const resource = useResource(
        () => api.get(`/deep-assessments/${id}/vulnerabilities`, { limit: 20, offset }),
        [id, offset, reloadToken]
    );
    const data = resource.data;
    const findings = data?.vulnerabilities || [];
    const cases = Array.isArray(data?.cases) ? data.cases : [];
    const distinctTotal = data?.distinct_total ?? findings.length;
    const rawTotal = data?.raw_total ?? data?.total ?? findings.length;

    const openDetail = async record => {
        setDetailLoading(true);
        try {
            const payload = await api.get(`/deep-assessments/${id}/vulnerabilities/${record.id}`);
            setDetail(payload);
        } catch (error) {
            toastError(error, t('deepAssessments.findingsTab.readDetailFailed', null, "Failed to load vulnerability details"));
        } finally {
            setDetailLoading(false);
        }
    };

    const runConsolidation = async () => {
        setConsolidating(true);
        try {
            const res = await api.post(`/deep-assessments/${id}/vulnerabilities/consolidate`, {});
            toastSuccess(res?.summary || t('deepAssessments.findingsTab.consolidated', { count: res?.distinct_total ?? distinctTotal }, "Same-root-cause check complete ({{count}} distinct vulnerabilities)"));
            resource.reload();
        } catch (error) {
            toastError(error, t('deepAssessments.findingsTab.consolidateFailed', null, "AI auto-merge failed"));
        } finally {
            setConsolidating(false);
        }
    };

    const exportFindingMarkdown = async (findingId, e) => {
        e?.stopPropagation?.();
        setExportingId(findingId);
        try {
            const name = await downloadFile(`/deep-assessments/${id}/vulnerabilities/${encodeURIComponent(findingId)}/export`, {
                filename: `finding-${findingId}.md`
            });
            toastSuccess(t('deepAssessments.findingsTab.exported', { name }, "Exported {{name}}"));
        } catch (error) {
            toastError(error, t('deepAssessments.findingsTab.exportFailed', null, "Failed to export vulnerability report"));
        } finally {
            setExportingId('');
        }
    };

    const vuln = detail?.vulnerability || null;

    const columns = [
        {
            title: t('deepAssessments.findingsTab.colTitle', null, "Vulnerability title"),
            dataIndex: 'title',
            ellipsis: true,
            render: (value, record) => (
                <div className="assessment-list-name">
                    <div className="assessment-finding-head">
                        <Text strong ellipsis={{ showTooltip: true }} className="assessment-finding-title">{`#${String(record.id).slice(0, 8)} ${value || record.id}`}</Text>
                        {record.case_id ? <Tag size="small" color="purple" className="assessment-finding-tag">{t('deepAssessments.findingsTab.mergedCase', null, "Merged case")}</Tag> : null}
                    </div>
                    {record.target ? <Text type="tertiary" size="small" className="assessment-ellipsis" title={record.target}>{record.target}</Text> : null}
                </div>
            )
        },
        {
            title: t('deepAssessments.findingsTab.colSeverity', null, "Severity"),
            dataIndex: 'severity',
            width: 92,
            render: value => <SeverityTag severity={value} />
        },
        {
            title: t('deepAssessments.status', null, "Status"),
            dataIndex: 'status',
            width: 92,
            render: value => <Tag size="small">{vulnStatusText(t, value)}</Tag>
        },
        {
            title: t('deepAssessments.exploration.source', null, "Source intent"),
            dataIndex: 'assessment_step_title',
            width: 176,
            ellipsis: true,
            render: (value, record) => {
                const text = value || record.assessment_step_id || '—';
                return <span className="assessment-cell-ellipsis" title={text === '—' ? undefined : text}>{text}</span>;
            }
        },
        {
            title: t('deepAssessments.findingsTab.colRegisteredAt', null, "Registered at"),
            dataIndex: 'created_at',
            width: 164,
            render: value => formatDateTime(value)
        },
        {
            title: t('common.actions', null, "Actions"),
            width: 176,
            render: (_, record) => (
                <Space spacing={4}>
                    <Button size="small" theme="borderless" onClick={e => { e.stopPropagation(); openDetail(record); }} loading={detailLoading}>
                        {t('common.details', null, "Details")}
                    </Button>
                    <Button
                        size="small"
                        theme="borderless"
                        loading={exportingId === record.id}
                        onClick={e => exportFindingMarkdown(record.id, e)}
                    >
                        {t('deepAssessments.findingsTab.exportMd', null, "Export MD")}
                    </Button>
                </Space>
            )
        }
    ];

    const caseColumns = [
        {
            title: t('deepAssessments.findingsTab.caseRootTitle', null, "Distinct root-cause cases"),
            dataIndex: 'title',
            ellipsis: true,
            render: (val, row) => (
                <div className="assessment-list-name">
                    <Text strong ellipsis={{ showTooltip: true }}>{val}</Text>
                    <Text size="small" type="tertiary" ellipsis={{ showTooltip: true }}>{row.reason}</Text>
                </div>
            )
        },
        {
            title: t('deepAssessments.findingsTab.unifiedSeverity', null, "Unified severity"),
            dataIndex: 'severity',
            width: 100,
            render: val => val ? <SeverityTag severity={val} /> : <Tag size="small">{t('deepAssessments.findingsTab.pendingSeverity', null, "Pending severity")}</Tag>
        },
        {
            title: t('deepAssessments.findingsTab.memberCount', null, "Merged member count"),
            width: 110,
            render: (_, row) => <Tag size="small" color="purple">{t('deepAssessments.findingsTab.reportsCount', { count: (row.member_ids || []).length }, "{{count}} reports")}</Tag>
        },
        {
            title: t('deepAssessments.findingsTab.unifiedReport', null, "Unified report"),
            width: 120,
            render: (_, row) => (
                <Button size="small" theme="borderless" onClick={() => setSelectedCase(row)}>
                    {row.report_markdown
                        ? t('deepAssessments.findingsTab.viewReport', { version: row.report_version }, "View report (v{{version}})")
                        : t('deepAssessments.findingsTab.viewCase', null, "View case")}
                </Button>
            )
        }
    ];

    return (
        <div className="assessment-tab">
            {cases.length > 0 ? (
                <SectionCard
                    title={t('deepAssessments.findingsTab.casesTitle', { count: cases.length }, "Same-root-cause merged cases ({{count}} groups)")}
                    description={t('deepAssessments.findingsTab.casesDescription', null, "Each raw report and receipt is kept unchanged; multiple findings sharing the same backend handler/parameter root cause are aggregated into a distinct vulnerability case.")}
                >
                    <DataTable columns={caseColumns} dataSource={cases} rowKey="id" pagination={false} scroll={{ x: 720 }} />
                </SectionCard>
            ) : null}

            <SectionCard
                title={t('deepAssessments.findings', null, "Findings")}
                description={t('deepAssessments.findingsTab.description', null, "Registered findings still require independent reproduction; one click merges by shared root cause and exports a single-vulnerability Markdown with a Mermaid evidence traceability diagram.")}
                extra={(
                    <Space>
                        <Tag color="red">{t('deepAssessments.findingsTab.distinctCount', { count: distinctTotal }, "Distinct root-cause vulnerabilities · {{count}}")}</Tag>
                        <Tag color="grey">{t('deepAssessments.findingsTab.rawCount', { count: rawTotal }, "Raw reports · {{count}}")}</Tag>
                        {canConsolidate ? (
                            <Button
                                size="small"
                                theme="light"
                                type="primary"
                                loading={consolidating}
                                disabled={rawTotal < 2}
                                onClick={runConsolidation}
                            >
                                {t('deepAssessments.findingsTab.autoMerge', null, "AI auto-merge")}
                            </Button>
                        ) : null}
                        <Button size="small" onClick={() => resource.reload()} loading={resource.loading}>{t('deepAssessments.refresh', null, "Refresh")}</Button>
                    </Space>
                )}
            >
                <ErrorBanner error={resource.error} onRetry={() => resource.reload()} />
                <DataTable
                    columns={columns}
                    dataSource={findings}
                    rowKey="id"
                    loading={resource.loading}
                    pagination={false}
                    scroll={{ x: 1120 }}
                    onRow={record => ({ onClick: () => openDetail(record), style: { cursor: 'pointer' } })}
                    emptyText={t('deepAssessments.findingsTab.empty', null, "No vulnerabilities registered yet.")}
                />
                <div className="assessment-pager">
                    <Space>
                        <Button size="small" disabled={offset === 0} onClick={() => setOffset(value => Math.max(0, value - 20))}>
                            {t('deepAssessments.previous', null, "Previous")}
                        </Button>
                        <Text type="tertiary">{t('deepAssessments.findingsTab.totalRows', { count: data?.total ?? 0 }, "{{count}} rows in total")}</Text>
                        <Button size="small" disabled={!data?.has_more} onClick={() => setOffset(value => value + 20)}>
                            {t('deepAssessments.next', null, "Next")}
                        </Button>
                    </Space>
                </div>
            </SectionCard>

            <Drawer
                visible={Boolean(detail)}
                onCancel={() => setDetail(null)}
                title={vuln
                    ? `#${String(vuln.id).slice(0, 8)} ${vuln.title || t('deepAssessments.findingsTab.vulnDetail', null, "Vulnerability details")}`
                    : t('deepAssessments.findingsTab.vulnDetail', null, "Vulnerability details")}
                width={700}
                footer={vuln ? (
                    <div className="assessment-form-actions">
                        <Button onClick={() => setDetail(null)}>{t('common.close', null, "Close")}</Button>
                        <Button
                            theme="solid"
                            type="primary"
                            loading={exportingId === vuln.id}
                            onClick={e => exportFindingMarkdown(vuln.id, e)}
                        >
                            {t('deepAssessments.findingsTab.exportSingleMd', null, "Export single-vulnerability Markdown (with Mermaid traceability diagram)")}
                        </Button>
                    </div>
                ) : null}
            >
                {vuln ? (
                    <div className="assessment-drawer">
                        <KeyValueList
                            columns={2}
                            items={[
                                { label: t('deepAssessments.findingsTab.colSeverity', null, "Severity"), value: <SeverityTag severity={vuln.severity} /> },
                                { label: t('deepAssessments.status', null, "Status"), value: vulnStatusText(t, vuln.status) },
                                { label: t('deepAssessments.findingsTab.type', null, "Type"), value: vuln.type || '—' },
                                { label: t('deepAssessments.findingsTab.target', null, "Target"), value: vuln.target || '—' },
                                { label: t('deepAssessments.exploration.source', null, "Source intent"), value: detail.step?.title || vuln.assessment_step_title || vuln.assessment_step_id || '—' },
                                { label: t('deepAssessments.findingsTab.mergedCaseLabel', null, "Merged case"), value: vuln.case_title || vuln.case_id || t('deepAssessments.findingsTab.standaloneRecord', null, "Standalone record") },
                                { label: t('deepAssessments.findingsTab.colRegisteredAt', null, "Registered at"), value: formatDateTime(vuln.created_at) },
                                { label: t('deepAssessments.findingsTab.vulnId', null, "Vulnerability ID"), value: vuln.id }
                            ]}
                        />
                        {[
                            [t('common.description', null, "Description"), vuln.description],
                            [t('vulnerabilityPage.detailPreconditions', null, "Preconditions"), vuln.preconditions],
                            [t('deepAssessments.reproduction', null, "Reproduction steps"), vuln.reproduction_steps],
                            [t('deepAssessments.findingEvidence', null, "Reproduction evidence"), vuln.evidence],
                            [t('vulnerabilityPage.detailImpact', null, "Impact"), vuln.impact],
                            [t('vulnerabilityPage.detailRecommendation', null, "Remediation"), vuln.recommendation],
                            [t('deepAssessments.acceptance.note', null, "Review note"), vuln.retest_notes]
                        ].filter(([, value]) => value).map(([label, value]) => (
                            <section className="assessment-section" key={label}>
                                <Text strong>{label}</Text>
                                <Paragraph className="assessment-pre">{value}</Paragraph>
                            </section>
                        ))}
                        {detail.step ? (
                            <section className="assessment-section">
                                <Text strong>{t('deepAssessments.findingsTab.sourceIntentSummary', null, "Source intent summary")}</Text>
                                <Paragraph className="assessment-pre">{truncateText(detail.step.summary || detail.step.instruction, 600)}</Paragraph>
                            </section>
                        ) : null}
                        <JsonViewer title={t('deepAssessments.findingsTab.rawRecord', null, "Raw vulnerability record")} value={detail} collapsed />
                    </div>
                ) : null}
            </Drawer>

            <Drawer
                visible={Boolean(selectedCase)}
                onCancel={() => setSelectedCase(null)}
                title={selectedCase?.title || t('deepAssessments.findingsTab.caseReportTitle', null, "Merged case unified report")}
                width={720}
                footer={null}
            >
                {selectedCase ? (
                    <div className="assessment-drawer">
                        <KeyValueList
                            columns={2}
                            items={[
                                { label: t('deepAssessments.findingsTab.caseId', null, "Case ID"), value: selectedCase.id },
                                { label: t('deepAssessments.findingsTab.unifiedSeverity', null, "Unified severity"), value: selectedCase.severity ? <SeverityTag severity={selectedCase.severity} /> : t('deepAssessments.findingsTab.pendingSeverity', null, "Pending severity") },
                                { label: t('deepAssessments.findingsTab.membersIncluded', null, "Members included"), value: t('deepAssessments.findingsTab.memberRows', { count: (selectedCase.member_ids || []).length }, "{{count}} items") },
                                { label: t('deepAssessments.findingsTab.reportVersion', null, "Report version"), value: `v${selectedCase.report_version || 0}` },
                                { label: t('deepAssessments.findingsTab.mergeReason', null, "Merge reason"), value: selectedCase.reason || '—' },
                                { label: t('deepAssessments.findingsTab.severityReason', null, "Severity basis"), value: selectedCase.severity_reason || '—' }
                            ]}
                        />
                        {selectedCase.report_markdown ? (
                            <section className="assessment-section">
                                <MarkdownView content={selectedCase.report_markdown} />
                            </section>
                        ) : (
                            <Paragraph type="tertiary">{t('deepAssessments.findingsTab.reportPending', null, "The unified report is pending; each member's original report is still kept separately.")}</Paragraph>
                        )}
                    </div>
                ) : null}
            </Drawer>
        </div>
    );
}
