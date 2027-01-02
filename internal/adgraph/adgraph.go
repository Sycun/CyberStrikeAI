// Package adgraph provides a pure-Go, zero-egress offline Active Directory topology
// and privilege-path analyzer for exported BloodHound (v4/v5 JSON/ZIP), Certipy, and
// LDAP snapshot files inside the confined workspace.
package adgraph

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"cyberstrike-ai/internal/codegraph"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"
)

const maxSnapshotBytes = 32 << 20 // 32 MiB bounded offline parse

var highPrivilegeEdgeKinds = map[string]bool{
	"memberof": true, "adminto": true, "hassession": true, "genericall": true,
	"genericwrite": true, "writedacl": true, "writeowner": true, "forcechangepassword": true,
	"addmember": true, "allextendedrights": true, "readlapspassword": true, "readgmsapassword": true,
	"allowedtodelegate": true, "allowedtoact": true, "addkeycredentiallink": true,
	"enroll": true, "manageca": true, "managecertificates": true, "owns": true,
}

type Node struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Kind           string `json:"kind"` // User | Group | Computer | GPO | OU | CertTemplate
	HighValue      bool   `json:"high_value,omitempty"`
	Unconstrained  bool   `json:"unconstrained_delegation,omitempty"`
	DontReqPreauth bool   `json:"asrep_roastable_config,omitempty"`
	HasSPN         bool   `json:"kerberoastable_spn,omitempty"`
}

type Edge struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Relation string `json:"relation"`
}

type PrivilegePath struct {
	StartID   string   `json:"start_id"`
	StartName string   `json:"start_name"`
	TargetID  string   `json:"target_id"`
	Target    string   `json:"target_name"`
	Hops      int      `json:"hops"`
	Steps     []string `json:"steps"`
}

type SurfaceSummary struct {
	NodeCounts       map[string]int `json:"node_counts"`
	TotalNodes       int            `json:"total_nodes"`
	TotalEdges       int            `json:"total_edges"`
	HighValueTargets []string       `json:"high_value_targets"`
	PostureNotes     []string       `json:"posture_notes"`
}

type Graph struct {
	Nodes map[string]Node
	Edges []Edge
	adj   map[string][]Edge
}

type Service struct {
	confiner *codegraph.Service
}

func NewService(allowedRootsFn func() []string) *Service {
	return &Service{confiner: codegraph.NewService(allowedRootsFn)}
}

func (s *Service) LoadGraph(requestedPath string) (*Graph, error) {
	safePath, err := s.confiner.ConfinePath(requestedPath)
	if err != nil {
		return nil, err
	}
	g := &Graph{
		Nodes: map[string]Node{},
		adj:   map[string][]Edge{},
	}
	info, err := os.Stat(safePath)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		entries, err := os.ReadDir(safePath)
		if err != nil {
			return nil, err
		}
		for _, ent := range entries {
			if ent.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(ent.Name()))
			if ext == ".json" || ext == ".zip" {
				_ = ingestFile(g, filepath.Join(safePath, ent.Name()))
			}
		}
	} else {
		if err := ingestFile(g, safePath); err != nil {
			return nil, err
		}
	}
	return g, nil
}

