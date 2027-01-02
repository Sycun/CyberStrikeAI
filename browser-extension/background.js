// CyberStrikeAI Dual-Jar Session & Traffic Companion (MV3 Service Worker)
// Security Invariant: Auth tokens are held strictly in volatile memory / chrome.storage.session
// and NEVER persisted to chrome.storage.local. Stopping sync immediately calls DELETE /api/traffic/sessions/:label.

const DEBOUNCE_MS = 400;
const AUTH_HEADER_ALLOWLIST = new Set([
  "authorization",
  "x-csrf-token",
  "x-xsrf-token",
  "x-api-key",
  "x-auth-token"
]);
const SENSITIVE_EVIDENCE_HEADERS = new Set([
  "authorization",
  "cookie",
  "set-cookie",
  "x-api-key",
  "x-auth-token"
]);

let volatileToken = "";
let syncTimer = null;
const capturedTokenHeaders = {
  normal: {},
  incognito: {}
};
const pendingReqMeta = new Map();

async function getConfig() {
  const local = await chrome.storage.local.get({
    serverUrl: "http://127.0.0.1:8080",
    projectId: "",
    allowedHosts: [],
    normalLabel: "user_a",
    incognitoLabel: "user_b",
    syncActive: false,
    forwardTraffic: false,
    redactHeaders: true
  });
  let token = volatileToken;
  if (!token && chrome.storage.session) {
    const sess = await chrome.storage.session.get({ csaiToken: "" });
    token = sess.csaiToken || "";
    volatileToken = token;
  }
  return { ...local, token };
}

function hostMatches(hostname, patterns) {
  if (!hostname || !Array.isArray(patterns) || patterns.length === 0) return false;
  const h = hostname.toLowerCase().replace(/\.$/, "");
  for (const raw of patterns) {
    const p = String(raw || "").trim().toLowerCase();
    if (!p) continue;
    if (p.startsWith("*.")) {
      const suffix = p.slice(1); // ".example.com"
      if (h.endsWith(suffix) && h.length > suffix.length) return true;
    } else if (h === p) {
      return true;
    }
  }
  return false;
}

function parseUrlHost(rawUrl) {
  try {
    return new URL(rawUrl).hostname.toLowerCase();
  } catch {
    return "";
  }
}

function scheduleCookieSync() {
  if (syncTimer) clearTimeout(syncTimer);
  syncTimer = setTimeout(() => {
    syncTimer = null;
    syncAllJars().catch(() => {});
  }, DEBOUNCE_MS);
}

async function syncJar(cfg, storeId, jarKind, label) {
  if (!label || !cfg.token || !cfg.serverUrl || cfg.allowedHosts.length === 0) {
    return { skipped: true };
  }
  let allCookies = [];
  try {
    allCookies = await chrome.cookies.getAll({ storeId });
  } catch {
    return { skipped: true, reason: "store_unavailable" };
  }
  const scopedCookies = allCookies
    .filter((c) => {
      const dom = String(c.domain || "").replace(/^\./, "").toLowerCase();
      return hostMatches(dom, cfg.allowedHosts) || cfg.allowedHosts.some((p) => {
        const clean = String(p).replace(/^\*\./, "").toLowerCase();
        return clean === dom || clean.endsWith("." + dom);
      });
    })
    .map((c) => ({
      name: c.name,
      value: c.value,
      domain: String(c.domain || "").replace(/^\./, ""),
      path: c.path || "/"
    }));

  const hdrs = jarKind === "incognito" ? capturedTokenHeaders.incognito : capturedTokenHeaders.normal;
  if (scopedCookies.length === 0 && Object.keys(hdrs).length === 0) {
    return { skipped: true, reason: "empty_jar" };
  }

  const base = cfg.serverUrl.replace(/\/+$/, "");
  const resp = await fetch(`${base}/api/traffic/sessions`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "Authorization": `Bearer ${cfg.token}`
    },
    body: JSON.stringify({
      label,
      jar: jarKind,
      project_id: cfg.projectId || "",
      allowed_hosts: cfg.allowedHosts,
      cookies: scopedCookies,
      token_headers: hdrs
    })
  });
  if (!resp.ok) {
    const errBody = await resp.json().catch(() => ({}));
    throw new Error(errBody.error || `HTTP ${resp.status}`);
  }
  return await resp.json();
}

async function syncAllJars() {
  const cfg = await getConfig();
  if (!cfg.syncActive || !cfg.token) return { ok: false, reason: "inactive" };
  const stores = await chrome.cookies.getAllCookieStores();
  const results = {};
  for (const st of stores) {
    if (st.id === "0" && cfg.normalLabel) {
      results.normal = await syncJar(cfg, "0", "normal", cfg.normalLabel);
    } else if (st.id === "1" && cfg.incognitoLabel) {
      results.incognito = await syncJar(cfg, "1", "incognito", cfg.incognitoLabel);
    }
  }
  await chrome.storage.local.set({ lastSyncAt: new Date().toISOString(), lastSyncError: "" });
  return { ok: true, results };
}

async function stopAndWipeRemoteSessions() {
  const cfg = await getConfig();
  const base = (cfg.serverUrl || "").replace(/\/+$/, "");
  const labels = [cfg.normalLabel, cfg.incognitoLabel].filter(Boolean);
  if (base && cfg.token) {
    await Promise.allSettled(
      labels.map((lbl) =>
        fetch(`${base}/api/traffic/sessions/${encodeURIComponent(lbl)}`, {
          method: "DELETE",
          headers: { "Authorization": `Bearer ${cfg.token}` }
        })
      )
    );
  }
  capturedTokenHeaders.normal = {};
  capturedTokenHeaders.incognito = {};
  pendingReqMeta.clear();
  volatileToken = "";
  if (chrome.storage.session) {
    await chrome.storage.session.remove("csaiToken");
  }
  await chrome.storage.local.set({ syncActive: false });
}

