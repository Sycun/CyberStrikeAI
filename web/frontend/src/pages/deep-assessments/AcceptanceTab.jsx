/** Acceptance evidence: coverage, evidence links, and source search. */
import { useEffect, useMemo, useRef, useState } from 'react';
import { Button, Checkbox, Input, Progress, Select, Space, Tag, TextArea, Typography } from '@douyinfe/semi-ui';
import { IconSearch } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { useDebounced, useResource } from '../../components/hooks';
import {
    SectionCard, StatGrid, DataTable, ErrorBanner, KeyValueList, JsonViewer, Drawer, toastError, toastSuccess, toastWarning
} from '../../components/ui';
import { formatDateTime } from '../../lib/format';
import { ACCEPTANCE_COLOR, acceptanceText, stateText, truncateText } from './labels';
import CoverageLedger from './CoverageLedger';

const { Text, Paragraph } = Typography;

const STATUS_FILTERS = ['', 'has_evidence', 'missing', 'needs_review'];

function SourceBrowser({ visible, id, onCancel, edit, onEdit, onSave, saving, saveError }) {
    const t = useT();
    const title = edit ? t('deepAssessments.acceptanceTab.editTitle', null, "Edit acceptance evidence links") : t('deepAssessments.acceptanceTab.sourceTitle', null, "Evidence sources");
    const [kind, setKind] = useState('fact');
    const [query, setQuery] = useState('');
    const [offset, setOffset] = useState(0);
    const debounced = useDebounced(query, 300);

    useEffect(() => { setOffset(0); }, [kind, debounced]);

    const resource = useResource(
        () => api.get(`/deep-assessments/${id}/acceptance/sources`, { kind, q: debounced, offset }),
        [id, kind, debounced, offset, visible],
        { skip: !visible }
    );
    const data = resource.data;
    const sources = data?.sources || [];
    const field = kind === 'fact' ? 'fact_ids' : 'receipt_ids';
    const toggle = (sourceId, checked) => onEdit(field,
        checked ? [...edit[field], sourceId] : edit[field].filter(value => value !== sourceId)
    );

    const columns = [
        ...(edit ? [{
            key: 'selected', title: t('deepAssessments.acceptanceTab.colLinked', null, "Link"), width: 80, render: (_, item) =>
                <Checkbox checked={edit[field].includes(item.id)} disabled={saving}
                    aria-label={t('deepAssessments.acceptanceTab.ariaLink', { name: item.title || item.id }, "Link {{name}}")}
                    onChange={event => toggle(item.id, event.target.checked)} />
        }] : []),
        {
            title: t('deepAssessments.surface.evidence', null, "Evidence"),
            dataIndex: 'title',
            ellipsis: true,
            render: (value, record) => (
                <div className="assessment-list-name">
                    <Text ellipsis={{ showTooltip: true }}>{value || record.id}</Text>
                    <Text type="tertiary" size="small" className="assessment-ellipsis">{record.id}</Text>
                </div>
            )
        },
        {
            title: t('deepAssessments.status', null, "Status"),
            dataIndex: 'state',
            width: 120,
            render: value => <Tag size="small">{stateText(t, value)}</Tag>
        },
        {
            title: t('deepAssessments.acceptanceTab.sourceStep', null, "Source intent"),
            dataIndex: 'step_id',
            width: 140,
            render: value => value || '—'
        },
        {
            title: t('deepAssessments.acceptanceTab.receiptRefs', null, "Receipt references"),
            dataIndex: 'receipt_ids',
            width: 100,
            render: value => (value || []).length || '—'
        },
        {
            title: t('common.time', null, "Time"),
            dataIndex: 'created_at',
            width: 170,
            render: value => formatDateTime(value)
        }
    ];

    return (
        <Drawer
            visible={visible}
            title={title}
            aria-label={title}
            onCancel={onCancel}
            width={900}
            closable={!saving}
            closeOnEsc={!saving}
            maskClosable={!saving}
            footer={edit && (
                <div className="assessment-form-actions">
                    <Button onClick={onCancel} disabled={saving}>{t('common.cancel', null, "Cancel")}</Button>
                    <Button theme="solid" onClick={onSave} loading={saving} disabled={saving}>{t('deepAssessments.acceptanceTab.saveMapping', null, "Save evidence links")}</Button>
                </div>
            )}
        >
            <div className="assessment-toolbar">
                <Select
                    value={kind}
                    onChange={value => setKind(value || 'fact')}
                    optionList={[
                        { value: 'fact', label: t('deepAssessments.facts', null, "Facts") },
                        { value: 'receipt', label: t('deepAssessments.acceptanceTab.rawReceipt', null, "Raw receipt") }
                    ]}
                    style={{ width: 140 }}
                />
                <Input
                    prefix={<IconSearch />}
                    value={query}
                    onChange={setQuery}
                    placeholder={t('deepAssessments.acceptanceTab.searchPlaceholder', null, "Search by name, source intent, or ID")}
                    style={{ width: 280 }}
                    showClear
                />
                <Text type="tertiary">{t('deepAssessments.acceptanceTab.sourceHint', null, "Only raw receipts and observed facts can be used as acceptance evidence.")}</Text>
            </div>
            <ErrorBanner error={resource.error} onRetry={() => resource.reload()} />
            <DataTable
                columns={columns}
                dataSource={sources}
                rowKey="id"
                loading={resource.loading}
                pagination={false}
                scroll={{ x: 780 }}
                emptyText={t('deepAssessments.acceptanceTab.sourceEmpty', null, "No matching evidence records.")}
            />
            <div className="assessment-pager">
                <Space>
                    <Button size="small" disabled={offset === 0} onClick={() => setOffset(value => Math.max(0, value - 20))}>
                        {t('deepAssessments.previous', null, "Previous")}
                    </Button>
                    <Text type="tertiary">{sources.length ? `${offset + 1} - ${offset + sources.length}` : '0'}</Text>
                    <Button size="small" disabled={!data?.has_more} onClick={() => setOffset(value => value + 20)}>
                        {t('deepAssessments.next', null, "Next")}
                    </Button>
                </Space>
            </div>
            {edit && <div className="assessment-section">
                <Space wrap>
                    {['fact_ids', 'receipt_ids'].flatMap(key => edit[key].map(id => (
                        <Tag key={key + id} closable={!saving} onClose={() => onEdit(key, edit[key].filter(value => value !== id))}>
                            {(key === 'fact_ids' ? t('deepAssessments.facts', null, "Facts") : t('deepAssessments.acceptanceTab.receipt', null, "Receipt")) + ' · ' + (edit.titles[id] || id)}
                        </Tag>
                    )))}
                </Space>
                <Checkbox checked={edit.needs_review} disabled={saving}
                    onChange={event => onEdit('needs_review', event.target.checked)}>{t('deepAssessments.acceptanceTab.markReview', null, "Mark for manual review")}</Checkbox>
                <TextArea aria-label={t('deepAssessments.acceptanceTab.reviewNote', null, "Review note")} placeholder={t('deepAssessments.acceptanceTab.reviewNote', null, "Review note")} value={edit.review_note} disabled={saving}
                    onChange={value => onEdit('review_note', value)} />
                <ErrorBanner error={saveError} />
            </div>}
        </Drawer>
    );
}

