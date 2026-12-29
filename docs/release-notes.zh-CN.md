# 发布记录

[English](release-notes.md)

## 未发布

### WorkItem 原始输入

创建工作项时可以[上传文件或附上链接](api-reference.zh-CN.md#artifact)。在任何任务开始前，执行者就能从工作项上下文找到这些材料。工作项和任务上下文都新增了 `work_item.inputs`，已有工作项的这个字段为 `[]`。

### Daemon 运行监控

新增实例总览、全量统计与状态筛选、执行历史、运行健康和按 Agent 汇总的趋势。参见 [API 参考](api-reference.zh-CN.md#daemon-平台观测)。旧版 Daemon 可继续使用原上报协议。升级后从第一页重新加载实例和事件列表，旧游标已失效。

### 从 `v0.1.0-alpha.1` 升级

1. 停止所有共用该数据库的 Core，备份数据库和托管文件。使用 SQLite 时，为重建 `artifacts` 表和索引预留磁盘空间。
2. 只启动一个新版 Core，等待自动迁移完成。`009_daemon_monitor` 为历史事件补充调度 ID、结果分类和索引。`010_daemon_slots` 补充实例并发容量。`011_work_item_inputs` 让原始输入可以独立于任务保存，并保留所有已有产物。PostgreSQL 只需调整产物表的列、约束和索引。
3. 确认 `/healthz` 正常，并检查历史实例和任务产物，再启动其他新版 Core。不要让旧版 Core 写入升级后的数据库。

如需回退，请先停服并单独保留升级后的新增数据，再恢复备份和旧版程序。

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
