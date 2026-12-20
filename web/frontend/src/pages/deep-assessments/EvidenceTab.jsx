/** Evidence: raw receipts, evidence path, assessment history comparison, and endpoint evidence. */
import { useEffect, useMemo, useState } from 'react';
import {
    Button, Input, InputNumber, Select, Space, Tag, Typography
} from '@douyinfe/semi-ui';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { useAuth } from '../../lib/auth';
import { useResource } from '../../components/hooks';
import {
    SectionCard, DataTable, ErrorBanner, KeyValueList, JsonViewer, StatusTag, Drawer, toastWarning
} from '../../components/ui';
import { formatDateTime } from '../../lib/format';
import { translate } from '../../lib/messages.js';
import { EvidencePanel } from '../evidence';
import { kindText, parseMaybeJson, stateText, statusText } from './labels';

const { Text, Paragraph } = Typography;

const ALL_MODES = [
    { value: 'receipts', i18n: 'deepAssessments.evidenceReceiptsMode', fallback: "Execution receipts" },
    { value: 'http', i18n: 'evidence.httpMode', fallback: "Raw HTTP Evidence", permission: 'monitor:read' },
    { value: 'path', i18n: 'deepAssessments.evidencePathMode', fallback: "Evidence path" },
    { value: 'history', i18n: 'deepAssessments.evidenceHistoryMode', fallback: "Assessment history", permission: 'asset:read' },
    { value: 'endpoints', i18n: 'deepAssessments.evidenceEndpointsMode', fallback: "Endpoint evidence", permission: 'asset:read' }
];

const MAX_RECEIPT_CHARS = 200000;

const receiptValue = value => {
    if (typeof value === 'string' && value.length > MAX_RECEIPT_CHARS) {
        const hidden = value.length - MAX_RECEIPT_CHARS;
        const note = translate('deepAssessments.evidenceTab.truncated', { count: hidden }, "… ({{count}} characters truncated; download the raw receipt for the full content)");
        return `${value.slice(0, MAX_RECEIPT_CHARS)}\n${note}`;
    }
    return parseMaybeJson(value);
};

const PATH_TYPES = [
    { value: 'criterion', i18n: 'deepAssessments.evidenceTab.pathCriterion', fallback: "Acceptance item number" },
    { value: 'asset', i18n: 'deepAssessments.evidenceTab.assetId', fallback: "Asset ID" },
    { value: 'fact', i18n: 'deepAssessments.evidenceTab.factId', fallback: "Fact ID" }
];

