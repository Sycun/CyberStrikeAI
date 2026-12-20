# Tool Configuration File Guide

## Overview

Each tool has its own configuration file stored in the `tools/` directory. This approach makes tool configuration clear and easy to maintain and manage. The system automatically loads all `.yaml` and `.yml` files in the `tools/` directory.

## Configuration File Format

Each tool configuration file is a YAML file. The table below lists the currently supported top-level fields and whether they are required. Please check each item before submitting:

| Field | Required | Type | Description |
|------|------|------|------|
| `name` | ✅ | string | Unique identifier for the tool. Lowercase letters, numbers, and hyphens are recommended. |
| `command` | ✅ | string | The command or script name actually executed. It must be on the system PATH or specified as an absolute path. |
| `enabled` | ✅ | bool | Whether to register the tool with MCP. When set to `false`, the tool is ignored. |
| `description` | ✅ | string | Detailed description supporting multi-line Markdown, used for in-depth AI understanding and `resources/read` queries. |
| `short_description` | Optional | string | A 20-50 character summary used in the tool list to reduce token consumption. If omitted, the beginning of `description` is automatically extracted. |
| `args` | Optional | string[] | Fixed arguments prepended to the command line in order, commonly used to define default scan modes. |
| `parameters` | Optional | array | List of configurable runtime parameters. See the "Parameter Definitions" section for details. |
| `arg_mapping` | Optional | string | Argument mapping mode (`auto`/`manual`/`template`), defaults to `auto`. No need to set it unless there are special requirements. |

> If a field is filled in incorrectly or a required field is missing, the system will skip that tool during loading and log a warning, but other tools will not be affected.

## Tool Descriptions

### Short Description (`short_description`)

- **Purpose**: Used in the tool list to reduce token consumption when sending to large language models
- **Requirement**: One sentence (20-50 characters) describing the core purpose of the tool
- **Example**: `"Network scanning tool for discovering network hosts, open ports, and services"`

### Detailed Description (`description`)

Supports multi-line text and should include:

1. **Tool capabilities**: The main functions of the tool
2. **Use cases**: When to use this tool
3. **Notes**: Cautions and warnings for use
4. **Examples**: Usage examples (optional)

**Important notes**:
- When the tool list is sent to a large language model, `short_description` is used (if present)
- If `short_description` is absent, the system automatically extracts the first line or the first 100 characters of `description`
- The detailed description can be retrieved through the MCP `resources/read` interface (URI: `tool://tool_name`)

This greatly reduces token consumption, especially when there are many tools (for example, 100 tools).

## Parameter Definitions

Each parameter can contain the following fields:

- `name`: Parameter name
- `type`: Parameter type (string, int, bool, array)
- `description`: Detailed parameter description (supports multiple lines)
- `required`: Whether the parameter is required (true/false)
- `default`: Default value
- `flag`: Command-line flag (such as "-u", "--url", "-p")
- `position`: Position of a positional argument (integer, starting from 0)
- `format`: Parameter format ("flag", "positional", "combined", "template")
- `template`: Template string (used with format="template")
- `options`: List of allowed values (for enumerated types)

### Parameter Format Reference

- **`flag`**: Flag parameter, formatted as `--flag value` or `-f value`
  - Example: `flag: "-u"` → `-u http://example.com`
  
- **`positional`**: Positional parameter, added to the command in order
  - Example: `position: 0` → added as the first positional argument
  
- **`combined`**: Combined format, formatted as `--flag=value`
  - Example: `flag: "--level"`, `format: "combined"` → `--level=3`
  
- **`template`**: Template format using a custom template string
  - Example: `template: "{flag} {value}"` → custom format

### Special Parameters

#### `additional_args` Parameter

`additional_args` is a special parameter used to pass extra command-line options not defined in the parameter list. This parameter is parsed and split by spaces into multiple arguments.

