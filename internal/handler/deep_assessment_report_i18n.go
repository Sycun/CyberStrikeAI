package handler

import (
	"cyberstrike-ai/internal/deepassessment"
)

// Only the report template is localized. Interpolate task data, links and
// evidence after choosing a locale so their contents always remain verbatim.
type assessmentReportLabels struct {
	header                string
	unrestricted          string
	overview              string
	activity              string
	guidance              string
	step                  string
	priority              string
	stepGuidance          string
	fact                  string
	hasEvidence           string
	missing               string
	needsReview           string
	matrix                string
	criterion             string
	criterionLink         string
	graphLink             string
	factLink              string
	receiptLabel          string
	directReceipt         string
	reviewNote            string
	comparison            string
	endpointCounts        string
	observations          string
	pendingCriterion      string
	changes               string
	incomparable          string
	markedFixed           string
	confirmed             string
	falsePositive         string
	ignored               string
	pending               string
	httpEvidence          string
	notes                 string
	truncated             string
	reported              string
	noIssue               string
	ruledOut              string
	notApplicable         string
	needsFollowUp         string
	ledger                string
	totals                string
	outcomeCount          string
	record                string
	reference             string
	reason                string
	gaps                  string
	followUp              string
	missingRisk           string
	missingEvidence       string
	missingReason         string
	subgoal               string
	scope                 string
	collectionHidden      string
	collection            string
	collectionUnavailable string
	projectScope          string
	noProject             string
	history               string
	coverage              string
	receiptUnavailable    string
	receipt               string
	findings              string
	findingsHidden        string
	finding               string
	target                string
	description           string
	preconditions         string
	steps                 string
	proof                 string
	impact                string
	recommendation        string
	retestNotes           string
	retestHistory         string
	httpHeading           string
	noReviews             string
	review                string
	registration          string
	inconclusive          string
	reviewDetails         string
	receiptError          string
	noFindings            string
	separator             string
	noRetest              string
	unverified            string
	checkEvidence         string
	verified              string
	missingRetestData     string
	missingRetestSource   string
}

