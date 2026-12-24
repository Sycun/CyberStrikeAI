import { api } from '../../lib/http';
import { translate } from '../../lib/messages.js';

export const PROVIDER_META = {
    arl: {
        id: 'arl',
        version: '2.6.3',
        logo: '/static/images/asm/arl.png',
        supportsPresets: true,
        defaultAuthType: 'password',
        get label() { return translate('asmScan.providers.arlLabel', null, 'ARL / 灯塔'); },
        get summary() { return translate('asmScan.providers.arlSummary', null, '资产灯塔系统，支持子域爆破、端口/服务指纹、站点识别、文件泄露、Nuclei 与弱口令策略。'); }
    },
    lunafox: {
        id: 'lunafox',
        version: 'v1',
        logo: '/static/images/asm/lunafox.png',
        supportsPresets: false,
        defaultAuthType: 'password',
        get label() { return translate('asmScan.providers.lunafoxLabel', null, 'LunaFox / 月狐'); },
        get summary() { return translate('asmScan.providers.lunafoxSummary', null, '月狐（XingRin 演进版）分布式攻击面管理平台，支持工作流编排、Subfinder/Naabu/HTTPX/Katana/FFUF/Chromium/Nuclei 与原生 MCP。'); }
    },
    xingrin: {
        id: 'xingrin',
        version: 'v1.5.8',
        logo: '/static/images/asm/xingrin.png',
        supportsPresets: false,
        defaultAuthType: 'password',
        get label() { return translate('asmScan.providers.xingrinLabel', null, 'XingRin / 星环'); },
        get summary() { return translate('asmScan.providers.xingrinSummary', null, '星环流水线扫描平台，支持 Subfinder/Naabu/HTTPX/Katana/FFUF/Playwright/Nuclei。'); }
    },
    scopesentry: {
        id: 'scopesentry',
        label: 'ScopeSentry',
        version: 'v1.9.3',
        logo: '/static/images/asm/scopesentry.png',
        supportsPresets: true,
        defaultAuthType: 'password',
        get summary() { return translate('asmScan.providers.scopesentrySummary', null, '分布式攻击面管理平台，支持多节点模板扫描、子域接管、爬虫、敏感信息与 POC 扫描。'); }
    }
};

export function providerMeta(provider) {
    const key = String(provider || '').toLowerCase();
    return PROVIDER_META[key] || {
        id: key || 'unknown',
        label: provider || translate('asmScan.providers.unknown', null, '未知平台'),
        version: '',
        logo: '',
        supportsPresets: false,
        defaultAuthType: 'password',
        summary: ''
    };
}

export const TASK_STATUS_META = {
    submitted: { color: 'blue', get label() { return translate('asmScan.status.submitted', null, '已提交'); } },
    running: { color: 'blue', get label() { return translate('asmScan.status.running', null, '扫描中'); } },
    waiting: { color: 'cyan', get label() { return translate('asmScan.status.waiting', null, '排队等待'); } },
    scheduled: { color: 'purple', get label() { return translate('asmScan.status.scheduled', null, '定时定义'); } },
    completed: { color: 'green', get label() { return translate('asmScan.status.completed', null, '已完成'); } },
    stopped: { color: 'amber', get label() { return translate('asmScan.status.stopped', null, '已停止'); } },
    failed: { color: 'red', get label() { return translate('asmScan.status.failed', null, '失败'); } }
};

export function taskStatusMeta(status) {
    const key = String(status || '').toLowerCase();
    return TASK_STATUS_META[key] || { color: 'grey', label: status || translate('tasks.unknown', null, '未知') };
}

export const SYNC_STATUS_META = {
    waiting: { color: 'grey', get label() { return translate('asmScan.status.syncWaiting', null, '等待完成'); } },
    pending: { color: 'cyan', get label() { return translate('asmScan.status.syncPending', null, '待本地化'); } },
    syncing: { color: 'blue', get label() { return translate('asmScan.status.syncing', null, '本地化中'); } },
    completed: { color: 'green', get label() { return translate('asmScan.status.syncCompleted', null, '已本地化'); } },
    partial: { color: 'amber', get label() { return translate('asmScan.status.syncPartial', null, '部分完成'); } },
    failed: { color: 'red', get label() { return translate('asmScan.status.syncFailed', null, '同步失败'); } }
};