func ingestFile(g *Graph, path string) error {
	if strings.EqualFold(filepath.Ext(path), ".zip") {
		zr, err := zip.OpenReader(path)
		if err != nil {
			return err
		}
		defer zr.Close()
		for _, f := range zr.File {
			if !strings.HasSuffix(strings.ToLower(f.Name), ".json") || f.UncompressedSize64 > maxSnapshotBytes {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				continue
			}
			raw, _ := io.ReadAll(io.LimitReader(rc, maxSnapshotBytes))
			_ = rc.Close()
			parseADJSON(g, raw)
		}
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(raw) > maxSnapshotBytes {
		raw = raw[:maxSnapshotBytes]
	}
	parseADJSON(g, raw)
	return nil
}

func parseADJSON(g *Graph, raw []byte) {
	var doc struct {
		Meta struct {
			Type string `json:"type"`
		} `json:"meta"`
		Data  []map[string]any `json:"data"`
		Nodes []map[string]any `json:"nodes"`
		Edges []map[string]any `json:"edges"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return
	}
	defaultKind := normalizeADKind(doc.Meta.Type)
	items := doc.Data
	if len(items) == 0 {
		items = doc.Nodes
	}
	for _, item := range items {
		id := strField(item, "ObjectIdentifier", "objectid", "id", "sid")
		props, _ := item["Properties"].(map[string]any)
		if props == nil {
			props = item
		}
		name := strField(props, "name", "Name", "samaccountname")
		if id == "" {
			id = strings.ToUpper(name)
		}
		if id == "" {
			continue
		}
		if name == "" {
			name = id
		}
		kind := normalizeADKind(strField(item, "kind", "ObjectType", "type"))
		if kind == "Object" && defaultKind != "Object" {
			kind = defaultKind
		}
		hv := boolField(props, "highvalue", "admincount") || isBuiltinHighValueName(name)
		node := Node{
			ID:             id,
			Name:           name,
			Kind:           kind,
			HighValue:      hv,
			Unconstrained:  boolField(props, "unconstraineddelegation"),
			DontReqPreauth: boolField(props, "dontreqpreauth"),
			HasSPN:         boolField(props, "hasspn"),
		}
		g.Nodes[id] = node

		// Group members: Group.Members -> Member --MemberOf--> Group
		if members, ok := item["Members"].([]any); ok {
			for _, m := range members {
				if mm, ok := m.(map[string]any); ok {
					mid := strField(mm, "ObjectIdentifier", "MemberId", "id")
					if mid != "" {
						g.addEdge(mid, id, "MemberOf")
					}
				}
			}
		}
		// LocalAdmins / Sessions on Computers
		for _, relSpec := range []struct {
			field    string
			relation string
			reverse  bool
		}{
			{"LocalAdmins", "AdminTo", false},
			{"Admins", "AdminTo", false},
			{"Sessions", "HasSession", true}, // Computer --HasSession--> User
		} {
			if list, ok := resolveNestedList(item, relSpec.field); ok {
				for _, entry := range list {
					if em, ok := entry.(map[string]any); ok {
						other := strField(em, "ObjectIdentifier", "UserId", "ComputerId", "id")
						if other == "" {
							continue
						}
						if relSpec.reverse {
							g.addEdge(id, other, relSpec.relation)
						} else {
							g.addEdge(other, id, relSpec.relation)
						}
					}
				}
			}
		}
		// Aces: PrincipalSID --RightName--> ObjectIdentifier
		if aces, ok := item["Aces"].([]any); ok {
			for _, a := range aces {
				if am, ok := a.(map[string]any); ok {
					principal := strField(am, "PrincipalSID", "principal")
					right := strField(am, "RightName", "right")
					if principal != "" && right != "" && highPrivilegeEdgeKinds[strings.ToLower(right)] {
						g.addEdge(principal, id, right)
					}
				}
			}
		}
	}

	for _, e := range doc.Edges {
		from := strField(e, "from", "source", "start")
		to := strField(e, "to", "target", "end")
		rel := strField(e, "relation", "label", "kind")
		if from != "" && to != "" && rel != "" {
			g.addEdge(from, to, rel)
		}
	}
}

func resolveNestedList(m map[string]any, key string) ([]any, bool) {
	v, ok := m[key]
	if !ok {
		return nil, false
	}
	if arr, ok := v.([]any); ok {
		return arr, true
	}
	if obj, ok := v.(map[string]any); ok {
		if arr, ok := obj["Results"].([]any); ok {
			return arr, true
		}
	}
	return nil, false
}

func (g *Graph) addEdge(from, to, rel string) {
	if from == "" || to == "" || from == to {
		return
	}
	if _, ok := g.Nodes[from]; !ok {
		g.Nodes[from] = Node{ID: from, Name: from, Kind: "Principal", HighValue: isBuiltinHighValueName(from)}
	}
	if _, ok := g.Nodes[to]; !ok {
		g.Nodes[to] = Node{ID: to, Name: to, Kind: "Principal", HighValue: isBuiltinHighValueName(to)}
	}
	edge := Edge{From: from, To: to, Relation: rel}
	g.Edges = append(g.Edges, edge)
	g.adj[from] = append(g.adj[from], edge)
}

func normalizeADKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "users", "user":
		return "User"
	case "groups", "group":
		return "Group"
	case "computers", "computer":
		return "Computer"
	case "gpos", "gpo":
		return "GPO"
	case "ous", "ou":
		return "OU"
	case "certtemplates", "certtemplate":
		return "CertTemplate"
	default:
		return "Object"
	}
}

func isBuiltinHighValueName(name string) bool {
	u := strings.ToUpper(name)
	for _, kw := range []string{"DOMAIN ADMINS", "ENTERPRISE ADMINS", "SCHEMA ADMINS", "ADMINISTRATORS@", "DOMAIN CONTROLLERS"} {
		if strings.Contains(u, kw) {
			return true
		}
	}
	return strings.HasSuffix(u, "-512") || strings.HasSuffix(u, "-519") || strings.HasSuffix(u, "-544")
}

func strField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func boolField(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if b, ok := v.(bool); ok && b {
				return true
			}
		}
	}
	return false
}

func (g *Graph) Summarize() SurfaceSummary {
	counts := map[string]int{}
	var hv []string
	unconstrained, preauth, spn := 0, 0, 0
	for _, n := range g.Nodes {
		counts[n.Kind]++
		if n.HighValue {
			hv = append(hv, n.Name)
		}
		if n.Unconstrained {
			unconstrained++
		}
		if n.DontReqPreauth {
			preauth++
		}
		if n.HasSPN && n.Kind == "User" {
			spn++
		}
	}
	sort.Strings(hv)
	var notes []string
	if unconstrained > 0 {
		notes = append(notes, fmt.Sprintf("发现 %d 个启用非约束委派（Unconstrained Delegation）的节点，建议收敛为约束委派", unconstrained))
	}
	if preauth > 0 {
		notes = append(notes, fmt.Sprintf("发现 %d 个未强制 Kerberos 预认证（DONT_REQ_PREAUTH）的账户", preauth))
	}
	if spn > 0 {
		notes = append(notes, fmt.Sprintf("发现 %d 个挂载 SPN 的用户服务账户，建议核查密钥强度或迁移至 gMSA", spn))
	}
	return SurfaceSummary{
		NodeCounts:       counts,
		TotalNodes:       len(g.Nodes),
		TotalEdges:       len(g.Edges),
		HighValueTargets: hv,
		PostureNotes:     notes,
	}
}

// ShortestPaths finds shortest directed privilege paths from non-high-value principals
// (or a specific sourceFilter) to high-value domain admin targets (or targetFilter).
func (g *Graph) ShortestPaths(sourceFilter, targetFilter string, maxPaths int) []PrivilegePath {
	if maxPaths <= 0 || maxPaths > 50 {
		maxPaths = 15
	}
	srcQ := strings.ToLower(strings.TrimSpace(sourceFilter))
	dstQ := strings.ToLower(strings.TrimSpace(targetFilter))

	isTarget := func(n Node) bool {
		if dstQ != "" {
			return strings.Contains(strings.ToLower(n.Name), dstQ) || strings.EqualFold(n.ID, dstQ)
		}
		return n.HighValue
	}

	var starts []Node
	for _, n := range g.Nodes {
		if srcQ != "" {
			if strings.Contains(strings.ToLower(n.Name), srcQ) || strings.EqualFold(n.ID, srcQ) {
				starts = append(starts, n)
			}
		} else if !n.HighValue && len(g.adj[n.ID]) > 0 {
			starts = append(starts, n)
		}
	}
	sort.Slice(starts, func(i, j int) bool { return starts[i].Name < starts[j].Name })

	var results []PrivilegePath
	for _, st := range starts {
		if p, ok := g.bfsFrom(st, isTarget); ok {
			results = append(results, p)
		}
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Hops != results[j].Hops {
			return results[i].Hops < results[j].Hops
		}
		return results[i].StartName < results[j].StartName
	})
	if len(results) > maxPaths {
		results = results[:maxPaths]
	}
	return results
}

func (g *Graph) bfsFrom(start Node, isTarget func(Node) bool) (PrivilegePath, bool) {
	type stepState struct {
		id    string
		steps []string
	}
	q := []stepState{{id: start.ID, steps: []string{start.Name}}}
	visited := map[string]bool{start.ID: true}
	for len(q) > 0 {
		cur := q[0]
		q = q[1:]
		if len(cur.steps) > 8 {
			continue
		}
		for _, edge := range g.adj[cur.id] {
			if visited[edge.To] {
				continue
			}
			visited[edge.To] = true
			dstNode := g.Nodes[edge.To]
			nextSteps := append(append([]string(nil), cur.steps...), fmt.Sprintf("--[%s]--> %s", edge.Relation, dstNode.Name))
			if isTarget(dstNode) {
				return PrivilegePath{
					StartID:   start.ID,
					StartName: start.Name,
					TargetID:  dstNode.ID,
					Target:    dstNode.Name,
					Hops:      len(nextSteps) - 1,
					Steps:     nextSteps,
				}, true
			}
			q = append(q, stepState{id: edge.To, steps: nextSteps})
		}
	}
	return PrivilegePath{}, false
}

func (s *Service) RegisterMCPTools(server *mcp.Server) {
	if s == nil || server == nil {
		return
	}
	str := map[string]any{"type": "string"}
	num := map[string]any{"type": "integer"}
	ro := map[string]bool{"readOnlyHint": true}

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolIngestADSurface,
		ShortDescription: "离线解析 AD 域控拓扑快照（BloodHound JSON/ZIP / Certipy / LDAP 导出）",
		Description:      "零网络外联离线解析工作区内的 Active Directory 权限快照，汇总域用户/组/计算机/ACL 规模、高价值目标与 Kerberos/委派配置风险提示。",
		Annotations:      ro,
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"path": str},
			"required":   []string{"path"},
		},
	}, func(_ context.Context, args map[string]any) (*mcp.ToolResult, error) {
		p, _ := args["path"].(string)
		g, err := s.LoadGraph(p)
		if err != nil {
			return &mcp.ToolResult{IsError: true, Content: []mcp.Content{{Type: "text", Text: err.Error()}}}, nil
		}
		raw, _ := json.Marshal(g.Summarize())
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: string(raw)}}}, nil
	})

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolADAttackPaths,
		ShortDescription: "离线计算 AD 域内到高权限组（Domain Admins 等）的最短权限提升路径",
		Description:      "基于离线 AD 权限图谱执行 BFS 最短路径搜索，定位从普通域主体通往高价值管理组的关键 ACL/委派/组成员链路，辅助域控权限治理。",
		Annotations:      ro,
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"path": str, "source": str, "target": str, "max_paths": num},
			"required":   []string{"path"},
		},
	}, func(_ context.Context, args map[string]any) (*mcp.ToolResult, error) {
		p, _ := args["path"].(string)
		src, _ := args["source"].(string)
		dst, _ := args["target"].(string)
		lim, _ := args["max_paths"].(float64)
		g, err := s.LoadGraph(p)
		if err != nil {
			return &mcp.ToolResult{IsError: true, Content: []mcp.Content{{Type: "text", Text: err.Error()}}}, nil
		}
		paths := g.ShortestPaths(src, dst, int(lim))
		raw, _ := json.Marshal(map[string]any{"count": len(paths), "paths": paths})
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: string(raw)}}}, nil
	})
}
