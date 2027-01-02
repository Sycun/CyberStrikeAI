// Package binaryintel provides pure-Go static binary format, hardening posture,
// imported symbol, and string surface extraction using Go standard library
// debug/elf, debug/pe, and debug/macho parsers (zero external tool execution).
package binaryintel

import (
	"context"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"

	"cyberstrike-ai/internal/codegraph"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"
)

var (
	urlOrPathStringRe = regexp.MustCompile(`^(?:https?://[^\s"']+|[A-Za-z0-9_./\-]{4,120}\.(?:so|dll|dylib|conf|json|yaml|db|pem|key)|/[a-zA-Z0-9_./\-]{4,120})$`)
	notableAPISet     = map[string]string{
		"strcpy": "memory_copy_unbounded", "strcat": "memory_copy_unbounded",
		"sprintf": "format_or_buffer", "vsprintf": "format_or_buffer", "gets": "memory_copy_unbounded",
		"system": "command_execution", "popen": "command_execution", "execve": "command_execution",
		"WinExec": "command_execution", "CreateProcessA": "command_execution", "CreateProcessW": "command_execution",
		"dlopen": "dynamic_loader", "LoadLibraryA": "dynamic_loader", "LoadLibraryW": "dynamic_loader",
		"VirtualAlloc": "executable_memory", "VirtualProtect": "executable_memory", "mmap": "executable_memory",
	}
)

type HardeningPosture struct {
	NX            bool   `json:"nx"`
	PIEOrASLR     bool   `json:"pie_or_aslr"`
	StackCanary   bool   `json:"stack_canary"`
	RELRO         string `json:"relro,omitempty"` // none | partial | full
	CodeSignature bool   `json:"code_signature,omitempty"`
}

type BinaryReport struct {
	Format          string            `json:"format"` // ELF | PE | Mach-O
	Architecture    string            `json:"architecture"`
	EntryPoint      string            `json:"entry_point"`
	Hardening       HardeningPosture  `json:"hardening"`
	Sections        []string          `json:"sections"`
	Libraries       []string          `json:"libraries"`
	NotableImports  map[string]string `json:"notable_imports"`
	InterestingStrs []string          `json:"interesting_strings"`
}

type Service struct {
	confiner *codegraph.Service
}

func NewService(allowedRootsFn func() []string) *Service {
	return &Service{confiner: codegraph.NewService(allowedRootsFn)}
}

