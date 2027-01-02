package builtin

// 内置工具名称常量
// 所有代码中使用内置工具名称的地方都应该使用这些常量，而不是硬编码字符串
const (
	// 漏洞管理工具
	ToolRecordVulnerability       = "record_vulnerability"
	ToolListVulnerabilities       = "list_vulnerabilities"
	ToolGetVulnerability          = "get_vulnerability"
	ToolUpdateVulnerabilityStatus = "update_vulnerability_status"
	ToolVerifyVulnerabilityReplay = "verify_vulnerability_replay"

	// 资产管理工具
	ToolCreateAsset       = "create_asset"
	ToolGetAsset          = "get_asset"
	ToolQueryAssets       = "query_assets"
	ToolUpdateAsset       = "update_asset"
	ToolDeleteAsset       = "delete_asset"
	ToolCompleteAssetScan = "complete_asset_scan"

	// 外部 ASM 统一适配工具（ARL / LunaFox / XingRin / ScopeSentry）及资产/漏洞入库联动
	ToolASMListResources         = "asm_list_resources"
	ToolASMTestConnection        = "asm_test_connection"
	ToolASMGetTaskProfile        = "asm_get_task_profile"
	ToolASMListTaskOptions       = "asm_list_task_options"
	ToolASMCreateTemplate        = "asm_create_template"
	ToolASMCreateTask            = "asm_create_task"
	ToolASMListTasks             = "asm_list_tasks"
	ToolASMGetTask               = "asm_get_task"
	ToolASMListAssets            = "asm_list_assets"
	ToolASMStopTask              = "asm_stop_task"
	ToolASMManageTask            = "asm_manage_task"
	ToolASMImportAssets          = "asm_import_assets"
	ToolASMImportVulnerabilities = "asm_import_vulnerabilities"

	// 项目范围与黑板（事实）工具
	ToolGetProjectScope      = "get_project_scope"
	ToolUpsertProjectFact    = "upsert_project_fact"
	ToolGetProjectFact       = "get_project_fact"
	ToolListProjectFacts     = "list_project_facts"
	ToolSearchProjectFacts   = "search_project_facts"
	ToolDeprecateProjectFact = "deprecate_project_fact"
	ToolRestoreProjectFact   = "restore_project_fact"
	ToolProjectCredentials   = "project_credentials"

	// 全局联网研究与 HTTP 证据库
	ToolWebSearch          = "web_search"
	ToolWebFetch           = "web_fetch"
	ToolHTTPRequest        = "http_request"
	ToolSearchHTTPEvidence = "search_http_evidence"
	ToolReadHTTPEvidence   = "read_http_evidence"
	ToolBindHTTPEvidence   = "bind_http_evidence"

	// 知识库工具
	ToolListKnowledgeRiskTypes = "list_knowledge_risk_types"
	ToolListKnowledgeItems     = "list_knowledge_items"
	ToolGetKnowledgeItem       = "get_knowledge_item"
	ToolSearchKnowledgeBase    = "search_knowledge_base"
	ToolLookupSecurityTaxonomy = "lookup_security_taxonomy"

	// 视觉分析（本地图片 → VL 模型 → 文本摘要）
	ToolAnalyzeImage = "analyze_image"

	// 长耗时工具执行控制（后台 execution 查询/等待/取消）
	ToolGetToolExecution    = "get_tool_execution"
	ToolWaitToolExecution   = "wait_tool_execution"
	ToolCancelToolExecution = "cancel_tool_execution"

	// WebShell 助手工具（AI 在 WebShell 管理 - AI 助手 中使用）
	ToolWebshellExec      = "webshell_exec"
	ToolWebshellFileList  = "webshell_file_list"
	ToolWebshellFileRead  = "webshell_file_read"
	ToolWebshellFileWrite = "webshell_file_write"

	// WebShell 连接管理工具（用于通过 MCP 管理 webshell 连接）
	ToolManageWebshellList   = "manage_webshell_list"
	ToolManageWebshellAdd    = "manage_webshell_add"
	ToolManageWebshellUpdate = "manage_webshell_update"
	ToolManageWebshellDelete = "manage_webshell_delete"
	ToolManageWebshellTest   = "manage_webshell_test"

	// 批量任务队列（与 Web 端批量任务一致，供模型创建/启停/查询队列）
	ToolBatchTaskList            = "batch_task_list"
	ToolBatchTaskGet             = "batch_task_get"
	ToolBatchTaskCreate          = "batch_task_create"
	ToolBatchTaskStart           = "batch_task_start"
	ToolBatchTaskRerun           = "batch_task_rerun"
	ToolBatchTaskPause           = "batch_task_pause"
	ToolBatchTaskDelete          = "batch_task_delete"
	ToolBatchTaskUpdateMetadata  = "batch_task_update_metadata"
	ToolBatchTaskUpdateSchedule  = "batch_task_update_schedule"
	ToolBatchTaskScheduleEnabled = "batch_task_schedule_enabled"
	ToolBatchTaskAdd             = "batch_task_add_task"
	ToolBatchTaskUpdate          = "batch_task_update_task"
	ToolBatchTaskRemove          = "batch_task_remove_task"

	// 深度测评协同与复盘工具（主对话与 MCP 编排）
	ToolDeepAssessmentList   = "deep_assessment_list"
	ToolDeepAssessmentReview = "deep_assessment_review"
	ToolDeepAssessmentCreate = "deep_assessment_create"
	ToolDeepAssessmentSteer  = "deep_assessment_steer"

	// 全局统一任务调度中枢（指挥官派单、进度观察、工作流与遥控）
	ToolTaskDispatch = "task_dispatch"
	ToolTaskStatus   = "task_status"
	ToolTaskSteer    = "task_steer"
	ToolWorkflowList = "workflow_list"
	ToolWorkflowRun  = "workflow_run"

	// C2 工具集（合并同类项，8 个统一工具）
	ToolC2Listener   = "c2_listener"    // 监听器管理（create/start/stop/list/get/update/delete）
	ToolC2Session    = "c2_session"     // 会话管理（list/get/set_sleep/kill/delete）
	ToolC2Task       = "c2_task"        // 任务下发（统一 task_type 参数）
	ToolC2TaskManage = "c2_task_manage" // 任务管理（get_result/wait/list/cancel）
	ToolC2Payload    = "c2_payload"     // Payload 生成（oneliner/build）
	ToolC2Event      = "c2_event"       // 事件查询
	ToolC2Profile    = "c2_profile"     // Malleable Profile 管理（list/get/create/update/delete）
	ToolC2File       = "c2_file"        // 文件管理（list/get_result）

	// 原生 Go 确定性协议与注入验证套件（支持凭据盲复用与双发基线降噪）
	ToolVerifySQLi        = "verify_sqli"
	ToolVerifyTiming      = "verify_timing"
	ToolRaceHTTP          = "race_http"
	ToolAuthMatrix        = "auth_matrix"
	ToolDiffIdentity      = "diff_identity"
	ToolParamMine         = "param_mine"
	ToolProbeBodyContract = "probe_body_contract"
	ToolBatchProbe        = "batch_probe"
	ToolVerifyGraphQL     = "verify_graphql"
	ToolVerifyJWTOIDC     = "verify_jwt_oidc"
	ToolDesyncProbe       = "desync_probe"
	ToolWAFDifferential   = "waf_differential"

	// 内置多协议 OOB 回调、RAM-Only 浏览器会话库与流量被动智能
	ToolOOBProbe         = "oob_probe"
	ToolOOBCheck         = "oob_check"
	ToolBrowserSessions  = "browser_sessions"
	ToolListTrafficLeads = "list_traffic_leads"

	// 利用链深度阶梯与 >=3 变体阻断收口门禁
	ToolExploitChainOpen    = "exploit_chain_open"
	ToolExploitChainAttempt = "exploit_chain_attempt"
	ToolExploitChainClose   = "exploit_chain_close"
	ToolExploitChainList    = "exploit_chain_list"

	// 纯 Go 离线静态分析图引擎（代码审计 / AD 域渗透 / 云与 K8s IAM / 二进制 / Android APK）
	ToolCodeSearchSymbols    = "code_search_symbols"
	ToolCodeCallers          = "code_callers"
	ToolCodeCallees          = "code_callees"
	ToolCodeRouteHandler     = "code_route_handler"
	ToolCodeTaintPaths       = "code_taint_paths"
	ToolIngestADSurface      = "ingest_ad_surface"
	ToolADAttackPaths        = "ad_attack_paths"
	ToolIngestCloudSurface   = "ingest_cloud_surface"
	ToolCloudAttackPaths     = "cloud_attack_paths"
	ToolIngestBinarySurface  = "ingest_binary_surface"
	ToolIngestAndroidSurface = "ingest_android_surface"

	// 紫队防御效能遥测关联与 CVE 驱动防御验证
	ToolCorrelateDefenseTelemetry = "correlate_defense_telemetry"
	ToolValidateCVEControl        = "validate_cve_control"
)

