import { api } from '../../lib/http';
import { translate } from '../../lib/messages.js';

export const PROVIDER_META = {
    arl: {
        id: 'arl',
        version: '2.6.3',
        logo: '/static/images/asm/arl.png',
        supportsPresets: true,
        defaultAuthType: 'password',
        get label() { return translate('asmScan.providers.arlLabel', null, "ARL / Lighthouse"); },
        get summary() { return translate('asmScan.providers.arlSummary', null, "Asset lighthouse system supporting subdomain brute force, port/service fingerprinting, site identification, file leak detection, Nuclei and weak password policies."); }
    },
    xingrin: {
        id: 'xingrin',
        version: 'v1.5.8',
        logo: '/static/images/asm/xingrin.png',
        supportsPresets: false,
        defaultAuthType: 'password',
        get label() { return translate('asmScan.providers.xingrinLabel', null, "XingRin"); },
        get summary() { return translate('asmScan.providers.xingrinSummary', null, "XingRin pipeline scanning platform supporting Subfinder/Naabu/HTTPX/Katana/FFUF/Playwright/Nuclei."); }
    },
    scopesentry: {
        id: 'scopesentry',
        label: 'ScopeSentry',
        version: 'v1.9.3',
        logo: '/static/images/asm/scopesentry.png',
        supportsPresets: true,
        defaultAuthType: 'password',
        get summary() { return translate('asmScan.providers.scopesentrySummary', null, "Distributed attack surface management platform supporting multi-node template scanning, subdomain takeover, crawling, sensitive information and POC scanning."); }
    }
};

export function providerMeta(provider) {
    const key = String(provider || '').toLowerCase();
    return PROVIDER_META[key] || {
        id: key || 'unknown',
        label: provider || translate('asmScan.providers.unknown', null, "Unknown platform"),
        version: '',
        logo: '',
        supportsPresets: false,
        defaultAuthType: 'password',
        summary: ''
    };
}

export const TASK_STATUS_META = {
    submitted: { color: 'blue', get label() { return translate('asmScan.status.submitted', null, "Submitted"); } },
    running: { color: 'blue', get label() { return translate('asmScan.status.running', null, "Scanning"); } },
    waiting: { color: 'cyan', get label() { return translate('asmScan.status.waiting', null, "Queued"); } },
    scheduled: { color: 'purple', get label() { return translate('asmScan.status.scheduled', null, "Scheduled"); } },
    completed: { color: 'green', get label() { return translate('asmScan.status.completed', null, "Completed"); } },
    stopped: { color: 'amber', get label() { return translate('asmScan.status.stopped', null, "Stopped"); } },
    failed: { color: 'red', get label() { return translate('asmScan.status.failed', null, "Failed"); } }
};

export function taskStatusMeta(status) {
    const key = String(status || '').toLowerCase();
    return TASK_STATUS_META[key] || { color: 'grey', label: status || translate('tasks.unknown', null, "Unknown") };
}

export const SYNC_STATUS_META = {
    waiting: { color: 'grey', get label() { return translate('asmScan.status.syncWaiting', null, "Waiting for completion"); } },
    pending: { color: 'cyan', get label() { return translate('asmScan.status.syncPending', null, "Pending localization"); } },
    syncing: { color: 'blue', get label() { return translate('asmScan.status.syncing', null, "Localizing"); } },
    completed: { color: 'green', get label() { return translate('asmScan.status.syncCompleted', null, "Localized"); } },
    partial: { color: 'amber', get label() { return translate('asmScan.status.syncPartial', null, "Partially completed"); } },
    failed: { color: 'red', get label() { return translate('asmScan.status.syncFailed', null, "Sync failed"); } }
};

export function syncStatusMeta(status) {
    const key = String(status || '').toLowerCase();
    return SYNC_STATUS_META[key] || { color: 'grey', label: status || translate('tasks.unknown', null, "Unknown") };
}

export const CONTINUATION_STATUS_META = {
    waiting: { color: 'cyan', get label() { return translate('asmScan.status.contWaiting', null, "Waiting for scan and localization"); } },
    ready: { color: 'blue', get label() { return translate('asmScan.status.contReady', null, "Ready for delivery"); } },
    queued: { color: 'blue', get label() { return translate('asmScan.status.contQueued', null, "Awaiting current turn to become idle"); } },
    running: { color: 'indigo', get label() { return translate('asmScan.status.contRunning', null, "Resuming Agent"); } },
    retry: { color: 'amber', get label() { return translate('asmScan.status.contRetry', null, "Awaiting retry"); } },
    completed: { color: 'green', get label() { return translate('asmScan.status.contCompleted', null, "Wake-up completed"); } },
    agent_consumed: { color: 'teal', get label() { return translate('asmScan.status.contAgentConsumed', null, "Agent has already read it"); } },
    user_stopped: { color: 'amber', get label() { return translate('asmScan.status.contUserStopped', null, "Cancelled by user stopping the conversation"); } },
    cancelled: { color: 'grey', get label() { return translate('asmScan.status.contCancelled', null, "Cancelled because scan terminated"); } },
    failed: { color: 'red', get label() { return translate('asmScan.status.contFailed', null, "Wake-up failed"); } }
};

