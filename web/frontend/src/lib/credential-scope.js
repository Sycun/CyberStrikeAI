/** 凭据适用目标/登录入口多值拆分、合并与候选项构建（深度测评与项目凭据库共用）。 */

export const MAX_CREDENTIAL_SCOPE_LENGTH = 2000;

const EXCLUSION_LINE_RE = /(排除|禁止|严禁|不得|exclude|out[- ]of[- ]scope)/i;
const AUTH_ENDPOINT_RE = /(login|signin|sign-in|sso|oauth|auth|session|token|cas|passport)/i;
const DECLARED_URL_RE = /https?:\/\/[^\s"'<>，。；！？、)）\]】]+/gi;

export function splitCredentialScopeText(raw) {
    const text = String(raw ?? '');
    if (!text.trim()) return [];
    const out = [];
    let buf = '';
    const flush = () => {
        const trimmed = buf.trim();
        buf = '';
        if (trimmed) out.push(trimmed);
    };
    for (let i = 0; i < text.length; i += 1) {
        const ch = text[i];
        if (ch === ';' || ch === '；' || ch === '，' || ch === '\n' || ch === '\r') {
            flush();
            continue;
        }
        if (ch === ',') {
            const cur = buf.trim();
            const rest = text.slice(i + 1);
            const nextSpace = rest.length > 0 && /\s/.test(rest[0]);
            const nextURL = /^https?:\/\//i.test(rest.trimStart());
            if (!cur.includes('://') || nextSpace || nextURL) {
                flush();
            } else {
                buf += ch;
            }
            continue;
        }
        buf += ch;
    }
    flush();
    return out;
}

export function parseCredentialScopes(value) {
    const list = Array.isArray(value) ? value : [value];
    const seen = new Set();
    const out = [];
    for (const item of list) {
        for (const token of splitCredentialScopeText(item)) {
            if (!seen.has(token)) {
                seen.add(token);
                out.push(token);
            }
        }
    }
    return out;
}

export function joinCredentialScopes(value) {
    return parseCredentialScopes(value).join('; ');
}

export function consumeDelimitedScopeInput(raw) {
    const text = String(raw ?? '');
    if (!text) return { committed: [], clear: false };
    const endsUnambiguous = /[;；，\r\n]\s*$/.test(text);
    const endsCommaSpace = /,\s+$/.test(text);
    const endsBareComma = /,$/.test(text) && !text.includes('://');
    if (!endsUnambiguous && !endsCommaSpace && !endsBareComma) {
        return { committed: [], clear: false };
    }
    const committed = parseCredentialScopes(text);
    return {
        committed,
        clear: committed.length > 0 || /^[;；，,\s]+$/.test(text)
    };
}

export function shouldSplitPastedScopeText(raw) {
    const text = String(raw ?? '');
    if (!text) return false;
    return /[;；，\r\n]/.test(text) || parseCredentialScopes(text).length > 1;
}

function resolveAssetOriginAndTarget(asset) {
    if (!asset || typeof asset !== 'object') return { origin: '', target: '' };
    const rawHost = String(asset.host || '').trim();
    if (/^https?:\/\//i.test(rawHost)) {
        const cleaned = rawHost.replace(/^(https?:\/\/[^/?#]+)\/+$/, '$1');
        const m = cleaned.match(/^(https?:\/\/[^/?#]+)/i);
        return { origin: m ? m[1] : cleaned, target: cleaned };
    }
    const base = String(asset.domain || asset.host || asset.ip || '').trim();
    if (!base) return { origin: '', target: '' };
    const port = Number(asset.port) || 0;
    const proto = String(asset.protocol || '').trim().toLowerCase();
    const hasPort = base.includes(':') && !base.startsWith('[');
    if (proto === 'https' || (!proto && port === 443)) {
        const hostPort = !hasPort && port > 0 && port !== 443 ? `${base}:${port}` : base;
        const origin = `https://${hostPort}`;
        return { origin, target: origin };
    }
    if (proto === 'http' || (!proto && port === 80)) {
        const hostPort = !hasPort && port > 0 && port !== 80 ? `${base}:${port}` : base;
        const origin = `http://${hostPort}`;
        return { origin, target: origin };
    }
    const hostPort = !hasPort && port > 0 ? `${base}:${port}` : base;
    return { origin: `https://${hostPort}`, target: hostPort };
}

function extractDeclaredUrls(texts) {
    const urls = [];
    for (const raw of texts || []) {
        const lines = String(raw || '').split(/\r?\n/);
        for (const line of lines) {
            if (!line.trim() || EXCLUSION_LINE_RE.test(line)) continue;
            const matches = line.match(DECLARED_URL_RE) || [];
            for (const m of matches) {
                const cleaned = m.replace(/[.,;:!?)]+$/, '').trim();
                if (cleaned) urls.push(cleaned);
            }
        }
    }
    return urls;
}

export function buildCredentialScopeCandidates({
    assets = [],
    graphNodes = [],
    declaredTexts = [],
    scopeTargets = [],
    existingCredentials = []
} = {}) {
    const assetOriginById = new Map();
    const assetTargets = [];
    for (const asset of Array.isArray(assets) ? assets : []) {
        const { origin, target } = resolveAssetOriginAndTarget(asset);
        if (asset?.id && origin) assetOriginById.set(String(asset.id), origin);
        if (target) assetTargets.push(target);
    }

    const authEndpoints = [];
    const otherEndpoints = [];
    for (const node of Array.isArray(graphNodes) ? graphNodes : []) {
        if (node?.kind !== 'endpoint') continue;
        let assetId = Array.isArray(node.asset_ids) && node.asset_ids.length ? String(node.asset_ids[0]) : '';
        let path = '';
        if (typeof node.body === 'string' && node.body.trim().startsWith('{')) {
            try {
                const parsed = JSON.parse(node.body);
                if (parsed?.asset_id) assetId = String(parsed.asset_id);
                if (typeof parsed?.path === 'string') path = parsed.path.trim();
            } catch {
                // Ignore malformed endpoint node payload.
            }
        }
        if (!path && typeof node.title === 'string') {
            const parts = node.title.trim().split(/\s+/);
            const candidatePath = parts[parts.length - 1] || '';
            if (candidatePath.startsWith('/')) path = candidatePath;
        }
        const origin = assetId ? assetOriginById.get(assetId) : '';
        if (!origin || !path.startsWith('/')) continue;
        const fullUrl = `${origin}${path}`;
        if (AUTH_ENDPOINT_RE.test(path)) {
            authEndpoints.push(fullUrl);
        } else if (otherEndpoints.length < 15) {
            otherEndpoints.push(fullUrl);
        }
    }

    const declaredUrls = extractDeclaredUrls(declaredTexts);
    const projectTargets = parseCredentialScopes(scopeTargets);
    const siblingScopes = [];
    for (const cred of Array.isArray(existingCredentials) ? existingCredentials : []) {
        siblingScopes.push(...parseCredentialScopes(cred?.target_scopes?.length ? cred.target_scopes : cred?.target_scope));
    }

    const all = parseCredentialScopes([
        ...authEndpoints,
        ...declaredUrls,
        ...projectTargets,
        ...siblingScopes,
        ...assetTargets,
        ...otherEndpoints
    ]);
    return all.map(entry => ({ value: entry, label: entry }));
}
