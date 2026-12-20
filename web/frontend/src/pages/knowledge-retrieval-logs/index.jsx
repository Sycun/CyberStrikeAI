import { useState } from 'react';
import { Button, Input, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { IconDelete, IconRefresh, IconSearch } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { useResource } from '../../components/hooks';
import { DataTable, ErrorBanner, JsonViewer, KeyValueList, PageHeader, SectionCard, confirmAction, toastError, toastSuccess, Drawer } from '../../components/ui';
import { formatDateTime } from '../../lib/format';

const { Text } = Typography;

export default function KnowledgeRetrievalLogsPage() {
    const t = useT();
    const { hasPermission } = useAuth();
    const canDelete = hasPermission('knowledge:delete');
    const [conversationId, setConversationId] = useState('');
    const [limit, setLimit] = useState(50);
    const [detail, setDetail] = useState(null);

    const logs = useResource(
        () => api.get('/knowledge/retrieval-logs', { conversationId: conversationId || undefined, limit }),
        [conversationId, limit]
    );
    const rows = Array.isArray(logs.data?.logs) ? logs.data.logs : [];

    const remove = row => confirmAction({
        title: t('retrievalLogs.deleteConfirm'),
        content: row.query || row.id,
        onOk: async () => {
            await api.del(`/knowledge/retrieval-logs/${encodeURIComponent(row.id)}`);
            toastSuccess(t('common.deleted'));
            logs.reload();
        }
    });

    const columns = [
        {
            title: t('retrievalLogs.query'), dataIndex: 'query', render: (value, record) => (
                <button type="button" className="link-button" onClick={() => setDetail(record)} style={{ background: 'none', border: 'none', padding: 0, cursor: 'pointer', textAlign: 'start', color: 'var(--semi-color-primary)' }}>
                    {value || t('retrievalLogs.noQuery')}
                </button>
            )
        },
        { title: t('retrievalLogs.riskType'), dataIndex: 'riskType', width: 140, render: value => (value ? <Tag size="small">{value}</Tag> : '—') },
        {
            title: t('retrievalLogs.retrievedItems'), dataIndex: 'retrievedItems', width: 160,
            render: value => <Text type="tertiary">{Array.isArray(value) ? value.length : 0}</Text>
        },
        { title: t('common.conversation'), dataIndex: 'conversationId', width: 200, render: value => <Text type="tertiary" ellipsis={{ showTooltip: true }}>{value || '—'}</Text> },
        { title: t('common.time'), dataIndex: 'createdAt', width: 180, render: value => formatDateTime(value) },
        {
            title: t('common.actions'), width: 110, render: (_, record) => (
                <Space>
                    <Button size="small" theme="borderless" onClick={() => setDetail(record)}>{t('common.details')}</Button>
                    {canDelete && <Button size="small" aria-label={t('common.delete')} theme="borderless" type="danger" icon={<IconDelete />} onClick={() => remove(record)} />}
                </Space>
            )
        }
    ];

    return (
        <div>
            <PageHeader
                title={t('nav.knowledgeRetrievalLogs', null, "Retrieval history")}
                description={t('retrievalLogs.description')}
                extra={<Button icon={<IconRefresh />} onClick={() => logs.reload()} loading={logs.loading}>{t('common.refresh')}</Button>}
            />
            <SectionCard title={t('retrievalLogs.records', { count: rows.length })}>
                <ErrorBanner error={logs.error} onRetry={() => logs.reload()} />
                <DataTable
                    columns={columns}
                    dataSource={rows}
                    rowKey="id"
                    loading={logs.loading}
                    pagination={false}
                    toolbar={(
                        <Space>
                            <Input
                                prefix={<IconSearch />}
                                placeholder={t('retrievalLogs.filterByConversation')}
                                value={conversationId}
                                onChange={setConversationId}
                                style={{ width: 260 }}
                            />
                            <Input
                                placeholder={t('retrievalLogs.limit')}
                                value={String(limit)}
                                onChange={value => setLimit(Math.min(Math.max(Number(value) || 50, 1), 500))}
                                style={{ width: 130 }}
                                aria-label={t('retrievalLogs.limit')}
                                suffix={<Text type="tertiary">{t('retrievalLogs.itemsUnit')}</Text>}
                            />
                        </Space>
                    )}
                />
            </SectionCard>
            <Drawer title={t('retrievalLogs.detailsTitle')} visible={Boolean(detail)} onCancel={() => setDetail(null)} width={560}>
                {detail && (
                    <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                        <KeyValueList items={[
                            { label: t('retrievalLogs.id'), value: detail.id },
                            { label: t('retrievalLogs.query'), value: detail.query || t('retrievalLogs.noQuery') },
                            { label: t('retrievalLogs.riskType'), value: detail.riskType || '—' },
                            { label: t('retrievalLogs.conversationId'), value: detail.conversationId || '—' },
                            { label: t('retrievalLogs.messageId'), value: detail.messageId || '—' },
                            { label: t('common.time'), value: formatDateTime(detail.createdAt) }
                        ]} />
                        <JsonViewer value={detail.retrievedItems || []} title={t('retrievalLogs.retrievedItems')} />
                    </div>
                )}
            </Drawer>
        </div>
    );
}
