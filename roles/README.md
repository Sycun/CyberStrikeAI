# Role Configuration Files

This directory contains all role configuration files. Each role defines the AI's behavior patterns and available tools.

## Creating a New Role

To create a new role, create a YAML file in the `roles/` directory with the following format:

**Option 1: Explicitly specify the tool list (recommended)**
```yaml
name: Role Name
description: Role description
user_prompt: User prompt (appended before the user message to guide AI behavior)
icon: "Icon (optional)"
tools:
    # Add the tools you need...
    # ⚠️ Important: It is recommended to include the following core built-in MCP tools (vulnerabilities and knowledge base)
    - record_vulnerability
    - list_knowledge_risk_types
    - search_knowledge_base
enabled: true
```

**Option 2: Omit the tools field (use all enabled tools)**
```yaml
name: Role Name
description: Role description
user_prompt: User prompt (appended before the user message to guide AI behavior)
icon: "Icon (optional)"
# Omit the tools field to use all tools enabled in MCP Management by default
enabled: true
```

## ⚠️ Important Reminder: Core Built-in MCP Tools

**If you set the `tools` field, be sure to include the following tools in the list (at least these three):**

1. **`record_vulnerability`** - Vulnerability management tool for recording discovered vulnerabilities
2. **`list_knowledge_risk_types`** - Knowledge base tool that lists available risk types
3. **`search_knowledge_base`** - Knowledge base tool for searching knowledge base content

You can also add other built-in or external tools as needed, such as WebShell and batch tasks (as enabled in MCP Management).

**Skills (skill packages)**: In **Pi single-agent or multi-agent** sessions, the built-in **`skill`** tool loads packages from `skills_dir` on demand; there is no binding relationship with role YAML files.

**Note**: If you do not set the `tools` field, the system uses all tools enabled in MCP Management by default. To explicitly control which tools a role can use, it is recommended to set the `tools` field.

## Role Configuration Fields

- **name**: Role name (required)
- **description**: Role description (required)
- **user_prompt**: User prompt appended before the user message to guide the AI toward specific testing methods and focus areas (optional)
- **icon**: Role icon, supports Unicode emoji (optional)
- **tools**: Tool list specifying the tools available to this role (optional)
  - **If the `tools` field is not set**: **all tools enabled in MCP Management** are selected by default
  - **If the `tools` field is set**: only the tools listed are used (it is recommended to include at least the core built-in tools above)
- **enabled**: Whether the role is enabled (required, true/false)

## Examples

Refer to other role files in this directory, such as `penetration-testing.yaml` and `web-app-scanning.yaml`.
