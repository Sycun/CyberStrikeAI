package agents

import (
	"os"
	"path/filepath"
	"testing"

	"cyberstrike-ai/internal/config"
)

func TestLoadMarkdownAgentsDir_OrchestratorExcludedFromSubs(t *testing.T) {
	dir := t.TempDir()
	orch := filepath.Join(dir, OrchestratorMarkdownFilename)
	if err := os.WriteFile(orch, []byte(`---
id: cyberstrike-deep
name: Main
description: Test desc
---

Hello orchestrator
`), 0644); err != nil {
		t.Fatal(err)
	}
	subPath := filepath.Join(dir, "worker.md")
	if err := os.WriteFile(subPath, []byte(`---
id: worker
name: Worker
description: W
---

Do work
`), 0644); err != nil {
		t.Fatal(err)
	}
	load, err := LoadMarkdownAgentsDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if load.Orchestrator == nil || load.Orchestrator.AgentName != "cyberstrike-deep" {
		t.Fatalf("orchestrator: %+v", load.Orchestrator)
	}
	if len(load.SubAgents) != 1 || load.SubAgents[0].ID != "worker" {
		t.Fatalf("subs: %+v", load.SubAgents)
	}
	if len(load.FileEntries) != 2 {
		t.Fatalf("file entries: %d", len(load.FileEntries))
	}
	var orchFile *FileAgent
	for i := range load.FileEntries {
		if load.FileEntries[i].IsOrchestrator {
			orchFile = &load.FileEntries[i]
			break
		}
	}
	if orchFile == nil || orchFile.Filename != OrchestratorMarkdownFilename {
		t.Fatal("missing orchestrator file entry")
	}
}

func TestLoadMarkdownAgentsDir_MultipleDeepOrchestratorsCoexist(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, OrchestratorMarkdownFilename), []byte("---\nname: A\n---\n\nx\n"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "b.md"), []byte("---\nname: B\nid: web-orch\nkind: orchestrator\nsubagents: [recon, worker]\n---\n\ny\n"), 0644)
	load, err := LoadMarkdownAgentsDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(load.Profiles) != 2 {
		t.Fatalf("profiles: %+v", load.Profiles)
	}
	if load.Orchestrator == nil || load.Orchestrator.Filename != OrchestratorMarkdownFilename || !load.Orchestrator.IsDefault {
		t.Fatalf("deep default should stay orchestrator.md: %+v", load.Orchestrator)
	}
	p := load.Profile("WEB-ORCH")
	if p == nil || p.Mode != ModeDeep || p.IsDefault || len(p.SubAgents) != 2 || p.SubAgents[0] != "recon" {
		t.Fatalf("custom profile: %+v", p)
	}
	if len(load.SubAgents) != 0 {
		t.Fatalf("orchestrators must not be sub-agents: %+v", load.SubAgents)
	}
	if err := ValidateProfileSet(load); err != nil {
		t.Fatalf("valid set rejected: %v", err)
	}
}

func TestLoadMarkdownAgentsDir_KindShorthandBecomesOrchestrator(t *testing.T) {
	dir := t.TempDir()
	// 旧版前端保存的 kind: plan_execute / supervisor 曾被误当成子代理。
	_ = os.WriteFile(filepath.Join(dir, "planner.md"), []byte("---\nname: Planner\nkind: plan_execute\n---\n\nplan\n"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "router.md"), []byte("---\nname: Router\nkind: orchestrator\nmode: supervisor\n---\n\nroute\n"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "worker.md"), []byte("---\nname: Worker\n---\n\nw\n"), 0644)
	load, err := LoadMarkdownAgentsDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(load.SubAgents) != 1 || load.SubAgents[0].ID != "worker" {
		t.Fatalf("subs: %+v", load.SubAgents)
	}
	if load.OrchestratorPlanExecute == nil || load.OrchestratorPlanExecute.Filename != "planner.md" {
		t.Fatalf("sole plan_execute orchestrator should be default: %+v", load.OrchestratorPlanExecute)
	}
	if load.OrchestratorSupervisor == nil || load.OrchestratorSupervisor.Filename != "router.md" {
		t.Fatalf("supervisor: %+v", load.OrchestratorSupervisor)
	}
	if load.Orchestrator != nil {
		t.Fatalf("no deep orchestrator expected: %+v", load.Orchestrator)
	}
}

