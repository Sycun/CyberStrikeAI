---
name: cyberstrike-pi-demo
description: "Fully-featured example skill package: SKILL.md + optional directories such as scripts/, references/, assets/; validates Pi skills and HTTP in-package paths (authorized security testing and education only)."
---

# CyberStrike × Pi Full-Featured Skill Demo

This package follows [Agent Skills](https://platform.claude.com/docs/en/agents-and-tools/agent-skills/overview): **`SKILL.md` is the manifest + main instructions** (no separate `SKILL.yaml`). The same directory may contain any subdirectories such as **`scripts/`**, **`references/`**, **`assets/`** (as long as paths are safe and within package depth/file count limits), read by **`ListPackageFiles` / `resource_path`** and Pi's local tools. See `FORMS.md` and `REFERENCE.md` for supplementary notes.

## Overview

Used for one-shot verification of:

- HTTP `GET /api/skills` listing (`script_count`, `file_count`, `progressive`, etc. are derived/scan results)
- `GET /api/skills/cyberstrike-pi-demo?depth=summary|full`
- `section=` corresponds to a **`##` heading** in `SKILL.md` or the short id of an ASCII heading (e.g., `## Payload Examples` usually corresponds to `section=payload`)
- Native **`skill`** tool in multi-agent (and optional local file tools) reads relative-path resources inside the package
- Native `skill` tool reads skill body, scripts, and reference materials

**Hard requirement**: Any testing must obtain written authorization and be limited to the agreed scope and time window.

## Authorized Testing Workflow

1. **Scope confirmation**: domain / IP, endpoint list, prohibited actions (DoS, mass data exfiltration, etc.).
2. **Baseline recording**: read-only probing of agreed assets, saving timestamps and raw request/response summaries.
3. **Categorized testing**: split tasks by vulnerability type; double-check authorization boundaries before high-risk operations.
4. **Evidence and reporting**: each finding includes reproduction steps, impact, and remediation recommendations; desensitize sensitive data.
5. **Wrap-up**: delete temporary accounts, clean up test data, hand over the report.

## Payload Examples

These are **educational placeholders**; actual testing must replace them with target context and must not be used against unauthorized systems:

- SQLi probe (error-based): `"'` (observe whether database error information is leaked)
- Reflected XSS (harmless): `<script>alert(1)</script>` → should be encoded or blocked by CSP in a target range
- Path traversal (read-only verification): `....//....//etc/passwd` (only in authorized file-read scenarios)

See `scripts/payloads.txt` for the detailed list.

## references/ and assets/

Used to verify whether subdirectories other than `scripts/` are treated equally:

| Path | Purpose |
|------|------|
| `references/citations.md` | Citations and HTTP `resource_path` test description |
| `assets/README.txt` | Placeholder asset (can be swapped for a real binary for file-read limit testing) |

## Recommended Toolchain

| Phase | Example tools |
|------|-----------|
| Proxy and replay | Burp Suite, mitmproxy |
| Scanning and directories | ffuf, nuclei (lower concurrency to respect authorization) |
| Vulnerability verification | Custom PoCs, official CLIs (sqlmap, etc.) only within authorized scope |
| Recording | Markdown + JSON snippet templates (see `scripts/report-snippet.json`) |

## Checklist and Verification

- [ ] Written authorization and testing window saved
- [ ] Files under `scripts/` are consistent with references in the body
- [ ] Web or `GET /api/skills?...` can verify the index; in multi-agent sessions use the **`skill`** tool to load per package to save tokens
- [ ] When details are needed, fetch the full text via **`skill`**, or HTTP `depth=full`, `section=<heading or short id>`
- [ ] When script source is needed, use local file tools or HTTP `resource_path=scripts/check-env.sh`
- [ ] `resource_path=references/citations.md` and `resource_path=assets/README.txt` are readable
