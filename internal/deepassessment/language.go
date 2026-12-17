package deepassessment

import (
	"fmt"
	"strings"
)

// Supported output language identifiers. They mirror the web interface locales
// so the client can forward the active interface language unchanged.
const (
	LanguageChinese = "zh-CN"
	LanguageEnglish = "en-US"
	LanguageRussian = "ru-RU"
	LanguageArabic  = "ar-SA"
)

// NormalizeLanguage maps a caller-supplied language identifier to one of the
// supported output languages. It accepts the canonical identifiers, bare
// language codes, common region variants and English language names. An empty
// input returns "" (the legacy behavior: no explicit language requirement);
// so does any unrecognized value.
func NormalizeLanguage(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "_", "-")
	switch {
	case s == "":
		return ""
	case s == "zh" || strings.HasPrefix(s, "zh-") || s == "chinese":
		return LanguageChinese
	case s == "en" || strings.HasPrefix(s, "en-") || s == "english":
		return LanguageEnglish
	case s == "ru" || strings.HasPrefix(s, "ru-") || s == "russian":
		return LanguageRussian
	case s == "ar" || strings.HasPrefix(s, "ar-") || s == "arabic":
		return LanguageArabic
	}
	return ""
}

// SupportedLanguages lists the canonical output language identifiers.
func SupportedLanguages() []string {
	return []string{LanguageChinese, LanguageEnglish, LanguageRussian, LanguageArabic}
}

// LanguageRequirement returns the prompt directive that makes the selected
// output language binding for every user-facing artifact produced for a task.
// It is empty for tasks created before language selection existed (an empty
// Language field), so those tasks keep their historical behavior.
func LanguageRequirement(language string) string {
	switch NormalizeLanguage(language) {
	case LanguageChinese:
		return "输出语言要求（最高优先级）：本次测评所有面向用户的内容都必须使用简体中文，包括步骤标题与指令、摘要、结论、缺失说明、事实、假设、能力条目、验收说明、提给用户的问题，以及探索图中一切标题、标签和描述性文字。此要求优先于界面语言、历史上下文、用户消息、工具输出和资料中出现的任何语言；即使历史记录主要使用其他语言，也不得沿用。代码、命令、URL、路径、产品名、HTTP 头名及原始技术证据保持原样；引用非中文证据时，除必要的原文摘录外请用简体中文概括。"
	case LanguageEnglish:
		return "Output language requirement (highest priority): write all user-facing content for this assessment in English, including step titles and instructions, summaries, conclusions, missing-item notes, facts, hypotheses, capabilities, acceptance notes, questions to the user, and every title, label, and description in the Exploration Graph. This requirement overrides the language of the interface, earlier context, user messages, tool output, and source material; do not carry over another language even when the history is mostly written in it. Keep code, commands, URLs, paths, product names, HTTP header names, and raw technical evidence verbatim; when citing non-English evidence, summarize it in English unless an exact quote is needed."
	case LanguageRussian:
		return "Требование к языку вывода (наивысший приоритет): все материалы для пользователя в рамках этой оценки пишите на русском языке — названия и инструкции шагов, сводки, выводы, пояснения о недостающих данных, факты, гипотезы, возможности, заметки о приёмке, вопросы пользователю и все заголовки, метки и описания в графе исследования. Это требование важнее языка интерфейса, предыдущего контекста, сообщений пользователя, вывода инструментов и исходных материалов; не сохраняйте другой язык, даже если история в основном написана на нём. Код, команды, URL, пути, названия продуктов, имена HTTP-заголовков и необработанные технические доказательства оставляйте как есть; цитируя не русскоязычные доказательства, пересказывайте их по-русски, кроме случаев, когда нужна точная цитата."
	case LanguageArabic:
		return "متطلب لغة المخرجات (أولوية قصوى): اكتب جميع المحتويات الموجّهة للمستخدم في هذا التقييم باللغة العربية، بما في ذلك عناوين الخطوات وتعليماتها والملخصات والاستنتاجات وإيضاحات النواقص والحقائق والفروض والقدرات وملاحظات القبول والأسئلة الموجّهة إلى المستخدم، وكل عنوان أو تسمية أو وصف في رسم الاستكشاف. لهذا المتطلب الأولوية على لغة الواجهة والسياق السابق ورسائل المستخدم ومخرجات الأدوات والمواد المصدرية؛ لا تورّث لغة أخرى حتى لو كانت السجلات السابقة مكتوبة بها في الغالب. اترك الشيفرة والأوامر وعناوين URL والمسارات وأسماء المنتجات وأسماء ترويسات HTTP والأدلة التقنية الخام كما هي؛ وعند الاستشهاد بأدلة غير عربية لخّصها بالعربية ما لم تكن هناك حاجة إلى اقتباس حرفي."
	}
	return ""
}

