/** 证据：原始回执、证据路径、历次测评对照与端点证据。 */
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
    { value: 'receipts', i18n: 'deepAssessments.evidenceReceiptsMode', fallback: '执行回执' },
    { value: 'http', i18n: 'evidence.httpMode', fallback: 'HTTP 原始证据', permission: 'monitor:read' },
    { value: 'path', i18n: 'deepAssessments.evidencePathMode', fallback: '证据路径' },
    { value: 'history', i18n: 'deepAssessments.evidenceHistoryMode', fallback: '历次测评', permission: 'asset:read' },
    { value: 'endpoints', i18n: 'deepAssessments.evidenceEndpointsMode', fallback: '端点证据', permission: 'asset:read' }
];

const MAX_RECEIPT_CHARS = 200000;

const receiptValue = value => {
    if (typeof value === 'string' && value.length > MAX_RECEIPT_CHARS) {
        const hidden = value.length - MAX_RECEIPT_CHARS;
        const note = translate('deepAssessments.evidenceTab.truncated', { count: hidden }, `…（已截断 ${hidden} 字符，完整内容请下载原始回执）`);
        return `${value.slice(0, MAX_RECEIPT_CHARS)}\n${note}`;
    }
    return parseMaybeJson(value);
};

const PATH_TYPES = [
    { value: 'criterion', i18n: 'deepAssessments.evidenceTab.pathCriterion', fallback: '验收项序号' },
    { value: 'asset', i18n: 'deepAssessments.evidenceTab.assetId', fallback: '资产 ID' },
    { value: 'fact', i18n: 'deepAssessments.evidenceTab.factId', fallback: '事实 ID' }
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
                toastWarning(t('deepAssessments.evidenceTab.invalidCriterion', null, '请填写有效的验收项序号'));
                return;
            }
            query = { criterion: Math.floor(number) };
        } else if (pathType === 'asset') {
            if (!value) { toastWarning(t('deepAssessments.evidenceTab.assetIdRequired', null, '请填写资产 ID')); return; }
            query = { asset_id: value };
        } else {
            if (!value) { toastWarning(t('deepAssessments.evidenceTab.factIdRequired', null, '请填写事实 ID')); return; }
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
        if (!value) { toastWarning(t('deepAssessments.evidenceTab.assetIdRequired', null, '请填写资产 ID')); return; }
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
        if (!value) { toastWarning(t('deepAssessments.evidenceTab.assetIdRequired', null, '请填写资产 ID')); return; }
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
            title: t('deepAssessments.status', null, '状态'),
            dataIndex: 'status',
            width: 110,
            render: value => <StatusTag status={value} label={statusText(t, value)} />
        },
        {
            title: t('deepAssessments.evidenceTab.tool', null, '工具'),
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
            title: t('deepAssessments.acceptanceTab.sourceStep', null, '来源意图'),
            dataIndex: 'step_id',
            width: 160,
            ellipsis: true,
            render: value => value || '—'
        },
        {
            title: t('deepAssessments.evidenceTab.executionId', null, '执行 ID'),
            dataIndex: 'execution_id',
            ellipsis: true,
            render: value => value ? <Text type="tertiary" ellipsis={{ showTooltip: true }}>{value}</Text> : '—'
        },
        {
            title: t('common.actions', null, '操作'),
            width: 90,
            render: (_, record) => (
                <Button size="small" theme="borderless" onClick={() => setReceipt(record)}>{t('deepAssessments.evidenceTab.view', null, '查看')}</Button>
            )
        }
    ];

    return (
        <div className="assessment-tab">
            <SectionCard
                title={t('deepAssessments.evidence', null, '证据回执')}
                description={t('deepAssessments.evidenceTab.description', null, '回执是执行原始记录；路径与对照只读展示已保存的关联，不改变测评状态。')}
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
                            {t('deepAssessments.refresh', null, '刷新')}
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
                            emptyText={t('deepAssessments.noRecords', null, '暂无记录')}
                        />
                        <div className="assessment-pager">
                            <Space>
                                <Button size="small" disabled={offset === 0} onClick={() => setOffset(value => Math.max(0, value - 50))}>
                                    {t('deepAssessments.previous', null, '上一页')}
                                </Button>
                                <Text type="tertiary">{t('deepAssessments.evidenceTab.totalRows', { count: receiptRows.length }, `共 ${receiptRows.length} 条`)}</Text>
                                <Button size="small" disabled={!receipts.data?.has_more} onClick={() => setOffset(value => value + 50)}>
                                    {t('deepAssessments.next', null, '下一页')}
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
                                    {t('evidence.filteredByExecution', null, '按执行 ID 过滤')}：{httpExecutionFilter}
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
                                    placeholder={t('deepAssessments.evidenceTab.pathCriterion', null, '验收项序号')}
                                    style={{ width: 160 }}
                                />
                            ) : (
                                <Input
                                    value={pathValue}
                                    onChange={setPathValue}
                                    placeholder={pathType === 'asset'
                                        ? t('deepAssessments.evidenceTab.assetId', null, '资产 ID')
                                        : t('deepAssessments.evidenceTab.factId', null, '事实 ID')}
                                    style={{ width: 320 }}
                                    showClear
                                />
                            )}
                            <Button size="small" theme="solid" type="primary" onClick={loadPath} loading={pathState.loading}>
                                {t('deepAssessments.evidenceTab.loadPath', null, '读取证据路径')}
                            </Button>
                        </div>
                        <ErrorBanner error={pathState.error} onRetry={loadPath} />
                        {pathView ? (
                            <>
                                <KeyValueList
                                    columns={3}
                                    items={[
                                        { label: t('deepAssessments.evidenceTab.rootNode', null, '根节点'), value: pathView.title || pathView.root },
                                        { label: t('deepAssessments.evidenceTab.nodeCount', null, '节点数'), value: pathView.total ?? (pathView.nodes || []).length },
                                        { label: t('deepAssessments.graphStates.folded', null, '已折叠'), value: pathView.folded ?? 0 },
                                        { label: t('deepAssessments.evidenceTab.unattributedReceipts', null, '未归属回执'), value: pathView.unattributed_receipts ?? 0 },
                                        { label: t('deepAssessments.evidenceTab.relatedIntents', null, '相关意图'), value: pathView.related_intent_count ?? 0 },
                                        { label: t('deepAssessments.evidenceTab.hasMore', null, '还有更多'), value: pathView.has_more ? t('common.yes', null, '是') : t('common.no', null, '否') }
                                    ]}
                                />
                                <DataTable
                                    columns={[
                                        { title: t('deepAssessments.evidenceTab.type', null, '类型'), dataIndex: 'kind', width: 120, render: (value, record) => kindText(t, value) || record.kind },
                                        { title: t('deepAssessments.evidenceTab.title', null, '标题'), dataIndex: 'title', ellipsis: true, render: (value, record) => <Text ellipsis={{ showTooltip: true }}>{value || record.id}</Text> },
                                        { title: t('common.status', null, '状态'), dataIndex: 'state', width: 120, render: value => stateText(t, value) },
                                        { title: t('deepAssessments.acceptanceTab.sourceStep', null, '来源意图'), dataIndex: 'step_id', width: 150, render: value => value || '—' }
                                    ]}
                                    dataSource={pathView.nodes || []}
                                    rowKey="id"
                                    pagination={false}
                                    size="small"
                                    emptyText={t('deepAssessments.evidenceTab.pathEmpty', null, '证据路径为空。')}
                                />
                                <Text type="tertiary" size="small">{t('deepAssessments.evidenceTab.edgeCount', { count: Array.isArray(pathView.edges) ? pathView.edges.length : 0 }, `关联边 ${Array.isArray(pathView.edges) ? pathView.edges.length : 0} 条`)}</Text>
                                <JsonViewer title={t('deepAssessments.graphPanel.evidencePathRaw', null, '证据路径原始数据')} value={pathView} collapsed />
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
                                placeholder={t('deepAssessments.evidenceTab.assetId', null, '资产 ID')}
                                style={{ width: 340 }}
                                showClear
                            />
                            <Button size="small" theme="solid" type="primary" onClick={loadHistory} loading={historyState.loading}>
                                {t('deepAssessments.evidenceTab.loadHistory', null, '读取历次测评')}
                            </Button>
                        </div>
                        <ErrorBanner error={historyState.error} onRetry={loadHistory} />
                        {history ? (
                            <>
                                <Text strong>{t('deepAssessments.evidenceTab.currentTitle', { name: history.title || history.asset_id }, `${history.title || history.asset_id} · 本次测评`)}</Text>
                                <KeyValueList
                                    columns={3}
                                    items={[
                                        { label: t('deepAssessments.evidenceTab.assessment', null, '测评'), value: history.current?.name || '—' },
                                        { label: t('common.status', null, '状态'), value: statusText(t, history.current?.state) },
                                        { label: t('deepAssessments.evidenceTab.validObservations', null, '有效观察'), value: history.current?.observed_facts ?? 0 },
                                        { label: t('deepAssessments.evidenceTab.evidenceEndpoints', null, '证据端点'), value: history.current?.observed_endpoints ?? 0 },
                                        { label: t('deepAssessments.evidenceTab.pendingCriteria', null, '待复核验收项'), value: (history.current?.pending_criteria || []).join(', ') || '—' },
                                        { label: t('deepAssessments.evidenceTab.lastObservation', null, '最近观察'), value: formatDateTime(history.current?.last_observation) }
                                    ]}
                                />
                                <DataTable
                                    columns={[
                                        { title: t('deepAssessments.evidenceTab.priorAssessment', null, '较早测评'), dataIndex: 'name', ellipsis: true, render: (value, record) => <Text ellipsis={{ showTooltip: true }}>{value || record.task_id}</Text> },
                                        { title: t('common.status', null, '状态'), dataIndex: 'state', width: 110, render: value => statusText(t, value) },
                                        { title: t('deepAssessments.evidenceTab.validObservations', null, '有效观察'), dataIndex: 'observed_facts', width: 100 },
                                        { title: t('deepAssessments.evidenceTab.evidenceEndpoints', null, '证据端点'), dataIndex: 'observed_endpoints', width: 100 },
                                        { title: t('deepAssessments.evidenceTab.newObservations', null, '新增观察'), dataIndex: 'new_observations', width: 100 },
                                        { title: t('deepAssessments.evidenceTab.newEndpoints', null, '新增端点'), dataIndex: 'new_endpoints', width: 100 },
                                        { title: t('deepAssessments.evidenceTab.unseenNow', null, '前次有本次无'), dataIndex: 'unseen_now', width: 120 },
                                        { title: t('deepAssessments.evidenceTab.comparable', null, '可比较'), dataIndex: 'comparable', width: 90, render: value => (value ? t('common.yes', null, '是') : t('common.no', null, '否')) },
                                        { title: t('deepAssessments.evidenceTab.createdAt', null, '创建时间'), dataIndex: 'created_at', width: 170, render: value => formatDateTime(value) }
                                    ]}
                                    dataSource={history.prior || []}
                                    rowKey="task_id"
                                    pagination={false}
                                    size="small"
                                    emptyText={historyQuery ? t('deepAssessments.evidenceTab.noPrior', null, '暂无可读的较早测评记录。') : '—'}
                                />
                                <Paragraph type="tertiary" className="assessment-hint">
                                    {t('deepAssessments.evidenceTab.historyHint', null, '差异基于两次已保存的证据记录；范围或项目口径不同时保留记录供人工对照。')}
                                </Paragraph>
                                <JsonViewer title={t('deepAssessments.evidenceTab.historyRaw', null, '历次测评原始数据')} value={history} collapsed />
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
                                placeholder={t('deepAssessments.evidenceTab.assetId', null, '资产 ID')}
                                style={{ width: 340 }}
                                showClear
                            />
                            <Button size="small" theme="solid" type="primary" onClick={loadEndpoints} loading={endpointState.loading}>
                                {t('deepAssessments.evidenceTab.loadEndpoints', null, '读取端点证据')}
                            </Button>
                        </div>
                        <ErrorBanner error={endpointState.error} onRetry={loadEndpoints} />
                        {endpoints ? (
                            <>
                                <KeyValueList
                                    columns={4}
                                    items={[
                                        { label: t('deepAssessments.assetsTab.asset', null, '资产'), value: endpoints.title || '—' },
                                        { label: t('deepAssessments.evidenceTab.observedCount', null, '已有观察'), value: endpoints.counts?.observed ?? 0 },
                                        { label: t('deepAssessments.graphStates.needs_review', null, '待复核'), value: endpoints.counts?.needs_review ?? 0 },
                                        { label: t('deepAssessments.acceptanceStatus.missing', null, '缺证据'), value: endpoints.counts?.missing ?? 0 }
                                    ]}
                                />
                                <DataTable
                                    columns={[
                                        { title: t('deepAssessments.exploration.method', null, '方法'), dataIndex: 'method', width: 90 },
                                        { title: t('deepAssessments.exploration.path', null, '路径'), dataIndex: 'path', ellipsis: true, render: (value, record) => <Text ellipsis={{ showTooltip: true }}>{value || record.id}</Text> },
                                        { title: t('deepAssessments.exploration.title', null, '名称'), dataIndex: 'title', width: 220, ellipsis: true, render: value => value || '—' },
                                        { title: t('deepAssessments.evidenceTab.evidenceState', null, '证据状态'), dataIndex: 'status', width: 120, render: value => <Tag size="small">{stateText(t, value)}</Tag> }
                                    ]}
                                    dataSource={endpoints.endpoints || []}
                                    rowKey="id"
                                    pagination={false}
                                    size="small"
                                    emptyText={t('deepAssessments.evidenceTab.endpointsEmpty', null, '该资产暂无登记端点。')}
                                />
                                <Paragraph type="tertiary" className="assessment-hint">
                                    {t('deepAssessments.evidenceTab.endpointsHint', null, '端点状态来自明确关联的事实；服务级观察不会计入端点。端点关联的写入在攻击面图与漏洞复核流程中完成。')}
                                </Paragraph>
                                <JsonViewer title={t('deepAssessments.evidenceTab.endpointsRaw', null, '端点证据原始数据')} value={endpoints} collapsed />
                            </>
                        ) : null}
                    </>
                ) : null}
            </SectionCard>

            <Drawer
                visible={Boolean(receipt)}
                onCancel={() => setReceipt(null)}
                title={receipt
                    ? `${receipt.tool || t('deepAssessments.acceptanceTab.receipt', null, '回执')} · ${receipt.step_id || ''}`
                    : t('deepAssessments.evidenceTab.receiptDetail', null, '回执详情')}
                width={720}
                footer={null}
            >
                {receipt ? (
                    <div className="assessment-drawer">
                        <KeyValueList
                            columns={2}
                            items={[
                                { label: t('deepAssessments.status', null, '状态'), value: <StatusTag status={receipt.status} label={statusText(t, receipt.status)} /> },
                                { label: t('deepAssessments.evidenceTab.receiptId', null, '回执 ID'), value: receipt.id },
                                { label: t('deepAssessments.acceptanceTab.sourceStep', null, '来源意图'), value: receipt.step_id || '—' },
                                { label: t('deepAssessments.evidenceTab.executionId', null, '执行 ID'), value: receipt.execution_id || '—' }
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
                                    {t('evidence.openLinkedHttp', null, '查看关联 HTTP 证据与重发器')}
                                </Button>
                            </Space>
                        ) : null}
                        <section className="assessment-section">
                            <Text strong>{t('deepAssessments.evidenceTab.arguments', null, '调用参数')}</Text>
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
                                    {t('evidence.openLinkedHttp', null, '查看关联 HTTP 证据与重发器')}
                                </Button>
                            </Space>
                        ) : null}
                        <section className="assessment-section">
                            <Text strong>{t('deepAssessments.evidenceTab.result', null, '调用结果')}</Text>
                            <JsonViewer title="result" value={receiptValue(receipt.result)} collapsed />
                        </section>
                    </div>
                ) : null}
            </Drawer>
        </div>
    );
}
