# Management modules and rollback

[中文](../zh-CN/management-architecture.md) · [Architecture overview](./architecture.md)

The management UI uses the existing Go process, SQLite files and static frontend. The application owns registration and resource lifetimes. Gin handlers translate identity, input and HTTP responses. Each domain defines the read scope or write sequence it needs. Database adapters own SQL and transactions. Clients keep their existing endpoints.

This guide covers administrative views, historical records and data retention. Runtime execution and external integrations keep their existing boundaries. Coverage of deep assessments is limited to existing history, archive counts and reading stored records.

## Request and data ownership

| Stage | Entry point and owner | Behavior to preserve |
| --- | --- | --- |
| P0 Baseline | [List contracts](../../internal/handler/conversation_lists_test.go) and [four locales](../../web/frontend/tests/interface-language.spec.mjs) | Check restricted accounts, empty results, ordering across pages and errors. Record mock UI tests separately from SQLite checks. |
| P1 Assembly | [Database lifetime](../../internal/app/database_lifecycle.go) and [list routes](../../internal/handler/conversation_lists.go) | Lock the instance before recovery and open SQLite after recovery. Close connections before unlocking, including on failure. Register each route once on the protected group. |
| P2 History | [List queries](../../internal/conversation/list/query.go) and [storage adapter](../../internal/database/conversation_lists.go) | Both views share the archive filter. Chat defaults to 50 rows, caps at 1,000 and optionally returns project groups. Project history defaults to 100 and includes active and archived counts. |
| P3 Archive | [Single and batch changes](../../internal/conversation/archive/change.go) and [persistence](../../internal/database/conversation_archive.go) | Remove blanks and duplicates before applying the 100 or 20 item limit. Preserve the first archive timestamp. Roll back a state change if detaching the binding fails. |
| P4 Pages | [Archive actions](../../web/frontend/src/features/conversation-archive/useConversationArchive.js) and [requests](../../web/frontend/src/features/conversation-archive/requests.js) | Chat and project pages manage selection and refresh independently. They share requests, a drawer and result handling. Clear selection on project change. |
| P5 Settings | [Policy snapshot](../../internal/config/storage_policy.go), [policy save](../../internal/handler/storage_policy.go) and [file replacement](../../internal/handler/config_file.go) | Write, sync, reread and validate a temporary file before replacement. Publish the new snapshot only after a successful save. |
| P6 Recovery | [Project cleanup](../../internal/database/project_delete_files.go) and [restore journal](../../internal/backup/recovery.go) | Save the remaining file list after failure. Check all destinations before rolling back an interrupted restore in reverse order. Keep both database schemas. |
| P7 Audit | [Read rules](../../internal/audit/query/read.go) and [history adapter](../../internal/audit/history.go) | Apply one scope to list, detail, summary and export. Redact historical detail on read. Preserve audit writes and retention. |
| P8A Usage | [Time window](../../internal/usage/query/window.go) and [read transaction](../../internal/database/model_token_usage_read.go) | Read one snapshot per response. Align mixed timestamp formats. Distinguish missing values, zero and access denial. |
| P8B Documents | [Attachment ownership](../../internal/attachment/reference.go) and [knowledge files](../../internal/knowledge/item_files.go) | Registered ownership takes precedence over directory names. Check access to a parent separately. Preserve shared files, directory aliases and local edits. |
| P8C Permissions | [UI scope](../../web/frontend/src/lib/permission-scope.js) and [server checks](../../internal/handler/management_access_test.go) | A permission-specific scope takes precedence. Remount affected views when the account or relevant permissions change. Authorize every request on the server. |
| P8D Storage | [Capacity](../../internal/storage/inspection.go), [manual cleanup](../../internal/handler/storage.go) and [confirmation](../../web/frontend/src/pages/settings/sections/StorageCleanupActions.jsx) | Capacity includes disabled categories. The deletion estimate counts enabled ones only. Preview and cancel leave files intact. |

## API and write behavior

### Lists and archives

Chat filters by user access. Project history checks project access and existence first. On a count error the project view keeps available rows and counts, while chat reports the error. The public list has its own [OpenAPI fragment](../../internal/handler/openapi_conversation_list.go). The project list keeps its internal response shape. After a batch returns HTTP 200, inspect both `succeeded` and `failed`.

### Project ledger

Preview creates no ledger entries. Assignment, individual entries and archival can commit separately. A failure on the second entry can leave the assignment and first entry in place. An archive failure can leave every entry committed. After a timeout or lost response, verify the project, ledger, archive state and audit before deciding which items remain. A client submission lock covers the current action only. It cannot ensure exactly-once delivery across clients.

### Settings

Storage policy uses the `storage` section of `PUT /api/config` and requires `config:write`. The UI sends changed fields and an optional `X-Storage-Base` header with their prior values. A conflicting edit returns 400. Refresh and review the current value. Older clients can omit the header and forgo that comparison. Main configuration saves keep a private backup of the original. Section saves reuse file replacement and retain their own backup and activation rules. Independent paths and settings requiring manual activation keep their existing behavior. The in-process lock and final file check cannot exclude every concurrent external editor.

### Storage

Reading policy metadata and capacity requires `storage:read`. Preview and cleanup require `storage:write`. An omitted or true `dry_run` requests a preview. A destructive request must explicitly include both `dry_run=false` and `confirm=true` in one object. Consecutive JSON documents are rejected. If the subsequent scan fails, keep the receipt and retry only the read. Check audit history and capacity if the outcome is unknown. The confirmation shows an estimate. Files can change before submission.

### Projects and documents

Project deletion returns 200 for completion, 202 for deleted records with pending file cleanup, 403 for denied access and 409 for a busy project. Retry only the remaining manifest entries. If the manifest itself could not be saved, check current ownership before retrying. Document changes attempt to restore the previous file on failure. SQLite and the filesystem do not share an atomic commit. Preserve and inspect any remaining `.previous-*` copies after an abrupt shutdown.

## Verification and rollback

1. Use temporary databases, configuration and ordinary text files in an isolated directory. Check [archive failures](../../internal/handler/conversation_archive_contract_test.go), [settings conflicts](../../internal/handler/storage_policy_test.go), [project cleanup](../../internal/handler/project_cleanup_contract_test.go), [shared documents](../../internal/knowledge/item_files_test.go) and [cleanup previews](../../internal/handler/storage_cleanup_test.go).
2. Compare status codes, fields, visible IDs and order across versions. Check [audit export](../../internal/handler/audit_contract_test.go), [usage windows](../../internal/handler/token_usage_contract_test.go) and [attachment visibility](../../internal/handler/attachment_access_test.go). Add a record with the candidate, then reopen the same copy twice with each version.
3. Restore a read adapter or registration point independently. Keep one registration per method and path. Roll back chat and projects independently with corresponding sources, translations and static files from the same build. Switch audit reads and exports separately while keeping audit writes enabled.
4. Pause affected writes when their outcome is unknown. Retain copies, receipts and logs. Restore only affected configuration fields, preserving later edits. If a restore journal check fails, preserve the files and rehearse recovery on an isolated copy. Reverting application code cannot undo a completed deletion.

See [Audit and monitoring](./audit-and-monitoring.md), [Usage reporting](./token-usage-monitoring.md) and [Role permissions](./rbac.md).
