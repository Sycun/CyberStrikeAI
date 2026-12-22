# 管理端模块与回退

[English](../en-US/management-architecture.md) · [架构总览](./architecture.md)

管理端沿用一个 Go 进程、现有 SQLite 文件和静态前端。应用负责组装路由与资源，Gin 处理身份、参数和 HTTP 响应，业务模块约束读取范围或写入顺序，数据库适配器负责 SQL 和事务。业务模块按各自的查询习惯定义接口。客户端继续使用原有地址。

本页只说明管理界面、历史数据和数据保全。运行时与外部执行流程保持原有边界。深度测评只涉及既有历史记录的展示、归档计数和回读。

## 从请求到数据

| 阶段 | 主要入口与归属 | 维护时必须保留的行为 |
| --- | --- | --- |
| P0 基线 | [列表契约](../../internal/handler/conversation_lists_test.go) 与 [四语页面](../../web/frontend/tests/interface-language.spec.mjs) | 分开记录受限账号、空列表、跨页顺序和错误码。浏览器模拟与临时 SQLite 结果分别登记。 |
| P1 装配 | [数据库生命周期](../../internal/app/database_lifecycle.go) 与 [列表路由](../../internal/handler/conversation_lists.go) | 取得实例锁后先处理还原日志，再开库。失败或关闭时先释放连接，再解锁。模块在已有受保护路由组注册一次。 |
| P2 历史列表 | [会话查询](../../internal/conversation/list/query.go) 与 [存储适配](../../internal/database/conversation_lists.go) | 共用归档筛选。聊天页默认 50 条，上限 1,000，请求分组时才返回分组统计。项目页默认 100 条，另给活动数和归档数。 |
| P3 归档 | [单条及批量](../../internal/conversation/archive/change.go) 与 [状态持久化](../../internal/database/conversation_archive.go) | 先去空、去重，再检查普通批量 100 条、带总结 20 条的上限。重复归档保留原时间。解绑失败时回滚本次状态变更。 |
| P4 两个页面 | [共享归档操作](../../web/frontend/src/features/conversation-archive/useConversationArchive.js) 与 [请求](../../web/frontend/src/features/conversation-archive/requests.js) | 聊天与项目保留各自选区和刷新逻辑，共用请求、抽屉和结果提示。切换项目不能沿用上一项目的选择。 |
| P5 设置 | [策略快照](../../internal/config/storage_policy.go)、[策略保存](../../internal/handler/storage_policy.go) 与 [文件替换](../../internal/handler/config_file.go) | 临时文件写入、同步、重读并校验后再替换。保存成功后发布新的策略快照。 |
| P6 文件与恢复 | [项目清理](../../internal/database/project_delete_files.go) 与 [恢复日志](../../internal/backup/recovery.go) | 文件清理失败后保存剩余清单。中断恢复先检查全部目标，再倒序回退。应用库和知识库沿用原结构。 |
| P7 审计 | [审计查询](../../internal/audit/query/read.go) 与 [审计历史](../../internal/audit/history.go) | 列表、详情、摘要、导出共用授权范围。读取旧详情时再次脱敏。保留原写入和留存规则。 |
| P8A 用量 | [时间窗口](../../internal/usage/query/window.go) 与 [只读事务](../../internal/database/model_token_usage_read.go) | 单次响应使用同一份快照。对齐不同时间格式，区分空值、零和拒绝访问。 |
| P8B 资料 | [附件归属](../../internal/attachment/reference.go) 与 [知识文档](../../internal/knowledge/item_files.go) | 注册记录优先于目录名。原上传者能读文件时仍需另验父记录。保护共享文档、目录别名和本地编辑。 |
| P8C 权限 | [页面可见范围](../../web/frontend/src/lib/permission-scope.js) 与 [服务端校验](../../internal/handler/management_access_test.go) | 具体权限的范围优先。账号或相关权限变化时重建对应视图。服务端逐请求授权。 |
| P8D 存储 | [容量查询](../../internal/storage/inspection.go)、[人工确认](../../internal/handler/storage.go) 与 [确认框](../../web/frontend/src/pages/settings/sections/StorageCleanupActions.jsx) | 查看容量包含停用类别，清理估算只含启用类别。预览和取消都不删除文件。 |