export default function EvidenceTab({ id, criterion = 0, factId = '', stepId = '', reloadToken }) {
    const t = useT();
    const { hasPermission } = useAuth();
    const modes = useMemo(
        () => ALL_MODES.filter(item => !item.permission || hasPermission(item.permission)),
        [hasPermission]
    );
    const [mode, setMode] = useState(criterion > 0 || factId ? 'path' : 'receipts');
    const activeMode = modes.some(item => item.value === mode) ? mode : 'receipts';

    const [offset, setOffset] = useState(0);
    const [receipt, setReceipt] = useState(null);
    const [httpExecutionFilter, setHttpExecutionFilter] = useState('');

    const receipts = useResource(
        () => api.get(`/deep-assessments/${id}/receipts`, { offset, step_id: stepId }),
        [id, offset, stepId, reloadToken],
        { skip: activeMode !== 'receipts' }
    );

    const [pathType, setPathType] = useState(factId ? 'fact' : 'criterion');
    const [pathValue, setPathValue] = useState(factId || (criterion > 0 ? String(criterion) : ''));
    const [pathView, setPathView] = useState(null);
    const [pathState, setPathState] = useState({ loading: false, error: null });

    const [assetId, setAssetId] = useState('');
    const [historyQuery, setHistoryQuery] = useState('');
    const [history, setHistory] = useState(null);
    const [historyState, setHistoryState] = useState({ loading: false, error: null });

    const [endpoints, setEndpoints] = useState(null);
    const [endpointState, setEndpointState] = useState({ loading: false, error: null });

    useEffect(() => { setOffset(0); }, [activeMode]);

    const loadPath = async () => {
        const value = pathValue.trim();
        let query = null;
        if (pathType === 'criterion') {
            const number = Number(value);
            if (!Number.isFinite(number) || number < 1) {
                toastWarning(t('deepAssessments.evidenceTab.invalidCriterion', null, "Enter a valid acceptance item number"));
                return;
            }
            query = { criterion: Math.floor(number) };
        } else if (pathType === 'asset') {
            if (!value) { toastWarning(t('deepAssessments.evidenceTab.assetIdRequired', null, "Enter an asset ID")); return; }
            query = { asset_id: value };
        } else {
            if (!value) { toastWarning(t('deepAssessments.evidenceTab.factIdRequired', null, "Enter a fact ID")); return; }
            query = { fact_id: value };
        }
        setPathState({ loading: true, error: null });
        try {
            const data = await api.get(`/deep-assessments/${id}/evidence-path`, query);
            setPathView(data);
            setPathState({ loading: false, error: null });
        } catch (error) {
            setPathView(null);
            setPathState({ loading: false, error });
        }
    };

    useEffect(() => {
        if (criterion > 0 || factId) loadPath();
        // A different link remounts this view via Workbench's key.
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [id, criterion, factId]);

    const loadHistory = async () => {
        const value = assetId.trim();
        if (!value) { toastWarning(t('deepAssessments.evidenceTab.assetIdRequired', null, "Enter an asset ID")); return; }
        setHistoryState({ loading: true, error: null });
        setHistoryQuery(value);
        try {
            const data = await api.get(`/deep-assessments/${id}/evidence-history`, { asset_id: value });
            setHistory(data);
            setHistoryState({ loading: false, error: null });
        } catch (error) {
            setHistory(null);
            setHistoryState({ loading: false, error });
        }
    };

    const loadEndpoints = async () => {
        const value = assetId.trim();
        if (!value) { toastWarning(t('deepAssessments.evidenceTab.assetIdRequired', null, "Enter an asset ID")); return; }
        setEndpointState({ loading: true, error: null });
        try {
            const data = await api.get(`/deep-assessments/${id}/endpoint-evidence`, { asset_id: value });
            setEndpoints(data);
            setEndpointState({ loading: false, error: null });
        } catch (error) {
            setEndpoints(null);
            setEndpointState({ loading: false, error });
        }
    };

    const receiptRows = receipts.data?.receipts || [];

    const receiptColumns = [
        {
            title: t('deepAssessments.status', null, "Status"),
            dataIndex: 'status',
            width: 110,
            render: value => <StatusTag status={value} label={statusText(t, value)} />
        },
        {
            title: t('deepAssessments.evidenceTab.tool', null, "Tool"),
            dataIndex: 'tool',
            width: 200,
            ellipsis: true,
            render: (value, record) => (
                <div className="assessment-list-name">
                    <Text strong ellipsis={{ showTooltip: true }}>{value || '—'}</Text>
                    <Text type="tertiary" size="small" className="assessment-ellipsis">{record.id}</Text>
                </div>
            )
        },
        {
            title: t('deepAssessments.acceptanceTab.sourceStep', null, "Source intent"),
            dataIndex: 'step_id',
            width: 160,
            ellipsis: true,
            render: value => value || '—'
        },
        {
            title: t('deepAssessments.evidenceTab.executionId', null, "Execution ID"),
            dataIndex: 'execution_id',
            ellipsis: true,
            render: value => value ? <Text type="tertiary" ellipsis={{ showTooltip: true }}>{value}</Text> : '—'
        },
        {
            title: t('common.actions', null, "Actions"),
            width: 90,
            render: (_, record) => (
                <Button size="small" theme="borderless" onClick={() => setReceipt(record)}>{t('deepAssessments.evidenceTab.view', null, "View")}</Button>
            )
        }
    ];

    return (
        <div className="assessment-tab">
            <SectionCard
                title={t('deepAssessments.evidence', null, "Execution receipts")}
                description={t('deepAssessments.evidenceTab.description', null, "Receipts are the raw execution records; paths and comparisons only display saved links in read-only mode and do not change the assessment status.")}
                extra={(
                    <Space>
                        <Select
                            value={activeMode}
                            onChange={value => {
                                setMode(value || 'receipts');
                                if (value !== 'http') setHttpExecutionFilter('');
                            }}
                            optionList={modes.map(item => ({ value: item.value, label: t(item.i18n, null, item.fallback) }))}
                            style={{ width: 170 }}
                        />
                        <Button
                            size="small"
                            onClick={() => (activeMode === 'receipts' ? receipts.reload() : undefined)}
                            disabled={activeMode !== 'receipts'}
                        >
                            {t('deepAssessments.refresh', null, "Refresh")}
                        </Button>
                    </Space>
                )}
            >
                {activeMode === 'receipts' ? (
                    <>
                        <ErrorBanner error={receipts.error} onRetry={() => receipts.reload()} />
                        <DataTable
                            columns={receiptColumns}
                            dataSource={receiptRows}
                            rowKey="id"
                            loading={receipts.loading}
                            pagination={false}
                            scroll={{ x: 860 }}
                            onRow={record => ({ onClick: () => setReceipt(record), style: { cursor: 'pointer' } })}
                            emptyText={t('deepAssessments.noRecords', null, "No records yet")}
                        />
                        <div className="assessment-pager">
                            <Space>
                                <Button size="small" disabled={offset === 0} onClick={() => setOffset(value => Math.max(0, value - 50))}>
                                    {t('deepAssessments.previous', null, "Previous")}
                                </Button>
                                <Text type="tertiary">{t('deepAssessments.evidenceTab.totalRows', { count: receiptRows.length }, "{{count}} rows in total")}</Text>
                                <Button size="small" disabled={!receipts.data?.has_more} onClick={() => setOffset(value => value + 50)}>
                                    {t('deepAssessments.next', null, "Next")}
                                </Button>
                            </Space>
                        </div>
                    </>
                ) : null}

                {activeMode === 'http' ? (
                    <>
                        {httpExecutionFilter ? (
                            <Space style={{ marginBottom: 12 }}>
                                <Tag color="blue" closable onClose={() => setHttpExecutionFilter('')}>
                                    {t('evidence.filteredByExecution', null, "Filtered by execution ID")}: {httpExecutionFilter}
                                </Tag>
                            </Space>
                        ) : null}
                        <EvidencePanel assessmentId={id} executionId={httpExecutionFilter} />
                    </>
                ) : null}

                {activeMode === 'path' ? (
                    <>
                        <div className="assessment-toolbar">
                            <Select
                                value={pathType}
                                onChange={value => setPathType(value || 'criterion')}
                                optionList={PATH_TYPES.map(item => ({ value: item.value, label: t(item.i18n, null, item.fallback) }))}
                                style={{ width: 150 }}
                            />
                            {pathType === 'criterion' ? (
                                <InputNumber
                                    value={pathValue === '' ? undefined : Number(pathValue)}
                                    onChange={value => setPathValue(value == null ? '' : String(value))}
                                    min={1}
                                    placeholder={t('deepAssessments.evidenceTab.pathCriterion', null, "Acceptance item number")}
                                    style={{ width: 160 }}
                                />
                            ) : (
                                <Input
                                    value={pathValue}
                                    onChange={setPathValue}
                                    placeholder={pathType === 'asset'
                                        ? t('deepAssessments.evidenceTab.assetId', null, "Asset ID")
                                        : t('deepAssessments.evidenceTab.factId', null, "Fact ID")}
                                    style={{ width: 320 }}
                                    showClear
                                />
                            )}
                            <Button size="small" theme="solid" type="primary" onClick={loadPath} loading={pathState.loading}>
                                {t('deepAssessments.evidenceTab.loadPath', null, "Load evidence path")}
                            </Button>
                        </div>
                        <ErrorBanner error={pathState.error} onRetry={loadPath} />
                        {pathView ? (
                            <>
                                <KeyValueList
                                    columns={3}
                                    items={[
                                        { label: t('deepAssessments.evidenceTab.rootNode', null, "Root node"), value: pathView.title || pathView.root },
                                        { label: t('deepAssessments.evidenceTab.nodeCount', null, "Node count"), value: pathView.total ?? (pathView.nodes || []).length },
                                        { label: t('deepAssessments.graphStates.folded', null, "Folded"), value: pathView.folded ?? 0 },
                                        { label: t('deepAssessments.evidenceTab.unattributedReceipts', null, "Unattributed receipts"), value: pathView.unattributed_receipts ?? 0 },
                                        { label: t('deepAssessments.evidenceTab.relatedIntents', null, "Related intents"), value: pathView.related_intent_count ?? 0 },
                                        { label: t('deepAssessments.evidenceTab.hasMore', null, "More available"), value: pathView.has_more ? t('common.yes', null, "Yes") : t('common.no', null, "No") }
                                    ]}
                                />
                                <DataTable
                                    columns={[
                                        { title: t('deepAssessments.evidenceTab.type', null, "Type"), dataIndex: 'kind', width: 120, render: (value, record) => kindText(t, value) || record.kind },
                                        { title: t('deepAssessments.evidenceTab.title', null, "Title"), dataIndex: 'title', ellipsis: true, render: (value, record) => <Text ellipsis={{ showTooltip: true }}>{value || record.id}</Text> },
                                        { title: t('common.status', null, "Status"), dataIndex: 'state', width: 120, render: value => stateText(t, value) },
                                        { title: t('deepAssessments.acceptanceTab.sourceStep', null, "Source intent"), dataIndex: 'step_id', width: 150, render: value => value || '—' }
                                    ]}
                                    dataSource={pathView.nodes || []}
                                    rowKey="id"
                                    pagination={false}
                                    size="small"
                                    emptyText={t('deepAssessments.evidenceTab.pathEmpty', null, "The evidence path is empty.")}
                                />
                                <Text type="tertiary" size="small">{t('deepAssessments.evidenceTab.edgeCount', { count: Array.isArray(pathView.edges) ? pathView.edges.length : 0 }, "{{count}} linked edges")}</Text>
                                <JsonViewer title={t('deepAssessments.graphPanel.evidencePathRaw', null, "Raw evidence path")} value={pathView} collapsed />
                            </>
                        ) : null}
                    </>
                ) : null}

                {activeMode === 'history' ? (
                    <>
                        <div className="assessment-toolbar">
                            <Input
                                value={assetId}
                                onChange={setAssetId}
                                placeholder={t('deepAssessments.evidenceTab.assetId', null, "Asset ID")}
                                style={{ width: 340 }}
                                showClear
                            />
                            <Button size="small" theme="solid" type="primary" onClick={loadHistory} loading={historyState.loading}>
                                {t('deepAssessments.evidenceTab.loadHistory', null, "Load assessment history")}
                            </Button>
                        </div>
                        <ErrorBanner error={historyState.error} onRetry={loadHistory} />
                        {history ? (
                            <>
                                <Text strong>{t('deepAssessments.evidenceTab.currentTitle', { name: history.title || history.asset_id }, "{{name}} · This assessment")}</Text>
                                <KeyValueList
                                    columns={3}
                                    items={[
                                        { label: t('deepAssessments.evidenceTab.assessment', null, "Assessment"), value: history.current?.name || '—' },
                                        { label: t('common.status', null, "Status"), value: statusText(t, history.current?.state) },
                                        { label: t('deepAssessments.evidenceTab.validObservations', null, "Valid observations"), value: history.current?.observed_facts ?? 0 },
                                        { label: t('deepAssessments.evidenceTab.evidenceEndpoints', null, "Evidence endpoints"), value: history.current?.observed_endpoints ?? 0 },
                                        { label: t('deepAssessments.evidenceTab.pendingCriteria', null, "Acceptance items pending review"), value: (history.current?.pending_criteria || []).join(', ') || '—' },
                                        { label: t('deepAssessments.evidenceTab.lastObservation', null, "Last observation"), value: formatDateTime(history.current?.last_observation) }
                                    ]}
                                />
                                <DataTable
                                    columns={[
                                        { title: t('deepAssessments.evidenceTab.priorAssessment', null, "Earlier assessments"), dataIndex: 'name', ellipsis: true, render: (value, record) => <Text ellipsis={{ showTooltip: true }}>{value || record.task_id}</Text> },
                                        { title: t('common.status', null, "Status"), dataIndex: 'state', width: 110, render: value => statusText(t, value) },
                                        { title: t('deepAssessments.evidenceTab.validObservations', null, "Valid observations"), dataIndex: 'observed_facts', width: 100 },
                                        { title: t('deepAssessments.evidenceTab.evidenceEndpoints', null, "Evidence endpoints"), dataIndex: 'observed_endpoints', width: 100 },
                                        { title: t('deepAssessments.evidenceTab.newObservations', null, "New observations"), dataIndex: 'new_observations', width: 100 },
                                        { title: t('deepAssessments.evidenceTab.newEndpoints', null, "New endpoints"), dataIndex: 'new_endpoints', width: 100 },
                                        { title: t('deepAssessments.evidenceTab.unseenNow', null, "In previous but not current"), dataIndex: 'unseen_now', width: 120 },
                                        { title: t('deepAssessments.evidenceTab.comparable', null, "Comparable"), dataIndex: 'comparable', width: 90, render: value => (value ? t('common.yes', null, "Yes") : t('common.no', null, "No")) },
                                        { title: t('deepAssessments.evidenceTab.createdAt', null, "Created at"), dataIndex: 'created_at', width: 170, render: value => formatDateTime(value) }
                                    ]}
                                    dataSource={history.prior || []}
                                    rowKey="task_id"
                                    pagination={false}
                                    size="small"
                                    emptyText={historyQuery ? t('deepAssessments.evidenceTab.noPrior', null, "No readable earlier assessment records.") : '—'}
                                />
                                <Paragraph type="tertiary" className="assessment-hint">
                                    {t('deepAssessments.evidenceTab.historyHint', null, "Differences are based on two saved evidence records; when scope or project definitions differ, the records are kept for manual comparison.")}
                                </Paragraph>
                                <JsonViewer title={t('deepAssessments.evidenceTab.historyRaw', null, "Raw assessment history data")} value={history} collapsed />
                            </>
                        ) : null}
                    </>
                ) : null}

                {activeMode === 'endpoints' ? (
                    <>
                        <div className="assessment-toolbar">
                            <Input
                                value={assetId}
                                onChange={setAssetId}
                                placeholder={t('deepAssessments.evidenceTab.assetId', null, "Asset ID")}
                                style={{ width: 340 }}
                                showClear
                            />
                            <Button size="small" theme="solid" type="primary" onClick={loadEndpoints} loading={endpointState.loading}>
                                {t('deepAssessments.evidenceTab.loadEndpoints', null, "Load endpoint evidence")}
                            </Button>
                        </div>
                        <ErrorBanner error={endpointState.error} onRetry={loadEndpoints} />
                        {endpoints ? (
                            <>
                                <KeyValueList
                                    columns={4}
                                    items={[
                                        { label: t('deepAssessments.assetsTab.asset', null, "Asset"), value: endpoints.title || '—' },
                                        { label: t('deepAssessments.evidenceTab.observedCount', null, "Observed"), value: endpoints.counts?.observed ?? 0 },
                                        { label: t('deepAssessments.graphStates.needs_review', null, "Needs review"), value: endpoints.counts?.needs_review ?? 0 },
                                        { label: t('deepAssessments.acceptanceStatus.missing', null, "Missing evidence"), value: endpoints.counts?.missing ?? 0 }
                                    ]}
                                />
                                <DataTable
                                    columns={[
                                        { title: t('deepAssessments.exploration.method', null, "Method"), dataIndex: 'method', width: 90 },
                                        { title: t('deepAssessments.exploration.path', null, "Path"), dataIndex: 'path', ellipsis: true, render: (value, record) => <Text ellipsis={{ showTooltip: true }}>{value || record.id}</Text> },
                                        { title: t('deepAssessments.exploration.title', null, "Name"), dataIndex: 'title', width: 220, ellipsis: true, render: value => value || '—' },
                                        { title: t('deepAssessments.evidenceTab.evidenceState', null, "Evidence status"), dataIndex: 'status', width: 120, render: value => <Tag size="small">{stateText(t, value)}</Tag> }
                                    ]}
                                    dataSource={endpoints.endpoints || []}
                                    rowKey="id"
                                    pagination={false}
                                    size="small"
                                    emptyText={t('deepAssessments.evidenceTab.endpointsEmpty', null, "This asset has no registered endpoints.")}
                                />
                                <Paragraph type="tertiary" className="assessment-hint">
                                    {t('deepAssessments.evidenceTab.endpointsHint', null, "Endpoint status comes from explicitly linked facts; service-level observations are not counted toward endpoints. Endpoint links are written in the attack surface graph and vulnerability review flows.")}
                                </Paragraph>
                                <JsonViewer title={t('deepAssessments.evidenceTab.endpointsRaw', null, "Raw endpoint evidence data")} value={endpoints} collapsed />
                            </>
                        ) : null}
                    </>
                ) : null}
            </SectionCard>

            <Drawer
                visible={Boolean(receipt)}
                onCancel={() => setReceipt(null)}
                title={receipt
                    ? `${receipt.tool || t('deepAssessments.acceptanceTab.receipt', null, "Receipt")} · ${receipt.step_id || ''}`
                    : t('deepAssessments.evidenceTab.receiptDetail', null, "Receipt details")}
                width={720}
                footer={null}
            >
                {receipt ? (
                    <div className="assessment-drawer">
                        <KeyValueList
                            columns={2}
                            items={[
                                { label: t('deepAssessments.status', null, "Status"), value: <StatusTag status={receipt.status} label={statusText(t, receipt.status)} /> },
                                { label: t('deepAssessments.evidenceTab.receiptId', null, "Receipt ID"), value: receipt.id },
                                { label: t('deepAssessments.acceptanceTab.sourceStep', null, "Source intent"), value: receipt.step_id || '—' },
                                { label: t('deepAssessments.evidenceTab.executionId', null, "Execution ID"), value: receipt.execution_id || '—' }
                            ]}
                        />
                        {receipt.execution_id && hasPermission('monitor:read') ? (
                            <Space style={{ marginTop: 12 }}>
                                <Button
                                    size="small"
                                    theme="solid"
                                    type="primary"
                                    onClick={() => {
                                        setHttpExecutionFilter(receipt.execution_id);
                                        setReceipt(null);
                                        setMode('http');
                                    }}
                                >
                                    {t('evidence.openLinkedHttp', null, "View linked HTTP evidence & repeater")}
                                </Button>
                            </Space>
                        ) : null}
                        <section className="assessment-section">
                            <Text strong>{t('deepAssessments.evidenceTab.arguments', null, "Call arguments")}</Text>
                            <JsonViewer title="arguments" value={receiptValue(receipt.arguments)} collapsed={false} />
                        </section>
                        {receipt.execution_id && hasPermission('monitor:read') ? (
                            <Space style={{ marginTop: 12 }}>
                                <Button
                                    size="small"
                                    theme="solid"
                                    type="primary"
                                    onClick={() => {
                                        setHttpExecutionFilter(receipt.execution_id);
                                        setReceipt(null);
                                        setMode('http');
                                    }}
                                >
                                    {t('evidence.openLinkedHttp', null, "View linked HTTP evidence & repeater")}
                                </Button>
                            </Space>
                        ) : null}
                        <section className="assessment-section">
                            <Text strong>{t('deepAssessments.evidenceTab.result', null, "Call result")}</Text>
                            <JsonViewer title="result" value={receiptValue(receipt.result)} collapsed />
                        </section>
                    </div>
                ) : null}
            </Drawer>
        </div>
    );
}
