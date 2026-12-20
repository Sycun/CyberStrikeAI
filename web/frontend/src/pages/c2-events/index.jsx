/**
 * C2 event audit: filter by level/category/session/time range, 5-second polling, and batch delete.
 */
import { useMemo, useState } from 'react';
import { Button, Input, Select, SideSheet, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { IconRefresh } from '@douyinfe/semi-icons';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { useInterval, useResource } from '../../components/hooks';
import {
    PageHeader, SectionCard, StatGrid, DataTable, ErrorBanner, JsonViewer,
    confirmAction, toastError, toastSuccess
} from '../../components/ui';
import { formatDateTime } from '../../lib/format';
import * as c2 from '../c2-sessions/components/c2-api';
import {
    EVENT_LEVEL_COLOR, TimePresetBar, TimeText, eventCategoryOptions, eventLevelOptions, presetToSince
} from '../c2-sessions/components/c2-shared';
import './page.css';

const { Text } = Typography;

export default function C2EventsPage() {
    const t = useT();
    const { hasPermission } = useAuth();
    const canDelete = hasPermission('c2:delete') || hasPermission('c2:write');

    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [level, setLevel] = useState('');
    const [category, setCategory] = useState('');
    const [preset, setPreset] = useState('24h');
    const [sessionInput, setSessionInput] = useState('');
    const [sessionFilter, setSessionFilter] = useState('');
    const [selectedKeys, setSelectedKeys] = useState([]);
    const [detail, setDetail] = useState(null);

    const query = useMemo(() => ({
        page,
        page_size: pageSize,
        level: level || undefined,
        category: category || undefined,
        session_id: sessionFilter || undefined,
        since: presetToSince(preset) || undefined
    }), [page, pageSize, level, category, sessionFilter, preset]);

    const { data, loading, error, reload } = useResource(() => c2.listEvents(query), [query]);
    const events = Array.isArray(data?.events) ? data.events : [];
    const total = Number(data?.total ?? events.length);
    const counts = data?.level_counts || {};

    useInterval(() => reload({ silent: true }), 5000);

    const applyFilters = () => {
        setSessionFilter(sessionInput.trim());
        setPage(1);
        setSelectedKeys([]);
    };

    const resetFilters = () => {
        setLevel('');
        setCategory('');
        setPreset('24h');
        setSessionInput('');
        setSessionFilter('');
        setPage(1);
        setSelectedKeys([]);
    };

    const metrics = [
        { id: 'total', label: t('c2.events.statTotal', null, "Filtered"), value: total },
        { id: 'info', label: t('c2.events.info', null, "Info"), value: counts.info || 0 },
        { id: 'warn', label: t('c2.events.warn', null, "Warning"), value: counts.warn || 0, tone: 'warning' },
        { id: 'critical', label: t('c2.events.critical', null, "Critical"), value: counts.critical || 0, tone: 'danger' }
    ];

    const remove = ids => {
        confirmAction({
            title: t('c2.events.batchDelete', null, "Delete selected"),
            content: ids.length > 1
                ? t('c2.events.confirmBatchDelete', null, "Delete {{n}} selected event(s)? This cannot be undone.").replace('{{n}}', String(ids.length))
                : t('c2.events.confirmDeleteOne', null, "Delete this event? This cannot be undone."),
            onOk: async () => {
                try {
                    const result = await c2.deleteEvents(ids);
                    toastSuccess(t('c2.events.toastDeleted', null, "Deleted {{n}} event(s)").replace('{{n}}', String(result?.deleted ?? ids.length)));
                    setSelectedKeys(current => current.filter(key => !ids.includes(key)));
                    reload();
                } catch (err) {
                    toastError(err);
                }
            }
        });
    };

    const columns = [
        {
            title: t('c2.events.level', null, "Level"),
            dataIndex: 'level',
            width: 90,
            render: value => <Tag size="small" color={EVENT_LEVEL_COLOR[value] || 'grey'}>{t(`c2.events.${value || 'info'}`, null, value || '—')}</Tag>
        },
        { title: t('c2.events.category', null, "Category"), dataIndex: 'category', width: 110 },
        {
            title: t('c2.events.message', null, "Message"),
            dataIndex: 'message',
            render: (value, record) => (
                <button type="button" className="c2-event-message" onClick={() => setDetail(record)} title={value}>
                    {value || '—'}
                </button>
            )
        },
        {
            title: t('c2.events.colSession', null, "Session"),
            dataIndex: 'sessionId',
            width: 150,
            render: value => <span className="c2-mono">{value || '—'}</span>
        },
        {
            title: t('c2.events.colTask', null, "Task"),
            dataIndex: 'taskId',
            width: 150,
            render: value => <span className="c2-mono">{value || '—'}</span>
        },
        { title: t('c2.events.time', null, "Time"), dataIndex: 'createdAt', width: 130, render: value => <TimeText value={value} /> },
        {
            title: t('c2.tasks.colActions', null, "Actions"),
            dataIndex: 'actions',
            width: 130,
            render: (_, record) => (
                <Space spacing={4}>
                    <Button size="small" theme="borderless" onClick={() => setDetail(record)}>{t('c2.events.view', null, "View")}</Button>
                    <Button size="small" theme="borderless" type="danger" disabled={!canDelete} onClick={() => remove([record.id])}>
                        {t('c2.events.deleteOne', null, "Delete")}
                    </Button>
                </Space>
            )
        }
    ];

    return (
        <div className="c2-page" id="page-c2-events">
            <PageHeader
                title={t('c2.events.title', null, "Event Audit")}
                description={t('c2.events.pageDesc', null, "Audit trail for listener, session, task and OPSEC events, refreshed automatically every 5 seconds")}
                extra={[
                    <Button key="refresh" icon={<IconRefresh />} onClick={() => reload()} loading={loading}>{t('c2.events.refresh', null, "Refresh")}</Button>,
                    <Button
                        key="delete"
                        type="danger"
                        disabled={!canDelete || !selectedKeys.length}
                        onClick={() => remove(selectedKeys)}
                    >
                        {t('c2.events.batchDelete', null, "Delete selected")}
                    </Button>
                ]}
            />

            <StatGrid metrics={metrics} columns={4} />
            <ErrorBanner error={error} onRetry={() => reload()} />

            <SectionCard
                title={t('c2.events.filterTitle', null, "Filter")}
                extra={<TimePresetBar value={preset} onChange={value => { setPreset(value); setPage(1); }} ns="events" />}
            >
                <div className="c2-toolbar-fields">
                    <div className="c2-field">
                        <span className="c2-field-label">{t('c2.events.level', null, "Level")}</span>
                        <Select
                            value={level}
                            onChange={value => { setLevel(value || ''); setPage(1); }}
                            style={{ width: 150 }}
                            optionList={[{ value: '', label: t('c2.events.filterAllLevels', null, "All levels") }, ...eventLevelOptions(t)]}
                        />
                    </div>
                    <div className="c2-field">
                        <span className="c2-field-label">{t('c2.events.category', null, "Category")}</span>
                        <Select
                            value={category}
                            onChange={value => { setCategory(value || ''); setPage(1); }}
                            style={{ width: 150 }}
                            optionList={[{ value: '', label: t('c2.events.filterAllCategories', null, "All categories") }, ...eventCategoryOptions(t)]}
                        />
                    </div>
                    <div className="c2-field">
                        <span className="c2-field-label">{t('c2.events.filterSession', null, "Session ID")}</span>
                        <Input
                            value={sessionInput}
                            onChange={setSessionInput}
                            onEnterPress={applyFilters}
                            placeholder={t('c2.events.filterSessionPlaceholder', null, 's_xxxxxxxx')}
                            style={{ width: 190 }}
                        />
                    </div>
                    <Space spacing={8}>
                        <Button theme="solid" type="primary" onClick={applyFilters}>{t('c2.events.applyFilters', null, "Apply filters")}</Button>
                        <Button onClick={resetFilters}>{t('c2.events.resetFilters', null, "Reset")}</Button>
                    </Space>
                </div>
            </SectionCard>

            <SectionCard title={t('c2.events.listTitle', null, "Event list")}>
                <DataTable
                    columns={columns}
                    dataSource={events}
                    rowKey="id"
                    loading={loading}
                    onRefresh={() => reload()}
                    rowSelection={{
                        selectedRowKeys: selectedKeys,
                        onChange: keys => setSelectedKeys(keys)
                    }}
                    pagination={{
                        currentPage: page,
                        pageSize,
                        total,
                        onPageChange: next => setPage(next),
                        onPageSizeChange: size => { setPageSize(size); setPage(1); }
                    }}
                    emptyText={t('c2.events.empty', null, "No events yet")}
                />
            </SectionCard>

            <SideSheet
                visible={Boolean(detail)}
                title={t('c2.events.detailTitle', null, "Event details")}
                width={560}
                onCancel={() => setDetail(null)}
            >
                {detail && (
                    <div className="c2-event-detail">
                        <div className="c2-event-detail-head">
                            <Tag size="small" color={EVENT_LEVEL_COLOR[detail.level] || 'grey'}>{detail.level}</Tag>
                            <Tag size="small">{detail.category}</Tag>
                            <Text type="tertiary" size="small">{formatDateTime(detail.createdAt)}</Text>
                        </div>
                        <Text>{detail.message}</Text>
                        <div className="c2-field-label">{t('c2.events.colId', null, "Event ID")}</div>
                        <Text className="c2-mono" copyable={{ text: detail.id }}>{detail.id}</Text>
                        {detail.sessionId && (
                            <>
                                <div className="c2-field-label">{t('c2.events.colSession', null, "Session")}</div>
                                <Text className="c2-mono">{detail.sessionId}</Text>
                            </>
                        )}
                        {detail.data && Object.keys(detail.data).length > 0 && (
                            <>
                                <div className="c2-field-label">{t('c2.events.detailData', null, "Additional data")}</div>
                                <JsonViewer value={detail.data} />
                            </>
                        )}
                    </div>
                )}
            </SideSheet>
        </div>
    );
}