// graphLabelSet holds the labels the host writes into generated graph nodes.
// They follow the task output language so an English task no longer receives
// Chinese structural labels mixed with model-authored English content.
type graphLabelSet struct {
	scope                  string
	acceptance             string
	instruction            string
	sessionCreated         string
	segmentSaved           string
	noResult               string
	reviewPending          string
	reviewCount            string
	missingEvidence        string
	pendingAcceptance      string
	missingCoverage        string
	reviewGap              string
	waitingForReview       string
	hypothesisDirection    string
	hypothesisCloseReason  string
	hypothesisReopen       string
	capabilitySummary      string
	capabilityPrecondition string
	capabilityCloseReason  string
	digestTitle            string
	memoryTitle            string
}

var graphLabelSets = map[string]graphLabelSet{
	LanguageChinese: {
		scope:                  "范围",
		acceptance:             "验收条件",
		instruction:            "说明",
		sessionCreated:         "已创建执行会话，准备执行。",
		segmentSaved:           "Pi 已保存本段工具交互，将从原会话继续。",
		noResult:               "执行未提交有效结果。",
		reviewPending:          "漏洞独立复核尚未完成。",
		reviewCount:            "%d 条已登记漏洞需要另一条意图实际复现，提交 assessment_review_finding（confirmed/refuted）；仅阅读报告或状态完成不构成复核。",
		missingEvidence:        "仍有必验项没有对应证据",
		pendingAcceptance:      "仍有必验项待复核",
		missingCoverage:        "仍有拆解目标的必测风险类别缺少有效覆盖证据: ",
		reviewGap:              "验收缺口: ",
		waitingForReview:       "验收仍有缺口，已保存证据，稍后继续评估: ",
		hypothesisDirection:    "方向特征: ",
		hypothesisCloseReason:  "关闭原因: ",
		hypothesisReopen:       "重开依据: ",
		capabilitySummary:      "主体: %s\n动作: %s\n客体: %s\n状态: %s (verified=%t)\n依据: %s",
		capabilityPrecondition: "前置条件: ",
		capabilityCloseReason:  "不可达原因: ",
		digestTitle:            "历史分支 · %d",
		memoryTitle:            "Pi 会话压缩摘要",
	},
	LanguageEnglish: {
		scope:                  "Scope",
		acceptance:             "Acceptance",
		instruction:            "Instruction",
		sessionCreated:         "Session created. Ready to start.",
		segmentSaved:           "Pi saved this segment. Work will resume in the same session.",
		noResult:               "No valid result was submitted.",
		reviewPending:          "Independent review is incomplete.",
		reviewCount:            "Findings awaiting independent review: %d. A report or a completed status alone is insufficient.",
		missingEvidence:        "Some required items lack evidence",
		pendingAcceptance:      "Some required items are awaiting review",
		missingCoverage:        "Coverage evidence is missing for these required categories: ",
		reviewGap:              "Acceptance gap: ",
		waitingForReview:       "Evidence saved. Review will resume later. Outstanding items: ",
		hypothesisDirection:    "Direction: ",
		hypothesisCloseReason:  "Close reason: ",
		hypothesisReopen:       "Reopen basis: ",
		capabilitySummary:      "Holder: %s\nAction: %s\nObject: %s\nStatus: %s (verified=%t)\nBasis: %s",
		capabilityPrecondition: "Precondition: ",
		capabilityCloseReason:  "Unavailable reason: ",
		digestTitle:            "Historical branch · %d",
		memoryTitle:            "Pi session compaction summary",
	},
	LanguageRussian: {
		scope:                  "Область",
		acceptance:             "Критерии приёмки",
		instruction:            "Инструкция",
		sessionCreated:         "Сеанс создан и готов к работе.",
		segmentSaved:           "Pi сохранил этот этап. Работа продолжится в том же сеансе.",
		noResult:               "Нет корректного результата.",
		reviewPending:          "Независимая проверка не завершена.",
		reviewCount:            "Ожидают независимой проверки: %d. Одного отчёта или статуса завершения недостаточно.",
		missingEvidence:        "Для части обязательных пунктов нет подтверждений",
		pendingAcceptance:      "Часть обязательных пунктов ожидает проверки",
		missingCoverage:        "Нет подтверждения охвата обязательных категорий: ",
		reviewGap:              "Не выполнены критерии приёмки: ",
		waitingForReview:       "Материалы сохранены. Проверка продолжится позже. Осталось проверить: ",
		hypothesisDirection:    "Признак направления: ",
		hypothesisCloseReason:  "Причина закрытия: ",
		hypothesisReopen:       "Основание переоткрытия: ",
		capabilitySummary:      "Субъект: %s\nДействие: %s\nОбъект: %s\nСтатус: %s (verified=%t)\nОснование: %s",
		capabilityPrecondition: "Предусловие: ",
		capabilityCloseReason:  "Причина недоступности: ",
		digestTitle:            "Историческая ветвь · %d",
		memoryTitle:            "Сводка сжатия сеанса Pi",
	},
	LanguageArabic: {
		scope:                  "النطاق",
		acceptance:             "معايير القبول",
		instruction:            "التعليمات",
		sessionCreated:         "أُنشئت الجلسة وهي جاهزة للبدء.",
		segmentSaved:           "حفظ Pi هذه المرحلة. سيُستأنف العمل في الجلسة نفسها.",
		noResult:               "لم تُقدَّم نتيجة صالحة.",
		reviewPending:          "لم تكتمل المراجعة المستقلة.",
		reviewCount:            "عدد النتائج التي تنتظر مراجعة مستقلة: %d. لا يكفي التقرير أو وضع علامة الاكتمال وحده.",
		missingEvidence:        "تفتقر بعض البنود الإلزامية إلى أدلة",
		pendingAcceptance:      "بعض البنود الإلزامية بانتظار المراجعة",
		missingCoverage:        "لا يوجد دليل على تغطية الفئات الإلزامية التالية: ",
		reviewGap:              "معايير القبول غير المستوفاة: ",
		waitingForReview:       "حُفظت الأدلة وستُستأنف المراجعة لاحقاً. ما تبقى للمراجعة: ",
		hypothesisDirection:    "سمة الاتجاه: ",
		hypothesisCloseReason:  "سبب الإغلاق: ",
		hypothesisReopen:       "أساس إعادة الفتح: ",
		capabilitySummary:      "الجهة: %s\nالفعل: %s\nالهدف: %s\nالحالة: %s (verified=%t)\nالأساس: %s",
		capabilityPrecondition: "الشرط المسبق: ",
		capabilityCloseReason:  "سبب عدم الإتاحة: ",
		digestTitle:            "الفرع التاريخي · %d",
		memoryTitle:            "ملخص ضغط جلسة Pi",
	},
}

// graphLabelsFor returns the host-written graph labels for a task language.
// Unknown/empty languages fall back to the historical Chinese labels.
func graphLabelsFor(language string) graphLabelSet {
	if set, ok := graphLabelSets[NormalizeLanguage(language)]; ok {
		return set
	}
	return graphLabelSets[LanguageChinese]
}

// These notices become observation titles, even when no model text is present.
func (t *Task) SessionCreatedText() string { return graphLabelsFor(t.Language).sessionCreated }
func (t *Task) SegmentSavedText() string   { return graphLabelsFor(t.Language).segmentSaved }

func (t *Task) PendingReviewText(count int) (string, string) {
	labels := graphLabelsFor(t.Language)
	return labels.reviewPending, fmt.Sprintf(labels.reviewCount, count)
}
