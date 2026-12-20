import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import { Button, Checkbox, Empty, Input, Space, Spin, Tag, Typography } from '@douyinfe/semi-ui';
import { IconMinus, IconPlus, IconRefresh, IconSearch } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { useResource } from '../../components/hooks';
import { ErrorBanner, SectionCard, confirmAction, toastError, toastSuccess } from '../../components/ui';
import { confidenceLabel, CONFIDENCE_META, NODE_COLORS, nodeTypeLabel, errorProp, errText } from './helpers';
import { GraphNodeIcon } from '../../components/graph-card';
import LineageReader from '../graph/LineageReader';
import { makeLineage } from '../graph/lineage';
import FactGraphCanvas from './fact-graph-canvas';

const { Text } = Typography;
const EMPTY = [];
const nodeTitle = node => node.summary || node.label || node.fact_key || node.id;

function GraphSearch({ nodes, onSelect, t }) {
    const [query, setQuery] = useState('');
    const [open, setOpen] = useState(false);
    const resultsId = useId();
    const search = query.trim().toLowerCase();
    const ordered = useMemo(() => [...nodes].sort((a, b) =>
        (a.fact_key || a.id).localeCompare(b.fact_key || b.id)), [nodes]);
    const matches = useMemo(() => {
        if (!search) return ordered;
        const results = ordered.filter(node => [node.fact_key, node.label, node.summary, node.category]
            .join(' ').toLowerCase().includes(search));
        const exact = results.findIndex(node => (node.fact_key || node.id).toLowerCase() === search);
        if (exact > 0) results.unshift(...results.splice(exact, 1));
        return results;
    }, [ordered, search]);

    const select = id => {
        onSelect(id);
        setOpen(false);
        setQuery('');
    };

    return (
        <div className="project-graph-search" onBlur={event => {
            if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false);
        }}>
            <Input
                prefix={<IconSearch />}
                value={query}
                showClear
                placeholder={t('projects.graphSearchPlaceholder', null, "Search nodes…")}
                aria-label={t('projects.graphSearchSr', null, "Search nodes")}
                aria-controls={open ? resultsId : undefined}
                onChange={value => { setQuery(value); setOpen(true); }}
                onFocus={() => setOpen(true)}
                onClick={() => setOpen(true)}
                onKeyDown={event => {
                    if (event.key === 'Escape' && open) setOpen(false);
                    if (event.key === 'Enter' && open && matches.length && !event.nativeEvent.isComposing) {
                        event.preventDefault();
                        select(matches[0].id);
                    }
                }}
            />
            {open && (
                <div className="project-graph-search-results" id={resultsId}>
                    <div className="project-graph-search-count" role="status">
                        {matches.length
                            ? t('projects.graphSearchCount', { count: matches.length }, "{{count}} nodes")
                            : t('projects.graphNoMatches', null, "No matching nodes")}
                    </div>
                    {matches.length > 0 && <ul className="project-graph-search-list">
                        {matches.map(node => (
                            <li key={node.id}>
                                <button className="project-graph-search-hit" type="button" onClick={() => select(node.id)}>
                                    <span title={nodeTitle(node)}>{nodeTitle(node)}</span>
                                    <code dir="auto">{node.fact_key || node.id}</code>
                                </button>
                            </li>
                        ))}
                    </ul>}
                </div>
            )}
        </div>
    );
}

