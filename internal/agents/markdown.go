// Package agents 从 agents/ 目录加载 Markdown 代理定义：子代理，以及任意数量的主代理（编排配置）。
//
// 每个主代理文件就是一套「编排配置」（agent profile）：它声明编排模式（mode）、
// 自己的指令，以及可选的子代理白名单（subagents）。每种模式至多一个默认主代理，
// 未显式选择编排配置时使用默认主代理，保持旧版单主代理行为。
package agents

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"cyberstrike-ai/internal/config"

	"gopkg.in/yaml.v3"
)

// OrchestratorMarkdownFilename 固定文件名：存在则视为 Deep 模式的默认主代理。
const OrchestratorMarkdownFilename = "orchestrator.md"

// OrchestratorPlanExecuteMarkdownFilename plan_execute 模式默认主代理（规划侧）专用 Markdown 文件名。
const OrchestratorPlanExecuteMarkdownFilename = "orchestrator-plan-execute.md"

// OrchestratorSupervisorMarkdownFilename supervisor 模式默认主代理专用 Markdown 文件名。
const OrchestratorSupervisorMarkdownFilename = "orchestrator-supervisor.md"

// OrchestratorDispatchMarkdownFilename dispatch（指挥官派单）模式默认主代理专用 Markdown 文件名。
const OrchestratorDispatchMarkdownFilename = "orchestrator-dispatch.md"

// 编排模式。
const (
	ModeDeep        = "deep"
	ModePlanExecute = "plan_execute"
	ModeSupervisor  = "supervisor"
	ModeDispatch    = "dispatch"
)

// FrontMatter 对应 Markdown 文件头部字段（与文档示例一致）。
type FrontMatter struct {
	Name           string                       `yaml:"name"`
	ID             string                       `yaml:"id"`
	Description    string                       `yaml:"description"`
	Tools          interface{}                  `yaml:"tools,omitempty"` // 字符串 "A, B" 或 []string
	MaxIterations  int                          `yaml:"max_iterations,omitempty"`
	BindRole       string                       `yaml:"bind_role,omitempty"`
	ModelTier      string                       `yaml:"model_tier,omitempty"`      // 可选认知层级：high | mid | low
	Kind           string                       `yaml:"kind,omitempty"`            // orchestrator = 主代理（也接受 plan_execute / supervisor 简写）
	Mode           string                       `yaml:"mode,omitempty"`            // 主代理：deep | plan_execute | supervisor
	SubAgents      interface{}                  `yaml:"subagents,omitempty"`       // 主代理：允许委派的子代理 ID；空表示全部
	Default        bool                         `yaml:"default,omitempty"`         // 主代理：是否为该模式的默认主代理
	PlaybookPolicy *config.PlaybookPolicyConfig `yaml:"playbook_policy,omitempty"` // 主代理：跨入口联动剧本策略
}

// OrchestratorMarkdown 从 agents 目录解析出的主代理（编排配置）定义。
type OrchestratorMarkdown struct {
	Filename       string
	AgentName      string // 编排配置 ID；写入流式事件过滤
	DisplayName    string
	Description    string
	Instruction    string
	MaxIterations  int
	ModelTier      string
	Mode           string                       // deep | plan_execute | supervisor
	SubAgents      []string                     // 子代理白名单；空表示全部
	Default        bool                         // 文件中显式声明 default: true
	IsDefault      bool                         // 解析后是否为该模式实际使用的默认主代理
	Fixed          bool                         // 是否为固定文件名（orchestrator*.md）
	PlaybookPolicy *config.PlaybookPolicyConfig // 跨入口联动剧本策略
}

// MarkdownDirLoad 一次扫描 agents 目录的结果（子代理不含主代理文件）。
type MarkdownDirLoad struct {
	SubAgents               []config.MultiAgentSubConfig
	Orchestrator            *OrchestratorMarkdown   // Deep 默认主代理
	OrchestratorPlanExecute *OrchestratorMarkdown   // plan_execute 默认主代理
	OrchestratorSupervisor  *OrchestratorMarkdown   // supervisor 默认主代理
	OrchestratorDispatch    *OrchestratorMarkdown   // dispatch 指挥官模式默认主代理
	Profiles                []*OrchestratorMarkdown // 全部有效主代理（编排配置），按文件名排序
	FileEntries             []FileAgent             // 含主代理与所有子代理，供管理 API 列表
	Warnings                []string                // 不影响运行的问题（解析失败、重复 ID、多个默认等）
}

