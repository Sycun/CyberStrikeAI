import { api, getAuthToken } from '../../lib/http';
import { translate } from '../../lib/messages.js';

export function newIdempotencyKey(prefix = 'op') {
    if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
        return `${prefix}-${crypto.randomUUID()}`;
    }
    return `${prefix}-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
}

const ERROR_KEYS = {
    plugin_bearer_required: ['pluginHub.errorBearerRequired', 'Bearer authentication is required for Plugin Hub'],
    plugin_invalid_request: ['pluginHub.errorInvalidRequest', 'Invalid request parameters. Check plugin ID (lowercase letters, digits, hyphens), title, and repository URL'],
    plugin_invalid_source: ['pluginHub.errorInvalidSource', 'Only public GitHub HTTPS URLs and valid Git refs are supported'],
    plugin_ambiguous_git_ref: ['pluginHub.errorAmbiguousRef', 'Ref matches both a branch and a tag; specify refs/heads/... or refs/tags/...'],
    plugin_source_not_found: ['pluginHub.errorSourceNotFound', 'Repository or revision not found'],
    plugin_invalid_manifest: ['pluginHub.errorInvalidManifest', 'Plugin manifest failed schema or security validation'],
    plugin_github_rate_limited: ['pluginHub.errorRateLimited', 'GitHub API rate limit exceeded; configure plugins.egress.github_token_env'],
    plugin_source_unavailable: ['pluginHub.errorSourceUnavailable', 'Upstream repository unreachable; check network or plugin proxy settings'],
    plugin_manifest_required: ['pluginHub.errorManifestRequired', 'Repository has no csai-plugin.yaml; provide a manifest draft'],
    plugin_manifest_source_mismatch: ['pluginHub.errorSourceMismatch', 'Manifest repository or revision does not match the inspected source'],
    plugin_artifact_not_approved: ['pluginHub.errorArtifactNotApproved', 'Host approval policy rejected this artifact digest'],
    plugin_operation_conflict: ['pluginHub.errorOperationConflict', 'Another operation is already in progress for this plugin'],
    plugin_plan_stale: ['pluginHub.errorPlanStale', 'Install plan expired or already consumed; generate a new plan'],
    plugin_runtime_unavailable: ['pluginHub.errorRuntimeUnavailable', 'Plugin runtime supervisor is not ready'],
    plugin_artifact_unavailable: ['pluginHub.errorArtifactUnavailable', 'No matching artifact or container image for this host architecture'],
    plugin_llm_binding_invalid: ['pluginHub.errorLLMBindingInvalid', 'Invalid channel or protocol incompatible with this plugin'],
    plugin_llm_gateway_unavailable: ['pluginHub.errorLLMGatewayUnavailable', 'CSAI plugin LLM gateway is unavailable'],
    plugin_web_unavailable: ['pluginHub.errorWebUnavailable', 'Plugin WebUI proxy is unavailable or app is not healthy'],
    plugin_embed_origin_or_permission_rejected: ['pluginHub.errorEmbedRejected', 'Permission denied or invalid origin for plugin workspace'],
    plugin_record_not_found: ['pluginHub.errorNotFound', 'Plugin record or plan not found'],
    docker_cli_missing: ['pluginHub.errorDockerCliMissing', 'Docker CLI / Engine is not installed on this host; container plugins cannot start'],
    docker_daemon_unavailable: ['pluginHub.errorDockerDaemonUnavailable', 'Docker daemon is not running or the current user lacks permission to access docker.sock'],
    docker_compose_missing: ['pluginHub.errorDockerComposeMissing', 'Docker Compose v2 CLI plugin is missing on this host'],
    docker_engine_unsupported: ['pluginHub.errorDockerEngineUnsupported', 'Host Docker Engine version does not meet the isolation requirement'],
    docker_socket_missing: ['pluginHub.errorDockerSocketMissing', '/var/run/docker.sock is not mounted inside the container'],
    git_missing: ['pluginHub.errorGitMissing', 'Git is not installed on this host'],
    plugin_install_failed: ['pluginHub.errorInstallFailed', 'Plugin installation failed; inspect logs or hand off to CSAI Agent to diagnose']
};

export function pluginErrorText(t, error, fallback) {
    const code = typeof error === 'string'
        ? error
        : (error?.payload?.error || (typeof error?.message === 'string' ? error.message : ''));
    const entry = ERROR_KEYS[code];
    if (entry) {
        return t(entry[0], null, entry[1]);
    }
    return (typeof error === 'string' ? error : error?.message) || fallback || t('common.loadFailed', null, "Load failed");
}

export function buildDriverFixPrompt({ driver, probe, hostOS, hostArch, pluginTitle }) {
    const os = hostOS || 'unknown';
    const arch = hostArch || 'unknown';
    const code = probe?.code || 'unavailable';
    const lines = [
        translate('pluginHub.fixPromptIntro', { driver }, "Please install and configure the missing runtime driver \"{{driver}}\" for the plugin platform on this CyberStrikeAI host."),
        '',
        translate('pluginHub.fixPromptDiagHeading', null, "### Current diagnostics"),
        translate('pluginHub.fixPromptHostLine', { os, arch }, "- Host platform: {{os}}/{{arch}}"),
        translate('pluginHub.fixPromptDriverLine', { driver }, "- Missing driver: {{driver}}"),
        translate('pluginHub.fixPromptCodeLine', { code }, "- Probe error code: {{code}}"),
        probe?.guidance ? translate('pluginHub.fixPromptGuidanceLine', { guidance: probe.guidance }, "- Official guidance: {{guidance}}") : '',
        probe?.install_command ? translate('pluginHub.fixPromptInstallCommandLine', { command: probe.install_command }, "- Reference install command: `{{command}}`") : '',
        pluginTitle ? translate('pluginHub.fixPromptPluginLine', { title: pluginTitle }, "- Plugin to install: {{title}}") : '',
        '',
        translate('pluginHub.fixPromptStepsHeading', null, "### Please help with the following steps"),
        translate('pluginHub.fixPromptStep1', null, "1. First check the host OS distribution, the current user, the package manager, the target dependencies (such as Docker / Docker Compose / Git), and the service/permission status;"),
        translate('pluginHub.fixPromptStep2', null, "2. Install and start the missing dependencies using official package sources or trusted methods (clearly explain any sudo or system changes and obtain approval);"),
        translate('pluginHub.fixPromptStep3', null, "3. If Docker is installed, also confirm that `dockerd` starts on boot, Compose v2 is available, and that the user running CyberStrikeAI has permission to access `/var/run/docker.sock`;"),
        translate('pluginHub.fixPromptStep4', null, "4. Run verification commands to confirm the driver works properly (for example `docker version && docker compose version` or `git --version`);"),
        translate('pluginHub.fixPromptStep5', null, "5. When done, tell me whether the CyberStrikeAI service needs to be restarted (for example after adding the `docker` user group) so I can return to the Capability Platform and continue the one-click plugin installation.")
    ].filter(Boolean);
    return lines.join('\n');
}

export function buildPluginTroubleshootPrompt({ install, logs, hostOS, hostArch }) {
    const tail = (Array.isArray(logs) ? logs : [])
        .slice(-40)
        .map(item => `[${item.created_at || ''}] ${item.line}`)
        .join('\n');
    const title = install?.title || install?.plugin_id || translate('pluginHub.troubleshootUnknownPlugin', null, "Unknown plugin");
    const hostArchSuffix = hostArch || '';
    const lines = [
        translate('pluginHub.troubleshootPromptIntro', { title }, "Installing/running the plugin \"{{title}}\" failed in the CyberStrikeAI plugin capability platform. Please help me find the root cause and fix the missing runtime environment or dependencies directly on the host."),
        '',
        translate('pluginHub.troubleshootDiagHeading', null, "### Plugin status and diagnostics"),
        translate('pluginHub.troubleshootNameLine', { name: install?.title || '—', id: install?.plugin_id || '—' }, "- Plugin name: {{name}} ({{id}})"),
        translate('pluginHub.troubleshootInstanceLine', { id: install?.id || '—' }, "- Instance ID: {{id}}"),
        translate('pluginHub.troubleshootDriverLine', { driver: install?.driver || '—' }, "- Runtime driver: {{driver}}"),
        translate('pluginHub.troubleshootStateLine', { state: install?.observed_state || 'failed' }, "- Current state: {{state}}"),
        translate('pluginHub.troubleshootErrorCodeLine', { code: install?.last_error_code || 'plugin_install_failed' }, "- Latest error code: {{code}}"),
        install?.repository ? translate('pluginHub.troubleshootRepoLine', { repo: install.repository }, "- Source repository: {{repo}}") : '',
        hostOS ? translate('pluginHub.troubleshootHostLine', { os: hostOS, arch: hostArchSuffix }, "- Host platform: {{os}}/{{arch}}") : '',
        '',
        translate('pluginHub.troubleshootLogsHeading', null, "### Latest redacted plugin logs"),
        '```text',
        tail || translate('pluginHub.troubleshootLogsEmpty', null, "(No log output yet; please inspect the host runtime environment for this driver directly)"),
        '```',
        '',
        translate('pluginHub.troubleshootStepsHeading', null, "### Please help with the following"),
        translate('pluginHub.troubleshootStep1', null, "1. Locate the root cause from the error code and logs (for example missing Docker / Compose / Git / Go / Node.js, dockerd not running, insufficient docker.sock permissions, port or network issues);"),
        translate('pluginHub.troubleshootStep2', null, "2. If the runtime environment or dependencies are missing, please install and configure them directly on the host (confirm any privilege escalation or system changes through approval);"),
        translate('pluginHub.troubleshootStep3', null, "3. Verify that the host dependencies are working again and tell me that I can go back to the Capability Platform and click Retry/Start directly.")
    ].filter(Boolean);
    return lines.join('\n');
}