export default function FactGraphPanel({
    projectId, canWrite, revision = 0, onOpenFact, onEditFact, onAddFact, onChanged
}) {
    const t = useT();
    const [view, setView] = useState('path');
    const reading = view !== 'canvas';
    const [locate, setLocate] = useState(null);
    const [hideDeprecated, setHideDeprecated] = useState(true);
    const [selectedId, setSelectedId] = useState('');
    const [showEdges, setShowEdges] = useState(false);
    const [fitView, setFitView] = useState('fitted');
    const chartRef = useRef(null);
    const sideRef = useRef(null);
    const scope = `${projectId}:${view}:${hideDeprecated}`;
    const graph = useResource(async () => ({
        scope,
        data: await api.get(`/projects/${projectId}/fact-graph`, {
            view: reading ? view : 'path', reader: reading ? '1' : '0', exclude_deprecated: hideDeprecated ? '1' : '0'
        })
    }), [projectId, scope, revision]);

    const currentGraph = graph.data?.scope === scope ? graph.data.data : null;
    const nodes = currentGraph?.nodes || EMPTY;
    const byId = useMemo(() => new Map(nodes.map(node => [node.id, node])), [nodes]);
    const edges = useMemo(() => (currentGraph?.edges || EMPTY)
        .filter(edge => byId.has(edge.source) && byId.has(edge.target)), [currentGraph, byId]);

    const lineage = useMemo(() => reading ? makeLineage(nodes, edges, true, t) : null, [reading, nodes, edges, t]);
    const selected = byId.get(selectedId);
    useEffect(() => {
        if (sideRef.current) sideRef.current.scrollTop = 0;
    }, [selected?.id]);
    const shownEdges = useMemo(() => selected
        ? edges.filter(edge => edge.source === selected.id || edge.target === selected.id)
        : edges, [edges, selected]);
    const shownNodes = useMemo(() => {
        if (!selected) return nodes;
        const neighborhood = new Set([selected.id]);
        for (const edge of shownEdges) {
            neighborhood.add(edge.source);
            neighborhood.add(edge.target);
        }
        return nodes.filter(node => neighborhood.has(node.id));
    }, [nodes, selected, shownEdges]);
    const types = Object.keys(NODE_COLORS).filter(type => shownNodes.some(node => node.type === type));
    const typeLabel = type => nodeTypeLabel(t, type);

    const openNode = useCallback(id => setSelectedId(id), []);
    const edgeList = useResource(
        () => (showEdges ? api.get(`/projects/${projectId}/fact-edges`) : Promise.resolve(null)),
        [projectId, showEdges, revision]
    );

    const refresh = () => {
        if (onChanged) onChanged();
        else {
            graph.reload();
            if (showEdges) edgeList.reload();
        }
    };

    const deleteEdge = edge => {
        confirmAction({
            title: t('projects.graphDeleteEdge', null, "Delete"),
            content: t('projects.confirmDeleteGraphEdge', null, "Delete this link?"),
            okText: t('common.delete', null, "Delete"),
            onOk: async () => {
                try {
                    await api.del(`/projects/${projectId}/fact-edges/${edge.id}`);
                    toastSuccess(t('projects.graphEdgeDeleteSuccess', null, "Edge deleted"));
                    refresh();
                } catch (error) {
                    toastError(errText(error, t('projects.graphEdgeDeleteFailed', null, "Failed to delete edge")));
                }
            }
        });
    };
    const stats = (nodeCount, edgeCount) => t(
        'projects.graphStats', { nodes: nodeCount, edges: edgeCount }, "Nodes: {{nodes}} | Edges: {{edges}}"
    );

    const graphLabel = t('projects.tabGraph', null, "Attack path");
    const viewHint = {
        reading: t('projects.graphReadingHint', null, "Text stays readable. Drag the canvas to browse more nodes."),
        overview: t('projects.graphFullOverviewHint', null, "Hover to preview a node. Select it to see its details.")
    }[fitView];
    const factSelected = selected && selected.type !== 'missing' && !selected.id.startsWith('vuln:');
    return (
        <SectionCard
            title={graphLabel}
            className="project-graph-card"
            extra={(
                <Space>
                    <Text type="tertiary" size="small">{stats(nodes.length, edges.length)}</Text>
                    <Button
                        icon={<IconRefresh />}
                        aria-label={t('common.refresh', null, "Refresh")}
                        theme="borderless"
                        loading={graph.loading}
                        onClick={refresh}
                    />
                </Space>
            )}
        >
            <ErrorBanner error={errorProp(graph.error)} onRetry={graph.reload} />
            <div className="project-toolbar project-graph-toolbar">
                <select className="lineage-select" value={view} aria-label={t('projects.graphScope', null, "Relationship scope")}
                    onChange={event => { setSelectedId(''); setLocate(null); setView(event.target.value); }}>
                    <option value="path">{t('projects.graphViewPath', null, "Attack path")}</option>
                    <option value="full">{t('projects.graphViewFull', null, "Full graph")}</option>
                    <option value="canvas">{t('graph.freeCanvas', null, "Free canvas")}</option>
                </select>
                <GraphSearch nodes={nodes} onSelect={id => {
                    openNode(id);
                    if (reading) setLocate({id});
                }} t={t} />
                <Checkbox checked={hideDeprecated} onChange={event => {
                    setSelectedId('');
                    setHideDeprecated(event.target.checked);
                }}>
                    {t('projects.hideDeprecated', null, "Hide deprecated")}
                </Checkbox>
                <Button className="project-graph-edges-toggle" aria-expanded={showEdges} onClick={() => setShowEdges(value => !value)}>
                    {t('projects.graphEdgesTitle', null, "Links")}
                </Button>
            </div>
            {nodes.length > 0 ? (
                <>
                    {!reading && <div className="project-graph-status">
                        {selected ? (
                            <>
                                <Button size="small" theme="light" type="primary" onClick={() => setSelectedId('')}>
                                    {t('projects.graphBackToOverview', null, "Back to overview")}
                                </Button>
                                <Text size="small" aria-live="polite">
                                    {t('projects.graphFocus', { stats: stats(shownNodes.length, shownEdges.length) }, "Direct connections · {{stats}}")}
                                </Text>
                            </>
                        ) : null}
                        {(!selected || viewHint) && (
                            <Text type="tertiary" size="small">
                                {viewHint || t('projects.graphOverviewHint', null, "Select a node to see its summary and connections.")}
                            </Text>
                        )}
                    </div>}
                    <div className={reading ? 'project-lineage-layout' : `project-graph-layout${selected && shownNodes.length <= 6 ? ' is-compact' : ''}`}>
                        {reading ? <LineageReader key={scope} graph={lineage} overview={view === 'full'} secondaryKind="finding" secondaryLabel={t('graph.projectFindings', null, "Project findings")}
                            kindLabel={typeLabel} selectedId={selectedId} onSelect={openNode} locate={locate} exportFilename={`project-${projectId}-${view}`} /> : <div className="project-graph-viewport">
                            <FactGraphCanvas
                                nodes={shownNodes}
                                edges={shownEdges}
                                selectedId={selected?.id}
                                onSelect={openNode}
                                chartRef={chartRef}
                                typeLabel={typeLabel}
                                onFitChange={setFitView}
                                label={t('projects.graphCanvas', null, "Attack path canvas")}
                                errorText={t('projects.graphRenderError', null, "Could not load the graph. Refresh to retry.")}
                            />
                            <div className="project-graph-footer">
                                <div className="project-graph-legend">
                                    {types.map(type => (
                                        <span key={type} style={{ '--graph-node-color': NODE_COLORS[type] }}>
                                            <GraphNodeIcon type={type} />
                                            {typeLabel(type)}
                                        </span>
                                    ))}
                                    {shownEdges.some(edge => edge.confidence === 'tentative') && (
                                        <span><i className="project-graph-legend-dash" aria-hidden="true" />{t('projects.graphTentativeEdge', null, "Tentative link")}</span>
                                    )}
                                </div>
                                <Space spacing={4} wrap>
                                    <Button size="small" icon={<IconMinus />} aria-label={t('projects.graphZoomOut', null, "Zoom out")} onClick={() => chartRef.current?.zoom(1 / 1.3)} />
                                    <Button size="small" icon={<IconPlus />} aria-label={t('projects.graphZoomIn', null, "Zoom in")} onClick={() => chartRef.current?.zoom(1.3)} />
                                    <Button
                                        size="small"
                                        aria-pressed={fitView === 'fitted' || fitView === 'reading'}
                                        onClick={() => chartRef.current?.fit()}
                                    >
                                        {t('projects.graphFit', null, "Fit to canvas")}
                                    </Button>
                                    <Button
                                        size="small"
                                        aria-pressed={fitView === 'overview'}
                                        onClick={() => chartRef.current?.overview()}
                                    >
                                        {t('projects.graphFullOverview', null, "Full overview")}
                                    </Button>
                                    <Button size="small" title={t('graph.exportPng', null, "Export PNG")} onClick={() => chartRef.current?.exportImage('png', `project-${projectId}-canvas`)}>PNG</Button>
                                    <Button size="small" title={t('graph.exportSvg', null, "Export SVG")} onClick={() => chartRef.current?.exportImage('svg', `project-${projectId}-canvas`)}>SVG</Button>
                                </Space>
                            </div>
                        </div>}
                        {selected && (
                            <aside ref={sideRef} className="project-graph-side" aria-label={t('projects.graphNodeDetails', null, "Node details")}>
                                <div className="project-detail-stack">
                                    <div>
                                        <Text strong>{nodeTitle(selected)}</Text>
                                        {reading && <Button size="small" theme="borderless" onClick={() => openNode('')}>{t('deepAssessments.graphPanel.closeDetails', null, "Close details")}</Button>}
                                        <code className="project-graph-node-key" dir="auto">{selected.fact_key || selected.id}</code>
                                        <div className="project-graph-side-tags">
                                            <Tag size="small" color="blue" type="light">{typeLabel(selected.type)}</Tag>
                                            {selected.confidence ? <Tag size="small" color={CONFIDENCE_META[selected.confidence]?.color || 'grey'}>
                                                {selected.confidence in CONFIDENCE_META
                                                    ? confidenceLabel(t, selected.confidence)
                                                    : selected.confidence || '—'}
                                            </Tag> : lineage?.byId.get(selected.id)?.status || selected.vulnerability_status || null}
                                        </div>
                                    </div>
                                    {factSelected && (
                                        <Space>
                                            <Button size="small" onClick={() => onOpenFact(selected.fact_key)}>{t('projects.details', null, "Details")}</Button>
                                            <Button size="small" disabled={!canWrite} onClick={() => onEditFact(selected.fact_key)}>
                                                {t('common.edit', null, "Edit")}
                                            </Button>
                                        </Space>
                                    )}
                                    <div>
                                        <Text strong size="small">{t('projects.graphDirectLinks', null, "Direct connections")} · {shownEdges.length}</Text>
                                        {shownEdges.length ? (
                                            <ul className="project-graph-neighbors">
                                                {shownEdges.map((edge, index) => {
                                                    const outgoing = edge.source === selected.id;
                                                    const peer = byId.get(outgoing ? edge.target : edge.source);
                                                    return (
                                                        <li key={edge.id || index}>
                                                            <div className="project-graph-edge-meta">
                                                                <span>{outgoing ? '→' : '←'} {outgoing ? t('projects.graphEdgeOutgoing', null, "Outgoing") : t('projects.graphEdgeIncoming', null, "Incoming")}</span>
                                                                <code>{edge.type}</code>
                                                                {edge.confidence === 'tentative' && <span>{t('projects.graphConfidence.tentative', null, "Tentative")}</span>}
                                                            </div>
                                                            <button type="button" className="project-graph-peer project-link-button" onClick={() => {openNode(peer.id); if (reading) setLocate({id:peer.id});}} title={peer.fact_key}>
                                                                {nodeTitle(peer)}
                                                            </button>
                                                        </li>
                                                    );
                                                })}
                                            </ul>
                                        ) : <div><Text type="tertiary" size="small">{t('projects.graphEdgesEmpty', null, "No links yet")}</Text></div>}
                                    </div>
                                </div>
                            </aside>
                        )}
                    </div>
                </>
            ) : graph.loading ? (
                <div className="project-graph-loading"><Spin /></div>
            ) : currentGraph && !graph.error ? (
                <Empty
                    title={t('projects.graphEmptyTitle', null, "Build your attack path")}
                    description={t('projects.graphEmpty', null, "No graph data yet. Add links on finding/exploit facts (discovered_on → target/*) to build the path.")}
                    style={{ padding: 40 }}
                >
                    <div className="project-graph-empty-steps">
                        <Text type="tertiary">{t('projects.graphEmptyStep1', null, "Add target facts (domains, endpoints, scope)")}</Text>
                        <Text type="tertiary">{t('projects.graphEmptyStep2', null, "Record findings/exploits with links between facts")}</Text>
                        <Text type="tertiary">{t('projects.graphEmptyStep3', null, "Use Connect mode or edit facts to add relationships")}</Text>
                    </div>
                    <Button type="primary" disabled={!canWrite} onClick={onAddFact}>
                        {t('projects.graphEmptyCta', null, "Add first fact")}
                    </Button>
                </Empty>
            ) : null}

            {showEdges ? (
                <div className="project-edge-table">
                    <ErrorBanner error={errorProp(edgeList.error)} onRetry={() => edgeList.reload()} />
                    {(edgeList.data || []).length ? (
                        <ul className="project-edge-rows">
                            {edgeList.data.map(edge => (
                                <li key={edge.id} className="project-edge-row">
                                    <code>{edge.source_fact_key}</code>
                                    <span className="project-edge-type">{edge.edge_type}</span>
                                    <span className="project-edge-arrow">→</span>
                                    <code>{edge.target_fact_key}</code>
                                    <Tag size="small" color={edge.confidence === 'tentative' ? 'amber' : 'green'}>
                                        {confidenceLabel(t, edge.confidence)}
                                    </Tag>
                                    <Button
                                        size="small"
                                        theme="borderless"
                                        type="danger"
                                        disabled={!canWrite}
                                        onClick={() => deleteEdge(edge)}
                                    >
                                        {t('projects.graphDeleteEdge', null, "Delete")}
                                    </Button>
                                </li>
                            ))}
                        </ul>
                    ) : (
                        <Text type="tertiary" size="small">{t('projects.graphEdgesEmpty', null, "No links yet")}</Text>
                    )}
                </div>
            ) : null}
        </SectionCard>
    );
}