## 接口与写入边界

### 列表和归档

聊天按用户范围查询，项目按项目授权并先检查项目是否存在。若计数出错，项目页仍返回可取得的列表与计数，聊天页返回错误。公共列表的 [OpenAPI 片段](../../internal/handler/openapi_conversation_list.go) 单独维护。项目列表沿用内部响应结构。批量返回 HTTP 200 时仍需分别读取 `succeeded` 与 `failed`。

### 项目账本

预览不写业务记录。绑定、逐条记账和归档可能分步完成。第二条失败时，第一条和项目绑定可能已经存在。归档失败时，账本可能已经写完。请求超时或响应丢失时先回读项目、账本、归档标志和审计，再判断哪些条目需要补办。页面的提交锁只覆盖当前操作，不能保证跨客户端仅提交一次。

### 设置

存储策略沿用 `PUT /api/config` 中的 `storage` 段，需要 `config:write`。页面只发送变更字段，可选请求头 `X-Storage-Base` 携带这些字段的旧值。同字段冲突返回 400，先刷新核对。旧客户端可省略请求头，此时没有页面基线冲突检查。主配置写入先保留原文件的私有备份。分区保存复用文件替换操作，保留原有备份规则与生效时机。独立保存路径和其他需要手动应用的设置沿用原行为。进程内互斥与替换前复核无法锁住所有外部编辑器。

### 存储

查看元数据和容量需要 `storage:read`。预览与执行都需要 `storage:write`。省略 `dry_run` 或传入 `true` 都只预览。执行必须在同一个请求对象里明确给出 `dry_run=false` 和 `confirm=true`。多个连续 JSON 文档会被拒绝。重新扫描失败时保留上一次回执，只重试读取。结果未知时先复核审计和容量。确认框显示估算值，文件状态仍可能在提交前发生变化。

### 项目与资料

项目删除返回 200 表示完成，202 表示业务记录已删除且仍有文件待清理，403 表示无权，409 表示忙碌。处理失败后仅重试清单中的剩余项。若清单本身也无法写回，先核对路径和当前归属。知识文档写入失败时尝试还原同目录旧副本。数据库和文件系统之间没有跨介质原子提交保证，异常断电后应保留并核对残留的 `.previous-*` 文件。

## 复核与回退

1. 在隔离目录准备临时数据库、配置和普通文本文件。核对 [归档故障](../../internal/handler/conversation_archive_contract_test.go)、[配置冲突](../../internal/handler/storage_policy_test.go)、[项目清理](../../internal/handler/project_cleanup_contract_test.go)、[共享文档](../../internal/knowledge/item_files_test.go) 和 [清理预览](../../internal/handler/storage_cleanup_test.go) 的回读断言。
2. 比较旧版与候选版的状态码、字段、可见 ID 和顺序，分别检查 [审计导出](../../internal/handler/audit_contract_test.go)、[用量窗口](../../internal/handler/token_usage_contract_test.go) 和 [附件范围](../../internal/handler/attachment_access_test.go)。在同一副本写入候选记录，再由旧版和候选版重复打开。
3. 读路径可按入口恢复旧注册或适配器，保证同一方法和路径只注册一次。聊天页和项目页可分别回退。恢复对应源码、词条及同一构建的静态文件。审计读取和导出分别切换，审计写入保持开启。
4. 写入状态不明时暂停受影响的写入口，保留副本、回执和日志。配置只恢复涉及的字段并保留后续人工修改。还原日志校验失败时保留现场，在独立副本演练恢复。切换程序版本无法撤销已经完成的删除。

详见[审计和监控](./audit-and-monitoring.md)、[用量统计](./token-usage-monitoring.md)与[角色权限](./rbac.md)。
