// Package codegraph provides a pure-Go, zero-egress multi-language static symbol,
// call-graph, HTTP route handler, and source-to-sink dataflow path analyzer for
// workspace repositories and uploaded source trees.
package codegraph

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"
)

const (
	maxIndexedFiles = 2500
	maxFileBytes    = 1 << 20 // 1 MiB per source file
)

var (
	supportedExts = map[string]string{
		".go":   "go",
		".js":   "javascript",
		".jsx":  "javascript",
		".ts":   "typescript",
		".tsx":  "typescript",
		".py":   "python",
		".java": "java",
		".php":  "php",
		".rb":   "ruby",
		".c":    "c",
		".cc":   "cpp",
		".cpp":  "cpp",
		".h":    "c",
		".rs":   "rust",
	}
	skipDirs = map[string]bool{
		".git": true, "node_modules": true, "vendor": true, "dist": true,
		"build": true, ".next": true, "__pycache__": true, "target": true, ".venv": true,
	}

	declPatterns = []*regexp.Regexp{
		regexp.MustCompile(`^\s*func\s+(?:\([^)]+\)\s*)?([A-Za-z_][A-Za-z0-9_]*)\s*\(`),
		regexp.MustCompile(`^\s*(?:export\s+)?(?:async\s+)?function\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*\(`),
		regexp.MustCompile(`^\s*(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*=\s*(?:async\s*)?(?:\([^)]*\)|[A-Za-z_$][A-Za-z0-9_$]*)\s*=>`),
		regexp.MustCompile(`^\s*(?:async\s+)?def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`),
		regexp.MustCompile(`^\s*(?:public|protected|private|static|final|synchronized|\s)+[A-Za-z0-9_<>\[\]]+\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`),
		regexp.MustCompile(`^\s*(?:pub\s+)?(?:async\s+)?fn\s+([A-Za-z_][A-Za-z0-9_]*)\s*[<(]`),
		regexp.MustCompile(`^\s*(?:export\s+)?(?:class|struct|interface)\s+([A-Za-z_][A-Za-z0-9_]*)`),
	}
	callTokenRe = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	callStopSet = map[string]bool{
		"if": true, "for": true, "while": true, "switch": true, "return": true,
		"catch": true, "func": true, "function": true, "def": true, "sizeof": true,
		"make": true, "len": true, "append": true, "new": true, "string": true,
	}

	routePatterns = []*regexp.Regexp{
		// Go Gin / Echo / Chi / Fiber / net/http
		regexp.MustCompile(`\.(GET|POST|PUT|DELETE|PATCH|Any|Handle|HandleFunc)\s*\(\s*["'\x60]([^"'\x60]+)["'\x60]\s*,\s*([A-Za-z0-9_.\[\]]+)`),
		// Express / Fastify
		regexp.MustCompile(`\b(?:app|router)\.(get|post|put|delete|patch|all|use)\s*\(\s*["'\x60]([^"'\x60]+)["'\x60]\s*,\s*([A-Za-z0-9_.$]+)`),
		// Python Flask / FastAPI decorators
		regexp.MustCompile(`@(?:app|router|bp)\.(route|get|post|put|delete|patch)\s*\(\s*["']([^"']+)["']`),
		// Java Spring annotations
		regexp.MustCompile(`@(GetMapping|PostMapping|PutMapping|DeleteMapping|PatchMapping|RequestMapping)\s*\(\s*(?:value\s*=\s*)?["']([^"']+)["']`),
	}

	inputSourceRe = regexp.MustCompile(`(?i)(\b(?:c|ctx|req|r|request)\.(Query|DefaultQuery|Param|PostForm|FormValue|ShouldBindJSON|BindJSON)\s*\(|req\.(query|params|body|headers)\b|request\.(args|form|json|values|GET|POST)\b|\$_(GET|POST|REQUEST|COOKIE)\b|@RequestParam|@PathVariable|@RequestBody|r\.URL\.Query\(\))`)
	sinkPatterns  = map[string]*regexp.Regexp{
		"database_query": regexp.MustCompile(`(?i)(\b(?:db|tx|conn|stmt|gorm|sqlx)\.(Query|QueryRow|QueryContext|Exec|ExecContext|Raw)\s*\(|cursor\.execute\s*\(|mysqli_query|PDO::query|JdbcTemplate\.[a-zA-Z]+\s*\()`),
		"command_exec":   regexp.MustCompile(`(?i)(exec\.Command(?:Context)?\s*\(|child_process\.(exec|execSync|spawn)\s*\(|subprocess\.(run|Popen|call)\s*\(|os\.system\s*\(|Runtime\.getRuntime\(\)\.exec\s*\(|ProcessBuilder\s*\()`),
		"file_access":    regexp.MustCompile(`(?i)(os\.(Open|ReadFile|WriteFile|Create)\s*\(|fs\.(readFile|readFileSync|createReadStream|writeFile)\s*\(|open\s*\(|file_get_contents\s*\(|Files\.read)`),
		"outbound_http":  regexp.MustCompile(`(?i)(http\.(Get|Post|NewRequest|NewRequestWithContext)\s*\(|axios\.(get|post|request)\s*\(|fetch\s*\(|requests\.(get|post|request)\s*\(|curl_exec\s*\()`),
		"template_html":  regexp.MustCompile(`(?i)(template\.HTML\s*\(|dangerouslySetInnerHTML|render_template_string\s*\(|innerHTML\s*=)`),
	}
)

