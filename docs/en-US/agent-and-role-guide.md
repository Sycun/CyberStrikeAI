# Agent and Role Guide

[中文](../zh-CN/agent-and-role-guide.md)

Agent behavior is shaped by roles, Markdown sub-agents, Skills, tool visibility, and HITL policy.

## Responsibility Boundaries

| Resource | Purpose | Not for |
| --- | --- | --- |
| Role | identity, tone, tool boundary, authorization rules | large reference material |
| Agent Markdown | multi-agent specialization, handoff format, local strategy | one-off facts |
| Skill | reusable procedures, checklists, templates, references | permission control |

Authorization boundaries belong in roles and HITL first, not only in Skills.

## Modes

| Mode | Good for | Poor fit |
| --- | --- | --- |
| `single` | short tasks, interactive analysis | large multi-stage work |
| `deep` | dynamic task decomposition | strict sequential workflows |
| `plan_execute` | plan, execute, replan loops | frequent user interruption |
| `supervisor` | expert routing | vague or too many sub-agents |

Start with `single`; use `plan_execute` for structured projects; use `deep` or `supervisor` when specialist agents matter.

## Markdown Sub-Agent

Example:

```yaml
---
name: Vulnerability Triage
id: vulnerability-triage
description: Validate, classify, and summarize vulnerability evidence
tools:
  - nmap
  - nuclei
bind_role: 综合漏洞扫描
max_iterations: 200
---
```

The body should define scope, tool order, output format, and prohibited actions.

## Orchestrators and Profiles

Every orchestrator file is an orchestration profile. You can define as many as you need and choose one per chat, project default, batch queue or workflow agent node (`agent_profile`).

```yaml
---
name: Web Orchestrator
id: web-orch
kind: orchestrator
mode: deep            # deep | plan_execute | supervisor (default deep)
subagents: [recon, vulnerability-triage]   # only these can be delegated; omit for all
default: false        # default orchestrator for this mode
---
```

- `orchestrator.md`, `orchestrator-plan-execute.md` and `orchestrator-supervisor.md` are the defaults of their modes. Otherwise the profile with `default: true` is used, or the only profile of that mode. Each mode has at most one default.
- The `subagents` allowlist is enforced at runtime: the specialist catalog lists only those sub-agents and delegating to any other is rejected. Plan-Execute uses the built-in executor and ignores the list.
- Resolution order: explicit run override > conversation choice > project default profile > mode default. A selected profile's `mode` overrides the requested orchestration. A missing profile fails the run instead of falling back to all sub-agents.
- APIs: `GET /api/multi-agent/profiles`; chat field `agentProfile`; project field `default_agent_profile`; batch queue field `agentProfile`.

## Tool Visibility

With `tool_search`, the model initially sees only a subset of tools:

- visible in UI does not mean visible in current model context;
- `tool_search_always_visible_tools` are easier to call;
- clear tool descriptions improve search hits;
- sub-agent tool constraints still matter.

When a tool is not used, check role tools, sub-agent tools, tool_search config, and description.

## Output Format

Sub-agents should return structured results:

```markdown
## Conclusion
## Evidence
- Tool:
- Key output:
- Confidence:
## Risks
## Suggested next step
```

This helps the orchestrator continue and supports reporting.

## Source Anchors

- Markdown Agent parser: `internal/agents/markdown.go`
- Multi-agent preparation: `internal/handler/multi_agent_prepare.go`
- Orchestration: `internal/multiagent/pi_runner.go`
- Tool search middleware: `internal/multiagent/pi_runner.go`