var assessmentReportLocales = map[string]*assessmentReportLabels{
	deepassessment.LanguageChinese: {
		header:                "生成时间：%s\n\n[打开本次测评](%s)\n\n",
		unrestricted:          "无额外限制",
		overview:              "# %s\n\n状态：%s\n\n## 目标\n%s\n\n## 范围\n%s\n\n## 验收条件\n%s\n\n## 当前结论\n%s\n\n## 路线\n%s\n",
		activity:              "\n## 运行记录\n\n类型：长程测评（当前状态见上方）\n\n累计规划：%d\n\n累计 Token：%d\n",
		guidance:              "\n## 人工补充\n",
		step:                  "\n## %s · %s [%s]\n\n%s\n\n前置：%s\n\n%s\n\n执行会话：%s\n\n证据回执：%s\n",
		priority:              "\n优先级：%d · 用户暂停：%t\n\n[打开来源意图与回执](%s)\n",
		stepGuidance:          "\n### 对此意图的人工补充\n",
		fact:                  "\n## 事实 %s · %s [%s]\n\n%s\n\n来源意图：%s\n\n原始回执：%s\n",
		hasEvidence:           "已有证据",
		missing:               "缺证据",
		needsReview:           "待人工复核",
		matrix:                "\n## 逐项验收\n\n验收证据矩阵：已有证据 %d 项，缺证据 %d 项，待人工复核 %d 项。缺证据的必验项不能视为完成。\n",
		criterion:             "\n### 验收项 %d · %s\n",
		criterionLink:         "\n[在工作台查看验收项](%s&criterion=%d)\n",
		graphLink:             "\n[查看局部证据图](%s&criterion=%d)\n",
		factLink:              "- [事实 %s](%s&graph_view=full&node_id=%s) · %s · %s\n",
		receiptLabel:          "原始回执",
		directReceipt:         "直接关联回执",
		reviewNote:            "\n复核说明\n",
		comparison:            "\n## 端点证据与历次测评对照\n\n按明确关联的事实统计端点。历史差异基于最近一条可读的较早测评记录及当前已保存的证据。新增观察按事实摘要与正文的原文比对。\n",
		endpointCounts:        "- 已有观察证据 %d 个端点，待人工复核 %d 个，缺证据 %d 个。[端点缺口](%s%s&endpoint_state=missing)\n",
		observations:          "- 本次已保存有效观察 %d 条。[历次测评](%s%s)\n",
		pendingCriterion:      "- [待人工复核的验收项 %d](%s&criterion=%d)\n",
		changes:               "- 对照前次记录，本次新增观察文本 %d 条，新增证据端点 %d 个，前次有证据而本次暂缺记录 %d 个。\n",
		incomparable:          "- 前次测评范围或项目口径不同，无法直接比较。\n",
		markedFixed:           "已标记修复",
		confirmed:             "已确认",
		falsePositive:         "误报",
		ignored:               "已忽略",
		pending:               "待处置",
		httpEvidence:          "\n**HTTP 证据 `%s`** · 用途 `%s` · 来源 `%s` · `%s %s` → HTTP `%d`（%d ms，SHA-256 `%s`）\n",
		notes:                 "\n备注：%s\n",
		truncated:             "\n[正文达到保存上限，已截断]",
		reported:              "已报告",
		noIssue:               "未发现问题",
		ruledOut:              "已排除",
		notApplicable:         "不适用",
		needsFollowUp:         "待跟进",
		ledger:                "\n## 覆盖账本与待补缺口\n\n",
		totals:                "覆盖记录 %d 条，待补缺口 %d 项。缺口表示仍需补齐记录、证据或理由。\n\n",
		outcomeCount:          "- %s %d 条\n",
		record:                "检查范围：%s\n风险域：%s\n结果：%s",
		reference:             "\n证据引用：",
		reason:                "\n说明：",
		gaps:                  "\n### 待补缺口\n",
		followUp:              "需要跟进",
		missingRisk:           "子目标的风险类别缺少覆盖记录",
		missingEvidence:       "缺少有效原始回执或观察事实",
		missingReason:         "缺少排除或不适用理由",
		subgoal:               " · 子目标 ",
		scope:                 "\n## 本次范围\n\n",
		collectionHidden:      "本次确认的资产集合当前不可读取。\n\n",
		collection:            "本次确认的资产集合：%s（%s）。\n\n",
		collectionUnavailable: "本次确认的资产集合 %s 当前不可读取。\n\n",
		projectScope:          "资产范围是资产库中该项目的可读资产，与对话和批量任务使用同一批记录。\n\n",
		noProject:             "未关联项目，范围以目标和补充限制为准。\n\n",
		history:               "\n## 项目历史观察\n\n当前账号能读取的项目事实里，已确认且有成功回执的资产 %d / %d。未审核的观察引用不会升为已确认。\n",
		coverage:              "\n## 本次覆盖\n\n可读的关联资产 %d 项，本次已有观察事实 %d 项，暂无观察事实 %d 项。\n\n这是本次测评覆盖，不是扫描覆盖，也不表示目标已经完成。\n\n[查看当前缺证据清单](%s&observation=missing)\n",
		receiptUnavailable:    "\n证据不可用：引用 %s 不是本意图可读取的测评回执，其余内容仍导出。\n",
		receipt:               "\n**回执 %s** · %s · %s\n\n[回到来源步骤与回执](%s)\n\n执行记录：%s\n\n已保存的回执摘录（完整执行过程请打开来源会话）：\n",
		findings:              "\n## 关联漏洞与复核\n\n以下仅包含当前账号有权查看的关联漏洞；已登记不等于已确认，复核结论单独列出。\n",
		findingsHidden:        "\n当前账号没有漏洞读取权限，未导出漏洞详情。\n",
		finding:               "\n### %d. %s\n\n漏洞 ID：%s · 严重程度：%s · 状态：%s · 处置：%s · 复测：%s\n\n来源意图：%s · %s\n\n[测评中的漏洞与证据](%s)\n",
		target:                "目标",
		description:           "说明",
		preconditions:         "前置条件",
		steps:                 "复现步骤",
		proof:                 "复现证据",
		impact:                "影响",
		recommendation:        "修复建议",
		retestNotes:           "复测说明",
		retestHistory:         "复测历史",
		httpHeading:           "#### 关联 HTTP 原始证据",
		noReviews:             "\n尚无独立复核记录。\n",
		review:                "发现复核",
		registration:          "首次登记",
		inconclusive:          "无法确认",
		reviewDetails:         "\n#### %s · %s\n\n意图：%s · 时间：%s\n\n[查看复核步骤与原始回执](%s)\n",
		receiptError:          "读取关联复核回执失败: %w",
		noFindings:            "\n当前账号可见的关联漏洞为 0；这不代表全部资产不存在漏洞。\n",
		separator:             "；",
		noRetest:              "尚无复测记录",
		unverified:            "未确认修复",
		checkEvidence:         "证据待核对",
		verified:              "修复已验证",
		missingRetestData:     "复测结论不能记为修复已验证：复测记录缺少可核对的成功回执或证据正文。其余内容仍导出。",
		missingRetestSource:   "复测结论不能记为修复已验证：来源会话 %s 没有可核对的成功回执或证据正文。其余内容仍导出。",
	},
	deepassessment.LanguageEnglish: {
		header:                "Generated at: %s\n\n[Open this assessment](%s)\n\n",
		unrestricted:          "No additional restrictions",
		overview:              "# %s\n\nStatus: %s\n\n## Objective\n%s\n\n## Scope\n%s\n\n## Acceptance criteria\n%s\n\n## Current conclusion\n%s\n\n## Strategy\n%s\n",
		activity:              "\n## Activity\n\nType: Long-running assessment (see status above)\n\nPlanning rounds: %d\n\nTotal tokens: %d\n",
		guidance:              "\n## User guidance\n",
		step:                  "\n## %s · %s [%s]\n\n%s\n\nPrerequisites: %s\n\n%s\n\nExecution session: %s\n\nEvidence receipts: %s\n",
		priority:              "\nPriority: %d · Paused by user: %t\n\n[Open source intent and receipts](%s)\n",
		stepGuidance:          "\n### User guidance for this intent\n",
		fact:                  "\n## Fact %s · %s [%s]\n\n%s\n\nSource intent: %s\n\nOriginal receipts: %s\n",
		hasEvidence:           "Evidence available",
		missing:               "Missing evidence",
		needsReview:           "Needs manual review",
		matrix:                "\n## Acceptance by criterion\n\nEvidence matrix: %d with evidence, %d missing evidence, %d awaiting manual review. Required criteria without evidence remain incomplete.\n",
		criterion:             "\n### Criterion %d · %s\n",
		criterionLink:         "\n[View criterion in workspace](%s&criterion=%d)\n",
		graphLink:             "\n[View local evidence graph](%s&criterion=%d)\n",
		factLink:              "- [Fact %s](%s&graph_view=full&node_id=%s) · %s · %s\n",
		receiptLabel:          "Original receipt",
		directReceipt:         "Directly linked receipt",
		reviewNote:            "\nReview note\n",
		comparison:            "\n## Endpoint evidence and assessment history\n\nEndpoint counts use explicitly linked facts. Differences are based on the latest accessible prior assessment and current saved evidence. New observations are identified by comparing the exact fact summaries and bodies.\n",
		endpointCounts:        "- Endpoints with observations: %d, awaiting manual review: %d, missing evidence: %d. [Endpoint gaps](%s%s&endpoint_state=missing)\n",
		observations:          "- Valid observations saved: %d. [Assessment history](%s%s)\n",
		pendingCriterion:      "- [Criterion %d awaiting manual review](%s&criterion=%d)\n",
		changes:               "- Compared with the previous assessment: %d new observations, %d new endpoints with evidence, %d previously documented endpoints without current records.\n",
		incomparable:          "- The previous assessment had a different scope or project and cannot be compared directly.\n",
		markedFixed:           "Marked as fixed",
		confirmed:             "Confirmed",
		falsePositive:         "False positive",
		ignored:               "Ignored",
		pending:               "Pending",
		httpEvidence:          "\n**HTTP evidence `%s`** · Role `%s` · Source `%s` · `%s %s` → HTTP `%d` (%d ms, SHA-256 `%s`)\n",
		notes:                 "\nNotes: %s\n",
		truncated:             "\n[Body truncated at the storage limit]",
		reported:              "Reported",
		noIssue:               "No issue found",
		ruledOut:              "Ruled out",
		notApplicable:         "Not applicable",
		needsFollowUp:         "Needs follow-up",
		ledger:                "\n## Coverage ledger and gaps\n\n",
		totals:                "Coverage records: %d. Open gaps: %d. Gaps indicate missing records, evidence or justification.\n\n",
		outcomeCount:          "- %s: %d\n",
		record:                "Scope: %s\nRisk area: %s\nOutcome: %s",
		reference:             "\nEvidence reference: ",
		reason:                "\nExplanation: ",
		gaps:                  "\n### Open gaps\n",
		followUp:              "Follow-up required",
		missingRisk:           "No coverage record for the subgoal’s risk category",
		missingEvidence:       "No valid original receipt or observed fact",
		missingReason:         "Missing reason for exclusion or inapplicability",
		subgoal:               " · Subgoal ",
		scope:                 "\n## Assessment scope\n\n",
		collectionHidden:      "The selected asset collection is unavailable.\n\n",
		collection:            "Selected asset collection: %s (%s).\n\n",
		collectionUnavailable: "The selected asset collection %s is unavailable.\n\n",
		projectScope:          "The scope covers accessible project assets in the asset library, using the same records as conversations and batch tasks.\n\n",
		noProject:             "No project is linked. The objective and additional restrictions define the scope.\n\n",
		history:               "\n## Project observation history\n\nAccessible project assets confirmed by successful receipts: %d / %d. Unreviewed observation references remain unconfirmed.\n",
		coverage:              "\n## Assessment coverage\n\nAccessible linked assets: %d. With observations: %d. Without observations: %d.\n\nThese counts describe this assessment only. They do not measure scan coverage or establish completion.\n\n[View assets missing evidence](%s&observation=missing)\n",
		receiptUnavailable:    "\nEvidence unavailable. Reference %s does not identify an accessible receipt for this intent. The rest of the report is included.\n",
		receipt:               "\n**Receipt %s** · %s · %s\n\n[Open source step and receipt](%s)\n\nExecution record: %s\n\nSaved receipt excerpt (open the source session for the full execution history):\n",
		findings:              "\n## Linked findings and reviews\n\nOnly findings visible to this account are included. Registration alone does not confirm a finding. Review outcomes are listed separately.\n",
		findingsHidden:        "\nThis account lacks permission to view vulnerabilities. Details are omitted.\n",
		finding:               "\n### %d. %s\n\nVulnerability ID: %s · Severity: %s · Status: %s · Disposition: %s · Retest: %s\n\nSource intent: %s · %s\n\n[Finding and evidence in this assessment](%s)\n",
		target:                "Target",
		description:           "Description",
		preconditions:         "Preconditions",
		steps:                 "Steps to reproduce",
		proof:                 "Reproduction evidence",
		impact:                "Impact",
		recommendation:        "Remediation",
		retestNotes:           "Retest notes",
		retestHistory:         "Retest history",
		httpHeading:           "#### Linked original HTTP evidence",
		noReviews:             "\nNo independent review has been recorded.\n",
		review:                "Finding review",
		registration:          "Initial registration",
		inconclusive:          "Inconclusive",
		reviewDetails:         "\n#### %s · %s\n\nIntent: %s · Time: %s\n\n[View review step and original receipts](%s)\n",
		receiptError:          "Cannot read linked review receipt: %w",
		noFindings:            "\nNo linked findings are visible to this account. This does not establish that all assets are free of vulnerabilities.\n",
		separator:             "; ",
		noRetest:              "No retest recorded",
		unverified:            "Fix unconfirmed",
		checkEvidence:         "Evidence pending review",
		verified:              "Fix verified",
		missingRetestData:     "The fix cannot be verified. The retest lacks a verifiable successful receipt or evidence text. The rest of the report is included.",
		missingRetestSource:   "The fix cannot be verified. Source session %s lacks a verifiable successful receipt or evidence text. The rest of the report is included.",
	},
	deepassessment.LanguageRussian: {
		header:                "Дата создания: %s\n\n[Открыть оценку](%s)\n\n",
		unrestricted:          "Нет дополнительных ограничений",
		overview:              "# %s\n\nСтатус: %s\n\n## Цель\n%s\n\n## Область оценки\n%s\n\n## Критерии приёмки\n%s\n\n## Текущий вывод\n%s\n\n## Стратегия\n%s\n",
		activity:              "\n## Журнал выполнения\n\nТип: длительная оценка (статус указан выше)\n\nЦиклов планирования: %d\n\nВсего токенов: %d\n",
		guidance:              "\n## Указания пользователя\n",
		step:                  "\n## %s · %s [%s]\n\n%s\n\nЗависимости: %s\n\n%s\n\nСеанс выполнения: %s\n\nКвитанции доказательств: %s\n",
		priority:              "\nПриоритет: %d · Приостановлено пользователем: %t\n\n[Открыть исходное намерение и квитанции](%s)\n",
		stepGuidance:          "\n### Указания пользователя для этого намерения\n",
		fact:                  "\n## Факт %s · %s [%s]\n\n%s\n\nИсходное намерение: %s\n\nИсходные квитанции: %s\n",
		hasEvidence:           "Есть доказательства",
		missing:               "Нет доказательств",
		needsReview:           "Нужна ручная проверка",
		matrix:                "\n## Приёмка по критериям\n\nМатрица доказательств: с доказательствами — %d, без доказательств — %d, ожидают ручной проверки — %d. Обязательные критерии без доказательств не выполнены.\n",
		criterion:             "\n### Критерий %d · %s\n",
		criterionLink:         "\n[Открыть критерий в рабочей области](%s&criterion=%d)\n",
		graphLink:             "\n[Открыть локальный граф доказательств](%s&criterion=%d)\n",
		factLink:              "- [Факт %s](%s&graph_view=full&node_id=%s) · %s · %s\n",
		receiptLabel:          "Исходная квитанция",
		directReceipt:         "Прямая ссылка на квитанцию",
		reviewNote:            "\nПримечание к проверке\n",
		comparison:            "\n## Доказательства по конечным точкам и история оценок\n\nУчитываются явно связанные факты. Сравнение основано на последней доступной предыдущей оценке и сохранённых доказательствах текущей оценки. Новые наблюдения определяются по точному тексту сводок и содержанию фактов.\n",
		endpointCounts:        "- Конечные точки с наблюдениями: %d, ожидают ручной проверки: %d, без доказательств: %d. [Пробелы](%s%s&endpoint_state=missing)\n",
		observations:          "- Сохранено действительных наблюдений: %d. [История оценок](%s%s)\n",
		pendingCriterion:      "- [Критерий %d ожидает ручной проверки](%s&criterion=%d)\n",
		changes:               "- По сравнению с предыдущей оценкой: новых наблюдений — %d, новых конечных точек с доказательствами — %d, ранее отмеченных точек без текущих записей — %d.\n",
		incomparable:          "- Область или проект предыдущей оценки отличаются. Прямое сравнение невозможно.\n",
		markedFixed:           "Отмечено как исправленное",
		confirmed:             "Подтверждено",
		falsePositive:         "Ложное срабатывание",
		ignored:               "Проигнорировано",
		pending:               "Ожидает решения",
		httpEvidence:          "\n**Доказательство HTTP `%s`** · Назначение `%s` · Источник `%s` · `%s %s` → HTTP `%d` (%d мс, SHA-256 `%s`)\n",
		notes:                 "\nПримечания: %s\n",
		truncated:             "\n[Содержимое обрезано из-за ограничения объёма хранения]",
		reported:              "Зарегистрировано",
		noIssue:               "Проблем не обнаружено",
		ruledOut:              "Исключено",
		notApplicable:         "Неприменимо",
		needsFollowUp:         "Требуется уточнение",
		ledger:                "\n## Журнал покрытия и пробелы\n\n",
		totals:                "Записей о покрытии: %d. Пробелов: %d. Пробелы означают отсутствие записей, доказательств или обоснований.\n\n",
		outcomeCount:          "- %s: %d\n",
		record:                "Область проверки: %s\nОбласть риска: %s\nРезультат: %s",
		reference:             "\nСсылка на доказательство: ",
		reason:                "\nПояснение: ",
		gaps:                  "\n### Оставшиеся пробелы\n",
		followUp:              "Требуется уточнение",
		missingRisk:           "Нет записи о покрытии категории риска подцели",
		missingEvidence:       "Нет действительной исходной квитанции или наблюдаемого факта",
		missingReason:         "Нет обоснования исключения или неприменимости",
		subgoal:               " · Подцель ",
		scope:                 "\n## Область текущей оценки\n\n",
		collectionHidden:      "Выбранная коллекция активов недоступна.\n\n",
		collection:            "Выбранная коллекция активов: %s (%s).\n\n",
		collectionUnavailable: "Выбранная коллекция активов %s недоступна.\n\n",
		projectScope:          "Область включает доступные активы проекта из библиотеки. В диалогах и пакетных задачах используются те же записи.\n\n",
		noProject:             "Проект не привязан. Область определяется целью и дополнительными ограничениями.\n\n",
		history:               "\n## История наблюдений проекта\n\nСреди доступных активов проекта подтверждены успешными квитанциями: %d / %d. Непроверенные ссылки на наблюдения остаются неподтверждёнными.\n",
		coverage:              "\n## Покрытие оценки\n\nДоступно связанных активов: %d. С наблюдениями: %d. Без наблюдений: %d.\n\nПоказатели относятся только к текущей оценке. Они не отражают охват сканирования и не подтверждают достижение цели.\n\n[Активы без доказательств](%s&observation=missing)\n",
		receiptUnavailable:    "\nДоказательство недоступно. Ссылка %s не указывает на доступную квитанцию этого намерения. Остальные данные включены в отчёт.\n",
		receipt:               "\n**Квитанция %s** · %s · %s\n\n[Открыть исходный шаг и квитанцию](%s)\n\nЗапись выполнения: %s\n\nСохранённый фрагмент квитанции (полная история доступна в исходном сеансе):\n",
		findings:              "\n## Связанные уязвимости и проверки\n\nВключены только доступные этой учётной записи уязвимости. Регистрация сама по себе не подтверждает уязвимость. Результаты проверок указаны отдельно.\n",
		findingsHidden:        "\nУ этой учётной записи нет права чтения уязвимостей. Подробности не включены.\n",
		finding:               "\n### %d. %s\n\nID уязвимости: %s · Критичность: %s · Статус: %s · Решение: %s · Повторная проверка: %s\n\nИсходное намерение: %s · %s\n\n[Уязвимость и доказательства в оценке](%s)\n",
		target:                "Объект",
		description:           "Описание",
		preconditions:         "Предварительные условия",
		steps:                 "Шаги воспроизведения",
		proof:                 "Доказательства воспроизведения",
		impact:                "Последствия",
		recommendation:        "Рекомендации по исправлению",
		retestNotes:           "Примечания к повторной проверке",
		retestHistory:         "История повторных проверок",
		httpHeading:           "#### Связанные исходные доказательства HTTP",
		noReviews:             "\nНезависимая проверка пока не зарегистрирована.\n",
		review:                "Проверка результата",
		registration:          "Первичная регистрация",
		inconclusive:          "Не удалось подтвердить",
		reviewDetails:         "\n#### %s · %s\n\nНамерение: %s · Время: %s\n\n[Открыть шаг проверки и исходные квитанции](%s)\n",
		receiptError:          "Не удалось прочитать связанную квитанцию проверки: %w",
		noFindings:            "\nЭтой учётной записи не видны связанные уязвимости. Это не гарантирует отсутствие уязвимостей у всех активов.\n",
		separator:             "; ",
		noRetest:              "Повторная проверка не зарегистрирована",
		unverified:            "Исправление не подтверждено",
		checkEvidence:         "Доказательства требуют проверки",
		verified:              "Исправление проверено",
		missingRetestData:     "Исправление нельзя подтвердить. Запись повторной проверки не содержит проверяемой квитанции об успехе или текста доказательства. Остальные данные включены в отчёт.",
		missingRetestSource:   "Исправление нельзя подтвердить. В исходном сеансе %s нет проверяемой квитанции об успехе или текста доказательства. Остальные данные включены в отчёт.",
	},
	deepassessment.LanguageArabic: {
		header:                "تاريخ الإنشاء: %s\n\n[فتح هذا التقييم](%s)\n\n",
		unrestricted:          "لا توجد قيود إضافية",
		overview:              "# %s\n\nالحالة: %s\n\n## الهدف\n%s\n\n## النطاق\n%s\n\n## معايير القبول\n%s\n\n## الاستنتاج الحالي\n%s\n\n## الاستراتيجية\n%s\n",
		activity:              "\n## سجل النشاط\n\nالنوع: تقييم طويل الأمد (الحالة موضحة أعلاه)\n\nجولات التخطيط: %d\n\nإجمالي الرموز: %d\n",
		guidance:              "\n## توجيهات المستخدم\n",
		step:                  "\n## %s · %s [%s]\n\n%s\n\nالمتطلبات المسبقة: %s\n\n%s\n\nجلسة التنفيذ: %s\n\nإيصالات الأدلة: %s\n",
		priority:              "\nالأولوية: %d · إيقاف مؤقت من المستخدم: %t\n\n[فتح النية الأصلية والإيصالات](%s)\n",
		stepGuidance:          "\n### توجيهات المستخدم لهذه النية\n",
		fact:                  "\n## حقيقة %s · %s [%s]\n\n%s\n\nالنية الأصلية: %s\n\nالإيصالات الأصلية: %s\n",
		hasEvidence:           "توجد أدلة",
		missing:               "الأدلة مفقودة",
		needsReview:           "تتطلب مراجعة يدوية",
		matrix:                "\n## القبول حسب المعيار\n\nمصفوفة الأدلة: %d بأدلة، %d بلا أدلة، %d بانتظار المراجعة اليدوية. تبقى المعايير الإلزامية دون أدلة غير مكتملة.\n",
		criterion:             "\n### المعيار %d · %s\n",
		criterionLink:         "\n[عرض المعيار في مساحة العمل](%s&criterion=%d)\n",
		graphLink:             "\n[عرض رسم الأدلة المحلي](%s&criterion=%d)\n",
		factLink:              "- [حقيقة %s](%s&graph_view=full&node_id=%s) · %s · %s\n",
		receiptLabel:          "الإيصال الأصلي",
		directReceipt:         "إيصال مرتبط مباشرة",
		reviewNote:            "\nملاحظة المراجعة\n",
		comparison:            "\n## أدلة نقاط النهاية وسجل التقييمات\n\nيستند عدد نقاط النهاية إلى الحقائق المرتبطة صراحةً. تقارن الأدلة المحفوظة حاليًا بآخر تقييم سابق متاح. تُحدَّد الملاحظات الجديدة بمقارنة النص الأصلي لملخصات الحقائق ومحتواها.\n",
		endpointCounts:        "- نقاط نهاية ذات ملاحظات: %d، بانتظار المراجعة اليدوية: %d، بلا أدلة: %d. [فجوات نقاط النهاية](%s%s&endpoint_state=missing)\n",
		observations:          "- الملاحظات الصالحة المحفوظة: %d. [سجل التقييمات](%s%s)\n",
		pendingCriterion:      "- [المعيار %d بانتظار المراجعة اليدوية](%s&criterion=%d)\n",
		changes:               "- مقارنة بالتقييم السابق: %d ملاحظات جديدة، %d نقاط نهاية جديدة بأدلة، %d نقاط نهاية موثقة سابقًا بلا سجلات حالية.\n",
		incomparable:          "- يختلف نطاق التقييم السابق أو مشروعه، لذا تتعذر المقارنة المباشرة.\n",
		markedFixed:           "تم وضع علامة الإصلاح",
		confirmed:             "مؤكد",
		falsePositive:         "نتيجة إيجابية كاذبة",
		ignored:               "تم التجاهل",
		pending:               "بانتظار المعالجة",
		httpEvidence:          "\n**دليل HTTP `%s`** · الغرض `%s` · المصدر `%s` · `%s %s` → HTTP `%d` (%d مللي ثانية، SHA-256 `%s`)\n",
		notes:                 "\nملاحظات: %s\n",
		truncated:             "\n[اقتُطع المحتوى لبلوغه حد التخزين]",
		reported:              "تم الإبلاغ",
		noIssue:               "لم تُكتشف مشكلة",
		ruledOut:              "مستبعد",
		notApplicable:         "غير منطبق",
		needsFollowUp:         "يتطلب متابعة",
		ledger:                "\n## سجل التغطية والفجوات\n\n",
		totals:                "سجلات التغطية: %d. الفجوات المتبقية: %d. تشير الفجوات إلى نقص في السجلات أو الأدلة أو التبريرات.\n\n",
		outcomeCount:          "- %s: %d\n",
		record:                "نطاق الفحص: %s\nمجال المخاطر: %s\nالنتيجة: %s",
		reference:             "\nمرجع الدليل: ",
		reason:                "\nالتوضيح: ",
		gaps:                  "\n### الفجوات المتبقية\n",
		followUp:              "المتابعة مطلوبة",
		missingRisk:           "لا يوجد سجل تغطية لفئة مخاطر الهدف الفرعي",
		missingEvidence:       "لا يوجد إيصال أصلي صالح أو حقيقة مرصودة",
		missingReason:         "سبب الاستبعاد أو عدم الانطباق مفقود",
		subgoal:               " · الهدف الفرعي ",
		scope:                 "\n## نطاق التقييم الحالي\n\n",
		collectionHidden:      "مجموعة الأصول المحددة غير متاحة.\n\n",
		collection:            "مجموعة الأصول المحددة: %s (%s).\n\n",
		collectionUnavailable: "مجموعة الأصول المحددة %s غير متاحة.\n\n",
		projectScope:          "يشمل النطاق أصول المشروع المتاحة في مكتبة الأصول، بنفس السجلات المستخدمة في المحادثات والمهام الدفعية.\n\n",
		noProject:             "لا يوجد مشروع مرتبط. يحدّد الهدف والقيود الإضافية النطاق.\n\n",
		history:               "\n## سجل ملاحظات المشروع\n\nأصول المشروع المتاحة والمؤكدة بإيصالات ناجحة: %d / %d. تظل مراجع الملاحظات غير المراجعة غير مؤكدة.\n",
		coverage:              "\n## تغطية التقييم\n\nالأصول المرتبطة المتاحة: %d. بملاحظات: %d. دون ملاحظات: %d.\n\nتخص هذه الأعداد التقييم الحالي فقط ولا تقيس تغطية الفحص أو تثبت اكتمال الهدف.\n\n[عرض الأصول التي تفتقر إلى أدلة](%s&observation=missing)\n",
		receiptUnavailable:    "\nالدليل غير متاح. لا يشير المرجع %s إلى إيصال متاح لهذه النية. تم تضمين بقية التقرير.\n",
		receipt:               "\n**الإيصال %s** · %s · %s\n\n[فتح الخطوة الأصلية والإيصال](%s)\n\nسجل التنفيذ: %s\n\nمقتطف محفوظ من الإيصال (افتح الجلسة الأصلية لعرض سجل التنفيذ الكامل):\n",
		findings:              "\n## النتائج المرتبطة والمراجعات\n\nيتضمن التقرير النتائج المتاحة لهذا الحساب فقط. التسجيل وحده لا يؤكد النتيجة. تُعرض نتائج المراجعة بشكل منفصل.\n",
		findingsHidden:        "\nلا يملك هذا الحساب إذن عرض الثغرات. حُذفت التفاصيل من التقرير.\n",
		finding:               "\n### %d. %s\n\nمعرّف الثغرة: %s · الخطورة: %s · الحالة: %s · الإجراء: %s · إعادة الاختبار: %s\n\nالنية الأصلية: %s · %s\n\n[النتيجة والأدلة في هذا التقييم](%s)\n",
		target:                "الهدف",
		description:           "الوصف",
		preconditions:         "الشروط المسبقة",
		steps:                 "خطوات إعادة الإنتاج",
		proof:                 "أدلة إعادة الإنتاج",
		impact:                "التأثير",
		recommendation:        "توصيات المعالجة",
		retestNotes:           "ملاحظات إعادة الاختبار",
		retestHistory:         "سجل إعادة الاختبار",
		httpHeading:           "#### أدلة HTTP الأصلية المرتبطة",
		noReviews:             "\nلم تُسجّل مراجعة مستقلة بعد.\n",
		review:                "مراجعة النتيجة",
		registration:          "التسجيل الأولي",
		inconclusive:          "غير حاسم",
		reviewDetails:         "\n#### %s · %s\n\nالنية: %s · الوقت: %s\n\n[عرض خطوة المراجعة والإيصالات الأصلية](%s)\n",
		receiptError:          "تعذرت قراءة إيصال المراجعة المرتبط: %w",
		noFindings:            "\nلا تظهر نتائج مرتبطة لهذا الحساب. لا يثبت ذلك خلو جميع الأصول من الثغرات.\n",
		separator:             "، ",
		noRetest:              "لا يوجد سجل لإعادة الاختبار",
		unverified:            "لم يتم تأكيد الإصلاح",
		checkEvidence:         "الأدلة بانتظار المراجعة",
		verified:              "تم التحقق من الإصلاح",
		missingRetestData:     "تعذر التحقق من الإصلاح. يفتقر سجل إعادة الاختبار إلى إيصال نجاح قابل للتحقق أو نص الدليل. تم تضمين بقية التقرير.",
		missingRetestSource:   "تعذر التحقق من الإصلاح. تفتقر الجلسة الأصلية %s إلى إيصال نجاح قابل للتحقق أو نص الدليل. تم تضمين بقية التقرير.",
	},
}
