package deepassessment

import "strings"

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
