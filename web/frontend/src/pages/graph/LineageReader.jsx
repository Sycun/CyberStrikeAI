import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Button } from '@douyinfe/semi-ui';
import { useT } from '../../lib/i18n';
import { readLineage } from './lineage';
import DagCanvas from './DagCanvas';

export default function LineageReader({graph, secondaryKind, secondaryLabel, kindLabel, overview = false,
    selectedId, onSelect, locate, exportFilename = 'relationship-graph'}) {
    const t = useT();
    const [kind, setKind] = useState('');
    const [targets, setTargets] = useState({});
    const [history, setHistory] = useState([]);
    const [expanded, setExpanded] = useState(false);
    const memory = useRef(new Map());
    const root = useRef(null);
    const lastLocate = useRef(null);
    const all = useMemo(() => {
        const order = node => node.group === 'confirmed' ? 0 : node.group === 'pending' ? 1 : 2;
        return [...graph.byId.values()].sort((a,b) => order(a)-order(b) || a.title.localeCompare(b.title,'zh') || a.id.localeCompare(b.id));
    }, [graph]);
    const results = all.filter(n => n.result);
    const secondary = all.filter(n => n.kind === secondaryKind);
    const active = kind || (overview ? 'all' : results.length ? 'result' : secondary.length ? secondaryKind : 'all');
    const choices = active === 'result' ? results : secondary;
    const target = targets[active];
    const chosen = active !== 'all' && (choices.find(n => n.id === target) || choices[0]);
    useEffect(() => {
        if (chosen && chosen.id !== target) setTargets(prev => ({...prev,[active]:chosen.id}));
        if (!kind && all.length) setKind(active);
    }, [active,all.length,chosen,kind,target]);

    const focusId = history.filter(entry => graph.byId.has(entry.id)).at(-1)?.id;
    const anchor = focusId || chosen?.id;
    const view = useMemo(() => {
        if (anchor) return readLineage(graph,anchor,Boolean(focusId),expanded,t);
        if (active === 'all') return {nodes:all,links:graph.links};
        return null;
    }, [graph,all,active,anchor,focusId,expanded,t]);
    const focus = id => {
        if (!graph.byId.has(id) || id === focusId) return;
        setHistory(h => [...h,{id,expanded}]); setExpanded(false); onSelect('');
        requestAnimationFrame(() => root.current?.querySelector('.lineage-heading strong')?.focus({preventScroll:true}));
    };
    useLayoutEffect(() => {
        if (!locate || lastLocate.current === locate || !graph.byId.has(locate.id)) return;
        lastLocate.current = locate;
        setHistory([{id:locate.id,expanded:false}]); setExpanded(false);
    }, [locate,graph]);
    const back = () => {
        const prior = history.at(-1);
        setHistory(h => h.slice(0,-1)); setExpanded(prior?.expanded || false); onSelect('');
        requestAnimationFrame(() => {
            const nodes = root.current?.querySelectorAll('[data-node-id]') || [];
            const previous = [...nodes].find(node => node.dataset.nodeId === prior?.id);
            (previous || root.current?.querySelector('.dag-viewport'))?.focus({preventScroll:true});
        });
    };
    const reset = () => { setHistory([]); setExpanded(false); onSelect(''); };
    const showResult = () => {
        setKind('result'); setTargets(prev => ({...prev,result:selectedId})); reset();
    };
    const selected = graph.byId.get(selectedId);
    const viewKey = JSON.stringify([active,anchor || '',Boolean(focusId),expanded]);
    const findingLabel = t('graph.filterFinding', null, "Findings");
    const filters = [
        ['all', t('graph.filterAll', null, "All"), all.length],
        ['result', findingLabel, results.length],
        [secondaryKind, secondaryLabel, secondary.length]
    ];
    const headingText = focusId
        ? t('graph.nodeFocus', { title: graph.byId.get(focusId)?.title || focusId }, 'Node focus · ' + (graph.byId.get(focusId)?.title || focusId))
        : active === 'all'
            ? t('graph.allRelations', null, "All relationships")
            : active === 'result'
                ? t('graph.findingSources', null, "Finding lineage")
                : t('graph.secondarySources', { label: secondaryLabel }, secondaryLabel + ' lineage');
    const footSummary = view ? (
        (focusId
            ? t('graph.focusStats', {
                sources: view.sourceCount,
                confirmed: view.outcomes.confirmed,
                pending: view.outcomes.pending
            }, "Upstream {{sources}} · Confirmed downstream {{confirmed}} · Pending {{pending}}")
            : t('graph.overviewStats', {
                nodes: view.nodes.length,
                links: view.links.length
            }, "{{nodes}} nodes · {{links}} relationships"))
        + (view.links.some(e => e.indirect) ? t('graph.indirectSuffix', null, " (includes indirect links)") : '')
    ) : '';
    const emptyText = active === 'result'
        ? t('graph.emptyFinding', null, "No visible findings yet")
        : t('graph.emptySecondary', { label: secondaryLabel }, "No {{label}} records yet");

    return <section className="lineage-reader" ref={root} aria-label={t('graph.relationshipDiagram', null, "Relationship diagram")}>
        <div className="lineage-toolbar">
            <div role="group" aria-label={t('graph.nodeTypes', null, "Node types")} className="lineage-filters">
                {filters.map(([key,labelText,n]) => <Button key={key} size="small" aria-pressed={active === key}
                    theme={active === key ? 'solid' : 'light'} onClick={() => {setKind(key); reset();}}>{`${labelText} · ${n}`}</Button>)}
            </div>
            {active !== 'all' && choices.length > 0 && <select
                aria-label={t('graph.selectTarget', { target: active === 'result' ? findingLabel : secondaryLabel }, 'Select ' + (active === 'result' ? 'finding' : secondaryLabel))}
                className="lineage-picker lineage-select" value={chosen.id} onChange={e => {
                    const id = e.target.value; setTargets(prev => ({...prev,[active]:id})); reset();
                }}>
                {choices.map(n => <option key={n.id} value={n.id}>{(n.status ? n.status+' · ' : '')+n.title}</option>)}
            </select>}
        </div>
        {view ? <>
            <div className="lineage-heading"><strong tabIndex={-1}>{headingText}</strong>
                {focusId && <Button size="small" onClick={back}>{t('graph.backPrevious', null, "Back to previous view")}</Button>}
                {view.moreSources && <Button size="small" onClick={() => setExpanded(v => !v)}>{expanded ? t('graph.directUpstreamOnly', null, "Direct upstream only") : t('graph.expandAllUpstream', null, "Expand all upstream")}</Button>}
            </div>
            <DagCanvas key={viewKey} viewKey={viewKey} memory={memory} nodes={view.nodes} links={view.links} anchor={anchor} groupDetails={active === 'all' && !focusId}
                selectedId={selectedId} onSelect={onSelect} onFocus={focus} kindLabel={kindLabel} label={t('graph.canvasLabel', null, "Relationship path canvas")}
                exportFilename={exportFilename} />
            <div className="lineage-foot"><span aria-live="polite">{footSummary}</span>
                {selected ? <div className="lineage-filters">
                    {selected.result && (focusId || anchor !== selected.id) && <Button size="small" onClick={showResult}>{t('graph.viewFindingSources', null, "View finding lineage")}</Button>}
                    {selected.id !== focusId && <Button size="small" onClick={() => focus(selected.id)}>{t('graph.focusThisNode', null, "Focus this node")}</Button>}
                </div> : <span>{t('graph.dragHint', null, "Drag canvas or nodes · Click for details · Double-click to focus")}</span>}</div>
        </> : <p>{emptyText}</p>}
    </section>;
}
