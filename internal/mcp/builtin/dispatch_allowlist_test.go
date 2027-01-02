package builtin

import "testing"

func TestDispatchModeAllowedToolsStrictlyExcludesActiveScanningAndExploitation(t *testing.T) {
	allowed := GetDispatchModeAllowedTools()
	if len(allowed) == 0 {
		t.Fatal("dispatch allowlist must not be empty")
	}

	// Task steering, read-only asset/scope/vuln/knowledge lookups MUST be allowed.
	for _, mustAllow := range []string{
		ToolTaskDispatch,
		ToolTaskStatus,
		ToolTaskSteer,
		ToolWorkflowList,
		ToolGetProjectScope,
		ToolQueryAssets,
		ToolListVulnerabilities,
		ToolListTrafficLeads,
	} {
		if !allowed[mustAllow] {
			t.Fatalf("expected %q to be allowed in Dispatch mode", mustAllow)
		}
	}

	// Active network / PoC / protocol probing / webshell / C2 tools MUST NEVER be in Dispatch mode!
	for _, mustForbid := range []string{
		ToolHTTPRequest,
		ToolWebFetch,
		ToolVerifyVulnerabilityReplay,
		ToolAuthMatrix,
		ToolVerifySQLi,
		ToolRaceHTTP,
		ToolOOBProbe,
		ToolWebshellExec,
		ToolValidateCVEControl,
	} {
		if allowed[mustForbid] {
			t.Fatalf("active execution tool %q MUST NOT be allowed in Dispatch mode", mustForbid)
		}
	}
}