type Symbol struct {
	Name     string `json:"name"`
	Language string `json:"language"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	EndLine  int    `json:"end_line"`
}

type CallEdge struct {
	Caller   string `json:"caller"`
	Callee   string `json:"callee"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Snippet  string `json:"snippet"`
}

type RouteBinding struct {
	Method  string `json:"method"`
	Path    string `json:"path"`
	Handler string `json:"handler"`
	File    string `json:"file"`
	Line    int    `json:"line"`
}

type DataflowPath struct {
	Category     string   `json:"category"`
	EntrySymbol  string   `json:"entry_symbol"`
	EntryFile    string   `json:"entry_file"`
	EntryLine    int      `json:"entry_line"`
	SinkSymbol   string   `json:"sink_symbol"`
	SinkFile     string   `json:"sink_file"`
	SinkLine     int      `json:"sink_line"`
	CallChain    []string `json:"call_chain"`
	SinkPreview  string   `json:"sink_preview"`
}

type Index struct {
	Root    string
	Symbols []Symbol
	ByName  map[string][]Symbol
	Calls   []CallEdge
	Routes  []RouteBinding
	sources map[string]Symbol   // symbolName -> source location
	sinks   []sinkSite
}

type sinkSite struct {
	category string
	symbol   string
	file     string
	line     int
	preview  string
}

type Service struct {
	allowedRootsFn func() []string
}

func NewService(allowedRootsFn func() []string) *Service {
	return &Service{allowedRootsFn: allowedRootsFn}
}