// Profile 按 ID（不区分大小写）查找编排配置。
func (l *MarkdownDirLoad) Profile(id string) *OrchestratorMarkdown {
	id = strings.TrimSpace(id)
	if l == nil || id == "" {
		return nil
	}
	for _, p := range l.Profiles {
		if strings.EqualFold(p.AgentName, id) {
			return p
		}
	}
	return nil
}

// DefaultProfile 返回指定模式的默认主代理；没有时返回 nil（运行时使用内置指令）。
func (l *MarkdownDirLoad) DefaultProfile(mode string) *OrchestratorMarkdown {
	if l == nil {
		return nil
	}
	switch NormalizeOrchestratorMode(mode) {
	case ModeDispatch:
		return l.OrchestratorDispatch
	case ModePlanExecute:
		return l.OrchestratorPlanExecute
	case ModeSupervisor:
		return l.OrchestratorSupervisor
	case ModeDeep:
		return l.Orchestrator
	}
	return nil
}

// NormalizeOrchestratorMode 严格规范编排模式；空字符串或无法识别时返回 ""。
func NormalizeOrchestratorMode(s string) string {
	switch strings.TrimSpace(strings.ToLower(s)) {
	case "dispatch", "auto", "commander":
		return ModeDispatch
	case "deep":
		return ModeDeep
	case "plan_execute", "plan-execute", "planexecute":
		return ModePlanExecute
	case "supervisor":
		return ModeSupervisor
	}
	return ""
}

// OrchestratorMarkdownKind 按固定文件名返回主代理类型：dispatch、deep、plan_execute、supervisor；否则返回空。
func OrchestratorMarkdownKind(filename string) string {
	base := filepath.Base(strings.TrimSpace(filename))
	switch {
	case strings.EqualFold(base, OrchestratorDispatchMarkdownFilename):
		return ModeDispatch
	case strings.EqualFold(base, OrchestratorPlanExecuteMarkdownFilename):
		return ModePlanExecute
	case strings.EqualFold(base, OrchestratorSupervisorMarkdownFilename):
		return ModeSupervisor
	case strings.EqualFold(base, OrchestratorMarkdownFilename):
		return ModeDeep
	default:
		return ""
	}
}

// ClassifyMarkdownAgent 判断文件是否为主代理及其编排模式。
// 优先级：固定文件名 > kind 简写（plan_execute / supervisor）> mode 字段 > deep。
// conflict 非空表示 mode 字段与文件名或 kind 冲突（保存时应拒绝，加载时按优先级处理并告警）。
func ClassifyMarkdownAgent(filename, kind, mode string) (isOrchestrator bool, resolvedMode string, conflict string) {
	declared := NormalizeOrchestratorMode(mode)
	rawMode := strings.TrimSpace(mode)
	if fixed := OrchestratorMarkdownKind(filename); fixed != "" {
		if rawMode != "" && declared != fixed {
			conflict = fmt.Sprintf("文件 %s 固定为 %s 模式，与 mode: %s 冲突", filepath.Base(filename), fixed, rawMode)
		}
		return true, fixed, conflict
	}
	k := strings.TrimSpace(strings.ToLower(kind))
	switch k {
	case "orchestrator", "main":
		if rawMode != "" && declared == "" {
			return true, ModeDeep, fmt.Sprintf("无效的编排模式 mode: %s", rawMode)
		}
		if declared == "" {
			declared = ModeDeep
		}
		return true, declared, ""
	}
	if implied := NormalizeOrchestratorMode(k); implied != "" {
		if rawMode != "" && declared != implied {
			conflict = fmt.Sprintf("kind: %s 与 mode: %s 冲突", k, rawMode)
		}
		return true, implied, conflict
	}
	return false, "", ""
}

// IsOrchestratorMarkdown 判断该文件是否为主代理（任意编排模式）。
func IsOrchestratorMarkdown(filename string, fm FrontMatter) bool {
	ok, _, _ := ClassifyMarkdownAgent(filename, fm.Kind, fm.Mode)
	return ok
}

// IsOrchestratorLikeMarkdown 是否应在前端/API 中显示为「主代理类」文件。
func IsOrchestratorLikeMarkdown(filename string, kind string) bool {
	ok, _, _ := ClassifyMarkdownAgent(filename, kind, "")
	return ok
}