chrome.cookies.onChanged.addListener(async (changeInfo) => {
  const cfg = await getConfig();
  if (!cfg.syncActive || !cfg.token) return;
  const dom = String(changeInfo.cookie?.domain || "").replace(/^\./, "");
  if (hostMatches(dom, cfg.allowedHosts)) {
    scheduleCookieSync();
  }
});

chrome.webRequest.onBeforeSendHeaders.addListener(
  (details) => {
    getConfig().then((cfg) => {
      if (!cfg.syncActive || !cfg.token) return;
      const host = parseUrlHost(details.url);
      if (!hostMatches(host, cfg.allowedHosts)) return;

      const isIncog = details.incognito === true || details.tabId < 0 ? false : details.incognito;
      const bucket = isIncog ? capturedTokenHeaders.incognito : capturedTokenHeaders.normal;
      let updated = false;
      const reqHeadersObj = {};

      for (const h of details.requestHeaders || []) {
        const lower = String(h.name || "").toLowerCase();
        if (AUTH_HEADER_ALLOWLIST.has(lower) && h.value) {
          if (bucket[h.name] !== h.value) {
            bucket[h.name] = h.value;
            updated = true;
          }
        }
        if (cfg.redactHeaders && SENSITIVE_EVIDENCE_HEADERS.has(lower)) {
          reqHeadersObj[h.name] = "[REDACTED_BY_EXTENSION]";
        } else if (h.value) {
          reqHeadersObj[h.name] = h.value;
        }
      }
      if (updated) {
        scheduleCookieSync();
      }
      if (cfg.forwardTraffic) {
        pendingReqMeta.set(details.requestId, {
          startedAt: Date.now(),
          method: details.method,
          url: details.url,
          requestHeaders: reqHeadersObj
        });
        if (pendingReqMeta.size > 500) {
          const oldest = pendingReqMeta.keys().next().value;
          pendingReqMeta.delete(oldest);
        }
      }
    });
  },
  { urls: ["<all_urls>"] },
  ["requestHeaders"]
);

chrome.webRequest.onCompleted.addListener(
  (details) => {
    const meta = pendingReqMeta.get(details.requestId);
    if (!meta) return;
    pendingReqMeta.delete(details.requestId);

    getConfig().then((cfg) => {
      if (!cfg.syncActive || !cfg.forwardTraffic || !cfg.token) return;
      const respHeaders = {};
      for (const h of details.responseHeaders || []) {
        const lower = String(h.name || "").toLowerCase();
        if (cfg.redactHeaders && SENSITIVE_EVIDENCE_HEADERS.has(lower)) {
          respHeaders[h.name] = "[REDACTED_BY_EXTENSION]";
        } else if (h.value) {
          respHeaders[h.name] = h.value;
        }
      }
      const base = cfg.serverUrl.replace(/\/+$/, "");
      fetch(`${base}/api/evidence/import`, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "Authorization": `Bearer ${cfg.token}`
        },
        body: JSON.stringify({
          source: "browser_extension",
          method: meta.method,
          url: meta.url,
          status: details.statusCode || 200,
          duration_ms: Math.max(1, Date.now() - meta.startedAt),
          request_headers: meta.requestHeaders,
          response_headers: respHeaders,
          project_id: cfg.projectId || "",
          note: "MV3 Companion Passive Import"
        })
      }).catch(() => {});
    });
  },
  { urls: ["<all_urls>"] },
  ["responseHeaders"]
);

chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  (async () => {
    try {
      if (msg?.type === "CSAI_START_SYNC") {
        volatileToken = String(msg.token || "").trim();
        if (chrome.storage.session) {
          await chrome.storage.session.set({ csaiToken: volatileToken });
        }
        await chrome.storage.local.set({
          serverUrl: String(msg.serverUrl || "http://127.0.0.1:8080").trim(),
          projectId: String(msg.projectId || "").trim(),
          allowedHosts: Array.isArray(msg.allowedHosts) ? msg.allowedHosts : [],
          normalLabel: String(msg.normalLabel || "user_a").trim(),
          incognitoLabel: String(msg.incognitoLabel || "user_b").trim(),
          forwardTraffic: Boolean(msg.forwardTraffic),
          redactHeaders: msg.redactHeaders !== false,
          syncActive: true
        });
        const res = await syncAllJars();
        sendResponse({ ok: true, ...res });
      } else if (msg?.type === "CSAI_SYNC_NOW") {
        const res = await syncAllJars();
        sendResponse(res);
      } else if (msg?.type === "CSAI_STOP_SYNC") {
        await stopAndWipeRemoteSessions();
        sendResponse({ ok: true });
      } else if (msg?.type === "CSAI_GET_STATE") {
        const cfg = await getConfig();
        sendResponse({
          ok: true,
          hasToken: Boolean(cfg.token),
          serverUrl: cfg.serverUrl,
          projectId: cfg.projectId,
          allowedHosts: cfg.allowedHosts,
          normalLabel: cfg.normalLabel,
          incognitoLabel: cfg.incognitoLabel,
          syncActive: cfg.syncActive,
          forwardTraffic: cfg.forwardTraffic,
          redactHeaders: cfg.redactHeaders
        });
      }
    } catch (e) {
      await chrome.storage.local.set({ lastSyncError: String(e?.message || e) });
      sendResponse({ ok: false, error: String(e?.message || e) });
    }
  })();
  return true;
});
