package project

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"go.uber.org/zap"
)

func TestProjectResumeSurvivesRestartAndStaysProjectScoped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "resume.db")
	db, err := database.NewDB(path, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Close() }()
	p, err := db.CreateProject(&database.Project{Name: "resume"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateProject(&database.Project{Name: "other"})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := db.CreateConversation("yesterday", database.ConversationCreateMeta{ProjectID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []*database.ProjectFact{
		{ProjectID: p.ID, FactKey: "artifact/parser", Category: "note", Summary: "\u5df2\u9a8c\u8bc1\u89e3\u6790\u811a\u672c", Body: "\u8def\u5f84 artifacts/parser.py\uff1b\u8c03\u7528 python parser.py --input capture.txt\uff1b\u9a8c\u8bc1\u8f93\u51fa PASS", Confidence: "confirmed", SourceConversationID: conv.ID},
		{ProjectID: p.ID, FactKey: "test/login-query", Category: "note", Summary: "\u5df2\u6d4b\u53c2\u6570\u672a\u53d1\u73b0\u5f02\u5e38", Body: "POST /login \u53c2\u6570 q \u533f\u540d\uff1a\u91cd\u590d\u4e09\u6b21\u54cd\u5e94\u76f8\u540c\uff1b\u4ec5\u5728\u8be5\u5165\u53e3\u6709\u6548\uff1b\u7248\u672c\u53d8\u5316\u518d\u6d4b", Confidence: "confirmed"},
		{ProjectID: p.ID, FactKey: "artifact/obsolete", Category: "note", Summary: "\u5e9f\u5f03\u65e7\u811a\u672c", Body: "obsolete-body", Confidence: "deprecated"},
		{ProjectID: other.ID, FactKey: "artifact/private", Category: "note", Summary: "other-project-secret", Body: "private-body", Confidence: "confirmed"},
	} {
		if _, err := db.UpsertProjectFact(f); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range []*database.Vulnerability{
		{ProjectID: p.ID, Title: "known finding", Severity: "medium", Status: "fixed", Target: "https://example.test/login"},
		{ProjectID: other.ID, Title: "private-vulnerability", Severity: "high"},
	} {
		if _, err := db.CreateVulnerability(v); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = database.NewDB(path, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	// Both a reopened conversation and a fresh conversation in the same project
	// receive saved results without relying on any chat history.
	for _, title := range []string{"reopened", "today"} {
		if _, err := db.CreateConversation(title, database.ConversationCreateMeta{ProjectID: p.ID}); err != nil {
			t.Fatal(err)
		}
		block, err := BuildProjectBlackboardBlock(db, p.ID, config.ProjectConfig{Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"artifacts/parser.py", "python parser.py", "POST /login", "\u7248\u672c\u53d8\u5316\u518d\u6d4b", "known finding", "fixed", conv.ID, "restore prior results first", "skip them by default"} {
			if !strings.Contains(block, want) {
				t.Errorf("missing %q in %s", want, block)
			}
		}
		for _, secret := range []string{"other-project-secret", "private-body", "private-vulnerability", "obsolete-body"} {
			if strings.Contains(block, secret) {
				t.Errorf("unexpected %q", secret)
			}
		}
	}
}

func TestResumeSupplementBudgetAndIndependentResultQuotas(t *testing.T) {
	db, err := database.NewDB(filepath.Join(t.TempDir(), "budget.db"), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p, err := db.CreateProject(&database.Project{Name: "budget"})
	if err != nil {
		t.Fatal(err)
	}
	var facts []*database.ProjectFact
	for i := 0; i < 25; i++ {
		facts = append(facts, &database.ProjectFact{FactKey: fmt.Sprintf("artifact/%d", i), Summary: strings.Repeat("\u5927", 2000), Body: strings.Repeat("\u6587", 10000), Confidence: "confirmed"})
		if _, err := db.CreateVulnerability(&database.Vulnerability{ProjectID: p.ID, Title: strings.Repeat("\u6f0f\u6d1e", 500), Severity: "high"}); err != nil {
			t.Fatal(err)
		}
	}
	facts = append(facts, &database.ProjectFact{FactKey: "test/negative", Summary: "bounded-negative", Body: "\u5df2\u6d4b\u6761\u4ef6\u4e0b\u672a\u53d1\u73b0", Confidence: "confirmed"})
	block := buildResumeSection(db, p.ID, facts)
	if n := len([]rune(block)); n > resumeSupplementMaxRunes {
		t.Fatalf("budget exceeded: %d", n)
	}
	if !strings.Contains(block, "test/negative") || (!strings.Contains(block, "/ 25") || strings.Contains(block, "artifact: showing 0")) || !strings.Contains(block, "get_vulnerability") {
		t.Fatalf("missing independent result quota or retrieval: %s", block)
	}
}

func TestProjectResumeWithoutFactsStillListsVulnerabilities(t *testing.T) {
	db, err := database.NewDB(filepath.Join(t.TempDir(), "empty.db"), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p, err := db.CreateProject(&database.Project{Name: "empty"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateVulnerability(&database.Vulnerability{ProjectID: p.ID, Title: "finding-without-facts", Severity: "low"}); err != nil {
		t.Fatal(err)
	}
	block, err := BuildFactIndexBlock(db, p.ID, config.ProjectConfig{Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(block, "finding-without-facts") {
		t.Fatal(block)
	}
	disabled, err := BuildFactIndexBlock(db, p.ID, config.ProjectConfig{})
	if err != nil || disabled != "" {
		t.Fatalf("disabled=%q, err=%v", disabled, err)
	}
}

func TestResumeSupplementRespectsMergedIndexBudget(t *testing.T) {
	db, err := database.NewDB(filepath.Join(t.TempDir(), "resume-cap.db"), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p, err := db.CreateProject(&database.Project{Name: "budget"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertProjectFact(&database.ProjectFact{ProjectID: p.ID, FactKey: "artifact/saved", Category: "note", Summary: "saved script", Body: "artifacts/saved.py " + FactIndexSectionEndMarker, Confidence: "confirmed"}); err != nil {
		t.Fatal(err)
	}
	for _, cap := range []int{30, 100, 300, 700, 3500, 6500, 12000} {
		block, err := BuildFactIndexBlock(db, p.ID, config.ProjectConfig{Enabled: true, FactIndexMaxRunes: cap})
		if err != nil {
			t.Fatal(err)
		}
		if n := len([]rune(block)); n > cap {
			t.Fatalf("index has %d runes for cap %d", n, cap)
		}
		if block != "" && (strings.Count(block, FactIndexSectionStartMarker) != 1 || strings.Count(block, FactIndexSectionEndMarker) != 1) {
			t.Fatalf("broken host markers: %s", block)
		}
		if cap == 12000 && !strings.Contains(block, "artifacts/saved.py") {
			t.Fatal("selected artifact body was not recovered from the index projection")
		}
	}
}