// SplitFrontMatter 分离 YAML front matter 与正文（--- ... ---）。
func SplitFrontMatter(content string) (frontYAML string, body string, err error) {
	s := strings.TrimSpace(content)
	if !strings.HasPrefix(s, "---") {
		return "", s, nil
	}
	rest := strings.TrimPrefix(s, "---")
	rest = strings.TrimLeft(rest, "\r\n")
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return "", "", fmt.Errorf("agents: 缺少结束的 --- 分隔符")
	}
	fm := strings.TrimSpace(rest[:end])
	body = strings.TrimSpace(rest[end+4:])
	body = strings.TrimLeft(body, "\r\n")
	return fm, body, nil
}

func parseToolsField(v interface{}) []string {
	if v == nil {
		return nil
	}
	switch t := v.(type) {
	case string:
		return splitToolList(t)
	case []interface{}:
		var out []string
		for _, x := range t {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	case []string:
		var out []string
		for _, s := range t {
			if strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	default:
		return nil
	}
}

func splitToolList(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ';' || r == '|'
	})
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// SlugID 从 name 生成可用的代理 id（小写、连字符）。
func SlugID(name string) string {
	var b strings.Builder
	name = strings.TrimSpace(strings.ToLower(name))
	lastDash := false
	for _, r := range name {
		switch {
		case unicode.IsLetter(r) && r < unicode.MaxASCII, unicode.IsDigit(r):
			b.WriteRune(r)
			lastDash = false
		case r == ' ' || r == '_' || r == '/' || r == '.':
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return "agent"
	}
	return s
}

// sanitizeAgentAgentID 规范化 Deep 主代理在 Agent 中的 Name：小写 ASCII、数字、连字符，与默认 cyberstrike-deep 一致。
func sanitizeAgentAgentID(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) && r < unicode.MaxASCII, unicode.IsDigit(r):
			b.WriteRune(r)
		case r == '-':
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "cyberstrike-deep"
	}
	return out
}

func parseMarkdownAgentRaw(filename string, content string) (FrontMatter, string, error) {
	var fm FrontMatter
	fmStr, body, err := SplitFrontMatter(content)
	if err != nil {
		return fm, "", err
	}
	if strings.TrimSpace(fmStr) == "" {
		return fm, "", fmt.Errorf("agents: %s 无 YAML front matter", filename)
	}
	if err := yaml.Unmarshal([]byte(fmStr), &fm); err != nil {
		return fm, "", fmt.Errorf("agents: 解析 front matter: %w", err)
	}
	return fm, body, nil
}

func normalizePlaybookPolicy(in *config.PlaybookPolicyConfig) *config.PlaybookPolicyConfig {
	if in == nil {
		return nil
	}
	cp := config.PlaybookPolicyConfig{
		DefaultNoiseProfile: strings.ToLower(strings.TrimSpace(in.DefaultNoiseProfile)),
		AcceptanceGateMode:  strings.ToLower(strings.TrimSpace(in.AcceptanceGateMode)),
		DefaultModelProfile: config.NormalizeModelProfile(in.DefaultModelProfile),
		ExploitDepthGate:    in.ExploitDepthGate,
		PlannerDirective:    strings.TrimSpace(in.PlannerDirective),
	}
	if cp.DefaultModelProfile == "inherit" && strings.TrimSpace(in.DefaultModelProfile) == "" {
		cp.DefaultModelProfile = ""
	}
	if cp.DefaultNoiseProfile == "" && cp.AcceptanceGateMode == "" && cp.DefaultModelProfile == "" && !cp.ExploitDepthGate && cp.PlannerDirective == "" {
		return nil
	}
	return &cp
}

