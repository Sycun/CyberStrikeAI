# Changelog

## Unreleased

- **Complete fix for UI localization consistency (#24)**: Filled in i18n for the remaining pages, covering ASM scan, C2, WebShell, all Deep Assessments tabs, project credential store, batch tasks, workflows, information gathering, and asset library; made module-level copy for statuses/options/validation/hints resolve dynamically in the current language, added the `messages.js` runtime translation bridge, and completed missing entries in the `en-US` / `ru-RU` / `ar-SA` language packs (all four locales now have identical key sets and variable placeholders). Expanded multilingual browser regression tests and the full `audit:i18n --strict` check to prevent hardcoded Chinese and missing-key regressions.
- **Deep Assessments exploration graph language consistency (#23)**: Added per-task output language `language` (`zh-CN` / `en-US` / `ru-RU` / `ar-SA`), configurable at creation time and during execution via Web, API, or MCP. Node categories and statuses follow the UI language, while model output requirements, system progress hints, and archive titles follow the task language. Fixed auto-refresh resetting unsaved language selections, quick-save submitting stale values, and inconsistent archive titles/details after switching languages.
- **Deep Assessments serial-dependency deadlock prevention, prerequisite rebinding (`rebind`), and one-click unblock interaction**: Fixed the deadlock where a prerequisite intent fell into `blocked/failed` (even if facts were already persisted), so downstream `pending` chains could never satisfy `Ready`, while the planner submitted empty deltas and left the task repeatedly hanging at "waiting for new progress"; added `Proposal.Rebind` to rebind prerequisites of pending intents in place, unified stall diagnostics `StallDiagnostic`, planner `ready/unmet_depends_on` context pass-through, and `submit_plan` empty-delta deadlock interception and self-healing. Added a stall diagnosis banner and "Unblock and continue" action to the Web workbench, blocked labels in the intent queue, and per-intent "Unblock prerequisites / Continue / Retry / Withdraw" actions (also supported via HTTP control and `deep_assessment_steer` `resolve_deadlock`).
- **Fixed table layout and severity column visibility in vulnerability management and Deep Assessments**: Fixed vulnerability management (list/by domain/by task) and Deep Assessments (related vulnerabilities, consolidated cases, and long-text lists in the same workbench) not enabling Semi `<Table>` fixed layout (`table-layout: fixed`), which let overlong titles expand the first column and push later columns such as `Severity` / `Severity Level` out of the viewport; added hover tooltips showing full text for overlong titles, multilingual support in `SeverityTag`, and a `1280×800` viewport regression test.
- **Chat workbench and sidebar interaction improvements, unified scrollbars**: On desktop, consolidated notification/language/theme/account actions at the bottom of the sidebar, keeping them accessible in both expanded and collapsed states with adaptive popover direction; new conversations default to a local draft state (persisted when the first message is sent), conversation groups are sorted by recent activity and auto-collapse when the default workspace is empty, and added four-language running/unread status markers for conversations and groups, a `Project / Conversation Title` breadcrumb-style header, a project subline in the vulnerability list, and global thin capsule scrollbars (Thanks @Whbgz for the UX proposal in #19).
- **Added Keenable as an optional global web search provider**: Added optional `keenable` to `web_search.provider` (default remains DuckDuckGo); when `keenable_api_key` is configured, requests go to `POST /v1/search` (`X-API-Key`), and without a key the keyless public endpoint `POST /v1/search/public` (`X-Keenable-Title: CyberStrikeAI`) can be used. Updated the settings page, i18n copy, example configuration, docs, and unit tests (Thanks @KGKallasmaa for #14).

## 2026-12-11 · v1.8.5 Global security governance, encrypted backups and evidence loop, web research, project credential store, and Pi 1.8.0 upgrade

- **Pi SDK `1.8.0` and MCP Go SDK `v1.9.0` upgrade and streaming resilience fixes**: Upgraded Pi SDK to `1.8.0` and MCP Go SDK to `v1.9.0` (supporting an optional per-external-MCP-server `protocol` version switch, defaulting to `2025-11-25` for compatibility with older services), completed the Pi native tool bridge (`createReadTool`/`Write`/`Edit`/`Ls`/`Find`/`Grep`/`Bash` delegating to host permissions and sandbox), native sub-agent usage aggregation via `appendUsage`, explicit `DONE` compatibility when streaming text lacks a finish reason, truncated JSONL diagnostics on shutdown, and automatic eviction of `.builds` build cache.
- **Unified HTTP / LLM evidence store, provenance metadata, and plugin ingestion loop**: Added `internal/evidence` (AES-256-GCM encryption at rest + SHA-256 verification + auth header redaction + vulnerability binding + replay tool + report export), uniformly covering `http_request`, `http-framework-test`, `web_fetch`, and model diagnostics; added `provenance` metadata (distinguishing direct capture, tool-output parsing, external import, and truncation/redaction status) and the unified `POST /api/evidence/import` ingestion endpoint, so browser extensions and the Burp Suite plugin can write captured traffic directly into the same evidence ledger.
- **Unified target-scope guard across all entry points and Go-host runtime rate pacing**: Added `internal/project.TargetScopeGuard` (blocking `exclude`/`deny` blacklists by default, with an optional `strict_targets` allowlist strict mode in project settings), covering all entry points: regular chat, Pi multi-agent, Deep Assessments, workflows, batch tasks, robots, built-in/external MCP, Pi local `execute`, and the manual replay tool; added cross-session shared `NoiseGovernor` (per-host token-bucket RPS, concurrency limits, and `429`/`503` `Retry-After` cooldown backoff), making `quiet/balanced/aggressive` actually take effect on Go-host HTTP requests.
- **Encrypted instance backup/restore and `data/secret.key` isolation**: Added shutdown-consistent snapshot backup and offline restore (`-restore-backup`), always using independent passphrase encryption (`Argon2id` + chunked streaming `AES-256-GCM`, outputting `.csai-backup`); exports never package plaintext `data/secret.key`, recording only its SHA-256 fingerprint, and restore preserves the host's existing `secret.key` and verifies consistency.
- **Global project encrypted credential store, external MCP trust baseline, capability inspection, and unified review**: Extended encrypted test credentials from Deep Assessments to a project-wide shared service (`/api/projects/:id/credentials` + `project_credentials` tool + project settings UI, supporting purpose allowlists, expiration, strict target-scope matching, and one-click revocation); added a normalized SHA-256 trust baseline and drift detection for external MCP tool descriptions and schemas (`/api/external-mcp/:name/trust` and `approve`); added cross-entry capability and boundary health inspection (`GET /api/config/operations/health` and settings page display) and a per-conversation unified review timeline (`GET /api/evidence/review`, aggregating tool execution, HITL approvals, HTTP evidence, and vulnerability findings).
- **Optional task containers, approval script snapshots, and global web research**: Added an optional task sandbox based on a non-root read-only Docker container (fails closed without silently falling back to the host, with clear isolation boundaries for Go-host built-in network tools and external MCP), HITL approval entry script snapshot execution binding, global web search (`web_search`) and public web page fetching (`web_fetch`), and permanent deletion of project data/workspaces; switched the `artex.yaml` catalog plugin to the community-maintained line `BaaRai/ARTEX` (`ghcr.io/baarai/artex:0.7.1`).
- **Dependency security, HTTPS, and stability hardening**: Reduced reachable `govulncheck` vulnerabilities to zero (upgraded `x/net`, `x/image`, `x/text`, `gorilla/websocket`, `dompurify`, and raised the Go baseline to `1.26`); fixed Go 1.26 HTTP/2 state on same-port HTTP→HTTPS reuse, request header timeouts, cross-page dashboard statistics, surfacing model test errors, offline cleanup of old frontend assets during in-place upgrades, IPv4 fallback for pre-TLS-handshake `ECONNRESET`, and the CI quality gate (`ci-quality.yml`).

## 2026-12-05 · v1.8.4 Full-pipeline external attack surface management (ASM) integration, Deep Assessments planner ledger upgrade, and one-click version rollback

- **Full-platform external attack surface management (ASM) integration and Semi Design workbench**: Unified management of the `ARL 2.6.3` (Lighthouse), `XingRin v1.5.8` (Star Ring), and `ScopeSentry v1.9.3` mapping platforms, supporting encrypted credential hosting, connection testing, one-click calibration of four built-in preset policies, ScopeSentry template validation tokens and controlled engine parameter orchestration, and providing an `ASM Scan` workbench consistent with the site-wide visual style under `Asset Management` plus a system settings quick-configuration entry.
- **Zero-silo global data flow and closed-loop retesting**: After an ASM scan task completes, all site/IP/service/vulnerability snapshots and authenticated page screenshots are automatically pulled back into local SQLite and, by default, automatically merged into the unified `assets` and `vulnerabilities` tables (supporting expansion of `provider_detail` request/response packet evidence, deterministic-fingerprint idempotent deduplication, and automatic creation or reuse of project asset collections), driving global vulnerability dashboard statistics, asset scan coverage, asset risk levels, and robot new-vulnerability alerts in real time; connected the two-way flow "select in asset library and push to ASM scan → Deep Assessments / one-click vulnerability retest" and unified readable source labels.
- **Native continuation in Pi Agent runtime and 13 built-in ASM MCP tools**: Implemented an external-framework-free serial conversation continuation queue for Pi Runtime (`after_turn` millisecond-level wakeup) and immediate injection at active-session safe points (`next_checkpoint` -> `Steer`), preserving full HITL manual approval interception and real-time frontend chat stream broadcasting; added 13 fine-grained RBAC-authorized `asm_*` built-in MCP tools integrated with reconnaissance/intelligence role prompts.
- **Deep Assessments planner ledger, AI case consolidation, live tuning, and scope guardrails**: Upgraded the Deep Assessments planner ledger (Planner Ledger), task-level secure test credential hosting, automatic AI vulnerability case consolidation (Case Consolidation), runtime live-tuning drawer, automatic model failover, and strict target scope guardrails.
- **Plugin capability platform expansion and one-click version rollback**: Built the `Full-Chain-Sentinel` catalog plugin into the capability center (supporting one-click install/open and reusing the host LLM channel) and improved the install plan review drawer interaction; "System Settings · Update Status" now supports one-click rollback to the previous installed version, while restoring AI workflow draft generation, queue schedule editing, and conversation sidebar Markdown export.

## 2026-12-02 · v1.8.3 Containerized deployment, Pi 1.7 runtime upgrade, plugin platform, and graph/acceptance enhancements

- **Docker / Docker Compose two-tier container deployment and multi-architecture GHCR publishing**: Added a multi-stage `Dockerfile` (default `slim` lightweight edition and `--target kali` full security-tool enhanced edition), `docker-compose.yml`, `.env.example`, and container startup/health-check scripts, supporting automatic builds and pushes to GHCR for `linux/amd64` and `linux/arm64`; avoided single-file bind-mount atomic-write `EBUSY` via config-directory mounts and symlinks, and automatically synced the `config.yaml` version number during image upgrades; added `CYBERSTRIKE_CONTAINER` container-mode detection and the `CYBERSTRIKE_HTTP` environment variable switch, blocking source recompilation inside containers and showing image upgrade guidance on the "Update Status" page.
- **Pi 1.7.0 runtime upgrade, hot worker pool, and network resilience improvements**: Upgraded Pi SDK to `1.7.0` (`undici` `8.12.4`), unified skill loading on native `loadSkills`, removed redundant legacy LLM client paths, and supported native image blocks returned by host tools plus QuickJS-WASI `codemode` batch orchestration; introduced strict cancellation-isolated Pi Worker hot process pool reuse, upgraded host file/edit/`glob`/`grep` streaming boundaries and image read receipts; fixed model connection failures caused by fragmented post-quantum TLS `ClientHello`, handshake `ECONNRESET`, stale Fake-IP DNS, and invalid local proxies, adding IPv4 / TLS 1.2 / direct-connection fallbacks.
- **Deep Assessments interactive DAG graph, provenance tracing, and acceptance auto-association hardening**: Restored and upgraded the interactive directed acyclic graph (DAG) for the Deep Assessments exploration graph and project asset relationships, supporting lineage tracing for recorded vulnerabilities/findings and focusing on related outcomes; fixed zero-intent planning spinning, extraction of unassociated declared goals, and synchronization of assets accumulated from classic conversations into project scope; aligned the `Plan-Execute` orchestrator turn budget with `max_iterations` and preserved stage outputs when the limit is reached; added automatic binding of acceptance evidence during the Agent lifecycle, changed `GET /deep-assessments/:id/acceptance` and stage reports to read-only, downgraded no-model keyword matches to "pending manual review", made auto-association reject failure receipts, expanded the window to 100 facts, and added 30-second rate limiting and cancellation protection.
- **Plugin Hub**: Added the plugin capability platform and marketplace catalog management (curated defaults keep ARTEX, supporting custom add, delete, and restore of catalog entries), providing embedded WebUI port/host proxying, a unified controlled LLM gateway, driver repair guidance, fault diagnosis, one-click handoff to a CSAI Agent for troubleshooting, and cleanup of abnormal container plugins when Docker is unavailable.
- **System settings, one-click update branch switching, and frontend performance improvements**: The console now supports creating and deleting model channels and adds GUI quick-configuration entries for vision models and the knowledge base; "One-Click Update" can fetch the remote branch list and select/switch the target branch; propagated `AbortSignal` for `GET` requests globally, eliminating full-load lag on long conversation histories, polling livelocks, and HTTP blocking during cross-page switching, and restored the active task status bar at the top of the chat workbench.

## 2026-11-27 · v1.8.2 Global security foundation integration and Deep Assessments enhancements

- **Global untrusted-data isolation and scan-surface convergence**: Added `internal/promptguard` with a random 16-byte (32-hex-character) Nonce envelope (`[[CSAI_DATA nonce=... field=...]]`), automatically neutralizing target-controllable marker stems and supporting optional tool-receipt isolation (`multi_agent.runtime.prompt_guard_tool_results`); added `internal/surfaceingest` to structurally parse `nmap`, `nuclei`, `httpx`, and `ffuf` output, strip URL credentials, filter excluded scopes, and store results idempotently via `Claim(executionID)` across regular MCP and Deep Assessments.
- **Deterministic vulnerability fingerprint deduplication and five-dimensional adversarial review**: `record_vulnerability`, status transitions, one-click retesting, and Deep Assessments independent review now share the same deterministic three-axis fingerprint (normalized location + vulnerability mechanism class + parameter/component anchor, merged by `project_id` / `assessment_id` / `conversation_id` scope while preserving explicit splits via `force_distinct_reason`) and five-dimensional quality checks (reachability, preconditions, reproducibility, authorization scope, and real impact, distinguishing effective control interception from invalid mechanisms); the vulnerability detail drawer now displays structured review fields.
- **Project-level structured constraints, scan noise profiles, and experience accumulation**: Extended project `scope_json` with structured `constraints` (`allow` / `deny`) and `noise_profile` (`off` / `quiet` / `balanced` / `aggressive`), providing concrete rate/concurrency parameters and `429`/`503` `Retry-After` backoff guidance for common scanners; added a receipt-evidence-based project-level experience library (`off` / `shadow` / `inject` three-state switch, automatically withdrawing and retiring failing rules, and safely injecting under the `CSAI_DATA` envelope in `inject` mode).
- **Offline security taxonomy and Pi prompt cache prefix splitting**: Built-in offline `lookup_security_taxonomy` tool (bundling OWASP WSTG v4.2, core CWE, MITRE ATT&CK technique summaries, and source license notices); Pi runtime supports a compact ordered skill index and `prompt_cache_prefix_split` static role prefix / dynamic context splitting.
- **Deep Assessments goal decomposition, coverage ledger, and graceful segment wrap-up**: Added pre-planning `set_goals` / `set_constraints` control conversations (blocking process-level pseudo-goals, resolving referential goals, automatically retrying once with smooth fallback when weak models fail to parse, and supporting task-level noise profile overrides); added a persistent coverage ledger and planning notes tools (`record_coverage`, `assessment_coverage_ledger`, `assessment_plan_notes`) to identify four types of coverage gaps and block premature closure when mandatory risk classes are uncovered in the acceptance gate (`AcceptanceGate`) (fully compatible with historical goal-less tasks); Pi provides a read-only graceful wrap-up round before execution segments are exhausted (`WrapupPrompt`), and server-side `BeforeTool` simultaneously blocks new scans and external commands during wrap-up.

## 2026-11-19 · Frontend fully migrated to React + Semi Design

- Rewrote the Web UI as a Vite-built React 19 single-page application with components uniformly using Semi Design; pages are routed by `#/<page id>`,
  and deep links (conversations, vulnerabilities, projects, assessments, settings sections, MCP executions, HITL approvals) remain shareable.
- The server no longer renders business templates: `GET /` returns `web/static/app/index.html` directly, `/api-docs` 302-redirects to `/#/api-docs`,
  and API docs are now an in-app OpenAPI browser (including live debugging).
- Reuses existing REST APIs, the `cyberstrike-auth` session token, `cyberstrike-theme` theme preference, and `web/static/i18n` entries;
  added `src/lib/http.js` for unified token injection, error handling, and SSE parsing, and `components/ui.jsx` for unified page shells, tables, metric cards,
  Markdown/JSON views, and drawers.
- All 30 business pages + API docs are implemented as React components, covering streaming chat replies and inline approvals, Deep Assessments graph and acceptance,
  assets/vulnerabilities/projects/tasks/workflows, WebShell and C2, MCP and HITL, knowledge and skills, roles and platform permissions, and system settings.
- Added `internal/app/spa_test.go` to verify build artifacts and entry routing; added `frontend-build.yml` to CI,
  changed frontend regression in `self-update.yml` to build validation, and removed the legacy-template-dependent `task-ui.yml` and browser fixture tests.

## 2026-11-15 · Deep Assessments workbench and complete pipeline

- Added two views to the exploration graph (main path / execution records), with cross-page references and paginated navigation of raw upstream/downstream nodes; archives are grouped by actual branches, cooldown rounds restart after re-referencing, vulnerabilities and manual leads stay visible, and old archive links remain readable.
- Details now show the run overview by default: planning/acceptance phase, active intents, tool activity, Pi native session status, queue counts, latest progress, and next wakeup; when nothing changes, the body is not rebuilt, preserving targeted-supplement drafts and reading position.
- Added per-intent pause, resume, priority, and targeted supplement; execution contexts are cancelled independently, supplements are persisted and sent only to the target session via Pi native steer; manual pauses cannot be bypassed by resuming the whole task or by the planner.
- Assessment reports now include related vulnerabilities readable by the current account, all independent review records, saved receipt excerpts, and source links; existing batch task behavior remains unchanged.

## 2026-11-15 · Deep Assessments start and whole-task pause

- Start/continue uniformly resumes the original Pi session; pause simultaneously cancels this assessment's planning and execution steps, clears scheduled automatic retries, and prevents late retries and background recovery queues from overriding manual pause.
- Fixed normal cancellation always being recorded as an unknown result: after resource cleanup or on manual start, terminal execution receipts matching the same task, step, session, and tool are automatically checked. Cancelled calls remain error receipts and do not count as success evidence; calls unconfirmed remotely or without reliable receipts still require verification.
- List and detail views retain start and pause entries, and verification-pending states can directly show related steps and receipts; the overview shows actual status and restart recovery settings, avoiding mistaking historical routes for active execution. Existing batch tasks remain unchanged.

## 2026-11-15 · Large-scale exploration paths and node reading fixes

- Fixed cyclic references stacking the whole group of nodes into a single column; layout now skips only back-edge hierarchy calculations, original nodes, edges, and evidence remain intact, and large numbers of nodes on the same layer use compact arrangement.
- Added locatable graph minimap navigation and relationship coloring; selecting a node outside the canvas or too small automatically locates it at a readable scale, and auto-refresh continues to preserve the user's view.
- Moved multiple target asset links into a collapsible section of the detail body to prevent the fixed action area from squeezing the body; switching between the two graphs no longer inherits a blank detail pane.

## 2026-11-15 · Deep Assessments graph reading experience

- Tidied task title, graph toolbar, and search spacing; fixed clipped focus borders on asset search and cramped controls, and added an empty-asset hint.
- Enlarged the node detail pane, supporting drag resizing and in-page expanded reading; organized content by summary, execution instructions, receipts, and sources, preserving scroll position and expanded state on refresh.
- Asset nodes use field-based details, preserving raw records and links to intents, evidence, and vulnerabilities; existing batch task logic remains unchanged.

## 2026-11-15 · Deep Assessments workspace and archiving

- Changed assessment details into a full workspace in the main content area, preserving deep links, vulnerability back navigation, and list filters; enlarged the graph canvas, allowed collapsing node details, and preserved zoom position after refresh and view switching.
- Row actions now provide start/continue, pause, details, and archive; archiving preserves evidence and associations, and archived items can be filtered and restored without automatically executing.
- Running tasks or tasks with unknown results cannot be archived, and archived tasks do not participate in automatic recovery; existing batch task logic remains unchanged.

## 2026-11-15 · Simplified new Deep Assessment creation

- Changed allowed scope to "Additional restrictions and exclusions (optional)" and also marked acceptance criteria as optional, with brief explanations and examples.
- When both fields are left empty, the full target is used; explicitly entered content remains independent. Saving drafts and existing batch task behavior remain unchanged.

## 2026-11-15 · Live fixes for Deep Assessments related-link navigation

- Periodic refresh now preserves expanded independent review records and exploration graph source references, preventing back links from disappearing while reading.
- After session expiry and re-login, restores assessment deep-link positioning and the current account's creation entry; batch task logic remains unchanged.

## 2026-11-15 · Deep Assessments dual graphs and intent queue

- Reused the existing asset library to build a shared asset graph linking assessment assets, service endpoints, and first-execution snapshots; the exploration graph now includes facts, vulnerabilities, and source relationships.
- Expanded steps into a persistent intent queue supporting asset anchoring, priority, dependencies, and status filtering; planning/acceptance uses a new Pi native session each round, while workers continue to use native resume and compaction.
- Fact, vulnerability, and asset changes trigger replanning by persistent version, rejecting stale plans and completion conclusions; new changes can wake waiting tasks, while manual pause stays paused.
- Registered assessment vulnerabilities bind the intent's original receipt, with independent review coming from another intent, appending records and syncing vulnerability status; legacy vulnerability links and existing batch task behavior are preserved.

## 2026-11-14 · Deep Assessments vulnerability association

- Registered vulnerabilities automatically bind their source assessment and step; vulnerability management groups by assessment name and supports search by assessment name and filtering by assessment ID; batch task ID, queue, and grouping semantics remain unchanged.
- Added a related vulnerabilities entry in assessment details; vulnerability details can jump back to the specific step and reproduction evidence, with positioning preserved across pagination and refresh.
- Backfilled trusted source associations for existing records, validating vulnerability and assessment permissions separately; deleting an assessment preserves the vulnerability and a source snapshot.

## 2026-11-14 · Continuous exploration and graph memory

- Removed Deep Assessments limits on task duration, cumulative tokens, planning rounds, total steps, and cumulative segment count; usage statistics and manual pause/stop are retained. Old budget-exhausted records are migrated to paused and can be resumed directly.
- Added an interactive exploration graph persisting steps, observations, execution receipts, manual leads, and Pi native compaction summaries; cold history collapses by reference, active dependencies re-expand, and original text can be searched by node.
- When there is no new progress, state is saved and periodically re-evaluated; transient model failures back off and then continue. Existing task management remains unchanged.

## 2026-11-14 · Unified Deep Assessments interface

- Moved the Deep Assessments entry below Chat, changed the main page to a full-width row list, and unified details, creation, and budget adjustment into right-side drawers.
- Supports closing the current drawer via overlay click, Esc, and the close button, preserving existing batch task behavior.

## 2026-11-14 · Standalone Deep Assessments

- Added a standalone Deep Assessments section with a default 48-hour task window, persistent plans, evidence receipts, segmented continuation, model failure backoff, and restart recovery; existing batch task management remains unchanged.
- Reuses Pi native session, compaction, Skills, tool search, structured tools, and lifecycle APIs; ambiguous tool results wait for verification, and phase end or budget exhaustion is not reported as completion.
- Added isolated recovery tests, real Pi SDK mock-model integration, and browser regression for the standalone page. The 48-hour effectiveness against real targets still awaits acceptance; see [Deep Assessments](docs/zh-CN/deep-assessments.md).

## 2026-11-14 · Restored batch task management

- Restored the v1.8.0 batch queue, creation window, and detail actions, and reverted goal tasks and the subsequent unified list and layout changes.
- Kept Deep Assessments removed and PR #383 closed; existing tasks, conversations, and historical data are not deleted, and fixes in other modules are not reverted.

## 2026-11-13 · Task Management

- Removed the Deep Assessments module; closed upstream PR #383 while keeping the general authorization and asset-ownership fixes.
- Task Management added goal tasks: persistent plans and dependencies, full Pi Agent steps, limited concurrency, result-triggered replanning, in-task process retrieval, independent acceptance, pause/resume, and direction supplements.
- Retained the batch queue; goal tasks are created as drafts, with interrupted/blocked/budget-exhausted states displayed separately from completed.

## Unreleased

- Task management currently restores the batch queue logic; see `docs/zh-CN/task-management.md`.

### Added

- Personal-edition context optimization now uniformly uses the Pi automatic policy from #399, removing legacy summary, message, and tool-output budget overrides and auxiliary request adaptations from #367. DeepSeek input savings, local-service window detection, and existing channel configuration compatibility continue to be handled by the automatic policy.

- Migrated the default Agent runtime to Pi 1.5.2: the Go tool gateway continues to handle roles, approvals, monitoring, and evidence, while chat and sub-agents connect to Pi. Added a Node Worker published by source fingerprint, streaming protocol, session recovery, and native tool search. Deployment requires Node.js >=22.19; the Eino kernel, model adapters, bridge, and all related dependencies have been removed, and the runtime supports Pi only.
- Workflow now uses a native DAG and versioned checkpoints, and the knowledge base uses its own documents, chunking, embeddings, and retrieval components. Old Eino Workflow checkpoints cannot be restored directly by the new version; complete or export old tasks before upgrading. See [Pi Migration Guide](docs/zh-CN/pi-runtime.md).
- The personal repository is officially named `Sycun/CyberStrikeAI`, and the original upstream contribution fork is renamed to `Sycun/CyberStrikeAI-upstream-fork`. Added design research documentation for task intake, phase reporting, and proactive requests (not yet launched as product features).

- AI channels support custom HTTP headers, environment variables, and session ID placeholders; saved auth headers can be safely used for connection tests, independent audit identities isolate main-channel request headers, and custom headers are not forwarded across cross-origin redirects.
- Added a proxy submenu in system settings providing fixed egress, proxy pools, minimum switch interval, and credential masking; configuration is injected only into subsequent HTTP tool processes and does not affect other Kali tools or model APIs. `http-framework-test` now supports an optional proxy pool: static/structured proxy lists and provider APIs, sticky/round-robin strategies, static fallback on provider failure, failure cooldown, and bounded switching; only GET/HEAD/OPTIONS are automatically replayed, 429 Retry-After is respected, and switch failures return a response or error without falling back to direct connections. Includes Chinese/English guides and local HTTP/HTTPS/SOCKS5 regression tests (#357).

- Added support for configuring single-agent, multi-agent, workflow, and asynchronous task execution timeout via `agent.task_timeout_minutes`: defaults to 600 minutes when unset, `0` means unlimited, and negative values are rejected at load time; continuation preserves the timer reset behavior, and per-tool timeouts still apply independently.

- The single-item download button in the vulnerability list now opens a format selection dialog supporting Markdown and Word (`.docx`); Word downloads reuse vulnerability read permissions and include only the selected vulnerability (#365).

- Added single-agent and multi-agent asynchronous conversation APIs: they return a task receipt on acceptance, and execution continues if the client disconnects; supports user-isolated idempotent submission, persistent status and result queries, explicit cancellation, and interrupted state after service restart. Synchronous APIs remain compatible.

- On startup, automatically checks all project management tables against the unified latest SQLite definition, creating missing tables and adding missing columns without maintaining a field-by-field migration list; preserves existing data and extra tables/columns, and rolls back and blocks startup if schema completion fails. HITL and notification tables are included in unified initialization, and historical vulnerability foreign-key migrations preserve extra columns, indexes, triggers, and dependency records.

### Fixed

- Fixed WebShell batch liveness checks getting stuck in "checking" when request construction failed; now uses the connection's own ID to read saved credentials and restores the button and continues processing other connections after a liveness check fails.

- Fixed audit Agent requests failing against compatible gateways that do not support the thinking field; added support for an independent compatibility profile and detects default behavior by model and endpoint.

- Fixed official OpenAI models known to support `none` still using server-default reasoning after reasoning was disabled (#366): sends and preserves the explicit disabled parameter by provider, endpoint, and model, covering Planner and forced tool selection; preserves DeepSeek and third-party compatible gateway behavior and clearly warns about tool-calling restrictions requiring Responses.

- Prevented built-in administrator lockout: rejects disabling the built-in `admin` or removing its system administrator role, preserving original profile, permissions, and sessions on failure; the UI disables the corresponding actions.

- Fixed asset management information gathering failing queries because it requested the unsupported `province` return field from FOFA by default; standardized on `region`, kept compatibility with legacy form/API field aliases, preserved province for imported assets, and corrected the intelligence field preset to `asn/org`.

- Fixed single-agent, multi-agent, role workflow, and batch tasks misclassifying downstream call timeouts as whole-task timeouts: only expiration of the task context's own deadline marks the task as timed out, and downstream failures retain their original diagnostics; overall time limits and existing retry policies remain unchanged.

- Deleting nonexistent C2 Profile and WebShell objects now uniformly returns 404, and database failures during deletion return a generic 500 message instead of exposing SQL errors; vulnerability and batch task lists without matching records uniformly return `[]`; added HTTP contract regression verification.

- Fixed stale drafts overwriting others' changes when multiple users edit tool call guard rules: only one save succeeds per version, and conflicts preserve the draft and prompt to refresh; API saves must include the ETag/If-Match from the read.

- Fixed platform role updates/deletes logging out all users: only sessions of affected role members are revoked; updates to name, description, or an equivalent permission set keep sessions valid.

- Fixed overflow in dashboard status cards, risk badges, and queue labels caused by long copy such as Russian; sidebar and risk names wrap fully, and layout adapts to the card's available width.

- Self-update restore now strictly validates recovery records, State, commits, and binary pairing before rewriting files; rejects missing, duplicate, or contradictory evidence and preserves the recoverable state.
- Editing a stopped external MCP no longer accidentally starts the connection; start/stop, configuration edits, and application restarts preserve consistent enabled/disabled state.

- Changed the login password visibility toggle to an eye icon inside the input, unified input width/height, and added keyboard focus support, a 44px touch target, Chinese/English/Russian accessibility labels, and light/dark theme support.
