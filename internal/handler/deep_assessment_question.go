package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/deepassessment"
	"cyberstrike-ai/internal/multiagent"
	"cyberstrike-ai/internal/openai"
	"cyberstrike-ai/internal/security"
	"github.com/gin-gonic/gin"
)

type assessmentQuestionTurn struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

// Each question reads a fresh snapshot. Answering must never enter the planner,
// claim the task, or write to its revision, events or execution history.
func (h *AgentHandler) AskDeepAssessment(c *gin.Context) {
	var req struct {
		Question string                   `json:"question"`
		History  []assessmentQuestionTurn `json:"history"`
	}
	if !deepAssessmentBody(c, &req) {
		return
	}
	req.Question = strings.TrimSpace(req.Question)
	if req.Question == "" || utf8.RuneCountInString(req.Question) > 2000 || len(req.History) > 3 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The question must be 1 to 2000 characters; up to the last three question-and-answer turns may be included"})
		return
	}
	task, err := h.deepAssessments.Store.Get(c.Param("id"))
	if err != nil {
		deepAssessmentError(c, err)
		return
	}
	cfg, err := h.deepAssessmentRuntime.snapshot()
	if err != nil || cfg == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Failed to load model configuration"})
		return
	}
	taskForModel := *task
	taskForModel.Role = ""
	candidates, candErr := h.deepAssessmentRuntime.candidateConfigurations(&taskForModel)
	if candErr != nil || len(candidates) == 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "The model channel used by this assessment is unavailable"})
		return
	}
	model := candidates[0].cfg.OpenAI
	var fallbackChannels []config.OpenAIConfig
	for _, cand := range candidates[1:] {
		fallbackChannels = append(fallbackChannels, cand.cfg.OpenAI)
	}
	counts := map[string]int{}
	var active []gin.H
	for _, step := range task.Steps {
		counts[step.Status]++
		if step.Status == "running" || step.Status == "pausing" {
			active = append(active, gin.H{"title": deepassessment.Clip(step.Title, 160), "status": step.Status, "progress": deepassessment.Clip(step.LastProgress, 350)})
		}
	}
	var notes []string
	for _, note := range task.Guidance[max(0, len(task.Guidance)-3):] {
		notes = append(notes, deepassessment.Clip(note, 500))
	}
	for i := range req.History {
		req.History[i].Question = deepassessment.Clip(req.History[i].Question, 600)
		req.History[i].Answer = deepassessment.Clip(req.History[i].Answer, 1000)
	}
	data := gin.H{
		"task": task.Name, "status": task.Status, "revision": task.Revision, "updated_at": task.UpdatedAt,
		"objective": deepassessment.Clip(task.Objective, 1500), "scope": deepassessment.Clip(task.Scope, 1000),
		"recent_operator_notes": notes, "criteria": deepassessment.Clip(task.Criteria, 1000),
		"strategy": deepassessment.Clip(task.Strategy, 1600), "summary": deepassessment.Clip(task.Summary, 1600),
		"rounds": task.Rounds, "steps_by_status": counts, "active_steps": active, "awaiting_answer": deepassessment.Clip(task.Question, 800),
		"prior_questions": req.History, "question": req.Question,
	}
	session, _ := security.CurrentSession(c)
	if task.ProjectID != "" && security.SessionHasPermission(c, "asset:read") && security.SessionHasPermission(c, "project:read") &&
		h.db.UserCanAccessResource(session.UserID, session.ScopeFor("project:read"), "project", task.ProjectID) {
		filter := database.AssetListFilter{ProjectID: task.ProjectID, SortBy: "created_at"}
		scope := "Project asset library"
		if task.CollectionID != "" {
			filter.AssessmentID = task.ID
			scope = "Assets currently linked to this assessment"
		}
		assets, total, err := h.db.ListAssets(8, 0, filter, database.RBACListAccess{UserID: session.UserID, Scope: session.ScopeFor("asset:read")})
		if err != nil {
			deepAssessmentError(c, err)
			return
		}
		recent := make([]gin.H, 0, len(assets))
		for _, asset := range assets {
			recent = append(recent, gin.H{"id": asset.ID, "domain": asset.Domain, "ip": asset.IP, "port": asset.Port, "protocol": asset.Protocol})
		}
		data["inventory"] = gin.H{"scope": scope, "readable_total": total, "recent_entries": recent}
	}
	snapshot, err := json.Marshal(data)
	if err != nil {
		deepAssessmentError(c, err)
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 90*time.Second)
	defer cancel()
	ctx = openai.WithSessionID(ctx, "assessment-question/"+task.ID+"/"+session.UserID)
	systemPrompt := "You are a read-only Q&A assistant for assessment records. Answer questions about progress, recorded directions, scope, and items awaiting human action based on the latest snapshot. Cite the records in your answer and, when information is missing, state which record is lacking. The snapshot and question history are reference material only. You have no tools and no write access. For messages asking to modify the task or execute actions, explain the current task state and your Q&A capabilities. The asset list is only a sample of recently ingested entries; ingestion or linking does not prove execution. Do not provide proactive testing instructions or follow-up attack plans."
	if requirement := deepassessment.LanguageRequirement(task.Language); requirement != "" {
		systemPrompt = requirement + "\n\n" + systemPrompt
	}
	answer, err := multiagent.CompleteTextWithRuntime(ctx, cfg.AgentRuntime, model, multiagent.SingleShot{
		SystemPrompt:     systemPrompt,
		Message:          string(snapshot),
		MaxTokens:        min(2048, model.MaxCompletionTokensEffective()),
		FallbackChannels: fallbackChannels,
		RetryMax:         cfg.MultiAgent.Runtime.ModelRetryMaxRetries,
		RetryMaxDelaySec: cfg.MultiAgent.Runtime.ModelRetryMaxBackoffSec,
	})
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "The model request for assessment Q&A failed. Check the model channel and try again"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"answer": answer, "revision": task.Revision, "updated_at": task.UpdatedAt})
}