// Snapshot creates an immutable SHA-256 pinned snapshot of an orchestrator profile.
func (o *OrchestratorMarkdown) Snapshot() *config.PinnedPlaybookSnapshot {
	if o == nil {
		return nil
	}
	policy := normalizePlaybookPolicy(o.PlaybookPolicy)
	subs := append([]string(nil), o.SubAgents...)
	canonical, _ := json.Marshal(struct {
		ID            string                       `json:"id"`
		Mode          string                       `json:"mode"`
		MaxIterations int                          `json:"max_iterations,omitempty"`
		SubAgents     []string                     `json:"subagents,omitempty"`
		Policy        *config.PlaybookPolicyConfig `json:"policy,omitempty"`
		Instruction   string                       `json:"instruction"`
	}{
		ID:            o.AgentName,
		Mode:          o.Mode,
		MaxIterations: o.MaxIterations,
		SubAgents:     subs,
		Policy:        policy,
		Instruction:   strings.TrimSpace(o.Instruction),
	})
	sum := sha256.Sum256(canonical)
	return &config.PinnedPlaybookSnapshot{
		AgentName:     o.AgentName,
		DisplayName:   o.DisplayName,
		Filename:      o.Filename,
		Mode:          o.Mode,
		Instruction:   o.Instruction,
		MaxIterations: o.MaxIterations,
		SubAgents:     subs,
		Policy:        policy,
		SHA256:        hex.EncodeToString(sum[:]),
		PinnedAt:      time.Now().UTC().Format(time.RFC3339),
	}
}

// OrchestratorFromSnapshot reconstructs a runtime OrchestratorMarkdown from a pinned snapshot.
func OrchestratorFromSnapshot(snap *config.PinnedPlaybookSnapshot) *OrchestratorMarkdown {
	if snap == nil || strings.TrimSpace(snap.AgentName) == "" {
		return nil
	}
	mode := NormalizeOrchestratorMode(snap.Mode)
	if mode == "" {
		mode = ModeDeep
	}
	return &OrchestratorMarkdown{
		Filename:       snap.Filename,
		AgentName:      snap.AgentName,
		DisplayName:    snap.DisplayName,
		Instruction:    snap.Instruction,
		MaxIterations:  snap.MaxIterations,
		Mode:           mode,
		SubAgents:      append([]string(nil), snap.SubAgents...),
		PlaybookPolicy: normalizePlaybookPolicy(snap.Policy),
	}
}

func orchestratorFromParsed(filename string, fm FrontMatter, body string, mode string) *OrchestratorMarkdown {
	display := strings.TrimSpace(fm.Name)
	if display == "" {
		display = "Orchestrator"
	}
	rawID := strings.TrimSpace(fm.ID)
	if rawID == "" {
		rawID = SlugID(display)
	}
	return &OrchestratorMarkdown{
		Filename:       filepath.Base(strings.TrimSpace(filename)),
		AgentName:      sanitizeAgentAgentID(rawID),
		DisplayName:    display,
		Description:    strings.TrimSpace(fm.Description),
		Instruction:    strings.TrimSpace(body),
		MaxIterations:  fm.MaxIterations,
		ModelTier:      config.NormalizeModelTier(fm.ModelTier),
		Mode:           mode,
		SubAgents:      dedupeIDs(parseToolsField(fm.SubAgents)),
		Default:        fm.Default,
		Fixed:          OrchestratorMarkdownKind(filename) != "",
		PlaybookPolicy: normalizePlaybookPolicy(fm.PlaybookPolicy),
	}
}

func dedupeIDs(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func orchestratorConfigFromOrchestrator(o *OrchestratorMarkdown) config.MultiAgentSubConfig {
	if o == nil {
		return config.MultiAgentSubConfig{}
	}
	return config.MultiAgentSubConfig{
		ID:             o.AgentName,
		Name:           o.DisplayName,
		Description:    o.Description,
		Instruction:    o.Instruction,
		MaxIterations:  o.MaxIterations,
		ModelTier:      o.ModelTier,
		Kind:           "orchestrator",
		Mode:           o.Mode,
		SubAgents:      append([]string(nil), o.SubAgents...),
		Default:        o.Default,
		PlaybookPolicy: normalizePlaybookPolicy(o.PlaybookPolicy),
	}
}

func subAgentFromFrontMatter(filename string, fm FrontMatter, body string) (config.MultiAgentSubConfig, error) {
	var out config.MultiAgentSubConfig
	name := strings.TrimSpace(fm.Name)
	if name == "" {
		return out, fmt.Errorf("agents: %s 缺少 name 字段", filename)
	}
	id := strings.TrimSpace(fm.ID)
	if id == "" {
		id = SlugID(name)
	}
	out.ID = id
	out.Name = name
	out.Description = strings.TrimSpace(fm.Description)
	out.Instruction = strings.TrimSpace(body)
	out.RoleTools = parseToolsField(fm.Tools)
	out.MaxIterations = fm.MaxIterations
	out.BindRole = strings.TrimSpace(fm.BindRole)
	out.ModelTier = config.NormalizeModelTier(fm.ModelTier)
	out.Kind = strings.TrimSpace(fm.Kind)
	if isOrch, mode, _ := ClassifyMarkdownAgent(filename, fm.Kind, fm.Mode); isOrch {
		out.Kind = "orchestrator"
		out.Mode = mode
		out.SubAgents = dedupeIDs(parseToolsField(fm.SubAgents))
		out.Default = fm.Default
		out.PlaybookPolicy = normalizePlaybookPolicy(fm.PlaybookPolicy)
	}
	return out, nil
}

func collectMarkdownBasenames(dir string) ([]string, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, nil
	}
	st, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("agents: 不是目录: %s", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		if strings.HasPrefix(n, ".") {
			continue
		}
		if !strings.EqualFold(filepath.Ext(n), ".md") {
			continue
		}
		if strings.EqualFold(n, "README.md") {
			continue
		}
		names = append(names, n)
	}
	sort.Strings(names)
	return names, nil
}

