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
			Title:        "Full-Chain Sentinel",
			Repository:   "https://github.com/zgsfsec/Full-Chain-Sentinel-System",
			Summary:      "A penetration testing Agent platform by the Zhigong Shanfang Lab (covering Web, mini-programs, Android/iOS security testing, traffic replay, and open-source vulnerability monitoring) that automatically reuses CSAI model settings.",
			Availability: "plan_available",
			Builtin:      true,
		},
		{
			ID:           "artex",
			Title:        "ARTEX",
			Repository:   "https://github.com/RuoJi6/ARTEX",
			Summary:      "AI-driven autonomous penetration testing platform (Go backend + Next.js frontend + PostgreSQL) that can directly reuse CSAI model channels.",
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
