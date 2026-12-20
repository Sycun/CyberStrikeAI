package app

import (
	"context"
	"fmt"
	"strings"

	"cyberstrike-ai/internal/asm"
	"cyberstrike-ai/internal/authctx"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"

	"go.uber.org/zap"
)

const asmAgentContinuationMCPGuidance = "Every ASM resource already has an Agent continuation policy configured by the user on the ASM scan page; the agent_continuation returned by asm_list_resources is the currently effective setting. After the Agent/MCP dispatches a task, the system tracks the scan in the background and, once results and screenshots are localized, resumes the source conversation according to that policy. If the user actively stops the source conversation, the system permanently cancels any not-yet-triggered ASM continuation for that conversation; do not restart the Agent. After a task is created successfully, do not call sleep to wait, and do not poll task status in a loop to wait for completion; only when the user explicitly requests an immediate progress view should you perform a single bounded status query."

func registerASMTools(server *mcp.Server, service *asm.Service, db *database.DB, logger *zap.Logger) {
	if server == nil || service == nil {
		return
	}

	register := func(tool mcp.Tool, run func(context.Context, map[string]interface{}) (interface{}, error)) {
		server.RegisterTool(tool, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
			value, err := run(ctx, args)
			if err != nil {
				if logger != nil {
					logger.Warn("ASM MCP tool call failed", zap.String("tool", tool.Name), zap.Error(err))
				}
				return textResult("Error: "+err.Error(), true), nil
			}
			return textResult(asm.MarshalResult(value), false), nil
		})
	}

	register(mcp.Tool{
		Name: builtin.ToolASMListResources, ShortDescription: "List available ASM connections and Agent continuation settings",
		Description: "List currently enabled ASM resources with masked credentials, including their type, connection status, capabilities, and Agent continuation settings. Call this tool to choose resource_id before dispatching an ASM task." + asmAgentContinuationMCPGuidance,
		InputSchema: map[string]interface{}{"type": "object", "properties": map[string]interface{}{}},
	}, func(_ context.Context, _ map[string]interface{}) (interface{}, error) {
		return service.ListResources(true)
	})

	resourceSchema := func(extra map[string]interface{}, required ...string) map[string]interface{} {
		properties := map[string]interface{}{"resource_id": map[string]interface{}{"type": "string", "description": "ASM resource ID returned by asm_list_resources"}}
		for key, value := range extra {
			properties[key] = value
		}
		allRequired := append([]string{"resource_id"}, required...)
		return map[string]interface{}{"type": "object", "properties": properties, "required": allRequired}
	}

	register(mcp.Tool{
		Name: builtin.ToolASMTestConnection, ShortDescription: "Test ASM connection",
		Description: "Verify whether the specified ASM address and credentials are usable and update the resource connection status. Does not create a scan task.",
		InputSchema: resourceSchema(nil),
	}, func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
		return service.TestConnection(ctx, asmStringArg(args, "resource_id"))
	})

	register(mcp.Tool{
		Name: builtin.ToolASMGetTaskProfile, ShortDescription: "Read ASM task creation configuration",
		Description: "Read the pinned version, task modes, available fields, enums, defaults, dependencies, and dynamic option categories of the specified ASM. Call this tool before creating a task to avoid passing invalid fields to the wrong platform.",
		InputSchema: resourceSchema(nil),
	}, func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
		return service.GetTaskProfile(ctx, asmStringArg(args, "resource_id"))
	})

	register(mcp.Tool{
		Name: builtin.ToolASMListTaskOptions, ShortDescription: "Query ASM dynamic task options",
		Description: "Query real-time platform policies, engines, wordlists, port wordlists, nodes, templates, plugins, POCs, or weak-password plugins by category; ARL uses pocs and brute_plugins to distinguish the two plugin types. kind=template_presets returns CyberStrikeAI built-in presets for quick discovery, information collection, vulnerability assessment, and full scan; each provider_config is the exact configuration for the current resource platform, and mcp_usage gives creation and dispatch parameters, which the Agent should compare before choosing preset_id. kind also accepts all to batch-query all list-type categories by current pagination; ARL policy_detail and ScopeSentry template_detail require id to query the specific upstream template settings individually. The capability_summary returned by ScopeSentry details is the basis for actual ports/capabilities; verification_token must be passed to asm_create_task. Do not infer \"full capability\" or \"all ports\" from template names alone.",
		InputSchema: resourceSchema(map[string]interface{}{
			"kind":      map[string]interface{}{"type": "string", "description": "Dynamic option category; passing all queries one page for each list-type category according to page/page_size"},
			"query":     map[string]interface{}{"type": "string", "description": "Name or keyword filter"},
			"id":        map[string]interface{}{"type": "string", "description": "Upstream ID used when querying details"},
			"page":      map[string]interface{}{"type": "integer", "minimum": 1},
			"page_size": map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 100},
		}, "kind"),
	}, func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
		return service.ListTaskOptions(ctx, asmStringArg(args, "resource_id"), asm.TaskOptionFilter{
			Kind: asmStringArg(args, "kind"), Query: asmStringArg(args, "query"), ID: asmStringArg(args, "id"),
			Page: asmIntArg(args, "page"), PageSize: asmIntArg(args, "page_size"),
		})
	})

	register(mcp.Tool{
		Name: builtin.ToolASMCreateTemplate, ShortDescription: "Create ASM scan template or policy",
		Description: "Create a scan policy on the ARL upstream or a scan template on the ScopeSentry upstream. Before custom creation you must call asm_get_task_profile and strictly use the template_create_options returned by the current provider; ARL must not use ScopeSentry's ports, concurrency, enabled_capabilities, or poc_ids, and should instead use port_scan_type/port_custom, port_parallelism, native capability toggles, and poc_selection/brute_selection. It is recommended to first call asm_list_task_options(kind=template_presets) to get the four built-in presets and then pass only preset_id; built-in presets are fixed, auditable, and repeatedly calibratable, and options must not be overridden at the same time. ARL vulnerability assessment selects all installed POCs in real time; full scan also selects all installed weak-password plugins, and repeated calls fix configuration drift of old policies with the same name. ScopeSentry custom templates use only available_template_capabilities; plugins that are installed but not enabled in the base template are automatically added, and arbitrary plugin command lines are still not accepted. If the upstream rejects a field, you must re-read the profile and correct the field; do not silently downgrade by removing options requested by the user. On success, template_id is returned uniformly; ARL returns effective_policy and template_verified, while ScopeSentry returns capability_summary and verification_token. XingRin currently has no native template creation capability.",
		InputSchema: resourceSchema(map[string]interface{}{
			"preset_id": map[string]interface{}{
				"type": "string", "enum": []string{"quick_discovery", "information_collection", "vulnerability_assessment", "full_scan"},
				"description": "Built-in scan preset; when used, name may be omitted and options/base_template_id must not be passed at the same time",
			},
			"name":             map[string]interface{}{"type": "string", "minLength": 1, "maxLength": 150, "description": "Required for custom ARL policy or ScopeSentry template; must be omitted when using preset_id"},
			"base_template_id": map[string]interface{}{"type": "string", "description": "ScopeSentry only: base template ID returned by templates; leave empty to clone default. Must not be passed for ARL"},
			"options": map[string]interface{}{
				"type": "object", "additionalProperties": false,
				"description": "Controlled union of platform-native template fields; pass only fields supported by the current ASM according to asm_get_task_profile.template_create_options",
				"properties": map[string]interface{}{
					"enabled_capabilities": map[string]interface{}{
						"type": "array", "description": "ScopeSentry only: enable specified capabilities; ARL must use native boolean fields such as domain_brute, port_scan, service_detection, site_identify instead",
						"items": map[string]interface{}{"type": "string", "enum": []string{
							"subdomain_discovery", "subdomain_takeover", "port_scan", "service_fingerprint", "site_identify",
							"site_capture", "tls_probe", "url_scan", "web_crawler", "sensitive_scan", "directory_scan",
							"vulnerability_scan", "passive_scan", "asset_handle",
						}}, "uniqueItems": true,
					},
					"ports":        map[string]interface{}{"type": "string", "description": "ScopeSentry only: port expression, e.g. 1-65535. ARL must use port_scan_type=custom and port_custom"},
					"concurrency":  map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 200, "description": "ScopeSentry only: port scan concurrency. ARL must use port_parallelism"},
					"site_capture": map[string]interface{}{"type": "boolean", "description": "ARL/ScopeSentry: whether to capture site screenshots"},
					"tls_probe":    map[string]interface{}{"type": "boolean", "description": "ScopeSentry only: whether to run TLS probing; the corresponding ARL capability is controlled by ssl_cert"},
					"poc_ids":      map[string]interface{}{"type": "array", "description": "ScopeSentry only: upstream POC IDs to use; ARL uses poc_selection=all to select all installed POCs", "maxItems": 500, "items": map[string]interface{}{"type": "string", "maxLength": 200}},

					"domain_brute":           map[string]interface{}{"type": "boolean", "description": "ARL only: enable subdomain brute force"},
					"domain_brute_type":      map[string]interface{}{"type": "string", "enum": []string{"test", "big"}, "description": "ARL only: subdomain dictionary level"},
					"alt_dns":                map[string]interface{}{"type": "boolean", "description": "ARL only: smart DNS dictionary generation"},
					"arl_search":             map[string]interface{}{"type": "boolean", "description": "ARL only: ARL historical query"},
					"dns_query_plugin":       map[string]interface{}{"type": "boolean", "description": "ARL only: domain query plugin"},
					"port_scan":              map[string]interface{}{"type": "boolean", "description": "ARL only: enable port scan"},
					"port_scan_type":         map[string]interface{}{"type": "string", "enum": []string{"test", "top100", "top1000", "all", "custom"}, "description": "ARL only: port range tier; when specifying ports use custom and fill port_custom"},
					"port_custom":            map[string]interface{}{"type": "string", "maxLength": 500, "description": "ARL only: custom port expression, allowing only digits, commas, hyphens, and whitespace"},
					"exclude_ports":          map[string]interface{}{"type": "string", "maxLength": 500, "description": "ARL only: excluded port expression"},
					"host_timeout_type":      map[string]interface{}{"type": "string", "enum": []string{"default", "custom"}, "description": "ARL only: host timeout mode"},
					"host_timeout":           map[string]interface{}{"type": "integer", "minimum": 60, "maximum": 7200, "description": "ARL only: host timeout seconds"},
					"port_parallelism":       map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 512, "description": "ARL only: port scan concurrency"},
					"port_min_rate":          map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 10000, "description": "ARL only: minimum port scan packet rate"},
					"service_detection":      map[string]interface{}{"type": "boolean", "description": "ARL only: service detection"},
					"os_detection":           map[string]interface{}{"type": "boolean", "description": "ARL only: OS detection"},
					"ssl_cert":               map[string]interface{}{"type": "boolean", "description": "ARL only: SSL certificate retrieval"},
					"skip_scan_cdn_ip":       map[string]interface{}{"type": "boolean", "description": "ARL only: skip CDN IPs"},
					"site_identify":          map[string]interface{}{"type": "boolean", "description": "ARL only: site identification"},
					"search_engines":         map[string]interface{}{"type": "boolean", "description": "ARL only: search engine queries"},
					"site_spider":            map[string]interface{}{"type": "boolean", "description": "ARL only: site spider"},
					"nuclei_scan":            map[string]interface{}{"type": "boolean", "description": "ARL only: nuclei calls"},
					"web_info_hunter":        map[string]interface{}{"type": "boolean", "description": "ARL only: WIH calls"},
					"file_leak":              map[string]interface{}{"type": "boolean", "description": "ARL only: file leak detection"},
					"npoc_service_detection": map[string]interface{}{"type": "boolean", "description": "ARL only: NPoC service detection"},
					"scope_id":               map[string]interface{}{"type": "string", "description": "ARL only: associated asset scope ID"},
					"poc_selection":          map[string]interface{}{"type": "string", "enum": []string{"none", "all"}, "description": "ARL only: whether to select all installed POCs"},
					"brute_selection":        map[string]interface{}{"type": "string", "enum": []string{"none", "all"}, "description": "ARL only: whether to select all installed weak-password plugins"},
				},
			},
		}),
	}, func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
		options, _ := args["options"].(map[string]interface{})
		return service.CreateTemplate(ctx, asmStringArg(args, "resource_id"), asm.TemplateRequest{
			Name: asmStringArg(args, "name"), PresetID: asmStringArg(args, "preset_id"), BaseTemplateID: asmStringArg(args, "base_template_id"), Options: options,
		})
	})

	optionProperties := map[string]interface{}{}
	for _, name := range []string{"domain_brute", "port_scan", "service_detection", "service_brute", "os_detection", "site_identify", "site_capture", "file_leak", "search_engines", "site_spider", "arl_search", "alt_dns", "ssl_cert", "dns_query_plugin", "skip_scan_cdn_ip", "nuclei_scan", "findvhost", "web_info_hunter"} {
		optionProperties[name] = map[string]interface{}{"type": "boolean"}
	}
	for _, name := range []string{
		"subdomain_discovery", "subdomain_bruteforce", "subdomain_permutation", "subdomain_resolve", "port_scan_passive",
		"directory_scan", "url_fetch", "dalfox_scan", "all_nodes", "scheduled", "tls_probe",
	} {
		optionProperties[name] = map[string]interface{}{"type": "boolean"}
	}
	optionProperties["task_mode"] = map[string]interface{}{"type": "string", "enum": []string{"direct", "policy"}, "description": "ARL dispatch mode: direct=custom scan directly, policy=use an existing ARL policy template"}
	optionProperties["policy_id"] = map[string]interface{}{"type": "string", "description": "Required in ARL policy mode; policy template ID returned by asm_list_task_options(kind=policies)"}
	optionProperties["task_tag"] = map[string]interface{}{
		"type": "string", "enum": []string{"task", "risk_cruising"},
		"description": "Available only in ARL policy mode; must not be passed in direct mode",
	}
	optionProperties["result_set_id"] = map[string]interface{}{
		"type": "string", "description": "Available only in ARL policy risk cruising mode; must not be passed in direct mode",
	}
	optionProperties["domain_brute_type"] = map[string]interface{}{"type": "string", "enum": []string{"test", "big"}}
	optionProperties["port_scan_type"] = map[string]interface{}{"type": "string", "enum": []string{"test", "top100", "top1000", "all"}}
	optionProperties["engine_ids"] = map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "integer"}, "maxItems": 20}
	for _, name := range []string{"subdomain_wordlist", "directory_wordlist", "nuclei_severity", "nuclei_tags", "template_id", "ignore", "duplicates", "target_source", "cycle_type", "source_search"} {
		optionProperties[name] = map[string]interface{}{"type": "string"}
	}
	optionProperties["duplicates"] = map[string]interface{}{"type": "string", "enum": []string{"None", "subdomain"}}
	optionProperties["target_source"] = map[string]interface{}{"type": "string", "enum": []string{"general", "project", "asset", "RootDomain", "subdomain"}}
	optionProperties["cycle_type"] = map[string]interface{}{"type": "string", "enum": []string{"daily", "ndays", "nhours", "weekly", "monthly"}}
	for _, name := range []string{"fingerprint_libraries", "screenshot_sources", "nuclei_template_repos", "node_names", "project_ids"} {
		optionProperties[name] = map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}}
	}
	optionProperties["template_verification_token"] = map[string]interface{}{"type": "string", "description": "verification_token returned by ScopeSentry template_detail; required when using template_id"}
	optionProperties["required_port_scope"] = map[string]interface{}{"type": "string", "enum": []string{"all", "top1000", "top100", "custom"}, "description": "ScopeSentry template port scope assertion; must pass all when the user requests all ports"}
	optionProperties["required_capabilities"] = map[string]interface{}{
		"type": "array", "description": "Capabilities explicitly requested by the user for ScopeSentry; should come from asm_get_task_profile.available_template_capabilities and are validated item by item against upstream template details before creation",
		"items": map[string]interface{}{"type": "string", "enum": []string{
			"subdomain_discovery", "subdomain_takeover", "port_scan", "service_fingerprint", "site_identify",
			"site_capture", "tls_probe", "url_scan", "web_crawler", "sensitive_scan", "directory_scan",
			"vulnerability_scan", "passive_scan", "asset_handle",
		}},
	}
	optionProperties["ports"] = map[string]interface{}{"type": "string", "description": "Comma-separated ports or port ranges used when supported by the adapter"}
	for _, name := range []string{"top_ports", "directory_concurrency", "request_timeout", "crawl_depth", "hour", "minute", "day", "week"} {
		optionProperties[name] = map[string]interface{}{"type": "integer"}
	}
	optionProperties["hour"] = map[string]interface{}{"type": "integer", "minimum": 0, "maximum": 23}
	optionProperties["minute"] = map[string]interface{}{"type": "integer", "minimum": 0, "maximum": 59}
	optionProperties["day"] = map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 31}
	optionProperties["week"] = map[string]interface{}{"type": "integer", "minimum": 0, "maximum": 6}
	optionProperties["source_limit"] = map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 100000}
	optionProperties["source_filter"] = map[string]interface{}{"type": "object", "additionalProperties": map[string]interface{}{"type": "array"}}
	optionProperties["rate_limit"] = map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 1000}
	optionProperties["concurrency"] = map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 200}

	register(mcp.Tool{
		Name: builtin.ToolASMCreateTask, ShortDescription: "Dispatch a scan task to ASM; the system uses resource continuation settings for a background wait; do not sleep or poll in a loop",
		Description: "Create an asset discovery task on the specified ASM. Call only when the user explicitly authorizes the target and requests a scan; if the current conversation is bound to a project, the target must satisfy the project test scope and exclusion boundaries. First call asm_get_task_profile, then query the required real-time options." + asmAgentContinuationMCPGuidance + "The agent_continuation in a successful response explains whether this task is bound, the current policy, and how to wait for results. ARL supports task_mode=direct for a direct custom scan, or task_mode=policy with a policy_id obtained in real time from policies to use a policy template; the two modes must not mix configurations. For multiple targets, XingRin returns multiple remote subtasks; the history_records, local_task_ids, and remote_task_ids in a successful response are the complete persisted list, and local_task_id is retained only for compatibility with old callers. When using template_id with ScopeSentry, you must first query template_detail separately and pass back template_verification_token; pass required_port_scope=all when the user requests all ports, and write each requested capability into required_capabilities. MCP validates before creating on the upstream, and effective_template in the successful response is the final configuration basis; do not claim \"full capability\" based solely on the task name or template name.",
		InputSchema: resourceSchema(map[string]interface{}{
			"name":    map[string]interface{}{"type": "string", "description": "Task name"},
			"target":  map[string]interface{}{"type": "string", "description": "Authorized domain, IP, or CIDR; pass multiple targets in the space/newline format supported by the ASM"},
			"options": map[string]interface{}{"type": "object", "properties": optionProperties, "additionalProperties": false},
		}, "target"),
	}, func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
		target := asmStringArg(args, "target")
		projectID := ""
		if db != nil {
			boundProjectID, scoped, scopeErr := agentAssetProjectScope(db, ctx)
			if scopeErr != nil {
				return nil, scopeErr
			}
			if scoped {
				projectID = boundProjectID
				if err := asm.ValidateProjectTargetScope(db, projectID, target); err != nil {
					return nil, err
				}
			}
		}
		options, _ := args["options"].(map[string]interface{})
		conversationID, ownerUserID := mcp.MCPConversationIDFromContext(ctx), ""
		if principal, ok := authctx.PrincipalFromContext(ctx); ok {
			ownerUserID = principal.UserID
		}
		return service.CreateTask(ctx, asmStringArg(args, "resource_id"), asm.TaskRequest{
			Name: asmStringArg(args, "name"), Target: target, Options: options,
			ProjectID: projectID, ConversationID: conversationID, OwnerUserID: ownerUserID,
		})
	})

	register(mcp.Tool{
		Name: builtin.ToolASMListTasks, ShortDescription: "Query ASM tasks with pagination",
		Description: "Query scan tasks on the specified ASM with pagination, filterable by task ID, name, target, and status. Used for user-initiated queries or locating results after resuming a conversation; do not use this tool to poll in a loop right after creating a task, and do not use sleep to wait.",
		InputSchema: resourceSchema(map[string]interface{}{
			"task_id": map[string]interface{}{"type": "string"}, "name": map[string]interface{}{"type": "string"},
			"target": map[string]interface{}{"type": "string"}, "status": map[string]interface{}{"type": "string"},
			"page": map[string]interface{}{"type": "integer", "minimum": 1}, "page_size": map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 100},
		}),
	}, func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
		return service.ListTasks(ctx, asmStringArg(args, "resource_id"), asm.TaskFilter{
			TaskID: asmStringArg(args, "task_id"), Name: asmStringArg(args, "name"), Target: asmStringArg(args, "target"), Status: asmStringArg(args, "status"),
			Page: asmIntArg(args, "page"), PageSize: asmIntArg(args, "page_size"),
		})
	})

	register(mcp.Tool{
		Name: builtin.ToolASMGetTask, ShortDescription: "Read ASM task details",
		Description: "Read scan status, statistics, and task options by CyberStrikeAI local task ID (asmtask_...) or provider remote task ID. Used for immediate progress queries explicitly requested by the user; do not call in a loop or use sleep to wait right after creating a task; background continuation resumes the source conversation after results are localized.",
		InputSchema: resourceSchema(map[string]interface{}{"task_id": map[string]interface{}{"type": "string"}}, "task_id"),
	}, func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
		return service.GetTask(ctx, asmStringArg(args, "resource_id"), asmStringArg(args, "task_id"))
	})

	register(mcp.Tool{
		Name: builtin.ToolASMListAssets, ShortDescription: "Read ASM findings with pagination",
		Description: "Read ASM findings from the CyberStrikeAI local database by result type with pagination; task_id can be the local task ID (asmtask_...) or provider remote task ID. After a task completes, results are automatically fully synced from the upstream; if the local database lacks the requested type, the first call syncs that type first. task_id is required; call asm_get_task_profile first to read provider-specific result_types.",
		InputSchema: resourceSchema(map[string]interface{}{
			"task_id":    map[string]interface{}{"type": "string"},
			"asset_type": map[string]interface{}{"type": "string", "enum": []string{"site", "domain", "ip", "cert", "service", "fileleak", "url", "vulnerability", "npoc_service", "cip", "nuclei_result", "stat_finger", "wih", "directory", "screenshot", "crawler", "sensitive", "takeover"}, "description": "Must use an ID supported by the current platform in asm_get_task_profile.result_types"},
			"query":      map[string]interface{}{"type": "string"},
			"page":       map[string]interface{}{"type": "integer", "minimum": 1}, "page_size": map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 100},
		}, "task_id"),
	}, func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
		resourceID, taskID := asmStringArg(args, "resource_id"), asmStringArg(args, "task_id")
		result, err := service.ListAssets(ctx, resourceID, asm.AssetFilter{
			TaskID: taskID, Type: asmStringArg(args, "asset_type"), Query: asmStringArg(args, "query"),
			Page: asmIntArg(args, "page"), PageSize: asmIntArg(args, "page_size"),
		})
		if err != nil {
			return nil, err
		}
		view, ok := result.(asm.TaskResultsView)
		if !ok {
			return result, nil
		}
		conversationID := mcp.MCPConversationIDFromContext(ctx)
		consumption, consumeErr := service.MarkAgentTaskResultConsumed(conversationID, resourceID, taskID, builtin.ToolASMListAssets, view)
		if consumeErr != nil {
			if logger != nil {
				logger.Warn("failed to record Agent-initiated ASM result read", zap.String("conversation_id", conversationID), zap.String("task_id", taskID), zap.Error(consumeErr))
			}
		} else if consumption.Consumed {
			view.AgentContinuation = &consumption
		}
		return view, nil
	})

	register(mcp.Tool{
		Name: builtin.ToolASMStopTask, ShortDescription: "Stop ASM scan task",
		Description: "Stop the specified ASM scan task. This operation changes remote task state; call only when the user explicitly requests stopping.",
		InputSchema: resourceSchema(map[string]interface{}{"task_id": map[string]interface{}{"type": "string"}}, "task_id"),
	}, func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
		return service.StopTask(ctx, asmStringArg(args, "resource_id"), asmStringArg(args, "task_id"))
	})

	register(mcp.Tool{
		Name: builtin.ToolASMManageTask, ShortDescription: "Manage ASM tasks; restart/resume uses system background wait; do not sleep or poll in a loop",
		Description: "Perform platform-supported restart, resume, delete, or result sync actions. restart/resume binds the current MCP conversation according to the resource-level Agent continuation settings, and the system waits in the background until result localization completes; after success, do not call sleep or poll in a loop. sync_results pulls all supported result types fully from the upstream and replaces the CyberStrikeAI local snapshot; other actions change remote task state.",
		InputSchema: resourceSchema(map[string]interface{}{
			"action":  map[string]interface{}{"type": "string", "enum": []string{"restart", "resume", "delete", "sync_results"}},
			"task_id": map[string]interface{}{"type": "string"},
			"options": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"delete_results": map[string]interface{}{"type": "boolean"},
					"scope_id":       map[string]interface{}{"type": "string"},
				},
				"additionalProperties": false,
			},
		}, "action", "task_id"),
	}, func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
		options, _ := args["options"].(map[string]interface{})
		conversationID, ownerUserID := mcp.MCPConversationIDFromContext(ctx), ""
		if principal, ok := authctx.PrincipalFromContext(ctx); ok {
			ownerUserID = principal.UserID
		}
		return service.ManageTask(ctx, asmStringArg(args, "resource_id"), asm.TaskManageRequest{
			Action: asmStringArg(args, "action"), TaskID: asmStringArg(args, "task_id"), Options: options,
			ConversationID: conversationID, OwnerUserID: ownerUserID,
		})
	})

	register(mcp.Tool{
		Name: builtin.ToolASMImportAssets, ShortDescription: "Bulk-import ASM discovered assets into the unified asset library",
		Description: "Deduplicate and import completed or localized ASM task results (site/service/ip/domain) into the unified \"asset library\", and optionally create a project asset collection for direct reference by deep assessments or batch tasks. If the current conversation is bound to a project, automatically assign to that project.",
		InputSchema: resourceSchema(map[string]interface{}{
			"task_id":           map[string]interface{}{"type": "string", "description": "Local task ID (asmtask_...) or remote task ID"},
			"project_id":        map[string]interface{}{"type": "string", "description": "Optional: owning project ID; conversations bound to a project automatically use the current project"},
			"collection_name":   map[string]interface{}{"type": "string", "description": "Optional: name of an asset collection to also create in the project"},
			"create_collection": map[string]interface{}{"type": "boolean", "description": "Whether to automatically create an asset collection in the target project"},
			"asset_types": map[string]interface{}{
				"type": "array", "items": map[string]interface{}{"type": "string", "enum": []string{"site", "service", "ip", "domain", "npoc_service"}},
			},
		}, "task_id"),
	}, func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
		projectID := asmStringArg(args, "project_id")
		if db != nil {
			boundProjectID, scoped, err := agentAssetProjectScope(db, ctx)
			if err != nil {
				return nil, err
			}
			if scoped {
				if projectID != "" && projectID != boundProjectID {
					return nil, fmt.Errorf("asset target project does not match the project bound to the current conversation")
				}
				projectID = boundProjectID
			}
		}
		owner, allowGlobal := "", false
		if principal, ok := authctx.PrincipalFromContext(ctx); ok {
			owner = principal.UserID
			allowGlobal = principal.ScopeFor("asset:write") == database.RBACScopeAll
		}
		createCol, _ := args["create_collection"].(bool)
		return service.ImportTaskAssets(ctx, asm.ImportTaskAssetsRequest{
			ResourceID:       asmStringArg(args, "resource_id"),
			TaskID:           asmStringArg(args, "task_id"),
			ProjectID:        projectID,
			CollectionName:   asmStringArg(args, "collection_name"),
			CreateCollection: createCol,
			AssetTypes:       asmStringSliceArg(args, "asset_types"),
			OwnerUserID:      owner,
			AllowGlobal:      allowGlobal,
		})
	})

	register(mcp.Tool{
		Name: builtin.ToolASMImportVulnerabilities, ShortDescription: "Deduplicate and import ASM detected vulnerabilities into vulnerability management",
		Description: "Deduplicate and import risk records localized from ASM tasks, such as vulnerabilities/Nuclei/subdomain takeover, by fingerprint into \"vulnerability management\", so they can later be re-tested with one click or included as references for project deep assessments. If the current conversation is bound to a project, automatically assign to that project.",
		InputSchema: resourceSchema(map[string]interface{}{
			"task_id":           map[string]interface{}{"type": "string", "description": "Local task ID (asmtask_...) or remote task ID"},
			"project_id":        map[string]interface{}{"type": "string", "description": "Optional: owning project ID; conversations bound to a project automatically use the current project"},
			"min_severity":      map[string]interface{}{"type": "string", "enum": []string{"info", "low", "medium", "high", "critical"}},
			"include_exposures": map[string]interface{}{"type": "boolean", "description": "Whether to also import sensitive file leaks and sensitive information exposures (fileleak/sensitive)"},
			"result_types": map[string]interface{}{
				"type": "array", "items": map[string]interface{}{"type": "string", "enum": []string{"vulnerability", "nuclei_result", "takeover", "fileleak", "sensitive"}},
			},
		}, "task_id"),
	}, func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
		projectID := asmStringArg(args, "project_id")
		if db != nil {
			boundProjectID, scoped, err := agentAssetProjectScope(db, ctx)
			if err != nil {
				return nil, err
			}
			if scoped {
				if projectID != "" && projectID != boundProjectID {
					return nil, fmt.Errorf("vulnerability target project does not match the project bound to the current conversation")
				}
				projectID = boundProjectID
			}
		}
		owner := ""
		if principal, ok := authctx.PrincipalFromContext(ctx); ok {
			owner = principal.UserID
		}
		includeExp, _ := args["include_exposures"].(bool)
		return service.ImportTaskVulnerabilities(ctx, asm.ImportTaskVulnerabilitiesRequest{
			ResourceID:       asmStringArg(args, "resource_id"),
			TaskID:           asmStringArg(args, "task_id"),
			ProjectID:        projectID,
			ConversationID:   mcp.MCPConversationIDFromContext(ctx),
			ResultTypes:      asmStringSliceArg(args, "result_types"),
			MinSeverity:      asmStringArg(args, "min_severity"),
			IncludeExposures: includeExp,
			OwnerUserID:      owner,
		})
	})
}

func asmStringArg(args map[string]interface{}, key string) string {
	if args == nil {
		return ""
	}
	value, exists := args[key]
	if !exists || value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func asmStringSliceArg(args map[string]interface{}, key string) []string {
	if args == nil {
		return nil
	}
	raw, exists := args[key]
	if !exists || raw == nil {
		return nil
	}
	switch typed := raw.(type) {
	case []string:
		return typed
	case []interface{}:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func asmIntArg(args map[string]interface{}, key string) int {
	value, exists := args[key]
	if !exists {
		return 0
	}
	switch number := value.(type) {
	case int:
		return number
	case int64:
		return int(number)
	case float64:
		return int(number)
	default:
		var parsed int
		_, _ = fmt.Sscanf(fmt.Sprint(value), "%d", &parsed)
		return parsed
	}
}
