/** Asset library: filters, pagination, inline actions, details, create/edit, bulk actions, import, merge, project binding, and export. */
import { useEffect, useMemo, useRef, useState } from 'react';
import { useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { Banner, Button, Space, Typography } from '@douyinfe/semi-ui';
import { IconBolt, IconPlus, IconRefresh, IconCloudUploadStroked } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { formatProjectOptionLabel } from '../../lib/project-options';
import { useDebounced, useResource } from '../../components/hooks';
import {
    ErrorBanner, PageHeader, SectionCard, confirmAction, toastError, toastSuccess, toastWarning
} from '../../components/ui';
import SavedViews from './components/SavedViews';
import AssetFilterBar, { additionalFilters, emptyAssetFilters } from './components/AssetFilterBar';
import AssetTable from './components/AssetTable';
import AssetDetailDrawer from './components/AssetDetailDrawer';
import AssetEditorModal from './components/AssetEditorModal';
import AssetImportModal from './components/AssetImportModal';
import AssetMergeModal from './components/AssetMergeModal';
import AssetProjectModal from './components/AssetProjectModal';
import AssetBulkEditModal from './components/AssetBulkEditModal';
import { useAssetProjects } from './components/useAssetProjects';
import { applyScanStateParam } from './components/assetConstants';
import { writeWorkbook } from '../../lib/table-files';
import { assetExportRows, assetsToCsv, downloadTextFile } from './components/assetCsv';
import './page.css';

const { Text } = Typography;

export function buildAssetQuery(filters, page, pageSize) {
    let query = {
        page,
        page_size: pageSize,
        q: filters.q,
        protocol: filters.protocol,
        source: filters.source,
        tag: filters.tag,
        status: filters.status,
        risk_level: filters.risk_level,
        environment: filters.environment,
        criticality: filters.criticality,
        ip: filters.ip,
        domain: filters.domain,
        port: filters.port
    };
    for (const key of Object.keys(additionalFilters)) {
        if (!filters[key]) continue;
        if (key.endsWith('_before')) {
            const day = new Date(filters[key] + 'T00:00:00Z');
            if (Number.isNaN(day.getTime())) continue;
            day.setUTCDate(day.getUTCDate() + 1);
            query[key] = day.toISOString().slice(0, 10);
        } else query[key] = filters[key];
    }
    query = applyScanStateParam(query, filters.scan);
    const [sortBy, sortOrder] = String(filters.sort || 'last_seen_at:desc').split(':');
    query.sort_by = sortBy;
    query.sort_order = sortOrder || 'desc';
    return query;
}

export default function AssetLibraryPage() {
    const [searchParams, setSearchParams] = useSearchParams();
    const projectResource = useAssetProjects();
    const projectId = searchParams.get('project_id') || '';
    const requestedScope = searchParams.get('scope') === 'unassigned' ? 'unassigned' : 'all';
    const scope = projectId ? `project:${projectId}` : requestedScope;
    return (
        <AssetLibraryWorkspace
            key={scope}
            projectId={projectId}
            scope={scope}
            projectResource={projectResource}
            searchParams={searchParams}
            setSearchParams={setSearchParams}
        />
    );
}

function AssetLibraryWorkspace({ projectId, scope, projectResource, searchParams, setSearchParams }) {
    const t = useT();
    const navigate = useNavigate();
    const { hasPermission } = useAuth();
    const canRead = hasPermission('asset:read');
    const canWrite = hasPermission('asset:write');
    const canDelete = hasPermission('asset:delete');
    const canASMScan = hasPermission('mcp:write');

    const deepId = searchParams.get('id') || '';
    const scopeQuery = useMemo(() => ({
        project_id: projectId,
        project_unassigned: scope === 'unassigned' ? true : undefined,
        sync_project_scope: projectId ? 1 : undefined
    }), [projectId, scope]);

    const location = useLocation();
    const [filters, setFilters] = useState(() => ({
        ...emptyAssetFilters(),
        q: searchParams.get('q') || '',
        ...location.state?.assetFilters
    }));
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [selection, setSelection] = useState({ keys: [], rows: [] });
    const selectionRevision = useRef(0);
    const [detailAsset, setDetailAsset] = useState(null);
    const [editorOpen, setEditorOpen] = useState(false);
    const [editorAsset, setEditorAsset] = useState(null);
    const [importOpen, setImportOpen] = useState(false);
    const [mergeOpen, setMergeOpen] = useState(false);
    const [projectOpen, setProjectOpen] = useState(false);
    const [bulkOpen, setBulkOpen] = useState(false);
    const [exporting, setExporting] = useState(false);

    const debouncedFilters = useDebounced(filters, 300);
    const query = useMemo(
        () => ({ ...buildAssetQuery(debouncedFilters, page, pageSize), ...scopeQuery }),
        [debouncedFilters, page, pageSize, scopeQuery]
    );
    const { data, loading, error, reload } = useResource(
        () => api.get('/assets', query),
        [query, canRead],
        { skip: !canRead }
    );
    const { projects, loading: projectsLoading, error: projectError, reload: reloadProjects } = projectResource;

    const assets = useMemo(() => (Array.isArray(data?.assets) ? data.assets : []), [data]);
    const total = error ? 0 : Number(data?.total || 0);
    const queryPending = loading || debouncedFilters !== filters;
    const scopeOptions = [
        { value: 'all', label: t('assets.scopeAll', null, "All assets") },
        { value: 'unassigned', label: t('assets.scopeUnassigned', null, "Unassigned assets") },
        ...projects.map(project => ({ value: `project:${project.id}`, label: formatProjectOptionLabel(project, t) }))
    ];
    if (projectId && !scopeOptions.some(option => option.value === scope)) {
        scopeOptions.push({ value: scope, label: projectId });
    }
    const scopeName = scopeOptions.find(option => option.value === scope)?.label;

    const resolvedDeep = useRef('');

    useEffect(() => () => { selectionRevision.current += 1; }, []);

    useEffect(() => {
        if (!deepId) {
            resolvedDeep.current = '';
            setDetailAsset(null);
            return undefined;
        }
        if (!canRead || deepId === resolvedDeep.current) return undefined;
        let cancelled = false;
        api.get('/assets', { ...scopeQuery, id: deepId, page_size: 1 }).then(payload => {
            if (cancelled) return;
            resolvedDeep.current = deepId;
            setDetailAsset(payload?.assets?.find(item => item.id === deepId) || null);
        }).catch(detailError => {
            if (!cancelled) toastError(detailError, t('assets.loadFailed', null, "Failed to load assets"));
        });
        return () => { cancelled = true; };
    }, [canRead, deepId, scopeQuery, t]);

    const changeScope = value => {
        if (value === scope) return;
        const next = new URLSearchParams();
        if (value?.startsWith('project:')) next.set('project_id', value.slice('project:'.length));
        else if (value) next.set('scope', value);
        setSearchParams(next);
    };

    const clearSelection = () => {
        selectionRevision.current += 1;
        setSelection({ keys: [], rows: [] });
    };

    const changeFilters = patch => {
        setFilters(prev => ({ ...prev, ...patch }));
        setPage(1);
        clearSelection();
    };

    const resetFilters = () => {
        setFilters(emptyAssetFilters());
        setPage(1);
        clearSelection();
    };

    const refresh = () => {
        clearSelection();
        reload();
        reloadProjects();
    };

    const writeDeepLink = assetId => {
        const next = new URLSearchParams(searchParams);
        if (assetId) next.set('id', assetId);
        else next.delete('id');
        setSearchParams(next, { replace: true });
    };

    const openDetail = asset => {
        resolvedDeep.current = asset.id;
        setDetailAsset(asset);
        if (asset?.id) writeDeepLink(asset.id);
    };

    const closeDetail = () => {
        setDetailAsset(null);
        if (deepId) {
            resolvedDeep.current = '';
            writeDeepLink('');
        }
    };

    const openEditor = asset => {
        setEditorAsset(asset || null);
        setEditorOpen(true);
        if (canWrite) reloadProjects();
    };

    const afterWrite = async () => {
        clearSelection();
        await reload();
    };

    const deleteAsset = async asset => {
        await api.del(`/assets/${encodeURIComponent(asset.id)}`);
        toastSuccess(t('assets.deleted', null, "Asset deleted"));
        if (detailAsset?.id === asset.id) closeDetail();
        await afterWrite();
    };

    const batchDelete = () => {
        const ids = selection.keys;
        if (!ids.length) return;
        confirmAction({
            title: t('assets.deleteConfirm', null, "Delete this asset?"),
            content: t('assets.scopedDeleteConfirm', {
                count: ids.length,
                project: selection.rows[0]?.project_name || selection.rows[0]?.project_id || t('assets.scopeUnassigned', null, "Unassigned assets")
            }, "Permanently delete {{count}} selected assets from “{{project}}”?"),
            okText: t('common.delete', null, "Delete"),
            onOk: async () => {
                try {
                    const result = await api.post('/assets/batch-delete', { asset_ids: ids });
                    toastSuccess(t('assets.batchDeleteDone', { count: Number(result?.deleted || ids.length) }, "Deleted {{count}} assets"));
                    await afterWrite();
                } catch (deleteError) {
                    toastError(deleteError, t('assets.batchDeleteFailed', null, "Bulk delete failed"));
                }
            }
        });
    };

    const selectionQuery = useMemo(() => {
        const { page: _page, page_size: _size, ...rest } = query;
        return rest;
    }, [query]);

    const selectAllMatching = async () => {
        const revision = ++selectionRevision.current;
        try {
            const payload = await api.get('/assets/selection', selectionQuery);
            if (revision !== selectionRevision.current) return;
            const rows = Array.isArray(payload?.assets) ? payload.assets : [];
            setSelection({ keys: rows.map(item => item.id), rows });
            toastSuccess(t('assets.allResultsSelected', { count: rows.length }, "All {{count}} matching assets selected"));
        } catch (selectionError) {
            if (revision === selectionRevision.current) toastError(selectionError, t('assets.selectAllFailed', null, "Failed to select all results"));
        }
    };

    const exportAssets = async (all, format = 'csv') => {
        if (exporting) return;
        setExporting(true);
        try {
            let rows = selection.rows;
            if (all) {
                const payload = await api.get('/assets/selection', selectionQuery);
                rows = Array.isArray(payload?.assets) ? payload.assets : [];
            } else if (!rows.length) {
                rows = assets;
            }
            if (!rows.length) {
                toastWarning(t('assets.exportEmpty', null, "No assets to export"));
                return;
            }
            const stamp = new Date().toISOString().slice(0, 10);
            if (format === 'xlsx') await writeWorkbook(`assets-${stamp}.xlsx`, [['Assets', assetExportRows(rows, t)]]);
            else downloadTextFile(`assets-${stamp}.csv`, assetsToCsv(rows, t));
            toastSuccess(t('assets.exportDone', { count: rows.length }, "Exported {{count}} assets"));
        } catch (exportError) {
            toastError(exportError, t('assets.exportFailed', null, "Export failed"));
        } finally {
            setExporting(false);
        }
    };

    const onSelectionChange = (keys, rows) => {
        selectionRevision.current += 1;
        setSelection({ keys: keys || [], rows: rows || [] });
    };

    const selectedCount = selection.keys.length;
    const mixedProjects = new Set(selection.rows.map(asset => asset.project_id || '')).size > 1;
    const canChangeSelection = selectedCount > 0 && !queryPending && !mixedProjects;

    const pushSelectionToASM = () => {
        if (!canChangeSelection) return;
        const targets = Array.from(new Set(
            selection.rows
                .map(row => String(row.domain || row.ip || row.host || '').trim())
                .filter(Boolean)
        ));
        if (!targets.length) {
            toastWarning(t('assets.asmScanNoTargets', null, "Selected assets have no domain or IP available for scanning"));
            return;
        }
        const selectedProjectId = selection.rows[0]?.project_id || projectId || '';
        try {
            sessionStorage.setItem('csai.asm.prefill', JSON.stringify({
                projectId: selectedProjectId,
                targets: targets.join('\n'),
                name: t('assets.asmScanTaskName', { count: targets.length }, "Asset library linked scan ({{count}} targets)")
            }));
        } catch {
            // Fall back to URL navigation if storage is unavailable.
        }
        const qs = new URLSearchParams({ create: '1' });
        if (selectedProjectId) qs.set('project_id', selectedProjectId);
        navigate(`/asm-scan?${qs}`);
    };

    if (!canRead) {
        return (
            <div className="asset-library-page">
                <PageHeader title={t('assets.libraryTitle', null, "Asset Library")} description={t('assetRecords.readRequired')} />
                <Banner
                    type="warning"
                    bordered
                    closeIcon={null}
                    description={t('assets.readDenied', null, "Viewing assets requires asset:read. Contact an administrator.")}
                />
            </div>
        );
    }

    return (
        <div className="asset-library-page">
            <PageHeader
                title={t('assets.libraryTitle', null, "Asset Library")}
                extra={(
                    <Space>
                        <Button icon={<IconRefresh />} onClick={refresh} loading={loading}>
                            {t('common.refresh', null, "Refresh")}
                        </Button>
                        {canWrite && (
                            <Button icon={<IconCloudUploadStroked />} onClick={() => setImportOpen(true)}>
                                {t('assets.bulkImport', null, "Bulk import")}
                            </Button>
                        )}
                        {canWrite && (
                            <Button theme="solid" type="primary" icon={<IconPlus />} onClick={() => openEditor(null)}>
                                {t('assets.addAsset', null, "Add asset")}
                            </Button>
                        )}
                    </Space>
                )}
            />
            <SectionCard title={t('assets.filterTitle', null, "Filters")} extra={
                <SavedViews filters={filters} scope={scope} onApply={view => {
                    const nextFilters = { ...emptyAssetFilters(), ...view.filters };
                    if (view.scope === scope) { changeFilters(nextFilters); return; }
                    const params = view.scope.startsWith('project:') ? { project_id: view.scope.slice(8) } : { scope: view.scope };
                    setSearchParams(params, { state: { assetFilters: nextFilters } });
                }} />
            }>
                <AssetFilterBar
                    scope={{ value: scope, options: scopeOptions, loading: projectsLoading, onChange: changeScope }}
                    filters={filters}
                    onChange={changeFilters}
                    onReset={resetFilters}
                />
                <ErrorBanner error={projectError} onRetry={reloadProjects} />
            </SectionCard>
            <ErrorBanner error={error} onRetry={refresh} />

            <SectionCard
                title={`${scopeName}（${total}）`}
                extra={(
                    <Space>
                        <Button
                            theme="borderless"
                            disabled={!selectedCount}
                            onClick={clearSelection}
                        >
                            {t('assets.clearSelection', null, "Clear selection")}
                        </Button>
                        <Button theme="borderless" disabled={queryPending || !total} onClick={() => exportAssets(false)} loading={exporting}>
                            {t('assets.exportCsv', null, "Export CSV")}
                        </Button>
                        <Button theme="borderless" disabled={queryPending || !total} onClick={() => exportAssets(false, 'xlsx')} loading={exporting}>
                            {t('assets.exportXlsx', null, "Export XLSX")}
                        </Button>
                        <Button theme="borderless" disabled={queryPending || !total} onClick={() => exportAssets(true)} loading={exporting}>
                            {t('assets.exportAll', null, "Export all filtered records")}
                        </Button>
                        <Button theme="borderless" disabled={queryPending || !total} onClick={() => exportAssets(true, 'xlsx')} loading={exporting}>
                            {t('assets.exportAllXlsx', null, "Export all to Excel")}
                        </Button>
                    </Space>
                )}
            >
                <div className="asset-library-toolbar">
                    <Space>
                        <Text type="tertiary">
                            {selectedCount
                                ? t('assets.selectedCount', { count: selectedCount }, "{{count}} selected")
                                : t('assets.selectedCount', { count: 0 }, "{{count}} selected")}
                        </Text>
                        <Button theme="borderless" size="small" disabled={queryPending || !total} onClick={selectAllMatching}>
                            {t('assets.selectAllResults', { count: total }, "Select all {{count}}")}
                        </Button>
                    </Space>
                    <Space>
                        {canASMScan && (
                            <Button size="small" icon={<IconBolt />} disabled={!canChangeSelection} onClick={pushSelectionToASM}>
                                {t('assets.pushToAsmScan', null, "Push to ASM scan")}
                            </Button>
                        )}
                        {canWrite && (
                            <Button size="small" disabled={!canChangeSelection || selectedCount < 2 || !canDelete} onClick={() => setMergeOpen(true)}>
                                {t('assets.mergeDuplicates', null, "Merge duplicates")}
                            </Button>
                        )}
                        {canWrite && (
                            <Button size="small" disabled={!canChangeSelection} onClick={() => setProjectOpen(true)}>
                                {t('assets.bindProject', null, "Bind project")}
                            </Button>
                        )}
                        {canWrite && (
                            <Button size="small" disabled={!canChangeSelection} onClick={() => setBulkOpen(true)}>
                                {t('assets.bulkEdit', null, "Bulk edit")}
                            </Button>
                        )}
                        {canDelete && (
                            <Button size="small" type="danger" disabled={!canChangeSelection} onClick={batchDelete}>
                                {t('assets.batchDelete', null, "Bulk delete…")}
                            </Button>
                        )}
                    </Space>
                </div>
                {mixedProjects && (canWrite || canDelete) && (
                    <Text type="tertiary" size="small">
                        {t('assets.mixedProjectSelection', null, "Select assets from one project or only unassigned assets to make bulk changes.")}
                    </Text>
                )}

                <AssetTable
                    assets={queryPending || error ? [] : assets}
                    loading={queryPending}
                    total={total}
                    page={page}
                    pageSize={pageSize}
                    onPageChange={next => { setPage(next); clearSelection(); }}
                    onPageSizeChange={next => { setPageSize(next); setPage(1); clearSelection(); }}
                    selectedRowKeys={selection.keys}
                    onSelectionChange={onSelectionChange}
                    onView={openDetail}
                    onEdit={openEditor}
                    onDelete={deleteAsset}
                    onRefresh={refresh}
                    canWrite={canWrite}
                    canDelete={canDelete}
                />
            </SectionCard>

            <AssetDetailDrawer
                asset={detailAsset}
                visible={Boolean(detailAsset)}
                onClose={closeDetail}
                onEdit={asset => { closeDetail(); openEditor(asset); }}
                onDelete={asset => {
                    confirmAction({
                        title: t('assets.deleteConfirm', null, "Delete this asset?"),
                        content: asset.host || asset.domain || asset.ip,
                        okText: t('common.delete', null, "Delete"),
                        onOk: () => deleteAsset(asset).catch(deleteError => toastError(deleteError, t('assets.deleteFailed', null, "Failed to delete asset")))
                    });
                }}
                canWrite={canWrite}
                canDelete={canDelete}
            />

            <AssetEditorModal
                visible={editorOpen}
                asset={editorAsset}
                defaultProjectId={projectId}
                projects={projects}
                onClose={() => setEditorOpen(false)}
                onSaved={afterWrite}
            />
            <AssetImportModal
                visible={importOpen}
                defaultProjectId={scope === 'all' ? undefined : projectId}
                projects={projects}
                onClose={() => setImportOpen(false)}
                onDone={afterWrite}
            />
            <AssetMergeModal
                visible={mergeOpen}
                assets={selection.rows}
                onClose={() => setMergeOpen(false)}
                onDone={afterWrite}
            />
            <AssetProjectModal
                visible={projectOpen}
                projects={projects}
                assetIds={selection.keys}
                onClose={() => setProjectOpen(false)}
                onDone={afterWrite}
            />
            <AssetBulkEditModal
                visible={bulkOpen}
                assetIds={selection.keys}
                onClose={() => setBulkOpen(false)}
                onDone={afterWrite}
            />
        </div>
    );
}