// LoadMarkdownAgentsDir 扫描 agents 目录：拆出全部主代理（编排配置）与子代理，并解析每种模式的默认主代理。
// 单个文件的问题（解析失败、ID 重复、多个默认）只记录到 Warnings 并跳过该文件，不影响其余代理运行。
// 仅目录本身不可读时返回错误。
func LoadMarkdownAgentsDir(dir string) (*MarkdownDirLoad, error) {
	out := &MarkdownDirLoad{}
	names, err := collectMarkdownBasenames(dir)
	if err != nil {
		return nil, err
	}
	warn := func(format string, args ...any) {
		out.Warnings = append(out.Warnings, fmt.Sprintf(format, args...))
	}
	profileByID := map[string]string{}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			return nil, err
		}
		fm, body, err := parseMarkdownAgentRaw(n, string(b))
		if err != nil {
			warn("%s: %v（已跳过）", n, err)
			out.FileEntries = append(out.FileEntries, FileAgent{Filename: n, Config: config.MultiAgentSubConfig{Name: n}, Error: err.Error()})
			continue
		}
		isOrch, mode, conflict := ClassifyMarkdownAgent(n, fm.Kind, fm.Mode)
		if isOrch {
			if conflict != "" {
				warn("%s: %s，按 %s 模式加载", n, conflict, mode)
			}
			orch := orchestratorFromParsed(n, fm, body, mode)
			entry := FileAgent{Filename: n, Config: orchestratorConfigFromOrchestrator(orch), IsOrchestrator: true}
			key := strings.ToLower(orch.AgentName)
			if other, dup := profileByID[key]; dup {
				msg := fmt.Sprintf("主代理 ID %s 已被 %s 使用", orch.AgentName, other)
				warn("%s: %s（已跳过）", n, msg)
				entry.Error = msg
				out.FileEntries = append(out.FileEntries, entry)
				continue
			}
			profileByID[key] = n
			out.Profiles = append(out.Profiles, orch)
			out.FileEntries = append(out.FileEntries, entry)
			continue
		}
		sub, err := subAgentFromFrontMatter(n, fm, body)
		if err != nil {
			warn("%s: %v（已跳过）", n, err)
			out.FileEntries = append(out.FileEntries, FileAgent{Filename: n, Config: config.MultiAgentSubConfig{Name: n}, Error: err.Error()})
			continue
		}
		out.SubAgents = append(out.SubAgents, sub)
		out.FileEntries = append(out.FileEntries, FileAgent{Filename: n, Config: sub})
	}
	for _, mode := range []string{ModeDispatch, ModeDeep, ModePlanExecute, ModeSupervisor} {
		def, problems := resolveDefaultProfile(out.Profiles, mode)
		out.Warnings = append(out.Warnings, problems...)
		if def == nil {
			continue
		}
		def.IsDefault = true
		switch mode {
		case ModeDispatch:
			out.OrchestratorDispatch = def
		case ModeDeep:
			out.Orchestrator = def
		case ModePlanExecute:
			out.OrchestratorPlanExecute = def
		case ModeSupervisor:
			out.OrchestratorSupervisor = def
		}
	}
	for i := range out.FileEntries {
		if p := out.Profile(out.FileEntries[i].Config.ID); p != nil && out.FileEntries[i].IsOrchestrator && out.FileEntries[i].Error == "" {
			out.FileEntries[i].IsDefault = p.IsDefault
		}
	}
	return out, nil
}

