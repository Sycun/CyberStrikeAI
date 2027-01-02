// Package cloudgraph provides a pure-Go, zero-egress offline Cloud IAM & Kubernetes RBAC
// permission-graph analyzer for exported AWS IAM, Kubernetes RBAC, Azure RBAC, and GCP IAM
// JSON/YAML snapshots inside the confined workspace.
package cloudgraph

import (
	"bytes"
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

	"gopkg.in/yaml.v3"
)

type Principal struct {
	ID       string `json:"id"`
	Platform string `json:"platform"` // aws | kubernetes | azure | gcp
	Kind     string `json:"kind"`
	IsAdmin  bool   `json:"is_admin,omitempty"`
}

type Edge struct {
	From       string `json:"from"`
	To         string `json:"to"`
	Permission string `json:"permission"`
}

type EscalationPath struct {
	Platform  string   `json:"platform"`
	Principal string   `json:"principal"`
	Target    string   `json:"target"`
	Hops      int      `json:"hops"`
	Steps     []string `json:"steps"`
}

type Graph struct {
	Principals map[string]Principal
	Edges      []Edge
	adj        map[string][]Edge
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
		Principals: map[string]Principal{},
		adj:        map[string][]Edge{},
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
			if ext == ".json" || ext == ".yaml" || ext == ".yml" {
				_ = parseCloudFile(g, filepath.Join(safePath, ent.Name()))
			}
		}
	} else {
		if err := parseCloudFile(g, safePath); err != nil {
			return nil, err
		}
	}
	return g, nil
}