func TestLoadMarkdownAgentsDir_DefaultResolution(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.md", "---\nname: A\nkind: orchestrator\n---\n\na\n")
	write("b.md", "---\nname: B\nkind: orchestrator\n---\n\nb\n")
	load, err := LoadMarkdownAgentsDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if load.Orchestrator != nil || len(load.Warnings) == 0 {
		t.Fatalf("two deep orchestrators without default must not pick one silently: %+v %v", load.Orchestrator, load.Warnings)
	}
	write("b.md", "---\nname: B\nkind: orchestrator\ndefault: true\n---\n\nb\n")
	load, _ = LoadMarkdownAgentsDir(dir)
	if load.Orchestrator == nil || load.Orchestrator.Filename != "b.md" {
		t.Fatalf("declared default: %+v", load.Orchestrator)
	}
	write(OrchestratorMarkdownFilename, "---\nname: Fixed\n---\n\nf\n")
	load, _ = LoadMarkdownAgentsDir(dir)
	if load.Orchestrator == nil || load.Orchestrator.Filename != OrchestratorMarkdownFilename {
		t.Fatalf("fixed filename wins: %+v", load.Orchestrator)
	}
	if err := ValidateProfileSet(load); err == nil {
		t.Fatal("fixed file plus default: true must fail strict validation")
	}
}

func TestLoadMarkdownAgentsDir_BrokenFilesDoNotBreakOthers(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.md"), []byte("---\nname: A\nid: same\nkind: orchestrator\n---\n\na\n"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "b.md"), []byte("---\nname: B\nid: same\nkind: orchestrator\n---\n\nb\n"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "broken.md"), []byte("no front matter\n"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "worker.md"), []byte("---\nname: Worker\n---\n\nw\n"), 0644)
	load, err := LoadMarkdownAgentsDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(load.Profiles) != 1 || load.Profiles[0].Filename != "a.md" {
		t.Fatalf("duplicate id must be skipped: %+v", load.Profiles)
	}
	if len(load.SubAgents) != 1 || len(load.Warnings) < 2 {
		t.Fatalf("subs=%+v warnings=%v", load.SubAgents, load.Warnings)
	}
	errs := 0
	for _, e := range load.FileEntries {
		if e.Error != "" {
			errs++
		}
	}
	if errs != 2 || len(load.FileEntries) != 4 {
		t.Fatalf("entries: %+v", load.FileEntries)
	}
}

func TestFilterSubAgents(t *testing.T) {
	subs := []config.MultiAgentSubConfig{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	out, missing := FilterSubAgents(subs, []string{"c", "a", "zz"})
	if len(out) != 2 || out[0].ID != "c" || out[1].ID != "a" || len(missing) != 1 || missing[0] != "zz" {
		t.Fatalf("out=%+v missing=%v", out, missing)
	}
	if all, _ := FilterSubAgents(subs, nil); len(all) != 3 {
		t.Fatal("empty allowlist keeps all")
	}
}

func TestBuildMarkdownFile_RoundTripsProfileFields(t *testing.T) {
	raw, err := BuildMarkdownFile(config.MultiAgentSubConfig{Name: "Planner", ID: "planner", Kind: "plan_execute", SubAgents: []string{"x", "x", "y"}, Default: true, Instruction: "plan"})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := ParseMarkdownSubAgent("planner.md", string(raw))
	if err != nil {
		t.Fatal(err)
	}
	if sub.Kind != "orchestrator" || sub.Mode != ModePlanExecute || !sub.Default || len(sub.SubAgents) != 2 {
		t.Fatalf("round trip: %+v\n%s", sub, raw)
	}
}

func TestLoadMarkdownAgentsDir_ModeOrchestratorsCoexist(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(OrchestratorMarkdownFilename, "---\nname: Deep\nmax_iterations: 400\n---\n\ndeep\n")
	write(OrchestratorPlanExecuteMarkdownFilename, "---\nname: PE\nmax_iterations: 600\n---\n\npe\n")
	write(OrchestratorSupervisorMarkdownFilename, "---\nname: SV\n---\n\nsv\n")
	write("worker.md", "---\nid: worker\nname: Worker\n---\n\nw\n")

	load, err := LoadMarkdownAgentsDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if load.Orchestrator == nil || load.Orchestrator.Instruction != "deep" || load.Orchestrator.MaxIterations != 400 {
		t.Fatalf("deep: %+v", load.Orchestrator)
	}
	if load.OrchestratorPlanExecute == nil || load.OrchestratorPlanExecute.Instruction != "pe" || load.OrchestratorPlanExecute.MaxIterations != 600 {
		t.Fatalf("pe: %+v", load.OrchestratorPlanExecute)
	}
	if load.OrchestratorSupervisor == nil || load.OrchestratorSupervisor.Instruction != "sv" {
		t.Fatalf("sv: %+v", load.OrchestratorSupervisor)
	}
	if len(load.SubAgents) != 1 || load.SubAgents[0].ID != "worker" {
		t.Fatalf("subs: %+v", load.SubAgents)
	}
}