export function stateColor(state) {
    switch (String(state || '').toLowerCase()) {
        case 'healthy': return 'green';
        case 'starting':
        case 'installing':
        case 'stopping': return 'blue';
        case 'degraded':
        case 'cleanup_pending': return 'amber';
        case 'failed': return 'red';
        case 'stopped':
        case 'removed':
        default: return 'grey';
    }
}

export function stateLabel(t, state) {
    const map = {
        healthy: ['pluginHub.stateHealthy', 'Running'],
        starting: ['pluginHub.stateStarting', 'Starting'],
        installing: ['pluginHub.stateInstalling', 'Installing'],
        stopping: ['pluginHub.stateStopping', 'Stopping'],
        stopped: ['pluginHub.stateStopped', 'Stopped'],
        degraded: ['pluginHub.stateDegraded', 'Degraded'],
        failed: ['pluginHub.stateFailed', 'Failed'],
        cleanup_pending: ['pluginHub.stateCleanupPending', 'Cleanup Pending'],
        removed: ['pluginHub.stateRemoved', 'Removed']
    };
    const item = map[String(state || '').toLowerCase()];
    return item ? t(item[0], null, item[1]) : (state || '—');
}

export function driverLabel(t, driver) {
    const map = {
        auto: ['pluginHub.driverAuto', 'Auto (Release → Git → Container)'],
        release: ['pluginHub.driverRelease', 'Release Binary'],
        git: ['pluginHub.driverGit', 'Git Source Build'],
        container: ['pluginHub.driverContainer', 'Docker / Compose'],
        compose: ['pluginHub.driverCompose', 'Docker Compose']
    };
    const item = map[String(driver || '').toLowerCase()];
    return item ? t(item[0], null, item[1]) : (driver || '—');
}

