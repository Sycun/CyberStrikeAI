import { api } from '../../lib/http';

const conversationPath = id => `/conversations/${encodeURIComponent(id)}`;

export function archiveConversation(id, archived) {
    return api.put(`${conversationPath(id)}/archive`, { archived });
}

export function previewLedger(id, payload) {
    return api.post(`${conversationPath(id)}/archive-ledger/preview`, payload);
}

export function commitLedger(id, payload) {
    return api.post(`${conversationPath(id)}/archive-ledger/commit`, payload);
}

export function ledgerCounts(result) {
    return {
        created: Number(result?.facts_created || 0),
        updated: Number(result?.facts_updated || 0)
    };
}

export async function archiveBatch(ids, { archived = true, summarize = false, projectId, aiChannelId }) {
    const result = await api.post('/conversations/batch-archive', {
        ids, archived, summarize,
        projectId: projectId || undefined,
        aiChannelId: aiChannelId || undefined
    });
    return {
        succeeded: Array.isArray(result?.succeeded) ? result.succeeded.length : 0,
        failed: Array.isArray(result?.failed) ? result.failed.length : 0,
        ...ledgerCounts(result)
    };
}