export function continuationStatusMeta(status) {
    const key = String(status || '').toLowerCase();
    return CONTINUATION_STATUS_META[key] || { color: 'grey', label: status || translate('tasks.unknown', null, "Unknown") };
}

export const RESOURCE_STATUS_META = {
    connected: { color: 'green', get label() { return translate('asmScan.status.resConnected', null, "Connected"); } },
    ok: { color: 'green', get label() { return translate('asmScan.status.resConnected', null, "Connected"); } },
    error: { color: 'red', get label() { return translate('asmScan.status.resError', null, "Connection error"); } },
    failed: { color: 'red', get label() { return translate('asmScan.status.resError', null, "Connection error"); } },
    unknown: { color: 'grey', get label() { return translate('asmScan.status.resUnknown', null, "Not tested"); } }
};

export function resourceStatusMeta(status, enabled = true) {
    if (!enabled) return { color: 'grey', label: translate('asmScan.status.resDisabled', null, "Disabled") };
    const key = String(status || '').toLowerCase();
    return RESOURCE_STATUS_META[key] || { color: 'grey', label: status || translate('asmScan.status.resUnknown', null, "Not tested") };
}

export const PRESET_META = {
    quick_discovery: { color: 'cyan', get badge() { return translate('asmScan.preset.quickDiscovery', null, "Low load"); } },
    information_collection: { color: 'blue', get badge() { return translate('asmScan.preset.informationCollection', null, "Information collection"); } },
    vulnerability_assessment: { color: 'orange', get badge() { return translate('asmScan.preset.vulnerabilityAssessment', null, "Vulnerability check"); } },
    full_scan: { color: 'red', get badge() { return translate('asmScan.preset.fullScan', null, "Full scan"); } }
};

export function presetMeta(presetId, level) {
    return PRESET_META[presetId] || { color: 'blue', badge: level || translate('asmScan.preset.fallback', null, "Preset") };
}

export function defaultTaskCenterPrompt() {
    return translate('asmScan.prompt.taskCenter', null, "ASM scan results are complete and localized.\nPlatform: {{provider}}\nResource ID: {{resource_id}}\nType: {{task_type}}\nTask ID: {{task_id}}\nTask name: {{task_name}}\nTargets: {{targets}}\nResult sync status: {{sync_status}}\n\nThis auto-analysis task was started by the ASM task center after the scan results and screenshots were fully localized. Use the resource ID and task ID above to read localized assets, vulnerabilities and screenshots via ASM MCP; when necessary, call asm_import_assets / asm_import_vulnerabilities to persist them into the project asset library and vulnerability management, and provide a security conclusion.");
}

export const asmApi = {
    listResources: () => api.get('/asm/resources'),
    createResource: body => api.post('/asm/resources', body),
    updateResource: (id, body) => api.put(`/asm/resources/${encodeURIComponent(id)}`, body),
    deleteResource: id => api.del(`/asm/resources/${encodeURIComponent(id)}`),
    testResource: id => api.post(`/asm/resources/${encodeURIComponent(id)}/test`),
    getTaskProfile: id => api.get(`/asm/resources/${encodeURIComponent(id)}/task-profile`),
    listTaskOptions: (id, query) => api.get(`/asm/resources/${encodeURIComponent(id)}/task-options`, query),
    createTemplate: (id, body) => api.post(`/asm/resources/${encodeURIComponent(id)}/templates`, body),
    createTask: (id, body) => api.post(`/asm/resources/${encodeURIComponent(id)}/tasks`, body),

    listTasks: query => api.get('/asm/tasks', query),
    getTask: id => api.get(`/asm/tasks/${encodeURIComponent(id)}`),
    syncTask: id => api.post(`/asm/tasks/${encodeURIComponent(id)}/sync`),
    stopTask: id => api.post(`/asm/tasks/${encodeURIComponent(id)}/stop`),
    listTaskResults: (id, query) => api.get(`/asm/tasks/${encodeURIComponent(id)}/results`, query),
    getTaskResultDetail: (id, query) => api.get(`/asm/tasks/${encodeURIComponent(id)}/results/detail`, query),
    syncTaskResults: id => api.post(`/asm/tasks/${encodeURIComponent(id)}/results/sync`),
    syncTaskScreenshots: id => api.post(`/asm/tasks/${encodeURIComponent(id)}/screenshots/sync`),

    importTaskAssets: (id, body) => api.post(`/asm/tasks/${encodeURIComponent(id)}/import-assets`, body),
    importTaskVulnerabilities: (id, body) => api.post(`/asm/tasks/${encodeURIComponent(id)}/import-vulnerabilities`, body),

    listContinuations: query => api.get('/asm/agent-continuations', query),
    fetchScreenshotBlobUrl: async screenshotId => {
        const res = await api.raw(`/asm/screenshots/${encodeURIComponent(screenshotId)}/content`);
        const blob = await res.blob();
        return URL.createObjectURL(blob);
    }
};
