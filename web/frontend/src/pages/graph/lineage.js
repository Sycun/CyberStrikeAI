const RELATIONS = {
    plans: 'plans', guides: 'guides', depends_on: 'depends on', produces: 'produces', supports: 'supports',
    derives: 'derives', reviews: 'reviews', informs: 'informs', executes: 'executes', records: 'records',
    summarizes: 'summarizes', exposes: 'exposes', associated_with: 'associated', serves: 'serves', discovered_on: 'discovered on', leads_to: 'leads to', enables: 'enables',
    exploits: 'exploits', contains: 'contains', part_of: 'part of', links_vuln: 'links finding'
};

const VERDICTS = {
    confirmed: 'Confirmed', open: 'Pending', reported: 'Awaiting review', inconclusive: 'Inconclusive',
    unreviewed: 'Unreviewed', refuted: 'Refuted', false_positive: 'False positive', fixed: 'Fixed', ignored: 'Ignored'
};
const PENDING = new Set(['open', 'reported', 'unreviewed', 'inconclusive']);

function relationLabel(type, t) {
    const fallback = RELATIONS[type] || type || 'related';
    if (!t) return fallback;
    if (!type) return t('graph.relations.related', null, "related");
    return t(`graph.relations.${type}`, null, fallback);
}

function verdictLabel(verdict, t) {
    const fallback = VERDICTS[verdict];
    if (!t) return fallback || 'Status unrecorded';
    if (!verdict || !fallback) return t('graph.verdicts.unrecorded', null, "Status unrecorded");
    return t(`graph.verdicts.${verdict}`, null, fallback);
}

export function makeLineage(nodes, edges, project = false, t = null) {
    const byId = new Map(nodes.map(raw => {
        const kind = project ? raw.type : raw.kind;
        const result = project ? kind === 'vulnerability' : kind === 'finding';
        const verdict = project ? raw.vulnerability_status : raw.state;
        return [raw.id, {
            id: raw.id, kind, result, state: raw.state || raw.confidence, title: raw.title || raw.summary || raw.label || raw.id,
            status: result ? verdictLabel(verdict, t) : '',
            group: result && (verdict === 'confirmed' ? 'confirmed' : PENDING.has(verdict) ? 'pending' : '')
        }];
    }));
    const incoming = new Map(), outgoing = new Map();
    for (const id of byId.keys()) {
        incoming.set(id, []);
        outgoing.set(id, []);
    }
    const links = [];
    for (const raw of edges) {
        let {source, target} = raw;
        if (!byId.has(source) || !byId.has(target)) continue;
        const type = raw.type || raw.relation;
        // Older project records express "finding discovered_on target". For
        // reading, start at the asset in either spelling of this relation.
        if (project && type === 'discovered_on' && byId.get(target).kind === 'target' && byId.get(source).kind !== 'target') {
            [source, target] = [target, source];
        }
        const edge = {source, target, type, label: relationLabel(type, t), tentative: raw.confidence === 'tentative'};
        links.push(edge);
        incoming.get(target).push(edge);
        outgoing.get(source).push(edge);
    }
    return {byId, incoming, outgoing, links};
}

// Breadth-first distances also terminate on historical graphs with feedback edges.
function distances(graph, start, reverse, certainOnly = false) {
    const distance = new Map([[start, 0]]);
    const queue = [start];
    for (const id of queue) {
        const edges = (reverse ? graph.incoming : graph.outgoing).get(id) || [];
        for (const edge of edges) {
            const next = reverse ? edge.source : edge.target;
            if (distance.has(next) || (certainOnly && edge.tentative)) continue;
            distance.set(next, distance.get(id) + 1);
            queue.push(next);
        }
    }
    return distance;
}

export function readLineage(graph, anchor, focused, allSources, t = null) {
    const sources = distances(graph, anchor, true);
    const direct = new Set(graph.incoming.get(anchor)?.map(e => e.source));
    const included = new Set([anchor]);
    for (const [id, depth] of sources) {
        if (!focused || allSources || depth <= 1) included.add(id);
    }
    const links = graph.links.filter(e => included.has(e.source) && included.has(e.target)
        && (!focused || allSources || e.target === anchor));
    const outcomes = {confirmed: 0, pending: 0};
    const sourceCount = included.size - 1;
    if (focused) {
        const downstream = distances(graph, anchor, false);
        const certain = distances(graph, anchor, false, true);
        const directByTarget = new Map();
        for (const edge of graph.outgoing.get(anchor) || []) {
            if (!directByTarget.has(edge.target)) directByTarget.set(edge.target, []);
            directByTarget.get(edge.target).push(edge);
        }
        for (const [id, depth] of downstream) {
            if (!depth || !graph.byId.get(id)?.group) continue;
            if (graph.byId.get(id).group === 'confirmed') outcomes.confirmed++;
            else outcomes.pending++;
            included.add(id);
            const directEdges = directByTarget.get(id);
            if (directEdges) {
                for (const edge of directEdges) if (!links.includes(edge)) links.push(edge);
            } else {
                const hops = (certain.get(id) ?? depth) - 1;
                const label = t ? t('graph.viaCount', { count: hops }, 'via ' + hops) : ('via ' + hops);
                links.push({source: anchor, target: id, label, indirect: true, tentative: !certain.has(id)});
            }
        }
    }
    return {nodes: [...included].map(id => graph.byId.get(id)).filter(Boolean), links, outcomes, sourceCount,
        moreSources: focused && sources.size > direct.size + 1};
}