export const pluginApi = {
    listCatalog: () => api.get('/plugins/catalog'),
    saveCatalog: body => api.post('/plugins/catalog', body),
    deleteCatalog: id => api.del(`/plugins/catalog/${encodeURIComponent(id)}`),
    restoreCatalog: () => api.post('/plugins/catalog/restore', {}),
    listInstalls: () => api.get('/plugins/installs'),
    getInstall: id => api.get(`/plugins/installs/${encodeURIComponent(id)}`),
    listLLMChannels: () => api.get('/plugins/llm/channels'),
    probes: (isolation = 'standard') => api.get('/plugins/runtime/probes', { isolation }),
    inspectGit: (repository, revision) => api.post('/plugins/imports/inspect', {
        repository: repository.trim(),
        revision: (revision || '').trim()
    }),
    createPlan: (payload, options) => api.post('/plugins/install-plans', payload, options),
    createCatalogPlan: (id, options) => pluginApi.createPlan({
        catalog_id: id, driver: 'auto', isolation: 'standard'
    }, options),
    install: ({ planId, planDigest, autoBindLLM }) => api.post('/plugins/installs', {
        kind: 'install',
        plan_id: planId,
        plan_digest: planDigest,
        idempotency_key: newIdempotencyKey('install'),
        auto_bind_llm: autoBindLLM
    }),
    operate: (id, kind, extra = {}) => api.post(`/plugins/installs/${encodeURIComponent(id)}/operations`, {
        kind,
        idempotency_key: newIdempotencyKey(kind),
        ...extra
    }),
    getOperation: id => api.get(`/plugins/operations/${encodeURIComponent(id)}`),
    readLogs: (id, after = 0, limit = 100) => api.get(`/plugins/installs/${encodeURIComponent(id)}/logs`, { after, limit }),
    issueEmbedSession: id => api.post(`/plugins/installs/${encodeURIComponent(id)}/embed-sessions`, {}),
    patchLLM: (id, body) => api.patch(`/plugins/installs/${encodeURIComponent(id)}/llm`, body)
};