export default function AcceptanceTab({ id, criterion, canWrite, reloadToken }) {
    const t = useT();
    const [filter, setFilter] = useState('');
    const [rowNumber, setRowNumber] = useState(null);
    const [edit, setEdit] = useState(null);
    const [saving, setSaving] = useState(false);
    const [autoLinking, setAutoLinking] = useState(false);
    const [saveError, setSaveError] = useState(null);
    const linkedCriterion = useRef(null);
    const pathSeq = useRef(0);
    const [sourcesOpen, setSourcesOpen] = useState(false);
    const [pathView, setPathView] = useState(null);
    const [pathLoading, setPathLoading] = useState(false);

    const resource = useResource(
        () => api.get(`/deep-assessments/${id}/acceptance`),
        [id, reloadToken]
    );
    const rows = resource.data?.rows || [];
    const row = rows.find(item => item.number === rowNumber);
    useEffect(() => {
        if (!criterion || linkedCriterion.current === criterion || !rows.some(item => item.number === criterion)) return;
        linkedCriterion.current = criterion;
        pathSeq.current++;
        setPathView(null);
        setPathLoading(false);
        setRowNumber(criterion);
    }, [criterion, rows]);

    const counts = useMemo(() => {
        const result = { has_evidence: 0, missing: 0, needs_review: 0 };
        rows.forEach(item => { result[item.status] = (result[item.status] || 0) + 1; });
        return result;
    }, [rows]);

    const percent = rows.length ? Math.round((counts.has_evidence / rows.length) * 100) : 0;
    const visibleRows = filter ? rows.filter(item => item.status === filter) : rows;

    const metrics = [
        { id: 'total', label: t('deepAssessments.acceptanceTab.criterion', null, "Acceptance item"), value: rows.length },
        { id: 'has_evidence', label: acceptanceText(t, 'has_evidence'), value: counts.has_evidence || 0 },
        { id: 'missing', label: acceptanceText(t, 'missing'), value: counts.missing || 0 },
        { id: 'needs_review', label: acceptanceText(t, 'needs_review'), value: counts.needs_review || 0 }
    ];

    const openRow = record => {
        pathSeq.current++;
        setRowNumber(record?.number ?? null);
        setPathView(null);
        setPathLoading(false);
    };

    const startEdit = () => {
        if (!row || !canWrite) return;
        setSaveError(null);
        setEdit({
            number: row.number, revision: row.revision,
            fact_ids: row.fact_ids || [], receipt_ids: row.receipt_ids || [],
            needs_review: Boolean(row.needs_review), review_note: row.review_note || '',
            titles: Object.fromEntries([...(row.facts || []), ...(row.receipts || [])].map(item => [item.id, item.title]))
        });
        setSourcesOpen(true);
    };

    const closeSources = () => {
        setSourcesOpen(false);
        setEdit(null);
    };

    const saveMapping = async () => {
        if (!canWrite || !edit || saving) return;
        const { number, revision, fact_ids, receipt_ids, needs_review, review_note } = edit;
        setSaving(true);
        setSaveError(null);
        try {
            await api.put(`/deep-assessments/${encodeURIComponent(id)}/acceptance/${number}`, {
                revision, fact_ids, receipt_ids, needs_review, review_note
            });
            toastSuccess(t('deepAssessments.acceptanceTab.saved', null, "Acceptance evidence links saved"));
            closeSources();
            await resource.reload();
        } catch (error) {
            setSaveError(error.status === 409 ? new Error(t('deepAssessments.acceptanceTab.conflict', null, "This acceptance item was modified. Cancel editing, reopen it, and save again.")) : error);
            if (error.status === 409) resource.reload();
        } finally {
            setSaving(false);
        }
    };

    const autoLink = async () => {
        if (!canWrite || autoLinking) return;
        setAutoLinking(true);
        try {
            // The model-backed matcher can run up to two minutes server-side.
            const res = await api.post(`/deep-assessments/${encodeURIComponent(id)}/acceptance/auto-link`, {}, { timeout: 180000 });
            const suggested = (res?.rows || []).filter(row => row.source === 'agent' && row.status === 'needs_review').length;
            const direct = Math.max(0, (res?.linked || 0) - suggested);
            toastSuccess(res?.linked > 0
                ? (suggested > 0
                    ? (direct > 0
                        ? t('deepAssessments.acceptanceTab.autoLinkedMixed', { direct, suggested }, "Linked {{direct}} evidence items; {{suggested}} suggestions await manual review")
                        : t('deepAssessments.acceptanceTab.autoSuggested', { count: suggested }, "Generated {{count}} acceptance evidence suggestions awaiting manual review"))
                    : t('deepAssessments.acceptanceTab.autoLinked', { count: res.linked }, "Automatically linked {{count}} acceptance evidence items"))
                : t('deepAssessments.acceptanceTab.autoNone', null, "No new evidence to auto-link right now"));
            if (res?.skipped > 0) toastWarning(t('deepAssessments.acceptanceTab.autoSkipped', { count: res.skipped }, "{{count}} acceptance evidence items could not be auto-linked; please check manually"));
            await resource.reload();
        } catch (error) {
            toastError(error, t('deepAssessments.acceptanceTab.autoFailed', null, "Failed to auto-link acceptance evidence"));
        } finally {
            setAutoLinking(false);
        }
    };

    const loadPath = async () => {
        if (!row) return;
        const seq = ++pathSeq.current;
        setPathLoading(true);
        try {
            const data = await api.get(`/deep-assessments/${id}/evidence-path`, { criterion: row.number });
            if (seq === pathSeq.current) setPathView(data);
        } catch (error) {
            if (seq === pathSeq.current) toastError(error, t('deepAssessments.acceptanceTab.pathFailed', null, "Failed to load evidence path"));
        } finally {
            if (seq === pathSeq.current) setPathLoading(false);
        }
    };

    const columns = [
        {
            title: t('deepAssessments.acceptanceTab.colIndex', null, "No."),
            dataIndex: 'number',
            width: 70
        },
        {
            title: t('deepAssessments.acceptanceTab.criterion', null, "Acceptance item"),
            dataIndex: 'text',
            ellipsis: true,
            render: (value, record) => (
                <div className="assessment-list-name">
                    <Text ellipsis={{ showTooltip: true }}>{value || '—'}</Text>
                    {record.review_note ? <Text type="tertiary" size="small" className="assessment-ellipsis">{t('deepAssessments.acceptanceTab.reviewNoteInline', { note: truncateText(record.review_note, 80) }, "Review note: {{note}}")}</Text> : null}
                </div>
            )
        },
        {
            title: t('deepAssessments.status', null, "Status"),
            dataIndex: 'status',
            width: 165,
            render: (value, record) => (
                <Space spacing={4}>
                    <Tag color={ACCEPTANCE_COLOR[value] || 'grey'} shape="circle">{acceptanceText(t, value)}</Tag>
                    {record.source === 'agent' ? <Tag size="small" color="cyan">{t('deepAssessments.acceptanceTab.sourceAuto', null, "Auto")}</Tag> : null}
                    {record.source === 'manual' ? <Tag size="small" color="blue">{t('deepAssessments.acceptanceTab.sourceManual', null, "Manual")}</Tag> : null}
                </Space>
            )
        },
        {
            title: t('deepAssessments.facts', null, "Facts"),
            dataIndex: 'facts',
            width: 80,
            render: value => (value || []).length
        },
        {
            title: t('deepAssessments.acceptanceTab.receipt', null, "Receipt"),
            dataIndex: 'receipts',
            width: 80,
            render: value => (value || []).length
        },
        {
            title: t('common.actions', null, "Actions"),
            width: 110,
            render: (_, record) => (
                <Button size="small" theme="borderless" onClick={() => openRow(record)}>{t('deepAssessments.acceptanceTab.viewEvidence', null, "View evidence")}</Button>
            )
        }
    ];

    return (
        <div className="assessment-tab">
            <StatGrid metrics={metrics} columns={4} />
            <SectionCard
                title={t('deepAssessments.acceptance.title', null, "Acceptance evidence")}
                description={t('deepAssessments.acceptanceTab.description', null, "During the Agent execution and acceptance stages, observed facts and raw successful receipts are linked automatically; reviewers can check or adjust them at any time (manual saves are no longer overwritten automatically). When no model is available, it falls back to keyword suggestions, which require manual review.")}
                extra={(
                    <Space>
                        {canWrite ? (
                            <Button size="small" theme="light" onClick={autoLink} loading={autoLinking} disabled={autoLinking || resource.loading}>
                                {t('deepAssessments.acceptanceTab.autoLink', null, "Auto-link evidence")}
                            </Button>
                        ) : null}
                        <Button size="small" onClick={() => resource.reload()} loading={resource.loading}>{t('deepAssessments.refresh', null, "Refresh")}</Button>
                        <Button size="small" onClick={() => setSourcesOpen(true)}>{t('deepAssessments.acceptanceTab.browseSources', null, "Browse evidence sources")}</Button>
                    </Space>
                )}
            >
                <div className="assessment-toolbar">
                    <Space>
                        <Progress percent={percent} showInfo size="small" strokeWidth={8} style={{ width: 220 }} />
                        <Text type="tertiary">{t('deepAssessments.acceptanceTab.coverage', { percent }, "Evidence coverage {{percent}}%")}</Text>
                    </Space>
                    <Select
                        value={filter}
                        onChange={value => setFilter(value || '')}
                        optionList={STATUS_FILTERS.map(value => ({
                            value,
                            label: value ? `${acceptanceText(t, value)} · ${counts[value] || 0}` : `${t('deepAssessments.all', null, "All statuses")} · ${rows.length}`
                        }))}
                        style={{ width: 190 }}
                    />
                </div>
                <ErrorBanner error={resource.error} onRetry={() => resource.reload()} />
                <DataTable
                    columns={columns}
                    dataSource={visibleRows}
                    rowKey="number"
                    loading={resource.loading}
                    pagination={false}
                    scroll={{ x: 820 }}
                    onRow={record => ({ onClick: () => openRow(record), style: { cursor: 'pointer' } })}
                    emptyText={t('deepAssessments.acceptanceTab.empty', null, "No acceptance items match the filter.")}
                />
            </SectionCard>

            <CoverageLedger key={id} id={id} reloadToken={reloadToken} />

            <SourceBrowser visible={sourcesOpen} id={id} onCancel={closeSources} edit={edit}
                onEdit={(key, value) => setEdit(previous => ({ ...previous, [key]: value }))}
                onSave={saveMapping} saving={saving} saveError={saveError} />

            <Drawer
                visible={Boolean(row)}
                onCancel={() => openRow(null)}
                title={row ? t('deepAssessments.acceptanceTab.criterionNamed', { number: row.number }, "Acceptance item {{number}}") : t('deepAssessments.acceptanceTab.criterion', null, "Acceptance item")}
                width={720}
                closeOnEsc={!sourcesOpen}
                footer={null}
            >
                {row ? (
                    <div className="assessment-drawer">
                        <KeyValueList
                            columns={1}
                            items={[
                                { label: t('deepAssessments.criteria', null, "Acceptance criteria"), value: <Paragraph className="assessment-pre">{row.text || '—'}</Paragraph> },
                                { label: t('deepAssessments.status', null, "Status"), value: <Tag color={ACCEPTANCE_COLOR[row.status] || 'grey'}>{acceptanceText(t, row.status)}</Tag> },
                                { label: t('deepAssessments.acceptanceTab.linkedSource', null, "Linked source"), value: row.source === 'agent'
                                    ? t('deepAssessments.acceptanceTab.sourceAgent', null, "Auto-linked by Agent")
                                    : row.source === 'manual'
                                        ? t('deepAssessments.acceptanceTab.sourceManualLock', null, "Locked by manual review")
                                        : t('deepAssessments.acceptanceTab.sourceNone', null, "Not linked") },
                                { label: t('deepAssessments.acceptanceTab.reviewNote', null, "Review note"), value: row.review_note || '—' },
                                { label: t('deepAssessments.acceptanceTab.manualReview', null, "Manually flagged for review"), value: row.needs_review ? t('common.yes', null, "Yes") : t('common.no', null, "No") }
                            ]}
                        />
                        <section className="assessment-section">
                            <Text strong>{t('deepAssessments.acceptanceTab.linkedFacts', null, "Linked facts")}</Text>
                            <DataTable
                                columns={[
                                    { title: t('deepAssessments.facts', null, "Facts"), dataIndex: 'title', render: (value, record) => <Text ellipsis={{ showTooltip: true }}>{value || record.id}</Text> },
                                    { title: t('deepAssessments.status', null, "Status"), dataIndex: 'state', width: 120, render: value => stateText(t, value) },
                                    { title: t('deepAssessments.acceptanceTab.receiptRefs', null, "Receipt references"), dataIndex: 'receipt_ids', width: 100, render: value => (value || []).length }
                                ]}
                                dataSource={row.facts || []}
                                rowKey="id"
                                pagination={false}
                                size="small"
                                emptyText={t('deepAssessments.acceptanceTab.noLinkedFacts', null, "No linked facts.")}
                            />
                        </section>
                        <section className="assessment-section">
                            <Text strong>{t('deepAssessments.acceptanceTab.linkedReceipts', null, "Linked receipts")}</Text>
                            <DataTable
                                columns={[
                                    { title: t('deepAssessments.acceptanceTab.receipt', null, "Receipt"), dataIndex: 'title', render: (value, record) => <Text ellipsis={{ showTooltip: true }}>{value || record.id}</Text> },
                                    { title: t('deepAssessments.status', null, "Status"), dataIndex: 'state', width: 120, render: value => stateText(t, value) },
                                    { title: t('deepAssessments.acceptanceTab.sourceStep', null, "Source intent"), dataIndex: 'step_id', width: 140 }
                                ]}
                                dataSource={row.receipts || []}
                                rowKey="id"
                                pagination={false}
                                size="small"
                                emptyText={t('deepAssessments.acceptanceTab.noLinkedReceipts', null, "No linked receipts.")}
                            />
                        </section>
                        <Space>
                            {canWrite && <Button size="small" theme="solid" onClick={startEdit}>{t('deepAssessments.acceptanceTab.editMapping', null, "Edit evidence links")}</Button>}
                            <Button size="small" onClick={loadPath} loading={pathLoading}>{t('deepAssessments.acceptanceTab.loadPath', null, "Load local evidence graph")}</Button>
                            <Button size="small" theme="borderless" onClick={() => setSourcesOpen(true)}>{t('deepAssessments.acceptanceTab.browseSources', null, "Browse evidence sources")}</Button>
                        </Space>
                        {pathView ? (
                            <section className="assessment-section">
                                <Text strong>{t('deepAssessments.acceptanceTab.pathTitle', { title: pathView.title || pathView.root }, "Evidence path · {{title}}")}</Text>
                                <div className="assessment-path-list">
                                    {(pathView.nodes || []).map(item => (
                                        <div key={item.id} className="assessment-path-node">
                                            <Tag size="small">{item.kind}</Tag>
                                            <Text ellipsis={{ showTooltip: true }}>{item.title || item.id}</Text>
                                        </div>
                                    ))}
                                </div>
                                <JsonViewer title={t('deepAssessments.graphPanel.evidencePathRaw', null, "Raw evidence path")} value={pathView} collapsed />
                            </section>
                        ) : null}
                    </div>
                ) : null}
            </Drawer>
        </div>
    );
}