export function syncStatusMeta(status) {
    const key = String(status || '').toLowerCase();
    return SYNC_STATUS_META[key] || { color: 'grey', label: status || translate('tasks.unknown', null, '未知') };
}

export const CONTINUATION_STATUS_META = {
    waiting: { color: 'cyan', get label() { return translate('asmScan.status.contWaiting', null, '等待扫描与本地化'); } },
    ready: { color: 'blue', get label() { return translate('asmScan.status.contReady', null, '就绪待投递'); } },
    queued: { color: 'blue', get label() { return translate('asmScan.status.contQueued', null, '等待当前回合空闲'); } },
    running: { color: 'indigo', get label() { return translate('asmScan.status.contRunning', null, '正在续跑 Agent'); } },
    retry: { color: 'amber', get label() { return translate('asmScan.status.contRetry', null, '等待重试'); } },
    completed: { color: 'green', get label() { return translate('asmScan.status.contCompleted', null, '已唤醒完成'); } },
    agent_consumed: { color: 'teal', get label() { return translate('asmScan.status.contAgentConsumed', null, 'Agent 已主动读取'); } },
    user_stopped: { color: 'amber', get label() { return translate('asmScan.status.contUserStopped', null, '用户停止对话已取消'); } },
    cancelled: { color: 'grey', get label() { return translate('asmScan.status.contCancelled', null, '扫描终止已取消'); } },
    failed: { color: 'red', get label() { return translate('asmScan.status.contFailed', null, '唤醒失败'); } }
};

export function continuationStatusMeta(status) {
    const key = String(status || '').toLowerCase();
    return CONTINUATION_STATUS_META[key] || { color: 'grey', label: status || translate('tasks.unknown', null, '未知') };
}

export const RESOURCE_STATUS_META = {
    connected: { color: 'green', get label() { return translate('asmScan.status.resConnected', null, '连接正常'); } },
    ok: { color: 'green', get label() { return translate('asmScan.status.resConnected', null, '连接正常'); } },
    error: { color: 'red', get label() { return translate('asmScan.status.resError', null, '连接异常'); } },
    failed: { color: 'red', get label() { return translate('asmScan.status.resError', null, '连接异常'); } },
    unknown: { color: 'grey', get label() { return translate('asmScan.status.resUnknown', null, '未测试'); } }
};

export function resourceStatusMeta(status, enabled = true) {
    if (!enabled) return { color: 'grey', label: translate('asmScan.status.resDisabled', null, '已停用') };
    const key = String(status || '').toLowerCase();
    return RESOURCE_STATUS_META[key] || { color: 'grey', label: status || translate('asmScan.status.resUnknown', null, '未测试') };
}

export const PRESET_META = {
    quick_discovery: { color: 'cyan', get badge() { return translate('asmScan.preset.quickDiscovery', null, '低负载'); } },
    information_collection: { color: 'blue', get badge() { return translate('asmScan.preset.informationCollection', null, '信息收集'); } },
    vulnerability_assessment: { color: 'orange', get badge() { return translate('asmScan.preset.vulnerabilityAssessment', null, '漏洞巡检'); } },
    full_scan: { color: 'red', get badge() { return translate('asmScan.preset.fullScan', null, '全量扫描'); } }
};

export function presetMeta(presetId, level) {
    return PRESET_META[presetId] || { color: 'blue', badge: level || translate('asmScan.preset.fallback', null, '预设') };
}

export function defaultTaskCenterPrompt() {
    return translate('asmScan.prompt.taskCenter', null, `ASM 扫描结果已完成并已本地化。
平台：{{provider}}
资源 ID：{{resource_id}}
类型：{{task_type}}
任务 ID：{{task_id}}
任务名称：{{task_name}}
目标：{{targets}}
结果同步状态：{{sync_status}}

这是由 ASM 任务中心在扫描结果与截图全部本地化后启动的自动分析任务。请使用上述资源 ID 和任务 ID，通过 ASM MCP 读取本地化的资产、漏洞与截图结果，必要时调用 asm_import_assets / asm_import_vulnerabilities 沉淀到项目资产库和漏洞管理，并给出安全结论。`);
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
