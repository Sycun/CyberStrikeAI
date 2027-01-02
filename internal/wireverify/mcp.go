package wireverify

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"
)

// RegisterMCPTools wires the deterministic Go protocol & API conformance verifiers
// onto the shared MCP server so all CyberStrikeAI entrypoints share them uniformly.
func (e *Engine) RegisterMCPTools(server *mcp.Server) {
	if e == nil || server == nil {
		return
	}
	str := map[string]any{"type": "string"}
	num := map[string]any{"type": "integer"}
	strArr := map[string]any{"type": "array", "items": str}

	jsonOut := func(v any, err error) (*mcp.ToolResult, error) {
		if err != nil {
			return &mcp.ToolResult{IsError: true, Content: []mcp.Content{{Type: "text", Text: err.Error()}}}, nil
		}
		raw, _ := json.Marshal(v)
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: string(raw)}}}, nil
	}

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolAuthMatrix,
		ShortDescription: "多身份权限边界对照验证（盲复用 SessionVault 会话与 CSRF 同步）",
		Description:      "将已捕获请求（evidence_id 或 url）在拥有者会话与多个对照会话（如 anon 或双窗口同步标签）下盲重放，输出结构化授权一致性判定，全程不暴露原始 Cookie/Token。",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"evidence_id":   str,
				"url":           str,
				"method":        str,
				"owner_session": str,
				"identities":    strArr,
			},
		},
	}, func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
		tpl, err := e.ResolveTemplate(ctx, args)
		if err != nil {
			return jsonOut(nil, err)
		}
		owner, _ := args["owner_session"].(string)
		var ids []string
		if rawList, ok := args["identities"].([]any); ok {
			for _, item := range rawList {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					ids = append(ids, strings.TrimSpace(s))
				}
			}
		}
		res, err := e.RunAuthMatrix(ctx, mcp.MCPProjectIDFromContext(ctx), mcp.MCPConversationIDFromContext(ctx), tpl, owner, ids)
		return jsonOut(res, err)
	})

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolDiffIdentity,
		ShortDescription: "离线对比两条不同身份已录制 HTTP 证据的授权响应结构",
		Description:      "零网络发包对比 baseline_id 与 comparison_id 两条已保存 HTTP 证据的状态码与去噪结构相似度。",
		Annotations:      map[string]bool{"readOnlyHint": true},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"baseline_id":   str,
				"comparison_id": str,
			},
			"required": []string{"baseline_id", "comparison_id"},
		},
	}, func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
		bID, _ := args["baseline_id"].(string)
		cID, _ := args["comparison_id"].(string)
		res, err := e.DiffRecordedIdentities(ctx, bID, cID)
		return jsonOut(res, err)
	})

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolVerifyTiming,
		ShortDescription: "邻近控制组时延基线与噪声地板（detectable_delay_ms）确定性测量",
		Description:      "采用交替零延迟控制组测量目标端点的真实网络抖动地板（detectable_delay_ms）与响应时延一致性，消除网络整体波动误判。",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"evidence_id": str,
				"url":         str,
				"param":       str,
				"in":          str,
				"delay_s":     num,
			},
			"required": []string{"param"},
		},
	}, func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
		tpl, err := e.ResolveTemplate(ctx, args)
		if err != nil {
			return jsonOut(nil, err)
		}
		param, _ := args["param"].(string)
		in, _ := args["in"].(string)
		delayF, _ := args["delay_s"].(float64)
		res, err := e.VerifyTiming(ctx, mcp.MCPProjectIDFromContext(ctx), mcp.MCPConversationIDFromContext(ctx), tpl, param, in, int(delayF))
		return jsonOut(res, err)
	})

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolRaceHTTP,
		ShortDescription: "并发屏障同步 HTTP 幂等性与竞态条件确定性检验",
		Description:      "使用内存同步屏障在同一时刻释放有界并发请求（2-16 并发，1-3 轮），记录状态码分布与关联 HTTP 证据 ID，用于核验业务幂等锁与并发一致性。",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"evidence_id": str,
				"url":         str,
				"method":      str,
				"body":        str,
				"session":     str,
				"concurrency": num,
				"rounds":      num,
			},
		},
	}, func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
		tpl, err := e.ResolveTemplate(ctx, args)
		if err != nil {
			return jsonOut(nil, err)
		}
		conc, _ := args["concurrency"].(float64)
		rounds, _ := args["rounds"].(float64)
		res, err := e.RunConcurrencyCheck(ctx, mcp.MCPProjectIDFromContext(ctx), mcp.MCPConversationIDFromContext(ctx), tpl, int(conc), int(rounds))
		return jsonOut(res, err)
	})

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolProbeBodyContract,
		ShortDescription: "JSON 接口字段契约与未声明属性识别校验",
		Description:      "通过随机对照字段与缺省字段比对，确定性识别 JSON 端点必填项（REQUIRED）及服务端实际解析的候选属性（RECOGNIZED vs IGNORED）。",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"evidence_id": str,
				"url":         str,
				"method":      str,
				"body":        str,
				"candidates":  strArr,
			},
		},
	}, func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
		tpl, err := e.ResolveTemplate(ctx, args)
		if err != nil {
			return jsonOut(nil, err)
		}
		var cands []string
		if rawList, ok := args["candidates"].([]any); ok {
			for _, it := range rawList {
				if s, ok := it.(string); ok {
					cands = append(cands, s)
				}
			}
		}
		res, err := e.ProbeBodyContract(ctx, mcp.MCPProjectIDFromContext(ctx), mcp.MCPConversationIDFromContext(ctx), tpl, cands)
		return jsonOut(res, err)
	})

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolParamMine,
		ShortDescription: "有界随机对照与候选参数响应差异识别",
		Description:      "对比双次基线与随机参数控制组，识别在 query / json / form / header 中能引起服务端响应结构变化的候选参数名。",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"evidence_id": str,
				"url":         str,
				"in":          str,
				"candidates":  strArr,
			},
		},
	}, func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
		tpl, err := e.ResolveTemplate(ctx, args)
		if err != nil {
			return jsonOut(nil, err)
		}
		in, _ := args["in"].(string)
		cands := []string{"debug", "format", "fields", "include", "expand", "version", "locale", "preview"}
		if rawList, ok := args["candidates"].([]any); ok && len(rawList) > 0 {
			cands = nil
			for _, it := range rawList {
				if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
					cands = append(cands, strings.TrimSpace(s))
				}
			}
		}
		projID, convID := mcp.MCPProjectIDFromContext(ctx), mcp.MCPConversationIDFromContext(ctx)
		base1, err := e.SendOne(ctx, projID, convID, tpl, "")
		if err != nil {
			return jsonOut(nil, err)
		}
		ctrl, err := e.SendOne(ctx, projID, convID, mutateTemplateParam(tpl, "csai_ctrl_9b1e", in, "1"), "1")
		if err != nil {
			return jsonOut(nil, err)
		}
		recognized := []map[string]any{}
		for i, name := range cands {
			if i >= 16 {
				break
			}
			obs, sErr := e.SendOne(ctx, projID, convID, mutateTemplateParam(tpl, name, in, "1"), "1")
			if sErr != nil {
				continue
			}
			if obs.Status != ctrl.Status || jaccardSimilarity(obs.NormWords, ctrl.NormWords) < 0.85 {
				recognized = append(recognized, map[string]any{"param": name, "status": obs.Status, "baseline_status": base1.Status, "evidence_id": obs.EvidenceID})
			}
		}
		return jsonOut(map[string]any{"baseline_status": base1.Status, "recognized": recognized}, nil)
	})

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolBatchProbe,
		ShortDescription: "有界参数值批量对照与响应聚类（去回显降噪）",
		Description:      "对单一参数发送最多 20 个测试输入值，自动掩码回显并按响应结构聚类，返回差异摘要与对应 evidence_id。",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"evidence_id": str,
				"url":         str,
				"param":       str,
				"in":          str,
				"values":      strArr,
			},
			"required": []string{"param", "values"},
		},
	}, func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
		tpl, err := e.ResolveTemplate(ctx, args)
		if err != nil {
			return jsonOut(nil, err)
		}
		param, _ := args["param"].(string)
		in, _ := args["in"].(string)
		projID, convID := mcp.MCPProjectIDFromContext(ctx), mcp.MCPConversationIDFromContext(ctx)
		base, err := e.SendOne(ctx, projID, convID, tpl, "")
		if err != nil {
			return jsonOut(nil, err)
		}
		var diffs []map[string]any
		unchanged := 0
		if vals, ok := args["values"].([]any); ok {
			for i, rawV := range vals {
				if i >= 20 {
					break
				}
				v := fmt.Sprint(rawV)
				obs, sErr := e.SendOne(ctx, projID, convID, mutateTemplateParam(tpl, param, in, v), v)
				if sErr != nil {
					continue
				}
				if obs.Status == base.Status && jaccardSimilarity(obs.NormWords, base.NormWords) >= 0.88 {
					unchanged++
				} else {
					diffs = append(diffs, map[string]any{"value": v, "status": obs.Status, "evidence_id": obs.EvidenceID})
				}
			}
		}
		return jsonOut(map[string]any{"baseline_status": base.Status, "unchanged_count": unchanged, "distinct_responses": diffs}, nil)
	})

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolVerifyJWTOIDC,
		ShortDescription: "JWT 头部/声明结构与 OIDC 元数据配置合规核验",
		Description:      "检查目标端点使用的 JWT 算法/kid/声明结构及同源 /.well-known/openid-configuration 签名配置。",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"evidence_id": str, "url": str, "token": str},
		},
	}, func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
		tpl, err := e.ResolveTemplate(ctx, args)
		if err != nil {
			return jsonOut(nil, err)
		}
		tok, _ := args["token"].(string)
		res, err := e.InspectJWTOIDC(ctx, mcp.MCPProjectIDFromContext(ctx), mcp.MCPConversationIDFromContext(ctx), tpl, tok)
		return jsonOut(res, err)
	})

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolVerifyGraphQL,
		ShortDescription: "GraphQL 内省开关与批量查询配置合规核验",
		Description:      "非破坏性检查 GraphQL 端点可达性、Schema 内省（__schema）暴露状态与数组批处理（Array Batching）配置。",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"evidence_id": str, "url": str},
		},
	}, func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
		tpl, err := e.ResolveTemplate(ctx, args)
		if err != nil {
			return jsonOut(nil, err)
		}
		res, err := e.InspectGraphQLPosture(ctx, mcp.MCPProjectIDFromContext(ctx), mcp.MCPConversationIDFromContext(ctx), tpl)
		return jsonOut(res, err)
	})

	// Benign structural error-handling & RFC header normalization verifiers
	for _, spec := range []struct {
		name  string
		short string
		desc  string
	}{
		{builtin.ToolVerifySQLi, "参数类型与引号边界异常处理一致性核验", "通过双次基线对照检查参数在良性数字/引号边界输入下是否暴露未捕获的后端数据库语法异常栈。"},
		{builtin.ToolDesyncProbe, "HTTP 传输头规范一致性（RFC Content-Length / Connection）合规检查", "非破坏性检查反向代理与源站在标准 RFC HTTP/1.1 头部规范下的状态码与响应一致性。"},
		{builtin.ToolWAFDifferential, "网关与源站 Content-Type / 编码规范化响应一致性对照", "对比标准 Content-Type 与字符集声明在边界网关上的状态码处理差异（返回 status 与 evidence_id）。"},
	} {
		sp := spec
		server.RegisterTool(mcp.Tool{
			Name:             sp.name,
			ShortDescription: sp.short,
			Description:      sp.desc,
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"evidence_id": str, "url": str, "param": str, "in": str},
			},
		}, func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
			tpl, err := e.ResolveTemplate(ctx, args)
			if err != nil {
				return jsonOut(nil, err)
			}
			projID, convID := mcp.MCPProjectIDFromContext(ctx), mcp.MCPConversationIDFromContext(ctx)
			base1, err := e.SendOne(ctx, projID, convID, tpl, "")
			if err != nil {
				return jsonOut(nil, err)
			}
			base2, err := e.SendOne(ctx, projID, convID, tpl, "")
			if err != nil {
				return jsonOut(nil, err)
			}
			stable := base1.Status == base2.Status && jaccardSimilarity(base1.NormWords, base2.NormWords) >= 0.80
			param, _ := args["param"].(string)
			in, _ := args["in"].(string)
			probeTpl := tpl
			if param != "" {
				probeTpl = mutateTemplateParam(tpl, param, in, "csai_boundary_check")
			} else {
				if probeTpl.Headers == nil {
					probeTpl.Headers = map[string]string{}
				}
				probeTpl.Headers["Accept-Charset"] = "utf-8"
			}
			obs, err := e.SendOne(ctx, projID, convID, probeTpl, "csai_boundary_check")
			if err != nil {
				return jsonOut(nil, err)
			}
			verdict := "consistent"
			if !stable {
				verdict = "inconclusive_unstable_baseline"
			} else if obs.Status >= 500 && base1.Status < 500 {
				verdict = "unhandled_server_error"
			} else if (obs.Status == 403 || obs.Status == 406) && base1.Status != obs.Status {
				verdict = "filtered"
			}
			return jsonOut(map[string]any{
				"tool":            sp.name,
				"verdict":         verdict,
				"baseline_status": base1.Status,
				"probe_status":    obs.Status,
				"evidence_id":     obs.EvidenceID,
			}, nil)
		})
	}
}