**Use cases:**
- Passing advanced options of the tool
- Passing parameters not defined in the configuration
- Passing complex combinations of parameters

**Example:**
```yaml
- name: "additional_args"
  type: "string"
  description: "Additional tool arguments, separated by spaces"
  required: false
  format: "positional"
```

**Usage examples:**
- `additional_args: "--script vuln -O"` → parsed as `["--script", "vuln", "-O"]`
- `additional_args: "-T4 --max-retries 3"` → parsed as `["-T4", "--max-retries", "3"]`

**Notes:**
- Arguments are split by spaces, but content inside quotes is preserved
- Ensure the arguments are properly formatted to avoid command injection risks
- This parameter is appended to the end of the command

#### `scan_type` Parameter (Specific Tools)

Some tools (such as `nmap`) support a `scan_type` parameter to override the default scan type arguments.

**Example (nmap):**
```yaml
- name: "scan_type"
  type: "string"
  description: "Scan type options that override the default scan type"
  required: false
  format: "positional"
```

**Usage examples:**
- `scan_type: "-sV -sC"` → version detection and script scanning
- `scan_type: "-A"` → comprehensive scan

**Notes:**
- If `scan_type` is specified, it replaces the default scan type arguments in the tool configuration
- Separate multiple options with spaces

### Parameter Description Requirements

Parameter descriptions should include:

1. **Parameter purpose**: What the parameter does
2. **Format requirements**: Format requirements for the parameter value (such as URL format, port range format, etc.)
3. **Example values**: Concrete example values (show multiple examples in a list)
4. **Notes**: Things to pay attention to when using the parameter (permission requirements, performance impact, security warnings, etc.)

**Description formatting suggestions:**
- Use Markdown to improve readability
- Use `**bold**` to highlight important information
- Use lists to show multiple examples or options
- Use code blocks to show complex formats

**Example:**
```yaml
description: |
  Target IP address or domain name. Can be a single IP, an IP range, CIDR notation, or a domain name.
  
  **Example values:**
  - Single IP: "192.168.1.1"
  - IP range: "192.168.1.1-100"
  - CIDR: "192.168.1.0/24"
  - Domain: "example.com"
  
  **Notes:**
  - Ensure the target address is properly formatted
  - Required parameter; cannot be empty
```

## Parameter Type Reference

### Boolean Type (bool)

Boolean parameters receive special handling:
- `true`: Adds only the flag without a value (such as `--flag`)
- `false`: Adds no argument
- Supports multiple input formats: `true`/`false`, `1`/`0`, `"true"`/`"false"`

**Example:**
```yaml
- name: "verbose"
  type: "bool"
  description: "Verbose output mode"
  required: false
  default: false
  flag: "-v"
  format: "flag"
```

### String Type (string)

The most commonly used parameter type, supporting arbitrary string values.

### Integer Type (int/integer)

Used for numeric parameters such as port numbers and levels.

**Example:**
```yaml
- name: "level"
  type: "int"
  description: "Testing level, ranging from 1 to 5"
  required: false
  default: 3
  flag: "--level"
  format: "combined"  # --level=3
```

### Array Type (array)

Arrays are automatically converted to comma-separated strings.

**Example:**
```yaml
- name: "ports"
  type: "array"
  item_type: "number"
  description: "List of ports"
  required: false
  # Input: [80, 443, 8080]
  # Output: "80,443,8080"
```

## Examples

Refer to the existing tool configuration files in the `tools/` directory:

- `nmap.yaml`: Network scanning tool (includes `scan_type` and `additional_args` examples)
- `sqlmap.yaml`: SQL injection detection tool (includes an `additional_args` example)
- `nikto.yaml`: Web server scanning tool
- `dirb.yaml`: Web directory scanning tool
- `exec.yaml`: System command execution tool

### Complete Example: nmap Tool Configuration

