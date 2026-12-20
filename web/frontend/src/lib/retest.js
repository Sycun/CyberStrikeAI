/**
 * Cross-page handoff for vulnerability retests: after creating a branch on the
 * vulnerability page, store the pending prompt; when the chat page loads the
 * matching branch, it consumes and sends it automatically. sessionStorage keeps
 * it recoverable across refreshes.
 */
export const RETEST_AUTOSEND_KEY = 'csai-retest-autosend';

function readEntry() {
    try {
        const raw = sessionStorage.getItem(RETEST_AUTOSEND_KEY);
        return raw ? JSON.parse(raw) : null;
    } catch (error) {
        return null;
    }
}

export function queueRetestAutosend(conversationId, prompt) {
    try {
        sessionStorage.setItem(RETEST_AUTOSEND_KEY, JSON.stringify({
            conversationId: String(conversationId || ''),
            prompt: String(prompt || '')
        }));
    } catch (error) { /* storage unavailable */ }
}

export function peekRetestAutosend(conversationId) {
    const entry = readEntry();
    return entry && entry.conversationId === conversationId ? entry : null;
}

export function consumeRetestAutosend(conversationId) {
    if (!peekRetestAutosend(conversationId)) return;
    try {
        sessionStorage.removeItem(RETEST_AUTOSEND_KEY);
    } catch (error) { /* storage unavailable */ }
}
