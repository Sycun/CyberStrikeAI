package handler

import (
	"net/http"
	"strings"

	"cyberstrike-ai/internal/agents"
	"cyberstrike-ai/internal/multiagent"

	"github.com/gin-gonic/gin"
)

// applyChatAgentProfile 在创建/续写多代理对话前解析编排配置：
// 请求显式指定 > 对话已保存的选择 > 项目默认编排配置。
// 选中编排配置时，用它的编排模式覆盖 req.Orchestration，使对话记录的模式与实际运行一致。
// 返回值非 nil 时表示请求显式指定了编排配置（可能为空字符串，表示恢复默认），调用方应保存到对话。
func (h *AgentHandler) applyChatAgentProfile(req *ChatRequest, conversationID, projectID, source string) (*string, error) {
	if req == nil || !strings.HasPrefix(strings.TrimSpace(source), "multi_agent") {
		return nil, nil
	}
	var persist *string
	id := ""
	if req.AgentProfile != nil {
		v := strings.TrimSpace(*req.AgentProfile)
		persist = &v
		id = v
	} else if conversationID != "" && h.db != nil {
		id, _ = h.db.GetConversationAgentProfile(conversationID)
	}
	if id == "" && h.db != nil {
		pid := strings.TrimSpace(projectID)
		if conversationID != "" {
			pid = h.conversationProjectID(conversationID)
		}
		if pid != "" {
			id, _ = h.db.GetProjectDefaultAgentProfile(pid)
		}
	}
	if id == "" {
		return persist, nil
	}
	profile, err := multiagent.LookupAgentProfile(h.agentsMarkdownDir, id)
	if err != nil {
		return nil, err
	}
	req.Orchestration = profile.Mode
	return persist, nil
}

// agentProfileView 供前端选择编排配置的精简信息（不含指令全文）。
type agentProfileView struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Mode        string   `json:"mode"`
	SubAgents   []string `json:"subagents,omitempty"`
	IsDefault   bool     `json:"is_default"`
	Filename    string   `json:"filename"`
}

func agentProfileViews(load *agents.MarkdownDirLoad) []agentProfileView {
	out := make([]agentProfileView, 0)
	if load == nil {
		return out
	}
	for _, p := range load.Profiles {
		out = append(out, agentProfileView{
			ID: p.AgentName, Name: p.DisplayName, Description: p.Description, Mode: p.Mode,
			SubAgents: append([]string(nil), p.SubAgents...), IsDefault: p.IsDefault, Filename: p.Filename,
		})
	}
	return out
}

// ListAgentProfiles GET /api/multi-agent/profiles
// 列出可选的编排配置（主代理），供对话、项目、批量队列与工作流节点选择。
func (h *AgentHandler) ListAgentProfiles(c *gin.Context) {
	dir := strings.TrimSpace(h.agentsMarkdownDir)
	if dir == "" {
		c.JSON(http.StatusOK, gin.H{"profiles": []agentProfileView{}})
		return
	}
	load, err := agents.LoadMarkdownAgentsDir(dir)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"profiles": agentProfileViews(load)})
}
