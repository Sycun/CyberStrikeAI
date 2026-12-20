/** Assets: shared assets linked to this assessment, observation coverage, and manual linking. */
import { useEffect, useMemo, useState } from 'react';
import { Button, Input, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { IconPlus, IconSearch } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { useAuth } from '../../lib/auth';
import { useDebounced, useInterval, useResource } from '../../components/hooks';
import { SectionCard, StatGrid, DataTable, ErrorBanner, KeyValueList, JsonViewer, toastError, toastSuccess, Drawer } from '../../components/ui';
import { formatDateTime } from '../../lib/format';
import { PERM_WRITE } from './labels';
import SurfaceItems from './SurfaceItems';
import TaskCredentialsCard from './TaskCredentialsCard';
import AssetDag from './AssetDag';

const { Text } = Typography;

function AssetPicker({ visible, task, onCancel, onSaved }) {
    const t = useT();
    const [query, setQuery] = useState('');
    const [page, setPage] = useState(1);
    const [selected, setSelected] = useState([]);
    const [saving, setSaving] = useState(false);
    const debounced = useDebounced(query, 300);

    useEffect(() => {
        if (!visible) return;
        setQuery('');
        setPage(1);
        setSelected([]);
    }, [visible]);

    useEffect(() => { setPage(1); }, [debounced]);

    const resource = useResource(
        () => api.get('/assets', { page, page_size: 10, q: debounced, project_id: task?.project_id || '' }),
        [page, debounced, task?.project_id, visible],
        { skip: !visible }
    );
    const assets = resource.data?.assets || [];

    const columns = [
        {
            title: t('deepAssessments.assetsTab.asset', null, "Asset"),
            dataIndex: 'host',
            render: (value, record) => (
                <div className="assessment-list-name">
                    <Text strong>{value || record.ip || record.domain || record.id}</Text>
                    <Text type="tertiary" size="small">
                        {[record.ip, record.port ? `:${record.port}` : '', record.protocol].filter(Boolean).join(' ')}
                    </Text>
                </div>
            )
        },
        {
            title: t('deepAssessments.assetsTab.project', null, "Project"),
            dataIndex: 'project_name',
            width: 160,
            render: value => value || '—'
        },
        {
            title: t('common.status', null, "Status"),
            dataIndex: 'status',
            width: 90,
            render: value => value || '—'
        }
    ];

    const submit = async () => {
        if (!selected.length) return;
        setSaving(true);
        try {
            await api.post(`/deep-assessments/${task.id}/assets`, { asset_ids: selected });
            toastSuccess(t('deepAssessments.assetsTab.linked', null, "Assets linked"));
            onSaved?.();
        } catch (error) {
            toastError(error, t('deepAssessments.assetsTab.linkFailed', null, "Failed to link assets"));
        } finally {
            setSaving(false);
        }
    };

    return (
        <Drawer
            visible={visible}
            title={t('deepAssessments.assetsTab.pickerTitle', null, "Link shared assets")}
            aria-label={t('deepAssessments.assetsTab.pickerTitle', null, "Link shared assets")}
            onCancel={onCancel}
            width={760}
            closable={!saving}
            closeOnEsc={!saving}
            maskClosable={!saving}
            footer={(
                <div className="assessment-form-actions">
                    <Button onClick={onCancel} disabled={saving}>{t('common.cancel', null, "Cancel")}</Button>
                    <Button theme="solid" onClick={submit} loading={saving} disabled={!selected.length || saving}>
                        {selected.length
                            ? t('deepAssessments.assetsTab.linkSelected', { count: selected.length }, "Link {{count}} items")
                            : t('deepAssessments.assetsTab.linkAction', null, "Link")}
                    </Button>
                </div>
            )}
        >
            <div className="assessment-toolbar">
                <Input
                    prefix={<IconSearch />}
                    value={query}
                    onChange={setQuery}
                    placeholder={t('deepAssessments.assetsTab.searchPlaceholder', null, "Search by address, IP, or domain")}
                    style={{ width: 280 }}
                    showClear
                />
                <Text type="tertiary">{t('deepAssessments.assetsTab.pickerHint', null, "Only shows assets readable by the current account that belong to the same project as the assessment.")}</Text>
            </div>
            <ErrorBanner error={resource.error} onRetry={() => resource.reload()} />
            <DataTable
                columns={columns}
                dataSource={assets}
                rowKey="id"
                loading={resource.loading}
                pagination={false}
                rowSelection={{
                    selectedRowKeys: selected,
                    onChange: keys => setSelected((keys || []).map(String))
                }}
                emptyText={t('deepAssessments.assetsTab.pickerEmpty', null, "No matching assets. Register them in the asset library first.")}
            />
            <div className="assessment-pager">
                <Space>
                    <Button size="small" disabled={page <= 1} onClick={() => setPage(value => Math.max(1, value - 1))}>
                        {t('deepAssessments.previous', null, "Previous")}
                    </Button>
                    <Text type="tertiary">{t('deepAssessments.page', { number: page }, "Page {{number}}")}</Text>
                    <Button size="small" disabled={!resource.data?.total_pages || page >= resource.data.total_pages} onClick={() => setPage(value => value + 1)}>
                        {t('deepAssessments.next', null, "Next")}
                    </Button>
                </Space>
            </div>
        </Drawer>
    );
}

function LinkedEndpoints({ taskId, assetId }) {
    const t = useT();
    const resource = useResource(
        () => api.get(`/deep-assessments/${taskId}/assets`, { asset_id: assetId }),
        [taskId, assetId],
        { skip: !assetId }
    );
    const endpoints = resource.data?.endpoints || [];
    if (resource.loading && !resource.data) return <Text type="tertiary">{t('deepAssessments.assetsTab.loadingEndpoints', null, "Loading endpoints…")}</Text>;
    if (!endpoints.length) {
        return <Text type="tertiary">{t('deepAssessments.assetsTab.noEndpoints', null, "This service has no endpoints in the asset library yet. Paths discovered during the task will appear here.")}</Text>;
    }
    return (
        <div>
            <Text strong>{t('deepAssessments.exploration.endpoint', null, "Endpoint")}</Text>
            {endpoints.map(endpoint => (
                <div key={endpoint.id}><Text>{endpoint.method} {endpoint.path}</Text></div>
            ))}
        </div>
    );
}

const LIVE_ASSESSMENT = new Set(['running', 'recovering', 'waiting_progress', 'waiting_retry', 'pausing', 'cancelling']);

export default function AssetsTab({ id, task, observation, reloadToken }) {
    const t = useT();
    const { hasPermission } = useAuth();
    const [display, setDisplay] = useState('graph');
    const [offset, setOffset] = useState(0);
    const [pickerOpen, setPickerOpen] = useState(false);
    const [selected, setSelected] = useState(null);

    const pageKey = JSON.stringify([id, offset, observation]);
    const resource = useResource(
        async () => ({pageKey, graph:await api.get(`/deep-assessments/${id}/assets`, { offset, observation })}),
        [id, offset, observation, reloadToken]
    );
    useInterval(() => {
        if (document.hidden) return;
        resource.reload({ silent: true });
    }, LIVE_ASSESSMENT.has(task?.status) ? 10000 : 0);
    const graph = resource.data?.pageKey === pageKey ? resource.data.graph : null;
    const assets = graph?.assets || [];
    const coverage = graph?.coverage || {};
    const linked = coverage.linked ?? graph?.total ?? 0;
    const observed = coverage.with_observed_evidence ?? 0;
    const percent = linked ? Math.round((observed / linked) * 100) : 0;

    const canWrite = hasPermission(PERM_WRITE);

    const metrics = useMemo(() => [
        { id: 'linked', label: t('deepAssessments.assetsTab.linkedAssets', null, "Linked assets"), value: linked },
        { id: 'observed', label: t('deepAssessments.exploration.coverageObserved', null, "With observed evidence"), value: observed },
        { id: 'coverage', label: t('deepAssessments.assetsTab.coverageRate', null, "Observation coverage"), value: `${percent}%`, detail: t('deepAssessments.assetsTab.coverageDetail', null, "Counts only linked assets readable by the current account") },
        { id: 'nodes', label: t('deepAssessments.attackSurfaceGraphNodes', null, "Attack surface graph nodes"), value: graph?.nodes?.length ?? 0 }
    ], [t, linked, observed, percent, graph?.nodes?.length]);

    const columns = [
        {
            title: t('deepAssessments.assetsTab.asset', null, "Asset"),
            dataIndex: 'host',
            render: (value, record) => (
                <div className="assessment-list-name">
                    <Text strong>{value || record.ip || record.domain || record.id}</Text>
                    <Text type="tertiary" size="small">{[record.ip, record.domain].filter(Boolean).join(' · ') || record.id}</Text>
                </div>
            )
        },
        {
            title: t('deepAssessments.assetsTab.project', null, "Project"),
            dataIndex: 'project_name',
            width: 160,
            render: value => value || '—'
        },
        {
            title: t('deepAssessments.assetsTab.portProtocol', null, "Port / Protocol"),
            width: 130,
            render: (_, record) => [record.port || null, record.protocol || null].filter(Boolean).join(' / ') || '—'
        },
        {
            title: t('common.status', null, "Status"),
            dataIndex: 'status',
            width: 100,
            render: value => value ? <Tag size="small">{value}</Tag> : '—'
        },
        {
            title: t('deepAssessments.assetsTab.risk', null, "Risk"),
            dataIndex: 'risk_level',
            width: 90,
            render: value => value || '—'
        },
        {
            title: t('deepAssessments.exploration.lastSeen', null, "Last seen"),
            dataIndex: 'last_seen_at',
            width: 170,
            render: value => formatDateTime(value)
        }
    ];

    return (
        <div className="assessment-tab">
            <StatGrid metrics={metrics} columns={4} />
            <SectionCard
                title={t('deepAssessments.attackSurfaceGraph', null, "Attack surface graph")}
                description={t('deepAssessments.assetsTab.description', null, "These are the same records as the asset library. Project assets and in-scope services and endpoints newly discovered by the task appear automatically. Observation coverage counts only assets that already have facts.")}
                extra={(
                    <Space>
                        <Button
                            icon={<IconPlus />}
                            size="small"
                            disabled={!canWrite || task?.archived}
                            onClick={() => setPickerOpen(true)}
                        >
                            {t('deepAssessments.assetsTab.addFromLibrary', null, "Add from asset library")}
                        </Button>
                        <Button size="small" onClick={() => resource.reload()} loading={resource.loading}>{t('deepAssessments.refresh', null, "Refresh")}</Button>
                    </Space>
                )}
            >
                <ErrorBanner error={resource.error} onRetry={() => resource.reload()} />
                <div className="lineage-toolbar" role="group" aria-label={t('deepAssessments.assetsTab.viewAria', null, "Asset view")}>
                    <Button size="small" aria-pressed={display === 'graph'} theme={display === 'graph' ? 'solid' : 'light'} onClick={() => setDisplay('graph')}>{t('deepAssessments.graphView.lineage', null, "Relationship diagram")}</Button>
                    <Button size="small" aria-pressed={display === 'table'} theme={display === 'table' ? 'solid' : 'light'} onClick={() => setDisplay('table')}>{t('deepAssessments.assetsTab.tableView', null, "Asset details")}</Button>
                </div>
                {display === 'graph' ? (graph ? <AssetDag key={pageKey} graph={graph} onAsset={setSelected} /> :
                    resource.loading && <Text type="tertiary">{t('deepAssessments.assetsTab.loadingGraph', null, "Loading asset relationships…")}</Text>) : <DataTable
                    columns={columns}
                    dataSource={assets}
                    rowKey="id"
                    loading={resource.loading}
                    pagination={false}
                    onRow={record => ({ onClick: () => setSelected(record), style: { cursor: 'pointer' } })}
                    emptyText={t('deepAssessments.assetsTab.empty', null, "No assets from the asset library are included in this assessment yet. Linking a project automatically brings in its assets.")}
                />}
                <div className="assessment-pager">
                    <Space>
                        <Button size="small" disabled={offset === 0} onClick={() => setOffset(value => Math.max(0, value - 20))}>
                            {t('deepAssessments.previous', null, "Previous")}
                        </Button>
                        <Text type="tertiary">{t('deepAssessments.assetsTab.totalCount', { count: graph?.total ?? 0 }, "{{count}} items in total")}</Text>
                        <Button size="small" disabled={!graph?.has_more} onClick={() => setOffset(value => value + 20)}>
                            {t('deepAssessments.next', null, "Next")}
                        </Button>
                    </Space>
                </div>
            </SectionCard>

            <SurfaceItems id={id} canWrite={canWrite && !task?.archived} reloadToken={reloadToken} />
            <TaskCredentialsCard id={id} canWrite={canWrite && !task?.archived} reloadToken={reloadToken} />
            <AssetPicker
                visible={pickerOpen}
                task={task}
                onCancel={() => setPickerOpen(false)}
                onSaved={() => { setPickerOpen(false); resource.reload(); }}
            />

            <Drawer
                visible={Boolean(selected)}
                onCancel={() => setSelected(null)}
                title={t('assets.detailTitle', null, "Asset details")}
                width={560}
                footer={null}
            >
                {selected ? (
                    <div className="assessment-drawer">
                        <KeyValueList
                            columns={2}
                            items={[
                                { label: t('deepAssessments.assetsTab.asset', null, "Asset"), value: selected.host || selected.ip || selected.id },
                                { label: 'ID', value: selected.id },
                                { label: 'IP', value: selected.ip || '—' },
                                { label: t('deepAssessments.exploration.domain', null, "Domain"), value: selected.domain || '—' },
                                { label: t('deepAssessments.exploration.port', null, "Port"), value: selected.port || '—' },
                                { label: t('deepAssessments.exploration.protocol', null, "Protocol"), value: selected.protocol || '—' },
                                { label: t('deepAssessments.assetsTab.project', null, "Project"), value: selected.project_name || '—' },
                                { label: t('common.status', null, "Status"), value: selected.status || '—' },
                                { label: t('deepAssessments.assetsTab.risk', null, "Risk"), value: selected.risk_level || '—' },
                                { label: t('deepAssessments.exploration.lastSeen', null, "Last seen"), value: formatDateTime(selected.last_seen_at) }
                            ]}
                        />
                        <LinkedEndpoints taskId={id} assetId={selected.id} />
                        <JsonViewer title={t('deepAssessments.assetsTab.rawRecord', null, "Raw asset record")} value={selected} collapsed />
                    </div>
                ) : null}
            </Drawer>
        </div>
    );
}
