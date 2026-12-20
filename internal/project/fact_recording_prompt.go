package project

import "cyberstrike-ai/internal/projectprompt"

// FactRecordingIncrementalRhythmMarkdown is defined in projectprompt.
func FactRecordingIncrementalRhythmMarkdown(coordinator, subAgent bool) string {
	return projectprompt.FactRecordingIncrementalRhythmMarkdown(coordinator, subAgent)
}

// FactRecordingBlackboardSection is defined in projectprompt.
func FactRecordingBlackboardSection(coordinatorDelegate bool) string {
	return projectprompt.FactRecordingBlackboardSection(coordinatorDelegate)
}

// FactRecordingSubAgentSection is defined in projectprompt.
func FactRecordingSubAgentSection() string {
	return projectprompt.FactRecordingSubAgentSection()
}

// FactRecordingBlackboardSectionMarkdown is defined in projectprompt.
func FactRecordingBlackboardSectionMarkdown(coordinatorDelegate bool) string {
	return projectprompt.FactRecordingBlackboardSectionMarkdown(coordinatorDelegate)
}
