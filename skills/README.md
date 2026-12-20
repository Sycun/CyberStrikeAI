# Skills Directory (Agent Skills / Pi)

- Each skill is a **subdirectory** and must have a **`SKILL.md`** at its root (YAML front matter: `name`, `description` + Markdown body), see [agentskills.io](https://agentskills.io/specification.md).
- **The directory name must match `name`**.
- **Runtime loading**: In **Pi single-agent or multi-agent** sessions, skills are progressively disclosed by the native **`skill` tool** (the system prompt lists each skill's name/description; the model then calls the **`skill`** tool to fetch the full `SKILL.md`). Optionally enable **`multi_agent.skills.filesystem_tools`** to use the same local `read_file` / `execute` tools to access scripts and resources inside the package.
- **Web management**: HTTP `/api/skills/*` is still used to list, edit, and upload files within packages (implemented as `internal/skillpackage`, not MCP).
- **Runtime**: Both single-agent and multi-agent modes load skills on demand through the native **`skill`** tool.