```yaml
name: "nmap"
command: "nmap"
args: ["-sT", "-sV", "-sC"]  # Default scan type
enabled: true

short_description: "Network scanning tool for discovering network hosts, open ports, and services"

description: |
  Network mapping and port scanning tool for discovering hosts, services, and open ports on a network.
  
  **Key features:**
  - Host discovery: Detect active hosts on the network
  - Port scanning: Identify open ports on target hosts
  - Service detection: Detect the service type and version running on a port
  - Operating system detection: Identify the target host's operating system
  - Vulnerability detection: Use NSE scripts to detect common vulnerabilities

parameters:
  - name: "target"
    type: "string"
    description: "Target IP address or domain name"
    required: true
    position: 0
    format: "positional"
  
  - name: "ports"
    type: "string"
    description: "Port range, for example: 1-1000"
    required: false
    flag: "-p"
    format: "flag"
  
  - name: "scan_type"
    type: "string"
    description: "Scan type options, for example: '-sV -sC'"
    required: false
    format: "positional"
  
  - name: "additional_args"
    type: "string"
    description: "Additional Nmap arguments, for example: '--script vuln -O'"
    required: false
    format: "positional"
```

## Adding a New Tool

To add a new tool, simply create a new YAML file in the `tools/` directory, for example `my_tool.yaml`:

```yaml
name: "my_tool"
command: "my-command"
args: ["--default-arg"]  # Fixed arguments (optional)
enabled: true

# Short description (recommended) - used in the tool list to reduce token consumption
short_description: "One sentence describing the tool's purpose"

# Detailed description - used for tool documentation and AI understanding
description: |
  Detailed tool description supporting multi-line text and Markdown.
  
  **Key features:**
  - Feature 1
  - Feature 2
  
  **Use cases:**
  - Scenario 1
  - Scenario 2
  
  **Notes:**
  - Cautions when using the tool
  - Permission requirements
  - Performance impact

parameters:
  - name: "target"
    type: "string"
    description: |
      Detailed description of the target parameter.
      
      **Example values:**
      - "value1"
      - "value2"
      
      **Notes:**
      - Format requirements
      - Usage restrictions
    required: true
    position: 0  # Positional argument
    format: "positional"
  
  - name: "option"
    type: "string"
    description: "Option parameter description"
    required: false
    flag: "--option"
    format: "flag"
  
  - name: "verbose"
    type: "bool"
    description: "Verbose output mode"
    required: false
    default: false
    flag: "-v"
    format: "flag"
  
  - name: "additional_args"
    type: "string"
    description: "Additional tool arguments, separated by spaces"
    required: false
    format: "positional"
```

After saving the file, restart the service to load the new tool automatically.

### Tool Configuration Best Practices

1. **Parameter design**
   - Define commonly used parameters individually to make them easier for AI to understand and use
   - Use `additional_args` for flexibility and advanced usage
   - Provide clear descriptions and examples for parameters

2. **Description optimization**
   - Use `short_description` to reduce token consumption
   - Make `description` detailed to help AI understand the tool's purpose
   - Use Markdown to improve readability

3. **Default values**
   - Set reasonable defaults for commonly used parameters
   - Boolean defaults are usually set to `false`
   - Set numeric defaults according to the tool's characteristics

4. **Parameter validation**
   - Clearly state format requirements in the description
   - Provide multiple example values
   - Explain parameter restrictions and caveats

5. **Security**
   - Add warnings to descriptions for dangerous operations
   - Explain permission requirements
   - Remind users to use the tool only in authorized environments

6. **Single Execution Duration and Timeout (Best Practice)**
   - If a tool often runs for a very long time (for example, still showing "Executing" after more than 10-30 minutes), it is abnormally hung and you should:
     - Set the maximum execution time for a single tool in `agent.tool_timeout_minutes` in **config.yaml** (default 10 minutes). After timing out, it is automatically terminated and resources are released.
     - Increase the value appropriately (such as 20 or 30) when longer scans are needed; setting it to 0 (unlimited) is not recommended.
     - On the task monitoring page, use "Stop Task" for the entire task to interrupt the current conversation and subsequent tool calls.
     - Where possible, implement tools to support interruption or built-in timeouts (such as a timeout inside the script) so they work together with the system timeout.

