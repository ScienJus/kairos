# 发布记录

[English](release-notes.md)

## 未发布

### WorkItem 原始输入

创建工作项时可附加[文件与外部引用](api-reference.zh-CN.md#artifact)。两种执行上下文均新增 `work_item.inputs`，已有工作项返回 `[]`。迁移 `011_work_item_inputs` 保留原有任务产物，重建 SQLite 的 Artifact 表并调整 PostgreSQL 的来源约束。请遵循下方备份与单 Core 升级步骤，为 SQLite 的表和索引重建预留空间。

### Daemon 运行监控

新增实例总览、全量统计与状态筛选、执行历史、运行健康和按 Agent 汇总的趋势。参见 [API 参考](api-reference.zh-CN.md#daemon-平台观测)。旧版 Daemon 可继续使用原上报协议。升级后从第一页重新加载实例和事件列表，旧游标已失效。

从 `v0.1.0-alpha.1` 升级时先停掉使用同一数据库的所有 Core，备份数据库和托管产物。先启动一个新版 Core，等待自动迁移 `009_daemon_monitor`、`010_daemon_slots` 和 `011_work_item_inputs` 完成。SQLite 和 PostgreSQL 都会为已有事件回填调度 ID 和结果分类并建立索引，同时回填已有实例的并发容量。耗时取决于保留的事件和实例数量。确认 `/healthz` 正常且历史实例可查看后再启动其余新版 Core。避免混用旧 Core 写入。回退时停服并恢复升级前备份及旧二进制，此后写入的数据需另行保留。

### 首次使用接入

空的创建工作弹层现在说明协作方案前置条件，并提供 Workflow 编辑器或 Blackboard 资料架入口。[安装指南](installation.zh-CN.md#接入-agent)补充独立安装 Skill 与 MCP 配置步骤。新包包含 quickstart、Skill、本地 Codex 配置及配套文档，可用 `sh examples/quickstart/run.sh` 免编译运行；脚本会打印包含实际端口的 MCP URL。已有 `v0.1.0-alpha.1` 附件保持原样，无需 API 或数据库迁移。

### 产物预览

Task 与 WorkItem 产物历史支持直接预览小型托管文本成果，可切换 Markdown 和原文并保留下载。预览沿用现有内容读取权限，无需 API 或数据库迁移。边界见 [产物预览说明](api-reference.zh-CN.md#artifact)。

### 人工关注中的 Workflow 恢复

人工关注新增 `workflow_recovery` 条目，显示失败原因并进入 WorkItem 恢复入口。客户端需识别新类型；此前作为 `human_task` 返回的失败 Task 改为按 WorkItem 聚合。筛选和移出规则见 [API 参考](api-reference.zh-CN.md#人工关注)。本变更基于 `v0.1.0-alpha.1`，不需要数据库迁移，也不改变恢复命令。

恢复项查询只扫描一次 Start Over 来源，避免 WorkItem 积累后按候选反复扫描全部历史。

### 首个 Alpha 候选版本

目标为面向早期试用的 `v0.1.0-alpha.1`，不承诺生产可用。范围包括 Workflow/Blackboard 协调、认证 HTTP/MCP、操作控制台、托管 Artifact、Core/Daemon 双二进制和隔离示例，使用方式见[安装指南](installation.zh-CN.md)。这不是发布公告，Snapshot 仍是未发布的候选包。

发布流水线验证 Linux/macOS 发布包的无模型本机执行；实际 Provider/CLI 组合的验证范围更窄。不保证 API/Schema 兼容、跨版本升级或生产备份恢复；Daemon 崩溃后的执行清理可能需要操作员介入。macOS 包没有 Developer ID 签名或公证。

### 执行上下文的破坏性变更

HTTP Task Context 与 MCP `get_task_context` 的扁平 `artifacts` 字段替换为 `staged_artifacts`、`input_artifacts` 和 `shared_artifacts`。升级服务时需同步更新客户端与 Agent 指令；仓库控制台和 Skill 已使用新字段。输入/共享分组携带准确的 Task/Submission 来源与审核状态，详见 [API 参考](api-reference.zh-CN.md#artifact)。

本变更以尚无正式发布的 API 版本为前提。不需要数据库迁移：持久化 Artifact、Submission 与 Workflow 输入记录均保持不变。WorkItem Context、产物历史查询和查看者 Task Detail 的 `artifacts` 集合保持不变。

WorkItem 的产物历史整体默认折叠，避免长结果挤占工作图和验收入口；含文件路径的来源标题在窄屏可收缩换行。控制台的 Workflow 产物历史按 node → 执行实例 → Submission 分组，Blackboard 按独立 Task → Submission 分组；Task Detail 直接展示提交历史。展示审核状态和反馈，默认折叠较早的执行与提交。
