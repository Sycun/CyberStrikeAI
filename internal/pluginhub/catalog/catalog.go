// Package catalog contains curated metadata for the read-only discovery UI.
package catalog

import _ "embed"

//go:embed artex.yaml
var artex []byte

//go:embed sentinel.yaml
var sentinel []byte

type Entry struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Repository   string `json:"repository"`
	Revision     string `json:"revision"`
	Summary      string `json:"summary"`
	Availability string `json:"availability"`
	Builtin      bool   `json:"builtin"`
}

func Entries() []Entry {
	return []Entry{
		{
			ID:           "full-chain-sentinel",
			Title:        "全链哨兵 (Full-Chain-Sentinel)",
			Repository:   "https://github.com/zgsfsec/Full-Chain-Sentinel-System",
			Summary:      "知攻善防实验室出品的渗透测试 Agent 平台（覆盖 Web、小程序、Android/iOS 安全测试、流量重放与开源漏洞监测），支持自动复用 CSAI 模型设置。",
			Availability: "plan_available",
			Builtin:      true,
		},
		{
			ID:           "artex",
			Title:        "ARTEX",
			Repository:   "https://github.com/BaaRai/ARTEX",
			Revision:     "v0.7.3.1",
			Summary:      "AI 自主渗透测试平台（Go 后端 + Next.js 前端 + PostgreSQL + 确定性验证与证据包），支持直接复用 CSAI 模型通道。",
			Availability: "plan_available",
			Builtin:      true,
		},
	}
}

func HasBuiltin(id string) bool {
	for _, entry := range Entries() {
		if entry.ID == id {
			return true
		}
	}
	return false
}

func Manifest(id string) ([]byte, bool) {
	switch id {
	case "full-chain-sentinel":
		return append([]byte(nil), sentinel...), true
	case "artex":
		return append([]byte(nil), artex...), true
	default:
		return nil, false
	}
}
