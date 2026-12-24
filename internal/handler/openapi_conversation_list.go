package handler

import "cyberstrike-ai/internal/conversation/list"

// The project panel uses a different, internal response envelope.
func conversationListOperation() map[string]any {
	query := func(name, description string, schema map[string]any) map[string]any {
		return map[string]any{"name": name, "in": "query", "required": false, "description": description, "schema": schema}
	}
	groups := map[string]any{
		"type": "array",
		"items": map[string]any{
			"type": "object", "required": []string{"projectId", "total"},
			"properties": map[string]any{
				"projectId": map[string]any{"type": "string"},
				"total":     map[string]any{"type": "integer"},
			},
		},
	}
	page := map[string]any{
		"type":     "object",
		"required": []string{"conversations", "total", "limit", "offset"},
		"properties": map[string]any{
			"conversations": map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/Conversation"}},
			"total":         map[string]any{"type": "integer"},
			"limit":         map[string]any{"type": "integer"},
			"offset":        map[string]any{"type": "integer"},
			"projectGroups": groups,
		},
	}
	return map[string]any{
		"tags":        []string{"对话管理"},
		"summary":     "列出对话",
		"description": "获取对话列表，支持分页和搜索",
		"operationId": "listConversations",
		"parameters": []map[string]any{
			query("limit", "返回数量限制", map[string]any{"type": "integer", "default": list.DefaultChatLimit, "minimum": 1, "maximum": list.MaxChatLimit}),
			query("offset", "偏移量", map[string]any{"type": "integer", "default": 0, "minimum": 0}),
			query("search", "搜索关键词", map[string]any{"type": "string"}),
			query("project_id", "按项目筛选；传 __none__ 表示仅未绑定项目的对话", map[string]any{"type": "string"}),
			query("sort_by", "排序字段：updated_at（默认）或 created_at", map[string]any{"type": "string", "enum": []string{"updated_at", "created_at"}}),
			query("archived", "归档状态筛选：false/active（默认，仅活跃对话）、true/archived（仅已归档）、all（全部）", map[string]any{
				"type": "string", "default": "false", "enum": []string{"false", "true", "active", "archived", "all", "0", "1", "no", "yes"},
			}),
			query("group_by_project", "传 1 时附带所有可见项目的匹配对话数", map[string]any{"type": "string", "enum": []string{"0", "1"}}),
		},
		"responses": map[string]any{
			"200": map[string]any{
				"description": "获取成功",
				"content":     map[string]any{"application/json": map[string]any{"schema": page}},
			},
			"400": map[string]any{"description": "请求参数错误"},
			"401": map[string]any{"description": "未授权，需要有效的Token"},
			"403": map[string]any{"description": "权限不足"},
			"500": map[string]any{"description": "服务器内部错误"},
		},
	}
}
