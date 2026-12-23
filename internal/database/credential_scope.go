package database

import (
	"strings"
	"unicode"
)

// MaxCredentialTargetScopeRunes bounds normalized multi-target / multi-login-entry scope strings.
const MaxCredentialTargetScopeRunes = 2000

// ParseCredentialTargetScopes splits a target_scope string into trimmed, deduplicated entries.
// Supported delimiters: ASCII/full-width semicolons (';', '；'), full-width commas ('，'),
// newlines ('\r', '\n'), and ASCII commas (',') when not part of an unspaced URL path/query.
func ParseCredentialTargetScopes(raw string) []string {
	tokens := splitCredentialScopeString(raw)
	if len(tokens) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(tokens))
	out := make([]string, 0, len(tokens))
	for _, item := range tokens {
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

// MergeCredentialTargetScopes normalizes either or both target_scopes slice and target_scope text
// into a canonical "; "-joined string and deduplicated slice.
func MergeCredentialTargetScopes(raw string, list []string) (string, []string) {
	seen := make(map[string]struct{})
	var out []string
	add := func(s string) {
		for _, part := range splitCredentialScopeString(s) {
			if _, ok := seen[part]; ok {
				continue
			}
			seen[part] = struct{}{}
			out = append(out, part)
		}
	}
	for _, entry := range list {
		add(entry)
	}
	add(raw)
	if len(out) == 0 {
		return "", nil
	}
	return strings.Join(out, "; "), out
}

func splitCredentialScopeString(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	var buf strings.Builder
	flush := func() {
		s := strings.TrimSpace(buf.String())
		buf.Reset()
		if s != "" {
			out = append(out, s)
		}
	}
	runes := []rune(raw)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch r {
		case ';', '；', '，', '\n', '\r':
			flush()
		case ',':
			cur := strings.TrimSpace(buf.String())
			nextSpace := i+1 < len(runes) && unicode.IsSpace(runes[i+1])
			restTrim := strings.TrimLeftFunc(string(runes[i+1:]), unicode.IsSpace)
			restLower := strings.ToLower(restTrim)
			nextURL := strings.HasPrefix(restLower, "http://") || strings.HasPrefix(restLower, "https://")
			if !strings.Contains(cur, "://") || nextSpace || nextURL {
				flush()
			} else {
				buf.WriteRune(r)
			}
		default:
			buf.WriteRune(r)
		}
	}
	flush()
	return out
}