// resolveDefaultProfile 固定文件名优先；否则取声明 default: true 的第一个；否则该模式仅有一个主代理时取它。
func resolveDefaultProfile(profiles []*OrchestratorMarkdown, mode string) (*OrchestratorMarkdown, []string) {
	var fixed *OrchestratorMarkdown
	var declared, all []*OrchestratorMarkdown
	for _, p := range profiles {
		if p.Mode != mode {
			continue
		}
		all = append(all, p)
		if p.Fixed {
			fixed = p
		} else if p.Default {
			declared = append(declared, p)
		}
	}
	var problems []string
	switch {
	case fixed != nil:
		for _, d := range declared {
			problems = append(problems, fmt.Sprintf("%s: 声明为 %s 默认主代理，但固定文件 %s 优先（default 未生效）", d.Filename, mode, fixed.Filename))
		}
		return fixed, problems
	case len(declared) > 0:
		for _, d := range declared[1:] {
			problems = append(problems, fmt.Sprintf("%s: %s 模式已有默认主代理 %s（default 未生效）", d.Filename, mode, declared[0].Filename))
		}
		return declared[0], problems
	case len(all) == 1:
		return all[0], nil
	case len(all) > 1:
		problems = append(problems, fmt.Sprintf("%s 模式有 %d 个主代理但没有默认，未指定编排配置时使用内置指令", mode, len(all)))
	}
	return nil, problems
}

// ValidateProfileSet 用于保存前的严格校验：返回会导致默认主代理或 ID 产生歧义的问题。
func ValidateProfileSet(load *MarkdownDirLoad) error {
	if load == nil {
		return nil
	}
	seen := map[string]string{}
	for _, p := range load.Profiles {
		key := strings.ToLower(p.AgentName)
		if other, ok := seen[key]; ok {
			return fmt.Errorf("主代理 ID %s 同时被 %s 和 %s 使用", p.AgentName, other, p.Filename)
		}
		seen[key] = p.Filename
	}
	for _, mode := range []string{ModeDispatch, ModeDeep, ModePlanExecute, ModeSupervisor} {
		var defaults []string
		for _, p := range load.Profiles {
			if p.Mode == mode && (p.Fixed || p.Default) {
				defaults = append(defaults, p.Filename)
			}
		}
		if len(defaults) > 1 {
			return fmt.Errorf("%s 模式只能有一个默认主代理，当前为：%s", mode, strings.Join(defaults, "、"))
		}
	}
	return nil
}

// FilterSubAgents 按编排配置的白名单筛选子代理；allow 为空时原样返回。missing 为白名单中不存在的 ID。
func FilterSubAgents(subs []config.MultiAgentSubConfig, allow []string) (out []config.MultiAgentSubConfig, missing []string) {
	if len(allow) == 0 {
		return subs, nil
	}
	byID := make(map[string]config.MultiAgentSubConfig, len(subs))
	for _, s := range subs {
		byID[strings.TrimSpace(s.ID)] = s
	}
	for _, id := range allow {
		if s, ok := byID[id]; ok {
			out = append(out, s)
		} else {
			missing = append(missing, id)
		}
	}
	return out, missing
}

// ParseMarkdownAgentForEdit 保留文件中的 ID、工具和绑定角色，避免用主代理的运行时配置回写文件。
func ParseMarkdownAgentForEdit(filename, content string) (config.MultiAgentSubConfig, error) {
	fm, body, err := parseMarkdownAgentRaw(filename, content)
	if err != nil {
		return config.MultiAgentSubConfig{}, err
	}
	if IsOrchestratorMarkdown(filename, fm) && strings.TrimSpace(fm.Name) == "" {
		fm.Name = "Orchestrator"
	}
	return subAgentFromFrontMatter(filename, fm, body)
}

// ParseOrchestratorProfile 解析单个主代理文件；非主代理返回 nil。conflict 非空表示 mode 与文件名/kind 冲突或无效。
func ParseOrchestratorProfile(filename, content string) (profile *OrchestratorMarkdown, conflict string, err error) {
	fm, body, err := parseMarkdownAgentRaw(filename, content)
	if err != nil {
		return nil, "", err
	}
	isOrch, mode, conflict := ClassifyMarkdownAgent(filename, fm.Kind, fm.Mode)
	if !isOrch {
		return nil, "", nil
	}
	return orchestratorFromParsed(filename, fm, body, mode), conflict, nil
}