func parseCloudFile(g *Graph, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(raw) > 16<<20 {
		raw = raw[:16<<20]
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".yaml" || ext == ".yml" {
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		for {
			var doc map[string]any
			if err := dec.Decode(&doc); err != nil {
				if err == io.EOF {
					break
				}
				return nil
			}
			ingestDocument(g, doc)
		}
		return nil
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) == nil {
		ingestDocument(g, doc)
	}
	return nil
}

func ingestDocument(g *Graph, doc map[string]any) {
	if len(doc) == 0 {
		return
	}
	// 1. Kubernetes List / Manifests
	if items, ok := doc["items"].([]any); ok {
		for _, it := range items {
			if m, ok := it.(map[string]any); ok {
				ingestDocument(g, m)
			}
		}
	}
	kind, _ := doc["kind"].(string)
	switch kind {
	case "ClusterRole", "Role":
		meta, _ := doc["metadata"].(map[string]any)
		roleName, _ := meta["name"].(string)
		if roleName == "" {
			return
		}
		roleID := "k8s:role:" + roleName
		isAdmin := roleName == "cluster-admin" || k8sRulesGrantAdmin(doc["rules"])
		g.ensurePrincipal(roleID, "kubernetes", kind, isAdmin)
		if isAdmin {
			g.addEdge(roleID, "k8s:admin:cluster-admin", "grants-cluster-admin", "kubernetes")
		}
	case "ClusterRoleBinding", "RoleBinding":
		roleRef, _ := doc["roleRef"].(map[string]any)
		roleName, _ := roleRef["name"].(string)
		if roleName == "" {
			return
		}
		roleID := "k8s:role:" + roleName
		if roleName == "cluster-admin" {
			g.ensurePrincipal(roleID, "kubernetes", "ClusterRole", true)
			g.addEdge(roleID, "k8s:admin:cluster-admin", "is-cluster-admin", "kubernetes")
		}
		subjects, _ := doc["subjects"].([]any)
		for _, s := range subjects {
			sm, _ := s.(map[string]any)
			sKind, _ := sm["kind"].(string)
			sName, _ := sm["name"].(string)
			sNS, _ := sm["namespace"].(string)
			if sName == "" {
				continue
			}
			subID := fmt.Sprintf("k8s:%s:%s", strings.ToLower(sKind), sName)
			if sNS != "" {
				subID = fmt.Sprintf("k8s:%s:%s/%s", strings.ToLower(sKind), sNS, sName)
			}
			g.ensurePrincipal(subID, "kubernetes", sKind, false)
			g.addEdge(subID, roleID, "bound-via-"+kind, "kubernetes")
		}
	}

	// 2. AWS IAM GetAccountAuthorizationDetails / Roles / Users
	for _, listKey := range []string{"RoleDetailList", "Roles", "UserDetailList", "Users"} {
		list, ok := doc[listKey].([]any)
		if !ok {
			continue
		}
		for _, entry := range list {
			em, _ := entry.(map[string]any)
			arn := firstStr(em, "Arn", "arn")
			name := firstStr(em, "RoleName", "UserName", "name")
			if arn == "" && name != "" {
				arn = "aws:iam:" + name
			}
			if arn == "" {
				continue
			}
			pKind := "IAMUser"
			if strings.Contains(strings.ToLower(listKey), "role") {
				pKind = "IAMRole"
			}
			g.ensurePrincipal(arn, "aws", pKind, false)

			// AssumeRole trust policy: TrustedPrincipal --sts:AssumeRole--> Role
			if trust, ok := em["AssumeRolePolicyDocument"].(map[string]any); ok {
				for _, principal := range extractTrustPrincipals(trust) {
					g.ensurePrincipal(principal, "aws", "Principal", false)
					g.addEdge(principal, arn, "sts:AssumeRole", "aws")
				}
			}
			// Inline / Attached policy statements
			for _, pol := range extractAWSPolicyDocs(em) {
				analyzeAWSPolicyDoc(g, arn, pol)
			}
		}
	}

	// 3. GCP / Azure bindings: {"bindings": [{"role": "roles/owner", "members": ["user:a@b.com"]}]}
	if bindings, ok := doc["bindings"].([]any); ok {
		for _, b := range bindings {
			bm, _ := b.(map[string]any)
			role, _ := bm["role"].(string)
			members, _ := bm["members"].([]any)
			isAdmin := strings.Contains(strings.ToLower(role), "owner") || strings.Contains(strings.ToLower(role), "admin") || strings.Contains(strings.ToLower(role), "tokencreator")
			for _, m := range members {
				ms, _ := m.(string)
				if ms == "" {
					continue
				}
				g.ensurePrincipal(ms, "gcp", "Member", false)
				if isAdmin {
					g.ensurePrincipal("gcp:admin:project-owner", "gcp", "AdminTarget", true)
					g.addEdge(ms, "gcp:admin:project-owner", role, "gcp")
				}
			}
		}
	}
	if assignments, ok := doc["roleAssignments"].([]any); ok {
		for _, a := range assignments {
			am, _ := a.(map[string]any)
			pID := firstStr(am, "principalId", "principalName")
			roleName := firstStr(am, "roleDefinitionName", "role")
			if pID == "" || roleName == "" {
				continue
			}
			g.ensurePrincipal("azure:"+pID, "azure", "Principal", false)
			lr := strings.ToLower(roleName)
			if strings.Contains(lr, "owner") || strings.Contains(lr, "contributor") || strings.Contains(lr, "user access administrator") {
				g.ensurePrincipal("azure:admin:subscription-owner", "azure", "AdminTarget", true)
				g.addEdge("azure:"+pID, "azure:admin:subscription-owner", roleName, "azure")
			}
		}
	}
}

func k8sRulesGrantAdmin(raw any) bool {
	rules, ok := raw.([]any)
	if !ok {
		return false
	}
	for _, r := range rules {
		rm, _ := r.(map[string]any)
		verbs := toStringSet(rm["verbs"])
		resources := toStringSet(rm["resources"])
		if (verbs["*"] && resources["*"]) ||
			((verbs["get"] || verbs["list"] || verbs["*"]) && resources["secrets"]) ||
			(verbs["escalate"] || verbs["bind"] || verbs["impersonate"]) ||
			((verbs["create"] || verbs["*"]) && (resources["pods"] || resources["pods/exec"] || resources["clusterrolebindings"])) {
			return true
		}
	}
	return false
}

func extractTrustPrincipals(trust map[string]any) []string {
	var out []string
	stmts, _ := trust["Statement"].([]any)
	for _, st := range stmts {
		sm, _ := st.(map[string]any)
		if eff, _ := sm["Effect"].(string); !strings.EqualFold(eff, "Allow") {
			continue
		}
		if pMap, ok := sm["Principal"].(map[string]any); ok {
			for _, v := range pMap {
				switch val := v.(type) {
				case string:
					out = append(out, val)
				case []any:
					for _, item := range val {
						if s, ok := item.(string); ok {
							out = append(out, s)
						}
					}
				}
			}
		}
	}
	return out
}

func extractAWSPolicyDocs(entry map[string]any) []map[string]any {
	var out []map[string]any
	for _, key := range []string{"RolePolicyList", "UserPolicyList", "Policies"} {
		if arr, ok := entry[key].([]any); ok {
			for _, p := range arr {
				pm, _ := p.(map[string]any)
				if doc, ok := pm["PolicyDocument"].(map[string]any); ok {
					out = append(out, doc)
				}
			}
		}
	}
	if attached, ok := entry["AttachedManagedPolicies"].([]any); ok {
		for _, a := range attached {
			am, _ := a.(map[string]any)
			pName := firstStr(am, "PolicyName", "PolicyArn")
			if strings.Contains(strings.ToLower(pName), "administratoraccess") {
				out = append(out, map[string]any{
					"Statement": []any{map[string]any{"Effect": "Allow", "Action": "*", "Resource": "*"}},
				})
			}
		}
	}
	return out
}

func analyzeAWSPolicyDoc(g *Graph, arn string, doc map[string]any) {
	stmts, _ := doc["Statement"].([]any)
	for _, st := range stmts {
		sm, _ := st.(map[string]any)
		if eff, _ := sm["Effect"].(string); !strings.EqualFold(eff, "Allow") {
			continue
		}
		actions := toStringSet(sm["Action"])
		res := toStringSet(sm["Resource"])
		if actions["*"] || actions["iam:*"] || actions["iam:createpolicyversion"] || actions["iam:attachuserpolicy"] || actions["iam:attachrolepolicy"] || actions["iam:putuserpolicy"] {
			g.ensurePrincipal("aws:admin:account-admin", "aws", "AdminTarget", true)
			g.addEdge(arn, "aws:admin:account-admin", "iam-admin-escalation", "aws")
		}
		if actions["iam:passrole"] || actions["sts:assumerole"] {
			for r := range res {
				if r == "*" {
					g.ensurePrincipal("aws:admin:account-admin", "aws", "AdminTarget", true)
					g.addEdge(arn, "aws:admin:account-admin", "wildcard-passrole-or-assumerole", "aws")
				} else {
					g.ensurePrincipal(r, "aws", "IAMRole", false)
					g.addEdge(arn, r, "iam:PassRole/sts:AssumeRole", "aws")
				}
			}
		}
	}
}

func toStringSet(v any) map[string]bool {
	out := map[string]bool{}
	switch val := v.(type) {
	case string:
		out[strings.ToLower(strings.TrimSpace(val))] = true
	case []any:
		for _, item := range val {
			if s, ok := item.(string); ok {
				out[strings.ToLower(strings.TrimSpace(s))] = true
			}
		}
	}
	return out
}

func firstStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func (g *Graph) ensurePrincipal(id, platform, kind string, isAdmin bool) {
	if existing, ok := g.Principals[id]; ok {
		if isAdmin && !existing.IsAdmin {
			existing.IsAdmin = true
			g.Principals[id] = existing
		}
		return
	}
	g.Principals[id] = Principal{ID: id, Platform: platform, Kind: kind, IsAdmin: isAdmin}
}

func (g *Graph) addEdge(from, to, perm, platform string) {
	if from == "" || to == "" || from == to {
		return
	}
	g.ensurePrincipal(from, platform, "Principal", false)
	g.ensurePrincipal(to, platform, "Principal", strings.Contains(to, ":admin:"))
	e := Edge{From: from, To: to, Permission: perm}
	g.Edges = append(g.Edges, e)
	g.adj[from] = append(g.adj[from], e)
}

func (g *Graph) ShortestAdminPaths(platformFilter string) []EscalationPath {
	plat := strings.ToLower(strings.TrimSpace(platformFilter))
	var out []EscalationPath
	for _, p := range g.Principals {
		if p.IsAdmin || (plat != "" && p.Platform != plat) {
			continue
		}
		if path, ok := g.bfsToAdmin(p); ok {
			out = append(out, path)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Hops != out[j].Hops {
			return out[i].Hops < out[j].Hops
		}
		return out[i].Principal < out[j].Principal
	})
	return out
}

func (g *Graph) bfsToAdmin(start Principal) (EscalationPath, bool) {
	type node struct {
		id    string
		steps []string
	}
	q := []node{{id: start.ID, steps: []string{start.ID}}}
	seen := map[string]bool{start.ID: true}
	for len(q) > 0 {
		cur := q[0]
		q = q[1:]
		if len(cur.steps) > 7 {
			continue
		}
		for _, e := range g.adj[cur.id] {
			if seen[e.To] {
				continue
			}
			seen[e.To] = true
			dst := g.Principals[e.To]
			next := append(append([]string(nil), cur.steps...), fmt.Sprintf("--[%s]--> %s", e.Permission, e.To))
			if dst.IsAdmin {
				return EscalationPath{
					Platform:  start.Platform,
					Principal: start.ID,
					Target:    dst.ID,
					Hops:      len(next) - 1,
					Steps:     next,
				}, true
			}
			q = append(q, node{id: e.To, steps: next})
		}
	}
	return EscalationPath{}, false
}

func (s *Service) RegisterMCPTools(server *mcp.Server) {
	if s == nil || server == nil {
		return
	}
	str := map[string]any{"type": "string"}
	ro := map[string]bool{"readOnlyHint": true}

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolIngestCloudSurface,
		ShortDescription: "离线解析多云 IAM 与 Kubernetes RBAC 权限配置快照",
		Description:      "零网络外联离线解析工作区内的 AWS IAM、Kubernetes RBAC、GCP IAM 与 Azure RBAC JSON/YAML 配置文件，汇总身份主体与高危权限绑定。",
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
		byPlatform := map[string]int{}
		adminCount := 0
		for _, pr := range g.Principals {
			byPlatform[pr.Platform]++
			if pr.IsAdmin {
				adminCount++
			}
		}
		raw, _ := json.Marshal(map[string]any{
			"total_principals": len(g.Principals),
			"total_edges":      len(g.Edges),
			"admin_principals": adminCount,
			"by_platform":      byPlatform,
		})
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: string(raw)}}}, nil
	})

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolCloudAttackPaths,
		ShortDescription: "离线计算多云 IAM / K8s RBAC 通往集群或账号管理员的最短权限提升链路",
		Description:      "基于离线云与容器 RBAC 图谱定位 AssumeRole、PassRole、ClusterRoleBinding、Secrets 读取等通往最高管理权限的越权路径。",
		Annotations:      ro,
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"path": str, "platform": str},
			"required":   []string{"path"},
		},
	}, func(_ context.Context, args map[string]any) (*mcp.ToolResult, error) {
		p, _ := args["path"].(string)
		plat, _ := args["platform"].(string)
		g, err := s.LoadGraph(p)
		if err != nil {
			return &mcp.ToolResult{IsError: true, Content: []mcp.Content{{Type: "text", Text: err.Error()}}}, nil
		}
		paths := g.ShortestAdminPaths(plat)
		raw, _ := json.Marshal(map[string]any{"count": len(paths), "paths": paths})
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: string(raw)}}}, nil
	})
}
