/** Facts: observed / inferred records, including raw receipt references. */
import { useEffect, useState } from 'react';
import { Button, Select, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { useResource } from '../../components/hooks';
import { SectionCard, DataTable, ErrorBanner, KeyValueList, JsonViewer, Drawer } from '../../components/ui';
import { formatDateTime } from '../../lib/format';
import { CONFIDENCE_COLOR, confidenceText, truncateText } from './labels';

const { Text, Paragraph } = Typography;

export default function FactsTab({ id, reloadToken }) {
    const t = useT();
    const [confidence, setConfidence] = useState('');
    const [offset, setOffset] = useState(0);
    const [selected, setSelected] = useState(null);

    useEffect(() => { setOffset(0); }, [confidence]);

    const resource = useResource(
        () => api.get(`/deep-assessments/${id}/facts`, { confidence, offset }),
        [id, confidence, offset, reloadToken]
    );
    const data = resource.data;
    const facts = data?.facts || [];

    const columns = [
        {
            title: t('projects.confidence', null, "Confidence"),
            dataIndex: 'confidence',
            width: 110,
            render: value => <Tag color={CONFIDENCE_COLOR[value] || 'grey'} shape="circle">{confidenceText(t, value)}</Tag>
        },
        {
            title: t('evidence.colSummary', null, "Summary"),
            dataIndex: 'summary',
            ellipsis: true,
            render: (value, record) => (
                <div className="assessment-list-name">
                    <Text ellipsis={{ showTooltip: true }}>{value || record.id}</Text>
                    {record.body ? <Text type="tertiary" size="small" className="assessment-ellipsis">{truncateText(record.body, 140)}</Text> : null}
                </div>
            )
        },
        {
            title: t('deepAssessments.acceptanceTab.sourceStep', null, "Source intent"),
            dataIndex: 'step_id',
            width: 140,
            ellipsis: true,
            render: value => value || '—'
        },
        {
            title: t('deepAssessments.assets', null, "Linked assets"),
            dataIndex: 'asset_ids',
            width: 140,
            ellipsis: true,
            render: value => (value || []).length ? <Text ellipsis={{ showTooltip: true }}>{value.join(', ')}</Text> : '—'
        },
        {
            title: t('deepAssessments.evidence', null, "Execution receipts"),
            dataIndex: 'evidence',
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
        <div className="assessment-tab">
            <SectionCard
                title={t('deepAssessments.facts', null, "Facts")}
                description={t('deepAssessments.factsTab.description', null, "observed means backed by a raw successful receipt; inferred is only an inference, not evidence.")}
                extra={<Button size="small" onClick={() => resource.reload()} loading={resource.loading}>{t('deepAssessments.refresh', null, "Refresh")}</Button>}
            >
                <div className="assessment-toolbar">
                    <Select
                        value={confidence}
                        onChange={value => setConfidence(value || '')}
                        optionList={[
                            { value: '', label: t('deepAssessments.all', null, "All statuses") },
                            { value: 'observed', label: confidenceText(t, 'observed') },
                            { value: 'inferred', label: confidenceText(t, 'inferred') }
                        ]}
                        style={{ width: 160 }}
                    />
                </div>
                <ErrorBanner error={resource.error} onRetry={() => resource.reload()} />
                <DataTable
                    columns={columns}
                    dataSource={facts}
                    rowKey="id"
                    loading={resource.loading}
                    pagination={false}
                    scroll={{ x: 960 }}
                    onRow={record => ({
                        onClick: () => setSelected(record),
                        style: { cursor: 'pointer' }
                    })}
                    emptyText={t('deepAssessments.noFacts', null, "No facts recorded.")}
                />
                <div className="assessment-pager">
                    <Space>
                        <Button size="small" disabled={offset === 0} onClick={() => setOffset(value => Math.max(0, value - 20))}>
                            {t('deepAssessments.previous', null, "Previous")}
                        </Button>
                        <Text type="tertiary">{facts.length ? `${offset + 1} - ${offset + facts.length}` : '0'}</Text>
                        <Button size="small" disabled={!data?.has_more} onClick={() => setOffset(value => value + 20)}>
                            {t('deepAssessments.next', null, "Next")}
                        </Button>
                    </Space>
                </div>
            </SectionCard>

            <Drawer
                visible={Boolean(selected)}
                onCancel={() => setSelected(null)}
                title={t('projects.factDetails', null, "Fact details")}
                width={620}
                footer={null}
            >
                {selected ? (
                    <div className="assessment-drawer">
                        <KeyValueList
                            columns={2}
                            items={[
                                { label: t('projects.confidence', null, "Confidence"), value: <Tag color={CONFIDENCE_COLOR[selected.confidence] || 'grey'}>{confidenceText(t, selected.confidence)}</Tag> },
                                { label: t('deepAssessments.evidenceTab.factId', null, "Fact ID"), value: selected.id },
                                { label: t('deepAssessments.acceptanceTab.sourceStep', null, "Source intent"), value: selected.step_id || '—' },
                                { label: t('common.time', null, "Time"), value: formatDateTime(selected.created_at) },
                                { label: t('deepAssessments.assets', null, "Linked assets"), value: (selected.asset_ids || []).join(', ') || '—' },
                                { label: t('deepAssessments.evidence', null, "Execution receipts"), value: (selected.evidence || []).join(', ') || '—' },
                                { label: t('deepAssessments.intentSources', null, "Source nodes"), value: (selected.source_ids || []).join(', ') || '—' }
                            ]}
                        />
                        <section className="assessment-section">
                            <Text strong>{t('evidence.colSummary', null, "Summary")}</Text>
                            <Paragraph className="assessment-pre">{selected.summary || '—'}</Paragraph>
                        </section>
                        <section className="assessment-section">
                            <Text strong>{t('evidence.bodyLabel', null, "Body")}</Text>
                            <Paragraph className="assessment-pre">{selected.body || '—'}</Paragraph>
                        </section>
                        <JsonViewer title={t('deepAssessments.factsTab.rawRecord', null, "Raw record")} value={selected} collapsed />
                    </div>
                ) : null}
            </Drawer>
        </div>
    );
}