var allBuiltinTools = []string{
	ToolRecordVulnerability,
	ToolListVulnerabilities,
	ToolGetVulnerability,
	ToolUpdateVulnerabilityStatus,
	ToolVerifyVulnerabilityReplay,
	ToolCreateAsset,
	ToolGetAsset,
	ToolQueryAssets,
	ToolUpdateAsset,
	ToolDeleteAsset,
	ToolCompleteAssetScan,
	ToolASMListResources,
	ToolASMTestConnection,
	ToolASMGetTaskProfile,
	ToolASMListTaskOptions,
	ToolASMCreateTemplate,
	ToolASMCreateTask,
	ToolASMListTasks,
	ToolASMGetTask,
	ToolASMListAssets,
	ToolASMStopTask,
	ToolASMManageTask,
	ToolASMImportAssets,
	ToolASMImportVulnerabilities,
	ToolGetProjectScope,
	ToolUpsertProjectFact,
	ToolGetProjectFact,
	ToolListProjectFacts,
	ToolSearchProjectFacts,
	ToolDeprecateProjectFact,
	ToolRestoreProjectFact,
	ToolProjectCredentials,
	ToolListKnowledgeRiskTypes,
	ToolListKnowledgeItems,
	ToolGetKnowledgeItem,
	ToolSearchKnowledgeBase,
	ToolLookupSecurityTaxonomy,
	ToolAnalyzeImage,
	ToolWebSearch,
	ToolWebFetch,
	ToolHTTPRequest,
	ToolSearchHTTPEvidence,
	ToolReadHTTPEvidence,
	ToolBindHTTPEvidence,
	ToolGetToolExecution,
	ToolWaitToolExecution,
	ToolCancelToolExecution,
	ToolWebshellExec,
	ToolWebshellFileList,
	ToolWebshellFileRead,
	ToolWebshellFileWrite,
	ToolManageWebshellList,
	ToolManageWebshellAdd,
	ToolManageWebshellUpdate,
	ToolManageWebshellDelete,
	ToolManageWebshellTest,
	ToolBatchTaskList,
	ToolBatchTaskGet,
	ToolBatchTaskCreate,
	ToolBatchTaskStart,
	ToolBatchTaskRerun,
	ToolBatchTaskPause,
	ToolBatchTaskDelete,
	ToolBatchTaskUpdateMetadata,
	ToolBatchTaskUpdateSchedule,
	ToolBatchTaskScheduleEnabled,
	ToolBatchTaskAdd,
	ToolBatchTaskUpdate,
	ToolBatchTaskRemove,
	ToolDeepAssessmentList,
	ToolDeepAssessmentReview,
	ToolDeepAssessmentCreate,
	ToolDeepAssessmentSteer,
	ToolTaskDispatch,
	ToolTaskStatus,
	ToolTaskSteer,
	ToolWorkflowList,
	ToolWorkflowRun,
	ToolC2Listener,
	ToolC2Session,
	ToolC2Task,
	ToolC2TaskManage,
	ToolC2Payload,
	ToolC2Event,
	ToolC2Profile,
	ToolC2File,
	ToolVerifySQLi,
	ToolVerifyTiming,
	ToolRaceHTTP,
	ToolAuthMatrix,
	ToolDiffIdentity,
	ToolParamMine,
	ToolProbeBodyContract,
	ToolBatchProbe,
	ToolVerifyGraphQL,
	ToolVerifyJWTOIDC,
	ToolDesyncProbe,
	ToolWAFDifferential,
	ToolOOBProbe,
	ToolOOBCheck,
	ToolBrowserSessions,
	ToolListTrafficLeads,
	ToolExploitChainOpen,
	ToolExploitChainAttempt,
	ToolExploitChainClose,
	ToolExploitChainList,
	ToolCodeSearchSymbols,
	ToolCodeCallers,
	ToolCodeCallees,
	ToolCodeRouteHandler,
	ToolCodeTaintPaths,
	ToolIngestADSurface,
	ToolADAttackPaths,
	ToolIngestCloudSurface,
	ToolCloudAttackPaths,
	ToolIngestBinarySurface,
	ToolIngestAndroidSurface,
	ToolCorrelateDefenseTelemetry,
	ToolValidateCVEControl,
}

