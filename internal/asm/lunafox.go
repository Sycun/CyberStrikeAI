package asm

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const lunafoxMaxResponseBytes = 4 * 1024 * 1024

var (
	lunafoxScanIDPattern     = regexp.MustCompile(`^[1-9][0-9]*$`)
	lunafoxWorkflowIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	lunafoxResourcePathLike  = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*/[0-9a-zA-Z_.-]+(/[a-zA-Z][a-zA-Z0-9_]*/[0-9a-zA-Z_.-]+)*$`)
)

type LunaFoxAdapter struct{}

func NewLunaFoxAdapter() *LunaFoxAdapter { return &LunaFoxAdapter{} }

func (a *LunaFoxAdapter) Provider() string { return ProviderLunaFox }

func (a *LunaFoxAdapter) Capabilities() []string {
	return []string{
		"test_connection", "get_task_profile", "list_task_options",
		"create_task", "list_tasks", "get_task", "list_assets", "stop_task", "manage_task",
	}
}

func lunafoxHTTPClient(verifyTLS bool) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: !verifyTLS} // #nosec G402 -- operator-controlled compatibility option for lab ASM deployments (LunaFox uses self-signed TLS by default).
	return &http.Client{
		Timeout:   45 * time.Second,
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func lunafoxPageToken(page int) string {
	if page <= 1 {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("page:%d", page)))
}

func lunafoxPaginationQuery(page, pageSize int) url.Values {
	page, size := normalizePagination(page, pageSize)
	query := url.Values{"pageSize": {strconv.Itoa(size)}}
	if token := lunafoxPageToken(page); token != "" {
		query.Set("pageToken", token)
	}
	return query
}

func lunafoxRequest(ctx context.Context, client *http.Client, conn *Connection, token, method, apiPath string, query url.Values, body interface{}) (interface{}, error) {
	endpoint := strings.TrimRight(conn.Resource.BaseURL, "/") + apiPath
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("编码 LunaFox 请求失败: %w", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, fmt.Errorf("创建 LunaFox 请求失败: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "CyberStrikeAI-ASM/1.0")
	if strings.TrimSpace(token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 LunaFox 失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, lunafoxMaxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取 LunaFox 响应失败: %w", err)
	}
	if len(raw) > lunafoxMaxResponseBytes {
		return nil, fmt.Errorf("LunaFox 响应超过 %d 字节限制", lunafoxMaxResponseBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := strings.TrimSpace(string(raw))
		if len(detail) > 500 {
			detail = detail[:500]
		}
		return nil, fmt.Errorf("LunaFox HTTP %d: %s", resp.StatusCode, detail)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]interface{}{}, nil
	}
	var payload interface{}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&payload); err != nil {
		return nil, fmt.Errorf("解析 LunaFox 响应失败: %w", err)
	}
	return payload, nil
}

func (a *LunaFoxAdapter) session(ctx context.Context, conn *Connection) (*http.Client, string, interface{}, error) {
	client := lunafoxHTTPClient(conn.Resource.VerifyTLS)
	switch strings.ToLower(strings.TrimSpace(conn.Resource.AuthType)) {
	case "", "password":
		if strings.TrimSpace(conn.Resource.Username) == "" || conn.Secret == "" {
			return nil, "", nil, fmt.Errorf("LunaFox 用户名或密码为空")
		}
		login, err := lunafoxRequest(ctx, client, conn, "", http.MethodPost, "/v1/sessions", nil, map[string]string{
			"username": strings.TrimSpace(conn.Resource.Username),
			"password": conn.Secret,
		})
		if err != nil {
			return nil, "", nil, err
		}
		loginObj := valueMap(login)
		token := meaningfulString(mapValue(loginObj, "accessToken", "access_token", "token"))
		if token == "" {
			return nil, "", nil, fmt.Errorf("LunaFox 登录响应未包含 accessToken")
		}
		return client, token, login, nil
	case "api_key":
		raw := strings.TrimSpace(conn.Secret)
		if strings.HasPrefix(strings.ToLower(raw), "bearer ") {
			raw = strings.TrimSpace(raw[7:])
		}
		if raw == "" {
			return nil, "", nil, fmt.Errorf("LunaFox Bearer Token 为空")
		}
		return client, raw, map[string]interface{}{"auth_type": "api_key"}, nil
	default:
		return nil, "", nil, fmt.Errorf("LunaFox 不支持的认证类型: %s", conn.Resource.AuthType)
	}
}

func (a *LunaFoxAdapter) Test(ctx context.Context, conn *Connection) (interface{}, error) {
	client, token, login, err := a.session(ctx, conn)
	if err != nil {
		return nil, err
	}
	me, err := lunafoxRequest(ctx, client, conn, token, http.MethodGet, "/v1/users/current", nil, nil)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"provider": ProviderLunaFox, "connected": true, "login": login, "session": me,
	}, nil
}

func lunafoxCollection(payload interface{}) []interface{} {
	if items, ok := payload.([]interface{}); ok {
		return items
	}
	if object := valueMap(payload); object != nil {
		for _, key := range []string{"results", "items", "scans"} {
			if items, ok := object[key].([]interface{}); ok {
				return items
			}
		}
	}
	return nil
}

func normalizeLunaFoxWorkflowID(value string) (string, string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "default", "scanWorkflows/default", nil
	}
	trimmed = strings.TrimPrefix(trimmed, "scanWorkflows/")
	trimmed = strings.TrimSuffix(trimmed, "/profile")
	if !lunafoxWorkflowIDPattern.MatchString(trimmed) || trimmed == "all" {
		return "", "", fmt.Errorf("LunaFox scan_workflow 格式无效: %s", value)
	}
	return trimmed, "scanWorkflows/" + trimmed, nil
}

func normalizeLunaFoxAgentName(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nil
	}
	idPart := strings.TrimPrefix(trimmed, "agents/")
	if !lunafoxScanIDPattern.MatchString(idPart) {
		return "", fmt.Errorf("LunaFox agent 格式无效，应为 agents/{id} 或正整数 ID")
	}
	return "agents/" + idPart, nil
}

func normalizeLunaFoxScanID(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	trimmed = strings.TrimPrefix(trimmed, "scans/")
	if !lunafoxScanIDPattern.MatchString(trimmed) {
		return "", fmt.Errorf("LunaFox 任务 ID 格式无效")
	}
	return trimmed, nil
}

func splitLunaFoxTargets(value string) ([]string, error) {
	parts := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) })
	if len(parts) == 0 || len(parts) > 5000 {
		return nil, fmt.Errorf("LunaFox 目标数必须在 1 到 5000 之间")
	}
	result := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, target := range parts {
		target = strings.TrimSpace(target)
		if target == "" || len(target) > 2048 {
			return nil, fmt.Errorf("LunaFox 目标为空或过长")
		}
		if _, exists := seen[target]; exists {
			continue
		}
		seen[target] = struct{}{}
		result = append(result, target)
	}
	return result, nil
}

func (a *LunaFoxAdapter) GetTaskProfile(_ context.Context, conn *Connection) (interface{}, error) {
	return map[string]interface{}{
		"provider": ProviderLunaFox, "resource_id": conn.Resource.ID, "upstream_version": "v1 (/v1 REST)",
		"task_modes":           []string{"quick_scan"},
		"dynamic_option_kinds": []string{"workflows", "workflow_detail", "engines", "wordlists", "agents"},
		"manage_actions":       []string{"delete"},
		"result_types":         providerResultTypes(ProviderLunaFox),
		"notes": []string{
			"quick_scan 通过 POST /v1/scans:quickCreate 下发，最多接受 5000 个目标；多目标会为每个有效目标生成独立远程子任务",
			"创建前会自动读取所选 scan_workflow 的实时 /profile 草案，按启用步骤裁剪并将字典候选名解析为上游规范的 wordlists/{id}",
			"未显式传入的步骤布尔开关默认沿用上游工作流 Profile 的默认启用状态（default 工作流默认关闭 nuclei_vulnerability，需漏洞检测时传 nuclei_scan=true）",
			"LunaFox 默认 Docker 部署使用 443 自签名证书；若使用自签名证书请关闭资源的 verify_tls",
		},
		"create_options": map[string]interface{}{
			"scan_workflow":         map[string]interface{}{"type": "string", "default": "default", "dynamic_kind": "workflows", "description": "工作流 ID 或 scanWorkflows/{id}，默认 default"},
			"input_source":          map[string]interface{}{"type": "string", "default": "scanSnapshot", "enum": []string{"scanSnapshot", "targetInventory"}, "description": "扫描输入源：scanSnapshot（本次快照）或 targetInventory（目标存量资产）"},
			"agent":                 map[string]interface{}{"type": "string", "dynamic_kind": "agents", "description": "可选指定执行节点 agents/{id}；留空由上游自动调度"},
			"subdomain_discovery":   map[string]interface{}{"type": "boolean", "description": "启用子域名发现步骤 (subdomain_discovery)"},
			"subdomain_bruteforce":  map[string]interface{}{"type": "boolean", "default": false, "description": "在子域名发现中启用主动字典爆破 (bruteforce)"},
			"subdomain_wordlist":    map[string]interface{}{"type": "string", "dynamic_kind": "wordlists", "description": "子域名爆破字典文件名或 wordlists/{id}"},
			"subdomain_resolvers":   map[string]interface{}{"type": "string", "dynamic_kind": "wordlists", "description": "DNS 解析器列表文件名或 wordlists/{id}"},
			"port_scan":             map[string]interface{}{"type": "boolean", "description": "启用 Naabu 端口扫描步骤 (port_scan)"},
			"port_scan_passive":     map[string]interface{}{"type": "boolean", "description": "启用被动端口扫描 (naabu_passive)"},
			"port_mode":             map[string]interface{}{"type": "string", "enum": []string{"top", "custom", "top-and-custom"}, "description": "端口扫描模式；传 ports 时默认自动切为 custom"},
			"ports":                 map[string]interface{}{"type": "string", "description": "自定义端口或端口范围，例如 80,443,8000-8100 或 1-65535"},
			"top_ports":             map[string]interface{}{"type": "integer", "description": "Top 端口档位：仅支持 100、1000 或 65535（对应上游 full）"},
			"site_identify":         map[string]interface{}{"type": "boolean", "description": "启用 HTTPX 站点发现步骤 (website_discovery；同 website_discovery)"},
			"website_discovery":     map[string]interface{}{"type": "boolean", "description": "启用 HTTPX 站点发现步骤 (website_discovery)"},
			"fingerprint_detection": map[string]interface{}{"type": "boolean", "description": "启用站点指纹识别步骤 (fingerprint_detection)"},
			"url_fetch":             map[string]interface{}{"type": "boolean", "description": "启用 Katana/Waymore URL 收集步骤 (url_collection；同 url_collection)"},
			"url_collection":        map[string]interface{}{"type": "boolean", "description": "启用 Katana/Waymore URL 收集步骤 (url_collection)"},
			"crawl_depth":           map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 10, "default": 3, "description": "Katana 爬虫深度 (1-10)"},
			"directory_scan":        map[string]interface{}{"type": "boolean", "description": "启用 FFUF 目录扫描步骤 (directory_scan)"},
			"directory_wordlist":    map[string]interface{}{"type": "string", "dynamic_kind": "wordlists", "description": "目录扫描字典文件名或 wordlists/{id}"},
			"directory_concurrency": map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 50, "description": "目录扫描并发线程数"},
			"site_capture":          map[string]interface{}{"type": "boolean", "description": "启用 Chromium 站点截图步骤 (screenshot；同 screenshot)"},
			"screenshot":            map[string]interface{}{"type": "boolean", "description": "启用 Chromium 站点截图步骤 (screenshot)"},
			"nuclei_scan":           map[string]interface{}{"type": "boolean", "description": "启用 Nuclei 安全检测步骤 (nuclei_vulnerability；同 nuclei_vulnerability)"},
			"nuclei_vulnerability":  map[string]interface{}{"type": "boolean", "description": "启用 Nuclei 安全检测步骤 (nuclei_vulnerability)"},
			"nuclei_severity":       map[string]interface{}{"type": "string", "default": "medium,high,critical", "description": "逗号分隔的 Nuclei 等级：info,low,medium,high,critical"},
			"nuclei_tags":           map[string]interface{}{"type": "string", "description": "可选逗号分隔的 Nuclei 模板标签筛选"},
			"nuclei_scan_targets":   map[string]interface{}{"type": "array", "items": map[string]interface{}{"enum": []string{"website", "endpoint"}}, "description": "Nuclei 扫描目标源：website / endpoint"},
			"rate_limit":            map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 1000, "description": "统一覆盖已启用步骤的发包速率上限"},
			"concurrency":           map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 200, "description": "统一覆盖已启用步骤的并发/线程上限（自动按各引擎上限裁剪）"},
			"request_timeout":       map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 120, "description": "统一覆盖已启用步骤的单请求超时秒数"},
		},
	}, nil
}

func normalizeLunaFoxOptionItems(kind string, rawItems []interface{}, search string) []interface{} {
	searchLower := strings.ToLower(strings.TrimSpace(search))
	items := make([]interface{}, 0, len(rawItems))
	for _, raw := range rawItems {
		item := valueMap(raw)
		if item == nil {
			continue
		}
		cloned := make(map[string]interface{}, len(item)+4)
		for k, v := range item {
			cloned[k] = v
		}
		switch kind {
		case "workflows":
			resName := meaningfulString(cloned["name"])
			wfID := strings.TrimPrefix(resName, "scanWorkflows/")
			if wfID != "" && meaningfulString(cloned["id"]) == "" {
				cloned["id"] = wfID
			}
			cloned["resource_name"] = resName
			if disp := meaningfulString(cloned["displayName"]); disp != "" {
				cloned["title"] = disp
				cloned["name"] = disp
			}
		case "engines":
			resName := meaningfulString(cloned["name"])
			engID := meaningfulString(cloned["engineId"])
			if engID == "" {
				engID = strings.TrimPrefix(resName, "engines/")
			}
			if engID != "" && meaningfulString(cloned["id"]) == "" {
				cloned["id"] = engID
			}
			cloned["resource_name"] = resName
		case "wordlists":
			resName := meaningfulString(cloned["name"])
			cloned["resource_name"] = resName
			if fn := meaningfulString(cloned["fileName"]); fn != "" && (resName == "" || strings.HasPrefix(resName, "wordlists/")) {
				cloned["title"] = fn
			}
		case "agents":
			resName := meaningfulString(cloned["name"])
			cloned["resource_name"] = resName
			if disp := meaningfulString(cloned["displayName"]); disp != "" {
				cloned["title"] = disp
			}
		}
		if searchLower != "" {
			rawJSON, _ := json.Marshal(cloned)
			if !strings.Contains(strings.ToLower(string(rawJSON)), searchLower) {
				continue
			}
		}
		items = append(items, cloned)
	}
	return items
}

func (a *LunaFoxAdapter) ListTaskOptions(ctx context.Context, conn *Connection, filter TaskOptionFilter) (interface{}, error) {
	kind := strings.ToLower(strings.TrimSpace(filter.Kind))
	client, token, _, err := a.session(ctx, conn)
	if err != nil {
		return nil, err
	}

	if kind == "workflow_detail" || kind == "workflow_profile" {
		wfID, wfName, wfErr := normalizeLunaFoxWorkflowID(filter.ID)
		if wfErr != nil {
			return nil, wfErr
		}
		workflow, getErr := lunafoxRequest(ctx, client, conn, token, http.MethodGet, "/v1/scanWorkflows/"+url.PathEscape(wfID), nil, nil)
		if getErr != nil {
			return nil, getErr
		}
		profile, profErr := lunafoxRequest(ctx, client, conn, token, http.MethodGet, "/v1/scanWorkflows/"+url.PathEscape(wfID)+"/profile", nil, nil)
		if profErr != nil {
			return nil, profErr
		}
		detail := map[string]interface{}{
			"id":            wfID,
			"scan_workflow": wfName,
			"workflow":      workflow,
			"profile":       profile,
		}
		return map[string]interface{}{
			"provider": ProviderLunaFox, "resource_id": conn.Resource.ID, "kind": filter.Kind,
			"options": detail, "item": detail,
		}, nil
	}

	var endpoint string
	switch kind {
	case "workflows":
		endpoint = "/v1/scanWorkflows"
	case "engines":
		if strings.TrimSpace(filter.ID) != "" {
			engID := strings.TrimPrefix(strings.TrimSpace(filter.ID), "engines/")
			detail, getErr := lunafoxRequest(ctx, client, conn, token, http.MethodGet, "/v1/engines/"+url.PathEscape(engID), nil, nil)
			if getErr != nil {
				return nil, getErr
			}
			return map[string]interface{}{
				"provider": ProviderLunaFox, "resource_id": conn.Resource.ID, "kind": filter.Kind,
				"options": map[string]interface{}{"item": detail}, "item": detail,
			}, nil
		}
		endpoint = "/v1/engines"
	case "wordlists":
		endpoint = "/v1/wordlists"
	case "agents":
		endpoint = "/v1/admin/agents"
	default:
		return nil, fmt.Errorf("LunaFox 不支持的动态选项类别: %s", filter.Kind)
	}

	query := lunafoxPaginationQuery(filter.Page, filter.PageSize)
	payload, err := lunafoxRequest(ctx, client, conn, token, http.MethodGet, endpoint, query, nil)
	if err != nil {
		return nil, err
	}
	items := normalizeLunaFoxOptionItems(kind, lunafoxCollection(payload), filter.Query)
	optionsObj := map[string]interface{}{
		"items":   items,
		"results": items,
		"total":   len(items),
	}
	if rawMap := valueMap(payload); rawMap != nil {
		if total, ok := findResultTotal(rawMap, 0); ok && filter.Query == "" {
			optionsObj["total"] = total
			optionsObj["totalSize"] = total
		}
		if next := meaningfulString(rawMap["nextPageToken"]); next != "" {
			optionsObj["nextPageToken"] = next
		}
	}
	return map[string]interface{}{
		"provider": ProviderLunaFox, "resource_id": conn.Resource.ID, "kind": filter.Kind,
		"items": items, "total": optionsObj["total"], "options": optionsObj,
	}, nil
}

func lunafoxWordlistCatalogMap(ctx context.Context, client *http.Client, conn *Connection, token string) (map[string]string, error) {
	lookup := make(map[string]string)
	pageToken := ""
	for page := 0; page < 10; page++ {
		query := url.Values{"pageSize": {"200"}}
		if pageToken != "" {
			query.Set("pageToken", pageToken)
		}
		payload, err := lunafoxRequest(ctx, client, conn, token, http.MethodGet, "/v1/wordlists", query, nil)
		if err != nil {
			return nil, err
		}
		for _, raw := range lunafoxCollection(payload) {
			item := valueMap(raw)
			if item == nil {
				continue
			}
			canonical := strings.TrimSpace(meaningfulString(item["name"]))
			idStr := meaningfulString(item["id"])
			if !strings.HasPrefix(canonical, "wordlists/") && idStr != "" {
				canonical = "wordlists/" + idStr
			}
			if !strings.HasPrefix(canonical, "wordlists/") {
				continue
			}
			lookup[strings.ToLower(canonical)] = canonical
			if idStr != "" {
				lookup[strings.ToLower(idStr)] = canonical
			}
			for _, key := range []string{"fileName", "name", "filePath"} {
				val := strings.TrimSpace(meaningfulString(item[key]))
				if val == "" {
					continue
				}
				lookup[strings.ToLower(val)] = canonical
				if idx := strings.LastIndex(val, "/"); idx >= 0 && idx+1 < len(val) {
					base := val[idx+1:]
					if _, exists := lookup[strings.ToLower(base)]; !exists {
						lookup[strings.ToLower(base)] = canonical
					}
				}
			}
		}
		obj := valueMap(payload)
		next := ""
		if obj != nil {
			next = strings.TrimSpace(meaningfulString(obj["nextPageToken"]))
		}
		if next == "" {
			break
		}
		pageToken = next
	}
	return lookup, nil
}

func canonicalLunaFoxWordlistRef(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "wordlists/") {
		return false
	}
	return lunafoxScanIDPattern.MatchString(strings.TrimPrefix(trimmed, "wordlists/"))
}

func clampInt(val, minVal, maxVal int) int {
	if val < minVal {
		return minVal
	}
	if val > maxVal {
		return maxVal
	}
	return val
}

func parseLunaFoxOptionalBool(options map[string]interface{}, keys ...string) (bool, bool, error) {
	var chosen bool
	found := false
	var firstKey string
	for _, key := range keys {
		if options == nil {
			continue
		}
		raw, exists := options[key]
		if !exists || raw == nil {
			continue
		}
		val, err := taskOptionBool("LunaFox", options, key, false)
		if err != nil {
			return false, false, err
		}
		if found && val != chosen {
			return false, false, fmt.Errorf("LunaFox 选项 %s 与 %s 取值冲突", firstKey, key)
		}
		chosen, found, firstKey = val, true, key
	}
	return chosen, found, nil
}

func parseLunaFoxCSVOrSlice(providerName, field string, options map[string]interface{}, maxItems int) ([]string, bool, error) {
	if options == nil {
		return nil, false, nil
	}
	raw, exists := options[field]
	if !exists || raw == nil {
		return nil, false, nil
	}
	var parts []string
	switch typed := raw.(type) {
	case string:
		for _, item := range strings.Split(typed, ",") {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				parts = append(parts, trimmed)
			}
		}
	default:
		slice, err := taskOptionStringSlice(providerName, options, field, nil, maxItems, 128)
		if err != nil {
			return nil, false, err
		}
		parts = slice
	}
	if len(parts) > maxItems {
		return nil, false, fmt.Errorf("%s 选项 %s 数量超过上限 (%d)", providerName, field, maxItems)
	}
	return parts, true, nil
}

func deepCloneJSONMap(input map[string]interface{}) (map[string]interface{}, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	var out map[string]interface{}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func buildLunaFoxWorkflowConfiguration(
	ctx context.Context,
	client *http.Client,
	conn *Connection,
	token string,
	profileDraft map[string]interface{},
	options map[string]interface{},
) (map[string]interface{}, []string, error) {
	allowed := taskOptionAllowed(
		"scan_workflow", "input_source", "agent",
		"subdomain_discovery", "subdomain_bruteforce", "subdomain_wordlist", "subdomain_resolvers",
		"port_scan", "port_scan_passive", "port_mode", "ports", "top_ports",
		"site_identify", "website_discovery", "fingerprint_detection",
		"url_fetch", "url_collection", "crawl_depth",
		"directory_scan", "directory_wordlist", "directory_concurrency",
		"site_capture", "screenshot",
		"nuclei_scan", "nuclei_vulnerability", "nuclei_severity", "nuclei_tags", "nuclei_scan_targets",
		"rate_limit", "concurrency", "request_timeout",
	)
	if err := rejectUnknownTaskOptions("LunaFox", options, allowed); err != nil {
		return nil, nil, err
	}

	rawConfig := valueMap(profileDraft["configuration"])
	if rawConfig == nil {
		rawConfig = profileDraft
	}
	clonedConfig, err := deepCloneJSONMap(rawConfig)
	if err != nil {
		return nil, nil, fmt.Errorf("解析 LunaFox 工作流 Profile 失败: %w", err)
	}
	steps := valueMap(clonedConfig["steps"])
	if len(steps) == 0 {
		return nil, nil, fmt.Errorf("LunaFox 工作流 Profile 未返回有效 steps")
	}

	stepBindings := []struct {
		stepID string
		keys   []string
	}{
		{"subdomain_discovery", []string{"subdomain_discovery"}},
		{"port_scan", []string{"port_scan"}},
		{"website_discovery", []string{"site_identify", "website_discovery"}},
		{"fingerprint_detection", []string{"fingerprint_detection"}},
		{"url_collection", []string{"url_fetch", "url_collection"}},
		{"directory_scan", []string{"directory_scan"}},
		{"screenshot", []string{"site_capture", "screenshot"}},
		{"nuclei_vulnerability", []string{"nuclei_scan", "nuclei_vulnerability"}},
	}

	for _, binding := range stepBindings {
		val, specified, boolErr := parseLunaFoxOptionalBool(options, binding.keys...)
		if boolErr != nil {
			return nil, nil, boolErr
		}
		if !specified {
			continue
		}
		stepObj := valueMap(steps[binding.stepID])
		if stepObj == nil {
			if val {
				return nil, nil, fmt.Errorf("当前 LunaFox 工作流不包含步骤 %s，无法启用该步骤", binding.stepID)
			}
			continue
		}
		stepObj["enabled"] = val
	}

	getSection := func(stepID, sectionID string) map[string]interface{} {
		stepObj := valueMap(steps[stepID])
		if stepObj == nil {
			return nil
		}
		engineCfg := valueMap(stepObj["engineConfig"])
		if engineCfg == nil {
			return nil
		}
		return valueMap(engineCfg[sectionID])
	}

	if bf, specified, bfErr := parseLunaFoxOptionalBool(options, "subdomain_bruteforce"); bfErr != nil {
		return nil, nil, bfErr
	} else if specified {
		if sec := getSection("subdomain_discovery", "bruteforce"); sec != nil {
			sec["enabled"] = bf
		}
	}
	if wl, wlErr := taskOptionString("LunaFox", options, "subdomain_wordlist", "", 200); wlErr != nil {
		return nil, nil, wlErr
	} else if wl != "" {
		if sec := getSection("subdomain_discovery", "bruteforce"); sec != nil {
			sec["wordlist"] = wl
		}
	}
	if res, resErr := taskOptionString("LunaFox", options, "subdomain_resolvers", "", 200); resErr != nil {
		return nil, nil, resErr
	} else if res != "" {
		if sec := getSection("subdomain_discovery", "resolve"); sec != nil {
			sec["resolvers"] = res
		}
		if sec := getSection("subdomain_discovery", "bruteforce"); sec != nil {
			sec["resolvers"] = res
		}
	}

	if passive, specified, pErr := parseLunaFoxOptionalBool(options, "port_scan_passive"); pErr != nil {
		return nil, nil, pErr
	} else if specified {
		if sec := getSection("port_scan", "naabu_passive"); sec != nil {
			sec["enabled"] = passive
		}
	}

	_, hasPorts := options["ports"]
	rawPorts := ""
	if hasPorts && options["ports"] != nil {
		rawPorts = strings.TrimSpace(fmt.Sprint(options["ports"]))
		if rawPorts != "" {
			validated, portErr := validateXingRinPorts(rawPorts)
			if portErr != nil {
				return nil, nil, fmt.Errorf("LunaFox ports 格式无效: %w", portErr)
			}
			rawPorts = validated
		}
	}
	topPorts, err := taskOptionInt("LunaFox", options, "top_ports", 0, 0, 65535)
	if err != nil {
		return nil, nil, err
	}
	topPortsEnum := ""
	if topPorts > 0 {
		switch topPorts {
		case 100:
			topPortsEnum = "100"
		case 1000:
			topPortsEnum = "1000"
		case 65535:
			topPortsEnum = "full"
		default:
			return nil, nil, fmt.Errorf("LunaFox top_ports 仅支持 100、1000 或 65535（全端口）")
		}
	}
	portMode, err := taskOptionString("LunaFox", options, "port_mode", "", 32)
	if err != nil {
		return nil, nil, err
	}
	if portMode != "" && !optionStringIn(portMode, "top", "custom", "top-and-custom") {
		return nil, nil, fmt.Errorf("LunaFox port_mode 仅支持 top、custom 或 top-and-custom")
	}
	if activeSec := getSection("port_scan", "naabu_active"); activeSec != nil {
		if rawPorts != "" {
			activeSec["ports"] = rawPorts
		}
		if topPortsEnum != "" {
			activeSec["top-ports"] = topPortsEnum
		}
		switch {
		case portMode != "":
			activeSec["port-mode"] = portMode
		case rawPorts != "" && topPortsEnum != "":
			activeSec["port-mode"] = "top-and-custom"
		case rawPorts != "":
			activeSec["port-mode"] = "custom"
		case topPortsEnum != "":
			activeSec["port-mode"] = "top"
		}
		if meaningfulString(activeSec["port-mode"]) == "custom" && strings.TrimSpace(meaningfulString(activeSec["ports"])) == "" {
			return nil, nil, fmt.Errorf("LunaFox port_mode=custom 时必须提供有效的 ports")
		}
	}

	if _, hasCrawlDepth := options["crawl_depth"]; hasCrawlDepth && options["crawl_depth"] != nil {
		crawlDepth, depthErr := taskOptionInt("LunaFox", options, "crawl_depth", 3, 1, 10)
		if depthErr != nil {
			return nil, nil, depthErr
		}
		if sec := getSection("url_collection", "katana"); sec != nil {
			sec["depth"] = crawlDepth
		}
	}

	if dirWL, dirErr := taskOptionString("LunaFox", options, "directory_wordlist", "", 200); dirErr != nil {
		return nil, nil, dirErr
	} else if dirWL != "" {
		if sec := getSection("directory_scan", "ffuf"); sec != nil {
			sec["wordlist"] = dirWL
		}
	}
	if _, hasDirConc := options["directory_concurrency"]; hasDirConc && options["directory_concurrency"] != nil {
		dirConc, dcErr := taskOptionInt("LunaFox", options, "directory_concurrency", 10, 1, 50)
		if dcErr != nil {
			return nil, nil, dcErr
		}
		if sec := getSection("directory_scan", "ffuf"); sec != nil {
			if _, exists := sec["threads"]; exists {
				sec["threads"] = dirConc
			}
			if _, exists := sec["concurrency"]; exists {
				sec["concurrency"] = dirConc
			}
		}
	}

	if severities, specified, sevErr := parseLunaFoxCSVOrSlice("LunaFox", "nuclei_severity", options, 10); sevErr != nil {
		return nil, nil, sevErr
	} else if specified && len(severities) > 0 {
		normalized := make([]string, 0, len(severities))
		for _, item := range severities {
			s := strings.ToLower(strings.TrimSpace(item))
			if !optionStringIn(s, "info", "low", "medium", "high", "critical") {
				return nil, nil, fmt.Errorf("LunaFox nuclei_severity 包含无效等级: %s", item)
			}
			normalized = append(normalized, s)
		}
		if sec := getSection("nuclei_vulnerability", "nuclei"); sec != nil {
			sec["severity"] = normalized
		}
	}
	if tags, specified, tagErr := parseLunaFoxCSVOrSlice("LunaFox", "nuclei_tags", options, 50); tagErr != nil {
		return nil, nil, tagErr
	} else if specified {
		for _, tag := range tags {
			if !regexp.MustCompile(`^[A-Za-z0-9_,.-]+$`).MatchString(tag) {
				return nil, nil, fmt.Errorf("LunaFox nuclei_tags 格式无效: %s", tag)
			}
		}
		if sec := getSection("nuclei_vulnerability", "nuclei"); sec != nil {
			sec["tags"] = tags
		}
	}
	if scanTargets, specified, stErr := parseLunaFoxCSVOrSlice("LunaFox", "nuclei_scan_targets", options, 2); stErr != nil {
		return nil, nil, stErr
	} else if specified && len(scanTargets) > 0 {
		for _, st := range scanTargets {
			if !optionStringIn(st, "website", "endpoint") {
				return nil, nil, fmt.Errorf("LunaFox nuclei_scan_targets 仅支持 website 或 endpoint")
			}
		}
		if sec := getSection("nuclei_vulnerability", "nuclei"); sec != nil {
			sec["scan-targets"] = scanTargets
		}
	}

	hasRate := options != nil && options["rate_limit"] != nil
	rateVal := 0
	if hasRate {
		rateVal, err = taskOptionInt("LunaFox", options, "rate_limit", 100, 1, 1000)
		if err != nil {
			return nil, nil, err
		}
	}
	hasConc := options != nil && options["concurrency"] != nil
	concVal := 0
	if hasConc {
		concVal, err = taskOptionInt("LunaFox", options, "concurrency", 25, 1, 200)
		if err != nil {
			return nil, nil, err
		}
	}
	hasTimeout := options != nil && options["request_timeout"] != nil
	timeoutVal := 0
	if hasTimeout {
		timeoutVal, err = taskOptionInt("LunaFox", options, "request_timeout", 10, 1, 120)
		if err != nil {
			return nil, nil, err
		}
	}

	var wordlistLookup map[string]string
	resolveWordlist := func(candidate string) (string, error) {
		trimmed := strings.TrimSpace(candidate)
		if canonicalLunaFoxWordlistRef(trimmed) {
			return trimmed, nil
		}
		if wordlistLookup == nil {
			var loadErr error
			wordlistLookup, loadErr = lunafoxWordlistCatalogMap(ctx, client, conn, token)
			if loadErr != nil {
				return "", fmt.Errorf("解析 LunaFox 字典资源失败: %w", loadErr)
			}
		}
		if resolved, ok := wordlistLookup[strings.ToLower(trimmed)]; ok {
			return resolved, nil
		}
		return "", fmt.Errorf("LunaFox 上游未找到字典资源 %q，请先通过 asm_list_task_options(kind=wordlists) 查询可用字典", trimmed)
	}

	enabledSteps := make([]string, 0, len(steps))
	finalSteps := make(map[string]interface{}, len(steps))
	for stepID, rawStep := range steps {
		stepObj := valueMap(rawStep)
		if stepObj == nil {
			continue
		}
		enabled, _ := stepObj["enabled"].(bool)
		if !enabled {
			// LunaFox's workflow configuration decoder strictly requires disabled
			// steps to omit engineConfig completely: {"enabled": false}.
			finalSteps[stepID] = map[string]interface{}{"enabled": false}
			continue
		}
		enabledSteps = append(enabledSteps, stepID)
		engineCfg := valueMap(stepObj["engineConfig"])
		if engineCfg == nil {
			engineCfg = map[string]interface{}{}
		}
		for sectionID, rawSection := range engineCfg {
			sec := valueMap(rawSection)
			if sec == nil {
				continue
			}
			secEnabled, hasEnabled := sec["enabled"].(bool)
			if hasEnabled && !secEnabled {
				continue
			}
			if hasRate {
				if _, exists := sec["rate-limit"]; exists {
					maxRate := 1000
					if sectionID == "katana" {
						maxRate = 500
					}
					sec["rate-limit"] = clampInt(rateVal, 1, maxRate)
				} else if _, exists := sec["rate"]; exists {
					sec["rate"] = clampInt(rateVal, 1, 1000)
				}
			}
			if hasConc {
				if _, exists := sec["concurrency"]; exists {
					maxConc := 200
					switch {
					case stepID == "screenshot" || sectionID == "capture":
						maxConc = 20
					case sectionID == "nuclei" || sectionID == "katana":
						maxConc = 100
					}
					sec["concurrency"] = clampInt(concVal, 1, maxConc)
				} else if _, exists := sec["threads"]; exists {
					if !(stepID == "directory_scan" && options != nil && options["directory_concurrency"] != nil) {
						sec["threads"] = clampInt(concVal, 1, 200)
					}
				}
			}
			if hasTimeout {
				if _, exists := sec["request-timeout"]; exists {
					sec["request-timeout"] = clampInt(timeoutVal, 1, 120)
				} else if _, exists := sec["page-timeout"]; exists {
					sec["page-timeout"] = clampInt(timeoutVal, 1, 120)
				}
			}
			for _, resourceKey := range []string{"wordlist", "resolvers"} {
				rawVal := strings.TrimSpace(meaningfulString(sec[resourceKey]))
				if rawVal == "" {
					continue
				}
				resolved, resolveErr := resolveWordlist(rawVal)
				if resolveErr != nil {
					return nil, nil, resolveErr
				}
				sec[resourceKey] = resolved
			}
		}
		finalSteps[stepID] = map[string]interface{}{
			"enabled":      true,
			"engineConfig": engineCfg,
		}
	}

	if len(enabledSteps) == 0 {
		return nil, nil, fmt.Errorf("LunaFox 至少需要启用一个扫描步骤")
	}
	sort.Strings(enabledSteps)
	return map[string]interface{}{"steps": finalSteps}, enabledSteps, nil
}

func enrichLunaFoxScanItem(raw interface{}) map[string]interface{} {
	item := valueMap(raw)
	if item == nil {
		return nil
	}
	if target := valueMap(item["target"]); target != nil {
		if meaningfulString(item["targetName"]) == "" {
			if name := firstNonEmpty(target, "name", "displayName"); name != "" {
				item["targetName"] = name
			}
		}
	}
	if stats := valueMap(item["cachedStats"]); stats != nil && item["summary"] == nil {
		item["summary"] = stats
	}
	if failure := valueMap(item["failure"]); failure != nil && meaningfulString(item["errorMessage"]) == "" {
		if msg := meaningfulString(failure["message"]); msg != "" {
			item["errorMessage"] = msg
		}
	}
	return item
}

func (a *LunaFoxAdapter) CreateTask(ctx context.Context, conn *Connection, req TaskRequest) (interface{}, error) {
	target := strings.TrimSpace(req.Target)
	if target == "" || len(target) > 10000 {
		return nil, fmt.Errorf("任务目标不能为空且不能超过 10000 字符")
	}
	targets, err := splitLunaFoxTargets(target)
	if err != nil {
		return nil, err
	}
	rawWorkflow, err := taskOptionString("LunaFox", req.Options, "scan_workflow", "default", 128)
	if err != nil {
		return nil, err
	}
	wfID, wfResourceName, err := normalizeLunaFoxWorkflowID(rawWorkflow)
	if err != nil {
		return nil, err
	}
	inputSource, err := taskOptionString("LunaFox", req.Options, "input_source", "scanSnapshot", 64)
	if err != nil {
		return nil, err
	}
	if !optionStringIn(inputSource, "scanSnapshot", "targetInventory") {
		return nil, fmt.Errorf("LunaFox input_source 仅支持 scanSnapshot 或 targetInventory")
	}
	rawAgent, err := taskOptionString("LunaFox", req.Options, "agent", "", 64)
	if err != nil {
		return nil, err
	}
	agentResourceName, err := normalizeLunaFoxAgentName(rawAgent)
	if err != nil {
		return nil, err
	}

	client, token, _, err := a.session(ctx, conn)
	if err != nil {
		return nil, err
	}
	profileRaw, err := lunafoxRequest(ctx, client, conn, token, http.MethodGet, "/v1/scanWorkflows/"+url.PathEscape(wfID)+"/profile", nil, nil)
	if err != nil {
		return nil, err
	}
	profileObj := valueMap(profileRaw)
	if profileObj == nil {
		return nil, fmt.Errorf("LunaFox 工作流 %s Profile 响应格式无效", wfResourceName)
	}
	configuration, enabledSteps, err := buildLunaFoxWorkflowConfiguration(ctx, client, conn, token, profileObj, req.Options)
	if err != nil {
		return nil, err
	}

	body := map[string]interface{}{
		"targets":       targets,
		"scanWorkflow":  wfResourceName,
		"configuration": configuration,
		"inputSource":   inputSource,
	}
	if agentResourceName != "" {
		body["agent"] = agentResourceName
	}

	payload, err := lunafoxRequest(ctx, client, conn, token, http.MethodPost, "/v1/scans:quickCreate", nil, body)
	if err != nil {
		return nil, err
	}
	if respObj := valueMap(payload); respObj != nil {
		if scans, ok := respObj["scans"].([]interface{}); ok {
			for i := range scans {
				if enriched := enrichLunaFoxScanItem(scans[i]); enriched != nil {
					scans[i] = enriched
				}
			}
		}
	}

	execProfile := map[string]interface{}{
		"kind":          "workflow",
		"label":         "LunaFox 工作流",
		"id":            wfResourceName,
		"name":          wfID,
		"enabled_steps": enabledSteps,
		"input_source":  inputSource,
	}
	if agentResourceName != "" {
		execProfile["agent"] = agentResourceName
	}

	return map[string]interface{}{
		"provider":          ProviderLunaFox,
		"resource_id":       conn.Resource.ID,
		"response":          payload,
		"execution_profile": execProfile,
	}, nil
}

func (a *LunaFoxAdapter) ListTasks(ctx context.Context, conn *Connection, filter TaskFilter) (interface{}, error) {
	client, token, _, err := a.session(ctx, conn)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(filter.TaskID) != "" {
		scanID, idErr := normalizeLunaFoxScanID(filter.TaskID)
		if idErr != nil {
			return nil, idErr
		}
		payload, getErr := lunafoxRequest(ctx, client, conn, token, http.MethodGet, "/v1/scans/"+url.PathEscape(scanID), nil, nil)
		if getErr != nil {
			return nil, getErr
		}
		if enriched := enrichLunaFoxScanItem(payload); enriched != nil {
			payload = enriched
		}
		return map[string]interface{}{
			"provider": ProviderLunaFox, "resource_id": conn.Resource.ID,
			"tasks": map[string]interface{}{
				"results": []interface{}{payload}, "total": 1, "totalSize": 1, "page": 1, "pageSize": 1,
			},
		}, nil
	}

	query := lunafoxPaginationQuery(filter.Page, filter.PageSize)
	if status := strings.TrimSpace(filter.Status); status != "" {
		query.Set("status", status)
	}
	search := strings.TrimSpace(filter.Target)
	if search == "" {
		search = strings.TrimSpace(filter.Name)
	}
	if search != "" {
		expr, exprErr := xingrinFilterExpression("target", search)
		if exprErr == nil && expr != "" {
			query.Set("filter", expr)
		}
	}
	payload, err := lunafoxRequest(ctx, client, conn, token, http.MethodGet, "/v1/scans", query, nil)
	if err != nil {
		return nil, err
	}
	if obj := valueMap(payload); obj != nil {
		if results, ok := obj["results"].([]interface{}); ok {
			for i := range results {
				if enriched := enrichLunaFoxScanItem(results[i]); enriched != nil {
					results[i] = enriched
				}
			}
		}
	}
	return map[string]interface{}{"provider": ProviderLunaFox, "resource_id": conn.Resource.ID, "tasks": payload}, nil
}

func (a *LunaFoxAdapter) GetTask(ctx context.Context, conn *Connection, taskID string) (interface{}, error) {
	return a.ListTasks(ctx, conn, TaskFilter{TaskID: taskID, Page: 1, PageSize: 1})
}

var lunafoxAssetEndpoints = map[string]struct{ segment, queryField string }{
	"site":          {"websites", "url"},
	"domain":        {"subdomains", "dnsName"},
	"ip":            {"hostPorts", "ip"},
	"service":       {"hostPorts", "ip"},
	"url":           {"endpoints", "url"},
	"directory":     {"directories", "url"},
	"vulnerability": {"vulnerabilities", "url"},
	"screenshot":    {"screenshots", "url"},
}

func isLunaFoxResourcePath(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || strings.Contains(trimmed, "://") {
		return false
	}
	return lunafoxResourcePathLike.MatchString(trimmed)
}

func parseLunaFoxRawOutput(raw interface{}) map[string]interface{} {
	if obj := valueMap(raw); obj != nil {
		return obj
	}
	if str, ok := raw.(string); ok {
		str = strings.TrimSpace(str)
		if strings.HasPrefix(str, "{") {
			var decoded map[string]interface{}
			if json.Unmarshal([]byte(str), &decoded) == nil {
				return decoded
			}
		}
	}
	return nil
}

func normalizeLunaFoxResultRow(assetType, scanID string, item map[string]interface{}) {
	if item == nil {
		return
	}
	if rawName := meaningfulString(item["name"]); isLunaFoxResourcePath(rawName) {
		item["resource_name"] = rawName
		// Remove AIP canonical path from "name" so generic summary/ecosystem
		// mappers don't mistake "scans/1/subdomainSnapshots/2" for a domain or title.
		delete(item, "name")
	}
	if sc := item["statusCode"]; sc != nil && item["status_code"] == nil {
		item["status_code"] = sc
	}
	if ws := meaningfulString(item["webserver"]); ws != "" && meaningfulString(item["server"]) == "" {
		item["server"] = ws
	}
	switch assetType {
	case "domain":
		if dns := meaningfulString(item["dnsName"]); dns != "" && meaningfulString(item["domain"]) == "" {
			item["domain"] = dns
		}
	case "directory":
		if st := item["status"]; st != nil && item["status_code"] == nil {
			item["status_code"] = st
		}
	case "screenshot":
		id := meaningfulString(item["id"])
		if id != "" && meaningfulString(item["screenshot_path"]) == "" {
			if scanID != "" {
				item["screenshot_path"] = "/v1/scans/" + scanID + "/screenshotSnapshots/" + id + "/blob"
			} else {
				item["screenshot_path"] = "/v1/screenshots/" + id + "/blob"
			}
		}
	case "vulnerability":
		vt := meaningfulString(item["vulnType"])
		if vt != "" && meaningfulString(item["vuln_type"]) == "" {
			item["vuln_type"] = vt
		}
		if rawOut := parseLunaFoxRawOutput(item["rawOutput"]); rawOut != nil {
			if tplID := firstNonEmpty(rawOut, "template-id", "template_id", "templateId"); tplID != "" && meaningfulString(item["template_id"]) == "" {
				item["template_id"] = tplID
			}
			if info := valueMap(rawOut["info"]); info != nil {
				if infoName := meaningfulString(info["name"]); infoName != "" && meaningfulString(item["vuln_name"]) == "" {
					item["vuln_name"] = infoName
				}
				if desc := meaningfulString(info["description"]); desc != "" && meaningfulString(item["description"]) == "" {
					item["description"] = desc
				}
				if rem := meaningfulString(info["remediation"]); rem != "" && meaningfulString(item["remediation"]) == "" {
					item["remediation"] = rem
				}
			}
			for _, mapping := range [][2]string{
				{"matched-at", "matched_at"},
				{"matcher-name", "matcher_name"},
				{"curl-command", "curl_command"},
				{"request", "request"},
				{"response", "response"},
			} {
				if val := meaningfulString(rawOut[mapping[0]]); val != "" && meaningfulString(item[mapping[1]]) == "" {
					item[mapping[1]] = val
				}
			}
		}
		if meaningfulString(item["vuln_name"]) == "" && vt != "" {
			item["vuln_name"] = vt
		}
	}
}

func (a *LunaFoxAdapter) ListAssets(ctx context.Context, conn *Connection, filter AssetFilter) (interface{}, error) {
	assetType := strings.ToLower(strings.TrimSpace(filter.Type))
	if assetType == "" {
		assetType = "site"
	}
	endpoint, ok := lunafoxAssetEndpoints[assetType]
	if !ok {
		return nil, fmt.Errorf("LunaFox 结果类型不支持: %s", assetType)
	}
	if strings.TrimSpace(filter.TaskID) == "" {
		return nil, fmt.Errorf("LunaFox 结果查询需要指定扫描任务 ID")
	}
	scanID, err := normalizeLunaFoxScanID(filter.TaskID)
	if err != nil {
		return nil, err
	}

	query := lunafoxPaginationQuery(filter.Page, filter.PageSize)
	expression, err := xingrinFilterExpression(endpoint.queryField, filter.Query)
	if err != nil {
		return nil, err
	}
	if expression != "" {
		query.Set("filter", expression)
	}
	apiPath := "/v1/scans/" + url.PathEscape(scanID) + "/" + endpoint.segment

	client, token, _, err := a.session(ctx, conn)
	if err != nil {
		return nil, err
	}
	payload, err := lunafoxRequest(ctx, client, conn, token, http.MethodGet, apiPath, query, nil)
	if err != nil {
		return nil, err
	}
	for _, raw := range lunafoxCollection(payload) {
		normalizeLunaFoxResultRow(assetType, scanID, valueMap(raw))
	}
	return map[string]interface{}{
		"provider": ProviderLunaFox, "resource_id": conn.Resource.ID,
		"asset_type": assetType, "results": payload,
	}, nil
}

func (a *LunaFoxAdapter) StopTask(ctx context.Context, conn *Connection, taskID string) (interface{}, error) {
	scanID, err := normalizeLunaFoxScanID(taskID)
	if err != nil {
		return nil, err
	}
	client, token, _, err := a.session(ctx, conn)
	if err != nil {
		return nil, err
	}
	payload, err := lunafoxRequest(ctx, client, conn, token, http.MethodPost, "/v1/scans/"+url.PathEscape(scanID)+":stop", nil, map[string]interface{}{})
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"provider": ProviderLunaFox, "resource_id": conn.Resource.ID, "response": payload}, nil
}

func (a *LunaFoxAdapter) ManageTask(ctx context.Context, conn *Connection, req TaskManageRequest) (interface{}, error) {
	scanID, err := normalizeLunaFoxScanID(req.TaskID)
	if err != nil {
		return nil, err
	}
	if strings.ToLower(strings.TrimSpace(req.Action)) != "delete" {
		return nil, fmt.Errorf("LunaFox 仅支持 delete 或 sync_results 任务管理操作")
	}
	client, token, _, err := a.session(ctx, conn)
	if err != nil {
		return nil, err
	}
	payload, err := lunafoxRequest(ctx, client, conn, token, http.MethodDelete, "/v1/scans/"+url.PathEscape(scanID), nil, nil)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"provider": ProviderLunaFox, "resource_id": conn.Resource.ID,
		"action": "delete", "task_id": scanID, "response": payload,
	}, nil
}

func (a *LunaFoxAdapter) FetchScreenshot(ctx context.Context, conn *Connection, reference string) ([]byte, string, error) {
	endpoint, err := resolveScreenshotURL(conn.Resource.BaseURL, reference)
	if err != nil {
		return nil, "", err
	}
	client, token, _, err := a.session(ctx, conn)
	if err != nil {
		return nil, "", err
	}
	var headers map[string]string
	if token != "" {
		headers = map[string]string{"Authorization": "Bearer " + token}
	}
	return downloadScreenshot(ctx, client, endpoint, headers)
}
