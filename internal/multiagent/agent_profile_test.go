package multiagent

import (
	"context"
	"strings"
	"testing"

	"cyberstrike-ai/internal/agents"
	"cyberstrike-ai/internal/config"
)

func TestSelectAgentProfile(t *testing.T) {
	deepDefault := &agents.OrchestratorMarkdown{AgentName: "cyberstrike-deep", Mode: agents.ModeDeep, IsDefault: true}
	web := &agents.OrchestratorMarkdown{AgentName: "web-orch", Mode: agents.ModeSupervisor, SubAgents: []string{"recon"}}
	load := &agents.MarkdownDirLoad{Orchestrator: deepDefault, Profiles: []*agents.OrchestratorMarkdown{deepDefault, web}}

	p, mode, err := SelectAgentProfile(load, "", "deep")
	if err != nil || p != deepDefault || mode != "deep" {
		t.Fatalf("default: %v %v %v", p, mode, err)
	}
	p, mode, err = SelectAgentProfile(load, "WEB-ORCH", "deep")
	if err != nil || p != web || mode != "supervisor" {
		t.Fatalf("profile mode must override request: %v %v %v", p, mode, err)
	}
	if _, _, err = SelectAgentProfile(load, "missing", "deep"); err == nil {
		t.Fatal("unknown profile must fail instead of running outside the expected scope")
	}
	if p, mode, err = SelectAgentProfile(nil, "", "plan_execute"); err != nil || p != nil || mode != "plan_execute" {
		t.Fatalf("no agents dir: %v %v %v", p, mode, err)
	}
}

func TestScopeSubAgentsToProfile(t *testing.T) {
	subs := []config.MultiAgentSubConfig{{ID: "recon"}, {ID: "exploit"}, {ID: "report"}}
	out, missing, err := scopeSubAgentsToProfile(subs, &agents.OrchestratorMarkdown{AgentName: "p", SubAgents: []string{"report", "gone"}})
	if err != nil || len(out) != 1 || out[0].ID != "report" || len(missing) != 1 {
		t.Fatalf("out=%v missing=%v err=%v", out, missing, err)
	}
	if out, _, _ = scopeSubAgentsToProfile(subs, &agents.OrchestratorMarkdown{AgentName: "p"}); len(out) != 3 {
		t.Fatal("empty allowlist keeps every sub-agent")
	}
	if _, _, err = scopeSubAgentsToProfile(subs, &agents.OrchestratorMarkdown{AgentName: "p", SubAgents: []string{"gone"}}); err == nil || !strings.Contains(err.Error(), "gone") {
		t.Fatalf("allowlist without any available sub-agent must fail: %v", err)
	}
}

func TestResolveAgentProfileIDPrefersExplicitOverride(t *testing.T) {
	if got := ResolveAgentProfileID(WithAgentProfile(context.Background(), " web-orch "), nil, "c", "p"); got != "web-orch" {
		t.Fatalf("override: %q", got)
	}
	if got := ResolveAgentProfileID(context.Background(), nil, "c", "p"); got != "" {
		t.Fatalf("no db: %q", got)
	}
}