var builtinToolSet = func() map[string]bool {
	m := make(map[string]bool, len(allBuiltinTools))
	for _, t := range allBuiltinTools {
		m[t] = true
	}
	return m
}()

// IsBuiltinTool 检查工具名称是否是内置工具
func IsBuiltinTool(toolName string) bool {
	return builtinToolSet[toolName]
}

// GetAllBuiltinTools 返回所有内置工具名称列表（副本）
func GetAllBuiltinTools() []string {
	out := make([]string, len(allBuiltinTools))
	copy(out, allBuiltinTools)
	return out
}

// GetCoreBuiltinTools 返回开启 tool_search 时默认常驻可见的高频核心内置工具集合；
// 其余低频专项套件（ASM / C2 / WebShell / Batch / 确定性验证器 / 离线图引擎 / 紫队）
// 由 Pi 原生 tool_search 按需发现解锁，单轮可节省 45+ KB Schema Token。
func GetCoreBuiltinTools() []string {
	return []string{
		ToolGetProjectScope,
		ToolQueryAssets,
		ToolCreateAsset,
		ToolListVulnerabilities,
		ToolGetVulnerability,
		ToolRecordVulnerability,
		ToolVerifyVulnerabilityReplay,
		ToolUpsertProjectFact,
		ToolListProjectFacts,
		ToolSearchProjectFacts,
		ToolProjectCredentials,
		ToolHTTPRequest,
		ToolSearchHTTPEvidence,
		ToolReadHTTPEvidence,
		ToolBindHTTPEvidence,
		ToolListTrafficLeads,
		ToolOOBProbe,
		ToolOOBCheck,
		ToolSearchKnowledgeBase,
		ToolLookupSecurityTaxonomy,
		ToolWebSearch,
		ToolAnalyzeImage,
		ToolGetToolExecution,
		ToolWaitToolExecution,
	}
}