// ParseMarkdownSubAgent 将单个 Markdown 文件解析为 MultiAgentSubConfig（主代理返回规范化后的编排配置）。
func ParseMarkdownSubAgent(filename string, content string) (config.MultiAgentSubConfig, error) {
	fm, body, err := parseMarkdownAgentRaw(filename, content)
	if err != nil {
		return config.MultiAgentSubConfig{}, err
	}
	if isOrch, mode, _ := ClassifyMarkdownAgent(filename, fm.Kind, fm.Mode); isOrch {
		return orchestratorConfigFromOrchestrator(orchestratorFromParsed(filename, fm, body, mode)), nil
	}
	return subAgentFromFrontMatter(filename, fm, body)
}

// FileAgent 单个 Markdown 文件及其解析结果。
type FileAgent struct {
	Filename       string
	Config         config.MultiAgentSubConfig
	IsOrchestrator bool
	IsDefault      bool   // 主代理：是否为该模式的默认主代理
	Error          string // 非空表示该文件未被加载
}

// LoadMarkdownAgentFiles 列出目录下全部 .md（含主代理），供管理 API 使用。
func LoadMarkdownAgentFiles(dir string) ([]FileAgent, error) {
	load, err := LoadMarkdownAgentsDir(dir)
	if err != nil {
		return nil, err
	}
	return load.FileEntries, nil
}

// MergeYAMLAndMarkdown 合并 config.yaml 中的 sub_agents 与 Markdown 定义：同 id 时 Markdown 覆盖 YAML；仅存在于 Markdown 的条目追加在 YAML 顺序之后。
func MergeYAMLAndMarkdown(yamlSubs []config.MultiAgentSubConfig, mdSubs []config.MultiAgentSubConfig) []config.MultiAgentSubConfig {
	mdByID := make(map[string]config.MultiAgentSubConfig)
	for _, m := range mdSubs {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		mdByID[id] = m
	}
	yamlIDSet := make(map[string]bool)
	for _, y := range yamlSubs {
		yamlIDSet[strings.TrimSpace(y.ID)] = true
	}
	out := make([]config.MultiAgentSubConfig, 0, len(yamlSubs)+len(mdSubs))
	for _, y := range yamlSubs {
		id := strings.TrimSpace(y.ID)
		if id == "" {
			continue
		}
		if m, ok := mdByID[id]; ok {
			out = append(out, m)
		} else {
			out = append(out, y)
		}
	}
	for _, m := range mdSubs {
		id := strings.TrimSpace(m.ID)
		if id == "" || yamlIDSet[id] {
			continue
		}
		out = append(out, m)
	}
	return out
}

// BuildMarkdownFile 根据配置序列化为可写回磁盘的 Markdown。
func BuildMarkdownFile(sub config.MultiAgentSubConfig) ([]byte, error) {
	fm := FrontMatter{
		Name:          sub.Name,
		ID:            sub.ID,
		Description:   sub.Description,
		MaxIterations: sub.MaxIterations,
		BindRole:      sub.BindRole,
		ModelTier:     config.NormalizeModelTier(sub.ModelTier),
	}
	kind := strings.TrimSpace(sub.Kind)
	mode := strings.TrimSpace(sub.Mode)
	// 兼容旧前端把模式写进 kind（plan_execute / supervisor）。
	if implied := NormalizeOrchestratorMode(kind); implied != "" {
		kind = "orchestrator"
		if mode == "" {
			mode = implied
		}
	}
	if kind != "" {
		fm.Kind = kind
	}
	if strings.EqualFold(kind, "orchestrator") {
		if m := NormalizeOrchestratorMode(mode); m != "" {
			fm.Mode = m
		} else if mode != "" {
			fm.Mode = mode // 保留无效值，交给保存校验报错
		}
		if ids := dedupeIDs(sub.SubAgents); len(ids) > 0 {
			fm.SubAgents = ids
		}
		fm.Default = sub.Default
		fm.PlaybookPolicy = normalizePlaybookPolicy(sub.PlaybookPolicy)
	}
	if len(sub.RoleTools) > 0 {
		fm.Tools = sub.RoleTools
	}
	head, err := yaml.Marshal(fm)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString("---\n")
	b.Write(head)
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimSpace(sub.Instruction))
	if !strings.HasSuffix(sub.Instruction, "\n") && sub.Instruction != "" {
		b.WriteString("\n")
	}
	return []byte(b.String()), nil
}
