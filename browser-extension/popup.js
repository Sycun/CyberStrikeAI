const $ = (id) => document.getElementById(id);

function setStatus(active, text) {
  const badge = $("statusBadge");
  badge.textContent = active ? "实时同步中" : "未同步";
  badge.className = active ? "badge active" : "badge";
  if (text !== undefined) {
    $("msg").textContent = text;
  }
}

chrome.runtime.sendMessage({ type: "CSAI_GET_STATE" }, (res) => {
  if (!res || !res.ok) return;
  $("serverUrl").value = res.serverUrl || "http://127.0.0.1:8080";
  $("projectId").value = res.projectId || "";
  $("allowedHosts").value = (res.allowedHosts || []).join(", ");
  $("normalLabel").value = res.normalLabel || "user_a";
  $("incognitoLabel").value = res.incognitoLabel || "user_b";
  $("forwardTraffic").checked = Boolean(res.forwardTraffic);
  $("redactHeaders").checked = res.redactHeaders !== false;
  if (res.hasToken) {
    $("token").placeholder = "内存已加载 Token（留空保持或重新输入）";
  }
  setStatus(Boolean(res.syncActive), "");
});

$("startBtn").addEventListener("click", () => {
  const hosts = $("allowedHosts").value
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
  if (hosts.length === 0) {
    $("msg").textContent = "请至少填写一个授权目标域名";
    return;
  }
  const tok = $("token").value.trim();
  chrome.runtime.sendMessage(
    {
      type: "CSAI_START_SYNC",
      serverUrl: $("serverUrl").value.trim(),
      token: tok,
      projectId: $("projectId").value.trim(),
      allowedHosts: hosts,
      normalLabel: $("normalLabel").value.trim() || "user_a",
      incognitoLabel: $("incognitoLabel").value.trim() || "user_b",
      forwardTraffic: $("forwardTraffic").checked,
      redactHeaders: $("redactHeaders").checked
    },
    (res) => {
      if (res?.ok) {
        $("token").value = "";
        setStatus(true, "双窗口会话已加密同步至 CSAI 内存保险箱");
      } else {
        setStatus(false, "同步失败: " + (res?.error || "请检查 Token 与服务地址"));
      }
    }
  );
});

$("syncNowBtn").addEventListener("click", () => {
  chrome.runtime.sendMessage({ type: "CSAI_SYNC_NOW" }, (res) => {
    if (res?.ok) {
      setStatus(true, "已完成即时同步 (" + new Date().toLocaleTimeString() + ")");
    } else {
      $("msg").textContent = "未处于活动同步或失败: " + (res?.error || res?.reason || "");
    }
  });
});

$("stopBtn").addEventListener("click", () => {
  chrome.runtime.sendMessage({ type: "CSAI_STOP_SYNC" }, () => {
    $("token").value = "";
    setStatus(false, "已停止同步并通知 CSAI 立即擦除内存会话");
  });
});
