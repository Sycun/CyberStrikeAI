package deepassessment

import (
	"strings"
	"testing"
)

func TestNormalizeLanguage(t *testing.T) {
	cases := map[string]string{
		"":          "",
		"   ":       "",
		"zh-CN":     LanguageChinese,
		"zh_cn":     LanguageChinese,
		"zh":        LanguageChinese,
		"chinese":   LanguageChinese,
		"en-US":     LanguageEnglish,
		"EN-us":     LanguageEnglish,
		"en":        LanguageEnglish,
		"english":   LanguageEnglish,
		"ru-RU":     LanguageRussian,
		"ru":        LanguageRussian,
		"russian":   LanguageRussian,
		"ar-SA":     LanguageArabic,
		"ar":        LanguageArabic,
		" arabic ":  LanguageArabic,
		"fr-FR":     "",
		"en-US-x":   LanguageEnglish,
		"not-a-loc": "",
	}
	for raw, want := range cases {
		if got := NormalizeLanguage(raw); got != want {
			t.Errorf("NormalizeLanguage(%q) = %q, want %q", raw, got, want)
		}
	}
	if got := SupportedLanguages(); len(got) != 4 {
		t.Fatalf("SupportedLanguages() = %v", got)
	}
}

func TestLanguageRequirementCoversEverySupportedLanguage(t *testing.T) {
	markers := map[string]string{
		LanguageChinese: "输出语言要求",
		LanguageEnglish: "Output language requirement",
		LanguageRussian: "Требование к языку вывода",
		LanguageArabic:  "متطلب لغة المخرجات",
	}
	for _, lang := range SupportedLanguages() {
		req := LanguageRequirement(lang)
		if req == "" || !strings.Contains(req, markers[lang]) {
			t.Errorf("LanguageRequirement(%q) = %q, missing %q", lang, req, markers[lang])
		}
	}
	if LanguageRequirement("") != "" || LanguageRequirement("xx-XX") != "" {
		t.Error("empty/unknown language must not add a requirement")
	}
}

func TestTaskValidateNormalizesLanguage(t *testing.T) {
	_, task := fixture(t)

	valid := *task
	valid.Language = " en_us "
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	if valid.Language != LanguageEnglish {
		t.Fatalf("Validate() normalized language to %q, want %q", valid.Language, LanguageEnglish)
	}

	legacy := *task
	legacy.Language = ""
	if err := legacy.Validate(); err != nil {
		t.Fatalf("legacy task without language must stay valid: %v", err)
	}

	invalid := *task
	invalid.Language = "de-DE"
	if err := invalid.Validate(); err == nil || !strings.Contains(err.Error(), "invalid language") {
		t.Fatalf("expected invalid language error, got %v", err)
	}
}

func TestGraphLabelsFollowTaskLanguage(t *testing.T) {
	store, task := fixture(t)
	if err := store.Change(task.ID, "", "", "", func(v *Task) error {
		v.Language = LanguageEnglish
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h, err := store.UpsertHypothesis(task.ID, HypothesisInput{
		Hypothesis: "Admin login accepts default credentials",
		Direction:  "admin.acme.test login form",
	})
	if err != nil {
		t.Fatal(err)
	}
	g, err := store.Graph(task.ID, "", 200, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range g.Nodes {
		if n.ID != h.ID {
			continue
		}
		if !strings.Contains(n.Body, "Direction: admin.acme.test login form") {
			t.Fatalf("English hypothesis body missing localized label: %q", n.Body)
		}
		if strings.Contains(n.Body, "方向特征") {
			t.Fatalf("English hypothesis body leaked Chinese label: %q", n.Body)
		}
		return
	}
	t.Fatalf("hypothesis node %s missing from graph", h.ID)
}

func TestGraphLabelsKeepChineseWhenLanguageIsEmpty(t *testing.T) {
	store, task := fixture(t)
	h, err := store.UpsertHypothesis(task.ID, HypothesisInput{
		Hypothesis: "Legacy hypothesis",
		Direction:  "legacy direction",
	})
	if err != nil {
		t.Fatal(err)
	}
	g, err := store.Graph(task.ID, "", 200, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range g.Nodes {
		if n.ID == h.ID {
			if !strings.Contains(n.Body, "方向特征: legacy direction") {
				t.Fatalf("legacy task should keep the Chinese label, got %q", n.Body)
			}
			return
		}
	}
	t.Fatalf("hypothesis node %s missing from graph", h.ID)
}

func TestGraphLabelsForLanguage(t *testing.T) {
	if got := graphLabelsFor(LanguageEnglish).digestTitle; got != "Historical branch · %d" {
		t.Errorf("English digest title = %q", got)
	}
	if got := graphLabelsFor(LanguageRussian).digestTitle; got != "Историческая ветвь · %d" {
		t.Errorf("Russian digest title = %q", got)
	}
	if got := graphLabelsFor(LanguageArabic).memoryTitle; got != "ملخص ضغط جلسة Pi" {
		t.Errorf("Arabic memory title = %q", got)
	}
	if got := graphLabelsFor("").hypothesisDirection; got != "方向特征: " {
		t.Errorf("empty language fallback = %q", got)
	}
	if got := graphLabelsFor("xx-XX").hypothesisDirection; got != "方向特征: " {
		t.Errorf("unknown language fallback = %q", got)
	}
}

func TestDigestTitleFollowsTaskLanguage(t *testing.T) {
	store, task := fixture(t)
	if err := store.Change(task.ID, "", "", "", func(v *Task) error {
		v.Language = LanguageEnglish
		v.Steps = []Step{{ID: "a", Title: "branch A", Instruction: "A", Status: "completed"}, {ID: "b", Title: "branch B", Instruction: "B", Status: "completed", DependsOn: []string{"a"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.PrepareGraph(task.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.Change(task.ID, "", "advance", "", func(v *Task) error { v.Rounds = 10; return nil }); err != nil {
		t.Fatal(err)
	}
	g, err := store.GraphViewVisible(task.ID, "", "summary", 80, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	archives := 0
	for _, n := range g.Nodes {
		if n.Kind != "digest" {
			continue
		}
		archives++
		if !strings.HasPrefix(n.Title, "Historical branch · ") {
			t.Fatalf("English digest title = %q", n.Title)
		}
		if strings.Contains(n.Title, "历史分支") {
			t.Fatalf("English digest title leaked Chinese: %q", n.Title)
		}
	}
	if archives == 0 {
		t.Fatal("expected at least one folded digest node")
	}
}
