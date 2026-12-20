# Citations and External Links (Example)

This file verifies whether the **`references/`** directory inside a skill package is properly recognized by the list API, HTTP `resource_path`, and multi-agent local file tools.

## Test Method (within an authorized environment)

1. `GET /api/skills/cyberstrike-pi-demo` response's `package_files` should include `references/citations.md`.
2. `GET /api/skills/cyberstrike-pi-demo?resource_path=references/citations.md` should return the contents of this file.
3. With multi-agent enabled and `skills.filesystem_tools` enabled, this file can be read via its relative path.

## Placeholder Citation

- [OWASP Testing Guide](https://owasp.org/www-project-web-security-testing-guide/) (link format example only)