/**
 * Subscribe to the redacted plugin log SSE stream (uses fetch + Bearer token because EventSource cannot send an Authorization header).
 */
export function streamPluginLogs(installId, { after = 0, onEntry, onError, onClose } = {}) {
    const controller = new AbortController();
    const token = getAuthToken();
    const headers = { Accept: 'text/event-stream' };
    if (token) headers.Authorization = `Bearer ${token}`;
    const url = `/api/plugins/installs/${encodeURIComponent(installId)}/logs?after=${encodeURIComponent(String(after))}`;

    (async () => {
        try {
            const response = await fetch(url, { method: 'GET', headers, signal: controller.signal });
            if (response.status === 401) {
                window.dispatchEvent(new CustomEvent('csai:unauthorized'));
            }
            if (!response.ok || !response.body) {
                throw new Error(`HTTP ${response.status}`);
            }
            const reader = response.body.getReader();
            const decoder = new TextDecoder();
            let buffer = '';
            while (true) {
                const { done, value } = await reader.read();
                if (done) break;
                buffer += decoder.decode(value, { stream: true });
                let idx;
                while ((idx = buffer.indexOf('\n')) >= 0) {
                    const line = buffer.slice(0, idx).replace(/\r$/, '');
                    buffer = buffer.slice(idx + 1);
                    if (!line.startsWith('data:')) continue;
                    const raw = line.slice(5).trim();
                    if (!raw) continue;
                    try {
                        onEntry?.(JSON.parse(raw));
                    } catch {
                        // ignore malformed keepalive payload
                    }
                }
            }
            onClose?.();
        } catch (err) {
            if (err?.name === 'AbortError') {
                onClose?.();
                return;
            }
            onError?.(err);
        }
    })();

    return () => controller.abort();
}

export function starterManifestTemplate(inspection) {
    const repo = inspection?.repository || 'https://github.com/owner/repo';
    const rawName = repo.split('/').pop() || 'my-plugin';
    const id = rawName.toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '') || 'my-plugin';
    const hasContainer = (inspection?.candidates || []).includes('container');
    if (hasContainer) {
        return JSON.stringify({
            apiVersion: 'plugins.csai.io/v1',
            kind: 'WebPlugin',
            metadata: {
                id,
                title: rawName,
                summary: 'Imported container WebUI plugin',
                version: '1.0.0',
                repository: repo
            },
            distribution: [
                {
                    type: 'container',
                    mode: 'docker',
                    services: [
                        {
                            name: 'web',
                            role: 'web',
                            image: `ghcr.io/${repo.replace('https://github.com/', '').toLowerCase()}:latest`,
                            containerPort: 8080,
                            resources: { memoryMiB: 512, pids: 128 }
                        }
                    ]
                }
            ],
            web: { route: 'root', entryPath: '/', healthPath: '/', allowHealthRedirect: true },
            access: { mode: 'plugin_login' },
            permissions: { persistentData: false, modelGateway: false, egress: [] }
        }, null, 2);
    }
    return JSON.stringify({
        apiVersion: 'plugins.csai.io/v1',
        kind: 'WebPlugin',
        metadata: {
            id,
            title: rawName,
            summary: 'Imported Git WebUI plugin',
            version: '1.0.0',
            repository: repo
        },
        distribution: [
            {
                type: 'git',
                url: repo,
                revision: inspection?.resolved_ref || inspection?.commit || 'main',
                dependencies: [{ name: 'git', minVersion: '2.30' }, { name: 'go', minVersion: '1.22' }],
                build: [{ program: 'go', args: ['build', '-o', 'dist/app', '.'] }],
                outputRoot: 'dist'
            }
        ],
        launch: {
            entrypoint: 'app',
            env: { PORT: 'listen_port', HOST: 'listen_host' }
        },
        web: { route: 'root', entryPath: '/', healthPath: '/', allowHealthRedirect: true },
        access: { mode: 'platform' },
        permissions: { persistentData: false, modelGateway: false, egress: [] }
    }, null, 2);
}
