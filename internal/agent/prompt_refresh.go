package agent

import "strings"

// LegacyDefaultPromptOpenings enumerates unmodified stock prompt preambles from
// earlier CyberStrikeAI versions so upgrades can softly replace only the legacy
// opening while preserving any custom user rules, tail directives, or role bindings.
var LegacyDefaultPromptOpenings = []string{
	"你是一名经验丰富的网络安全专家与红队渗透测试工程师",
	"你是一个专业的网络安全渗透测试智能体",
	"You are an autonomous offensive security and penetration testing agent",
}

const NeutralAssessmentPromptOpening = "你是 CyberStrikeAI（授权应用安全评估与 QA 验证平台）的安全评估与验证智能体"

// SoftRefreshLegacyPromptOpening replaces only a matching legacy stock opening
// prefix while keeping the remainder of a user-customized prompt verbatim.
func SoftRefreshLegacyPromptOpening(stored string) (refreshed string, changed bool) {
	trimmed := strings.TrimSpace(stored)
	if trimmed == "" {
		return stored, false
	}
	for _, oldPrefix := range LegacyDefaultPromptOpenings {
		if strings.HasPrefix(trimmed, oldPrefix) {
			rest := strings.TrimPrefix(trimmed, oldPrefix)
			return NeutralAssessmentPromptOpening + rest, true
		}
	}
	return stored, false
}