## Disabling Tools

To disable a tool, simply set the `enabled` field in its configuration file to `false`, or delete/rename the configuration file directly.

Once disabled, the tool does not appear in the tool list and AI cannot call it.

## Tool Configuration Validation

The system performs basic validation when loading tool configurations:

- ✅ Checks required fields (`name`, `command`, `enabled`)
- ✅ Validates parameter definition format
- ✅ Checks whether parameter types are supported

If a configuration is invalid, the system displays warning messages in the startup log but does not prevent the server from starting. Invalid tool configurations are skipped, and other tools remain available.

## FAQ

### Q: How do I pass multiple parameter values?

A: For array-type parameters, the system automatically converts them to a comma-separated string. To pass multiple independent arguments, use the `additional_args` parameter.

### Q: How do I override a tool's default arguments?

A: Some tools (such as `nmap`) support a `scan_type` parameter to override the default scan type. For other cases, use the `additional_args` parameter.

### Q: What should I do if a tool has been showing "Executing" for more than 30 minutes?

A: This is an abnormally long hang. Recommended actions:
1. Configure `agent.tool_timeout_minutes` in **config.yaml** (default 10). A single tool run exceeding that many minutes is automatically terminated.
2. Use "Stop Task" on the monitoring page for that task to interrupt it immediately.
3. If the tool genuinely needs more time, increase `tool_timeout_minutes` appropriately, but setting it to 0 is not recommended.

### Q: What should I do if a tool execution fails?

A: Check the following:
1. Whether the tool is installed and available on the system PATH
2. Whether the tool configuration is correct
3. Whether the argument format meets requirements
4. Check the server logs for detailed error information

### Q: How do I test a tool configuration?

A: You can use the `cmd/test-config/main.go` tool to test configuration loading:
```bash
go run cmd/test-config/main.go
```

### Q: How is parameter order controlled?

A: Use the `position` field to control the order of positional arguments. **The argument at position 0 (such as the `dir` subcommand of gobuster) is placed immediately after the command name and before all flag arguments**, to support CLIs that require a "subcommand + options" form. The remaining flag arguments are added in the order they appear in the `parameters` list, followed by the remaining positional arguments in order of position 1, 2, and so on. `additional_args` is appended to the end of the command.

## Tool Configuration Templates

### Basic Tool Template

```yaml
name: "tool_name"
command: "command"
enabled: true

short_description: "Short description (20-50 characters)"

description: |
  Detailed description explaining the tool's capabilities, use cases, and caveats.

parameters:
  - name: "target"
    type: "string"
    description: "Target parameter description"
    required: true
    position: 0
    format: "positional"
  
  - name: "additional_args"
    type: "string"
    description: "Additional tool arguments"
    required: false
    format: "positional"
```

### Tool Template with Flag Parameters

```yaml
name: "tool_name"
command: "command"
enabled: true

short_description: "Short description"

description: |
  Detailed description.

parameters:
  - name: "target"
    type: "string"
    description: "Target"
    required: true
    flag: "-t"
    format: "flag"
  
  - name: "option"
    type: "bool"
    description: "Option"
    required: false
    default: false
    flag: "--option"
    format: "flag"
  
  - name: "level"
    type: "int"
    description: "Level"
    required: false
    default: 3
    flag: "--level"
    format: "combined"
  
  - name: "additional_args"
    type: "string"
    description: "Additional arguments"
    required: false
    format: "positional"
```

## Related Documentation

- Main project README: See `README.md` for complete project documentation
- Tool list: See all tool configuration files in the `tools/` directory
- API documentation: See the API reference in the main README