// ConfinePath verifies that requestedPath resolves inside one of the configured allowed workspace roots.
func (s *Service) ConfinePath(requestedPath string) (string, error) {
	var roots []string
	if s != nil && s.allowedRootsFn != nil {
		roots = s.allowedRootsFn()
	}
	if len(roots) == 0 {
		cwd, _ := os.Getwd()
		roots = []string{filepath.Join(cwd, "tmp", "workspace"), filepath.Join(cwd, "chat_uploads")}
	}
	target := strings.TrimSpace(requestedPath)
	if target == "" || target == "." {
		target = roots[0]
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(roots[0], target)
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	realTarget, err := filepath.EvalSymlinks(absTarget)
	if err != nil {
		return "", fmt.Errorf("目标路径不存在或不可访问: %w", err)
	}
	for _, r := range roots {
		if strings.TrimSpace(r) == "" {
			continue
		}
		absRoot, err := filepath.Abs(r)
		if err != nil {
			continue
		}
		realRoot, err := filepath.EvalSymlinks(absRoot)
		if err != nil {
			realRoot = filepath.Clean(absRoot)
		}
		if realTarget == realRoot || strings.HasPrefix(realTarget, realRoot+string(filepath.Separator)) {
			return realTarget, nil
		}
	}
	return "", errors.New("路径超出工作区隔离边界（仅允许分析工作区与上传目录内的离线文件）")
}

func (s *Service) BuildIndex(requestedRoot string) (*Index, error) {
	root, err := s.ConfinePath(requestedRoot)
	if err != nil {
		return nil, err
	}
	idx := &Index{
		Root:    root,
		ByName:  map[string][]Symbol{},
		sources: map[string]Symbol{},
	}
	fileCount := 0
	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		lang, ok := supportedExts[strings.ToLower(filepath.Ext(d.Name()))]
		if !ok {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > maxFileBytes || info.Size() == 0 {
			return nil
		}
		fileCount++
		if fileCount > maxIndexedFiles {
			return fs.SkipAll
		}
		rel, rErr := filepath.Rel(root, path)
		if rErr != nil {
			rel = d.Name()
		}
		rel = filepath.ToSlash(rel)
		raw, err := os.ReadFile(path)
		if err != nil || bytes.IndexByte(raw, 0) >= 0 {
			return nil
		}
		indexSourceFile(idx, rel, lang, raw)
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	return idx, nil
}

func indexSourceFile(idx *Index, relFile, lang string, raw []byte) {
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	currentSym := "<module:" + relFile + ">"
	var symStartIdx = -1
	lineNo := 0
	var pendingDecoratorRoute *RouteBinding

	for scanner.Scan() {
		lineNo++
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") {
			continue
		}

		// Check function/class declaration.
		declared := ""
		for _, re := range declPatterns {
			if m := re.FindStringSubmatch(line); len(m) >= 2 {
				if !callStopSet[m[1]] {
					declared = m[1]
					break
				}
			}
		}
		if declared != "" {
			if symStartIdx >= 0 && symStartIdx < len(idx.Symbols) {
				idx.Symbols[symStartIdx].EndLine = lineNo - 1
			}
			sym := Symbol{
				Name:     declared,
				Language: lang,
				File:     relFile,
				Line:     lineNo,
				EndLine:  lineNo + 40,
			}
			idx.Symbols = append(idx.Symbols, sym)
			symStartIdx = len(idx.Symbols) - 1
			idx.ByName[declared] = append(idx.ByName[declared], sym)
			currentSym = declared
			if pendingDecoratorRoute != nil {
				pendingDecoratorRoute.Handler = declared
				idx.Routes = append(idx.Routes, *pendingDecoratorRoute)
				pendingDecoratorRoute = nil
			}
		}

		// Check HTTP route registration.
		for pIdx, rRe := range routePatterns {
			if m := rRe.FindStringSubmatch(line); len(m) >= 3 {
				method := strings.ToUpper(m[1])
				routePath := m[2]
				if pIdx >= 2 {
					method = strings.TrimSuffix(strings.ToUpper(m[1]), "MAPPING")
					if method == "REQUEST" || method == "ROUTE" {
						method = "ANY"
					}
					pendingDecoratorRoute = &RouteBinding{
						Method: method,
						Path:   routePath,
						File:   relFile,
						Line:   lineNo,
					}
				} else if len(m) >= 4 {
					idx.Routes = append(idx.Routes, RouteBinding{
						Method:  method,
						Path:    routePath,
						Handler: m[3],
						File:    relFile,
						Line:    lineNo,
					})
				}
				break
			}
		}

		// Record call edges inside current symbol.
		for _, cm := range callTokenRe.FindAllStringSubmatch(line, 8) {
			callee := cm[1]
			if callee == declared || callStopSet[callee] {
				continue
			}
			idx.Calls = append(idx.Calls, CallEdge{
				Caller:  currentSym,
				Callee:  callee,
				File:    relFile,
				Line:    lineNo,
				Snippet: clipLine(trimmed),
			})
		}

		// Check untrusted input source & sensitive sink usage.
		if inputSourceRe.MatchString(line) {
			if _, exists := idx.sources[currentSym]; !exists {
				idx.sources[currentSym] = Symbol{Name: currentSym, Language: lang, File: relFile, Line: lineNo}
			}
		}
		for cat, sRe := range sinkPatterns {
			if sRe.MatchString(line) {
				idx.sinks = append(idx.sinks, sinkSite{
					category: cat,
					symbol:   currentSym,
					file:     relFile,
					line:     lineNo,
					preview:  clipLine(trimmed),
				})
			}
		}
	}
	if symStartIdx >= 0 && symStartIdx < len(idx.Symbols) {
		idx.Symbols[symStartIdx].EndLine = lineNo
	}
}

func clipLine(s string) string {
	if len(s) > 160 {
		return s[:160] + "..."
	}
	return s
}

func (idx *Index) SearchSymbols(query string, limit int) []Symbol {
	if limit <= 0 || limit > 100 {
		limit = 40
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]Symbol, 0)
	for _, sym := range idx.Symbols {
		if q == "" || strings.Contains(strings.ToLower(sym.Name), q) || strings.Contains(strings.ToLower(sym.File), q) {
			out = append(out, sym)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

func (idx *Index) CallersOf(symbol string, limit int) []CallEdge {
	if limit <= 0 || limit > 100 {
		limit = 40
	}
	target := strings.TrimSpace(symbol)
	out := make([]CallEdge, 0)
	for _, e := range idx.Calls {
		if strings.EqualFold(e.Callee, target) {
			out = append(out, e)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

func (idx *Index) CalleesOf(symbol string, limit int) []CallEdge {
	if limit <= 0 || limit > 100 {
		limit = 40
	}
	target := strings.TrimSpace(symbol)
	out := make([]CallEdge, 0)
	for _, e := range idx.Calls {
		if strings.EqualFold(e.Caller, target) {
			out = append(out, e)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

func (idx *Index) FindRoutes(filter string) []RouteBinding {
	q := strings.ToLower(strings.TrimSpace(filter))
	out := make([]RouteBinding, 0)
	for _, r := range idx.Routes {
		if q == "" || strings.Contains(strings.ToLower(r.Path), q) || strings.Contains(strings.ToLower(r.Handler), q) {
			out = append(out, r)
		}
	}
	return out
}

// TraceDataflowPaths finds intra-procedural and multi-hop (up to 4 call hops) paths
// from request input handlers to sensitive API sinks.
func (idx *Index) TraceDataflowPaths(categoryFilter string, maxHops int) []DataflowPath {
	if maxHops <= 0 || maxHops > 5 {
		maxHops = 4
	}
	reverseCalls := map[string][]string{}
	seenEdge := map[string]bool{}
	for _, c := range idx.Calls {
		k := c.Callee + "<-" + c.Caller
		if !seenEdge[k] {
			seenEdge[k] = true
			reverseCalls[c.Callee] = append(reverseCalls[c.Callee], c.Caller)
		}
	}

	out := make([]DataflowPath, 0)
	seenPath := map[string]bool{}
	for _, sk := range idx.sinks {
		if categoryFilter != "" && !strings.EqualFold(categoryFilter, sk.category) {
			continue
		}
		type bfsNode struct {
			sym   string
			chain []string
		}
		queue := []bfsNode{{sym: sk.symbol, chain: []string{sk.symbol}}}
		visited := map[string]bool{sk.symbol: true}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			if src, ok := idx.sources[cur.sym]; ok {
				// Reverse chain so it reads Entry -> ... -> Sink
				fwd := make([]string, len(cur.chain))
				for i := range cur.chain {
					fwd[i] = cur.chain[len(cur.chain)-1-i]
				}
				dedup := fmt.Sprintf("%s|%s|%s:%d", sk.category, strings.Join(fwd, "->"), sk.file, sk.line)
				if !seenPath[dedup] {
					seenPath[dedup] = true
					out = append(out, DataflowPath{
						Category:    sk.category,
						EntrySymbol: src.Name,
						EntryFile:   src.File,
						EntryLine:   src.Line,
						SinkSymbol:  sk.symbol,
						SinkFile:    sk.file,
						SinkLine:    sk.line,
						CallChain:   fwd,
						SinkPreview: sk.preview,
					})
				}
				continue
			}
			if len(cur.chain) > maxHops {
				continue
			}
			for _, caller := range reverseCalls[cur.sym] {
				if !visited[caller] {
					visited[caller] = true
					nextChain := append(append([]string(nil), cur.chain...), caller)
					queue = append(queue, bfsNode{sym: caller, chain: nextChain})
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].CallChain) != len(out[j].CallChain) {
			return len(out[i].CallChain) < len(out[j].CallChain)
		}
		return out[i].SinkFile < out[j].SinkFile
	})
	return out
}

func (s *Service) RegisterMCPTools(server *mcp.Server) {
	if s == nil || server == nil {
		return
	}
	str := map[string]any{"type": "string"}
	num := map[string]any{"type": "integer"}
	ro := map[string]bool{"readOnlyHint": true}

	reply := func(v any, err error) (*mcp.ToolResult, error) {
		if err != nil {
			return &mcp.ToolResult{IsError: true, Content: []mcp.Content{{Type: "text", Text: err.Error()}}}, nil
		}
		raw, _ := json.Marshal(v)
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: string(raw)}}}, nil
	}

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolCodeSearchSymbols,
		ShortDescription: "多语言源码符号检索（函数 / 类 / 结构体定义位置）",
		Description:      "离线索引工作区源码树（支持 Go/JS/TS/Python/Java/PHP/Ruby/C/C++/Rust），按名称或文件路径检索符号声明及行号范围。",
		Annotations:      ro,
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"path": str, "query": str, "limit": num},
		},
	}, func(_ context.Context, args map[string]any) (*mcp.ToolResult, error) {
		p, _ := args["path"].(string)
		q, _ := args["query"].(string)
		lim, _ := args["limit"].(float64)
		idx, err := s.BuildIndex(p)
		if err != nil {
			return reply(nil, err)
		}
		items := idx.SearchSymbols(q, int(lim))
		return reply(map[string]any{"count": len(items), "symbols": items}, nil)
	})

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolCodeCallers,
		ShortDescription: "查询源码符号的上游调用方（Callers）及调用位置",
		Description:      "在工作区源码调用图中检索调用指定函数/方法的所有上游符号与代码行。",
		Annotations:      ro,
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"path": str, "symbol": str, "limit": num},
			"required":   []string{"symbol"},
		},
	}, func(_ context.Context, args map[string]any) (*mcp.ToolResult, error) {
		p, _ := args["path"].(string)
		sym, _ := args["symbol"].(string)
		lim, _ := args["limit"].(float64)
		idx, err := s.BuildIndex(p)
		if err != nil {
			return reply(nil, err)
		}
		items := idx.CallersOf(sym, int(lim))
		return reply(map[string]any{"symbol": sym, "count": len(items), "callers": items}, nil)
	})

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolCodeCallees,
		ShortDescription: "查询源码符号内部调用的下游函数（Callees）",
		Description:      "在工作区源码调用图中列出指定函数/方法内部调用的所有下游函数及行号。",
		Annotations:      ro,
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"path": str, "symbol": str, "limit": num},
			"required":   []string{"symbol"},
		},
	}, func(_ context.Context, args map[string]any) (*mcp.ToolResult, error) {
		p, _ := args["path"].(string)
		sym, _ := args["symbol"].(string)
		lim, _ := args["limit"].(float64)
		idx, err := s.BuildIndex(p)
		if err != nil {
			return reply(nil, err)
		}
		items := idx.CalleesOf(sym, int(lim))
		return reply(map[string]any{"symbol": sym, "count": len(items), "callees": items}, nil)
	})

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolCodeRouteHandler,
		ShortDescription: "提取源码中的 Web HTTP 路由注册表与对应处理函数映射",
		Description:      "自动识别 Go(Gin/Echo/Chi/net-http)、Node(Express/Fastify)、Python(Flask/FastAPI) 与 Java(Spring) 的路由端点及处理函数。",
		Annotations:      ro,
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"path": str, "query": str},
		},
	}, func(_ context.Context, args map[string]any) (*mcp.ToolResult, error) {
		p, _ := args["path"].(string)
		q, _ := args["query"].(string)
		idx, err := s.BuildIndex(p)
		if err != nil {
			return reply(nil, err)
		}
		routes := idx.FindRoutes(q)
		return reply(map[string]any{"count": len(routes), "routes": routes}, nil)
	})

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolCodeTaintPaths,
		ShortDescription: "跨函数静态数据流路径追踪（外部请求输入 Source -> 敏感操作 Sink）",
		Description:      "沿源码调用图追踪从外部请求参数读取点（Source）到数据库查询、系统命令、文件读写、外部 HTTP 请求或模板渲染点（Sink）的可达调用链，辅助白盒代码安全审计。",
		Annotations:      ro,
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"path": str, "category": str, "max_hops": num},
		},
	}, func(_ context.Context, args map[string]any) (*mcp.ToolResult, error) {
		p, _ := args["path"].(string)
		cat, _ := args["category"].(string)
		hops, _ := args["max_hops"].(float64)
		idx, err := s.BuildIndex(p)
		if err != nil {
			return reply(nil, err)
		}
		paths := idx.TraceDataflowPaths(cat, int(hops))
		return reply(map[string]any{"count": len(paths), "paths": paths}, nil)
	})
}
