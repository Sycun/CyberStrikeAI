import { useCallback, useMemo, useRef, useState } from 'react';
import { Button } from '@douyinfe/semi-ui';
import { useT } from '../../lib/i18n';
import DagCanvas from '../graph/DagCanvas';
import { makeLineage } from '../graph/lineage';

const serviceTitle = a => [a.host || a.domain || a.ip || a.id, a.port].filter(Boolean).join(':');

export default function AssetDag({graph, onAsset}) {
    const t = useT();
    const kindLabel = useCallback(kind => {
        switch (kind) {
            case 'domain': return t('deepAssessments.exploration.domain', null, "Domain");
            case 'subdomain': return t('deepAssessments.exploration.subdomain', null, "Subdomain");
            case 'ip': return t('deepAssessments.exploration.ip', null, "IP");
            case 'service': return t('deepAssessments.exploration.service', null, "Service");
            case 'application': return t('deepAssessments.exploration.application', null, "Application");
            case 'endpoint': return t('deepAssessments.exploration.endpoint', null, "Endpoint");
            default: return kind;
        }
    }, [t]);
    const [selectedId,setSelected] = useState('');
    const [focusId,setFocus] = useState('');
    const memory = useRef(new Map());
    const data = useMemo(() => {
        const assets = graph.assets || [];
        const raw = graph.nodes?.length ? graph.nodes : assets.map(a => ({
            id:'asset:'+a.id, title:a.host || a.domain || a.ip || a.id, kind:'service', asset_ids:[a.id]
        }));
        const model = makeLineage(raw,graph.edges || [], false, t);
        const byAsset = new Map(assets.map(a => [a.id,a]));
        for (const node of raw) {
            if (node.kind !== 'service') continue;
            const asset = byAsset.get(node.asset_ids?.[0]);
            if (asset) model.byId.get(node.id).status = [asset.protocol?.toUpperCase(), asset.port].filter(Boolean).join(' · ');
        }
        return {model, raw:new Map(raw.map(n => [n.id,n])), assets:byAsset};
    }, [graph, t]);
    const focus = data.model.byId.has(focusId) ? focusId : '';
    const view = useMemo(() => {
        if (!focus) return {nodes:[...data.model.byId.values()],links:data.model.links};
        const links = data.model.links.filter(e => e.source === focus || e.target === focus);
        const ids = new Set([focus,...links.flatMap(e => [e.source,e.target])]);
        return {nodes:[...ids].map(id => data.model.byId.get(id)),links};
    }, [data,focus]);
    const selected = data.raw.get(selectedId);
    const relatedAssets = (selected?.asset_ids || []).map(id => data.assets.get(id)).filter(Boolean);
    if (!view.nodes.length) return <p className="assessment-hint">{t('deepAssessments.assetDag.empty', null, "No linked asset nodes on this page.")}</p>;
    return <div className="lineage-reader">
        {focus && <div className="lineage-heading"><strong>{t('deepAssessments.assetDag.focusHeading', { title: data.model.byId.get(focus).title }, "Node focus · {{title}}")}</strong>
            <Button size="small" onClick={() => {setFocus(''); setSelected('');}}>{t('deepAssessments.assetDag.backToFull', null, "Back to page overview")}</Button></div>}
        <DagCanvas key={focus} viewKey={focus} memory={memory} groupDetails={!focus} nodes={view.nodes} links={view.links}
            selectedId={selectedId} anchor={focus} onSelect={setSelected} onFocus={setFocus} kindLabel={kindLabel} label={t('deepAssessments.assetDag.canvasLabel', null, "Asset relationship canvas")}
            exportFilename="attack-surface-graph" />
        <div className="lineage-foot"><span>{t('deepAssessments.assetDag.footerStats', { nodes: view.nodes.length, links: view.links.length }, "{{nodes}} nodes · {{links}} relations on this page")}</span>
            {selected ? <div className="lineage-filters">
                {selectedId !== focus && <Button size="small" onClick={() => setFocus(selectedId)}>{t('deepAssessments.assetDag.focusNode', null, "Focus this node")}</Button>}
                {relatedAssets.map(a => <Button key={a.id} size="small" onClick={() => onAsset(a)}>{`${t('assets.detailTitle', null, "Asset details")} · ${serviceTitle(a)}`}</Button>)}
            </div> : <span>{t('deepAssessments.assetDag.footerHint', null, "Click to view linked assets · Double-click to focus")}</span>}
        </div>
    </div>;
}