// GetDispatchModeAllowedTools 返回「指挥官派单模式（dispatch）」代码级允许暴露的全部工具集合。
// 任何主动扫描、Shell/本地文件执行、直接渗透发包工具均在此白名单之外，由运行时硬性剥离。
func GetDispatchModeAllowedTools() map[string]bool {
	list := []string{
		// 只读上下文、范围、资产、漏洞、证据与知识检索
		ToolGetProjectScope,
		ToolQueryAssets,
		ToolGetAsset,
		ToolListVulnerabilities,
		ToolGetVulnerability,
		ToolSearchHTTPEvidence,
		ToolReadHTTPEvidence,
		ToolListTrafficLeads,
		ToolBrowserSessions,
		ToolGetProjectFact,
		ToolListProjectFacts,
		ToolSearchProjectFacts,
		ToolListKnowledgeRiskTypes,
		ToolListKnowledgeItems,
		ToolGetKnowledgeItem,
		ToolSearchKnowledgeBase,
		ToolLookupSecurityTaxonomy,
		ToolWebSearch,
		ToolAnalyzeImage,
		ToolCorrelateDefenseTelemetry,
		// 全局统一任务调度中枢与四大任务引擎管理
		ToolTaskDispatch,
		ToolTaskStatus,
		ToolTaskSteer,
		ToolDeepAssessmentList,
		ToolDeepAssessmentReview,
		ToolDeepAssessmentCreate,
		ToolDeepAssessmentSteer,
		ToolBatchTaskList,
		ToolBatchTaskGet,
		ToolBatchTaskCreate,
		ToolBatchTaskStart,
		ToolBatchTaskRerun,
		ToolBatchTaskPause,
		ToolBatchTaskUpdateMetadata,
		ToolBatchTaskUpdateSchedule,
		ToolBatchTaskScheduleEnabled,
		ToolBatchTaskAdd,
		ToolBatchTaskUpdate,
		ToolWorkflowList,
		ToolWorkflowRun,
		ToolASMListResources,
		ToolASMGetTaskProfile,
		ToolASMListTaskOptions,
		ToolASMCreateTask,
		ToolASMListTasks,
		ToolASMGetTask,
		ToolASMListAssets,
		ToolASMStopTask,
		ToolASMImportAssets,
		ToolASMImportVulnerabilities,
	}
	m := make(map[string]bool, len(list))
	for _, name := range list {
		m[name] = true
	}
	return m
}