func (s *Service) Analyze(requestedPath string) (*BinaryReport, error) {
	safePath, err := s.confiner.ConfinePath(requestedPath)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(safePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	rep, err := tryAnalyzeELF(f)
	if err != nil {
		rep, err = tryAnalyzeMachO(f)
	}
	if err != nil {
		rep, err = tryAnalyzePE(f)
	}
	if err != nil {
		return nil, fmt.Errorf("未识别的可执行二进制格式（仅支持 ELF / PE / Mach-O）")
	}

	_, _ = f.Seek(0, io.SeekStart)
	raw, _ := io.ReadAll(io.LimitReader(f, 8<<20))
	rep.InterestingStrs = extractInterestingStrings(raw, 60)
	return rep, nil
}

func tryAnalyzeELF(r io.ReaderAt) (*BinaryReport, error) {
	ef, err := elf.NewFile(r)
	if err != nil {
		return nil, err
	}
	defer ef.Close()

	rep := &BinaryReport{
		Format:         "ELF",
		Architecture:   ef.Machine.String(),
		EntryPoint:     fmt.Sprintf("0x%x", ef.Entry),
		NotableImports: map[string]string{},
		Hardening: HardeningPosture{
			PIEOrASLR: ef.Type == elf.ET_DYN,
			RELRO:     "none",
		},
	}
	hasGNUPlotRelro := false
	hasBindNow := false
	for _, p := range ef.Progs {
		if p.Type == elf.PT_GNU_STACK && (p.Flags&elf.PF_X) == 0 {
			rep.Hardening.NX = true
		}
		if p.Type == elf.PT_GNU_RELRO {
			hasGNUPlotRelro = true
		}
	}
	if dyn, err := ef.DynValue(elf.DT_FLAGS); err == nil {
		for _, v := range dyn {
			if (v & uint64(elf.DF_BIND_NOW)) != 0 {
				hasBindNow = true
			}
		}
	}
	if dyn1, err := ef.DynValue(elf.DT_FLAGS_1); err == nil {
		for _, v := range dyn1 {
			if (v & uint64(elf.DF_1_NOW)) != 0 {
				hasBindNow = true
			}
		}
	}
	if hasGNUPlotRelro {
		if hasBindNow {
			rep.Hardening.RELRO = "full"
		} else {
			rep.Hardening.RELRO = "partial"
		}
	}
	for _, sec := range ef.Sections {
		if sec.Name != "" {
			rep.Sections = append(rep.Sections, sec.Name)
		}
	}
	if libs, err := ef.ImportedLibraries(); err == nil {
		rep.Libraries = libs
	}
	if syms, err := ef.ImportedSymbols(); err == nil {
		for _, sym := range syms {
			checkNotableSymbol(rep, sym.Name)
		}
	}
	return rep, nil
}

func tryAnalyzeMachO(r io.ReaderAt) (*BinaryReport, error) {
	mf, err := macho.NewFile(r)
	if err != nil {
		fat, fatErr := macho.NewFatFile(r)
		if fatErr != nil || len(fat.Arches) == 0 {
			return nil, err
		}
		defer fat.Close()
		mf = fat.Arches[0].File
	} else {
		defer mf.Close()
	}

	const mhPIE = 0x200000
	const mhNoHeapExecution = 0x1000000
	rep := &BinaryReport{
		Format:         "Mach-O",
		Architecture:   mf.Cpu.String(),
		EntryPoint:     "macho",
		NotableImports: map[string]string{},
		Hardening: HardeningPosture{
			NX:        true, // Modern macOS/iOS pages enforce W^X hardware NX
			PIEOrASLR: (mf.Flags&mhPIE) != 0 || (mf.Flags&mhNoHeapExecution) != 0,
		},
	}
	for _, sec := range mf.Sections {
		rep.Sections = append(rep.Sections, sec.Seg+"."+sec.Name)
	}
	if libs, err := mf.ImportedLibraries(); err == nil {
		rep.Libraries = libs
	}
	if syms, err := mf.ImportedSymbols(); err == nil {
		for _, sym := range syms {
			clean := strings.TrimPrefix(sym, "_")
			checkNotableSymbol(rep, clean)
		}
	}
	return rep, nil
}

func tryAnalyzePE(r io.ReaderAt) (*BinaryReport, error) {
	pf, err := pe.NewFile(r)
	if err != nil {
		return nil, err
	}
	defer pf.Close()

	rep := &BinaryReport{
		Format:         "PE",
		Architecture:   fmt.Sprintf("0x%x", pf.Machine),
		NotableImports: map[string]string{},
	}
	const dllCharDynamicBase = 0x0040
	const dllCharNXCompat = 0x0100
	switch oh := pf.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		rep.EntryPoint = fmt.Sprintf("0x%x", oh.AddressOfEntryPoint)
		rep.Hardening.PIEOrASLR = (oh.DllCharacteristics & dllCharDynamicBase) != 0
		rep.Hardening.NX = (oh.DllCharacteristics & dllCharNXCompat) != 0
		if len(oh.DataDirectory) > 4 && oh.DataDirectory[4].Size > 0 {
			rep.Hardening.CodeSignature = true
		}
	case *pe.OptionalHeader64:
		rep.EntryPoint = fmt.Sprintf("0x%x", oh.AddressOfEntryPoint)
		rep.Hardening.PIEOrASLR = (oh.DllCharacteristics & dllCharDynamicBase) != 0
		rep.Hardening.NX = (oh.DllCharacteristics & dllCharNXCompat) != 0
		if len(oh.DataDirectory) > 4 && oh.DataDirectory[4].Size > 0 {
			rep.Hardening.CodeSignature = true
		}
	}
	for _, sec := range pf.Sections {
		rep.Sections = append(rep.Sections, sec.Name)
	}
	if libs, err := pf.ImportedLibraries(); err == nil {
		rep.Libraries = libs
	}
	if syms, err := pf.ImportedSymbols(); err == nil {
		for _, sym := range syms {
			name := sym
			if idx := strings.IndexByte(sym, ':'); idx > 0 {
				name = sym[:idx]
			}
			checkNotableSymbol(rep, name)
		}
	}
	return rep, nil
}

func checkNotableSymbol(rep *BinaryReport, sym string) {
	if strings.Contains(sym, "stack_chk_fail") || strings.Contains(sym, "security_check_cookie") {
		rep.Hardening.StackCanary = true
	}
	base := sym
	if at := strings.IndexByte(base, '@'); at > 0 {
		base = base[:at]
	}
	if cat, ok := notableAPISet[base]; ok {
		rep.NotableImports[base] = cat
	}
}

func extractInterestingStrings(raw []byte, maxCount int) []string {
	var out []string
	seen := map[string]bool{}
	var cur []byte
	flush := func() {
		if len(cur) >= 6 && len(cur) <= 160 {
			s := string(cur)
			if urlOrPathStringRe.MatchString(s) && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
		cur = cur[:0]
	}
	for _, b := range raw {
		if b >= 0x20 && b <= 0x7e {
			cur = append(cur, b)
		} else {
			flush()
			if len(out) >= maxCount {
				break
			}
		}
	}
	flush()
	sort.Strings(out)
	return out
}

func (s *Service) RegisterMCPTools(server *mcp.Server) {
	if s == nil || server == nil {
		return
	}
	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolIngestBinarySurface,
		ShortDescription: "纯 Go 离线提取 ELF / PE / Mach-O 二进制架构、安全编译加固状态与敏感导入符号",
		Description:      "无需启动外部反编译进程，离线解析二进制文件的 NX/PIE/ASLR/Canary/RELRO 加固属性、段表、动态库依赖、危险 C 运行时符号与内嵌 URL/路径字符串。",
		Annotations:      map[string]bool{"readOnlyHint": true},
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"path": map[string]any{"type": "string"}},
			"required":   []string{"path"},
		},
	}, func(_ context.Context, args map[string]any) (*mcp.ToolResult, error) {
		p, _ := args["path"].(string)
		rep, err := s.Analyze(p)
		if err != nil {
			return &mcp.ToolResult{IsError: true, Content: []mcp.Content{{Type: "text", Text: err.Error()}}}, nil
		}
		raw, _ := json.Marshal(rep)
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: string(raw)}}}, nil
	})
}
