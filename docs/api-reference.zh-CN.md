# Kairos API 参考

[English](api-reference.md)

本页说明部署、认证、资源边界和跨接口行为。[OpenAPI 3.1](openapi.yaml) 是 HTTP 路径、字段、请求体、响应码、枚举和限制的权威契约；本页不重复逐字段 Schema。

## 启动与存储

默认使用 SQLite 和 Trusted Mode：

```bash
KAIROS_SQLITE_PATH=kairos.db \
KAIROS_LISTEN_ADDR=127.0.0.1:8080 \
go run ./cmd/kairos-server
```

设置 `KAIROS_POSTGRES_DSN` 后使用 PostgreSQL；它优先于 `KAIROS_SQLITE_PATH`。服务在接收请求前验证连接并应用内嵌 migration，显式配置的数据库不可用时启动失败。

| 配置 | 默认值 | 用途 |
| --- | --- | --- |
| `KAIROS_AGENT_CLAIM_LEASE` | `5m` | Agent Claim 默认 lease |
| `KAIROS_ARTIFACT_DIR` | `artifacts` | 托管 Artifact 根目录 |
| `KAIROS_ARTIFACT_MAX_UPLOAD_BYTES` | `16777216` | HTTP/MCP 上传内容上限 |
| `KAIROS_ARTIFACT_GC_RETENTION` | `24h` | 未提交 Artifact 与幂等记录保留时间 |
| `KAIROS_ARTIFACT_GC_INTERVAL` | `15m` | Artifact GC 间隔 |
| `KAIROS_HTTP_READ_TIMEOUT` | `60s` | 读取完整请求的总时间 |
| `KAIROS_HTTP_WRITE_TIMEOUT` | `120s` | 请求体、Handler 和响应共享的绝对 write deadline |
| `KAIROS_HTTP_IDLE_TIMEOUT` | `120s` | keep-alive 请求之间的空闲时间 |

SQLite 文件使用 `0600`。Artifact 根目录必须是专用、非根目录、非符号链接且权限为 `0700` 的路径；托管文件使用 `0600`。无法满足安全条件时服务拒绝启动，不自动放宽权限。

公网部署应由反向代理终止 TLS，并限制连接数、速率和请求体。代理的超时应略长于 Kairos 对应配置。MCP 转发到 loopback 时，上游 `Host` 应使用 loopback 目标，同时保留 `Authorization` 和 `Origin`。`403 invalid Host header` 表示代理/loopback 配置错误，不是业务冲突或 Token 过期。

`GET /healthz` 无需认证。HTTP API 位于 `/api/v1`，Streamable HTTP MCP 位于 `/mcp`。Core 与 Daemon 的完整启动示例见 [`examples/daemon`](https://github.com/ScienJus/kairos/blob/main/examples/daemon/README.zh-CN.md)。

## HTTP 约定

- JSON 字段统一使用 `snake_case`，请求对象拒绝未知字段。
- JSON 成功响应使用 `{ "data": ... }`；错误使用 `{ "error": { "code": string, "message": string } }`。
- 集合为空时返回 `[]`；真正可选的单值才返回 `null`。
- 释放 Claim、Daemon 上报和 Token 撤销返回无 Body 的 `204`。Artifact 内容使用 `application/octet-stream`。
- 列表使用 `{ "data": [...], "next_cursor": string | null }`。Cursor 不透明且与集合/过滤条件绑定。

| HTTP | 通用错误 code |
| --- | --- |
| `400` | `invalid_request` |
| `401` | `unauthenticated` |
| `403` | `forbidden` |
| `404` | `not_found` |
| `409` | `conflict` 或 `work_item_cancelled` |
| `413` | `artifact_too_large` |
| `500` | `internal_error` |

创建 WorkItem、Claim、Artifact 和 Blackboard Task 的请求可以使用稳定 `Idempotency-Key`；托管上传必须提供。相同 key 与相同参数返回原资源，参数改变时必须使用新 key。生命周期变更不重放旧响应，而是按当前状态重新判断。

## 身份与认证

### Trusted Mode

Trusted Mode 接受受信边界提供的 Header：

```text
X-Kairos-Actor-Id: codex-backend
X-Kairos-Actor-Kind: agent
X-Kairos-Actor-Role: backend
```

`kind` 默认为 `agent`。Agent 必须提供 role，Human 必须省略 role。

### Authenticated Mode

```bash
KAIROS_AUTH_MODE=authenticated \
KAIROS_ADMIN_TOKEN='<at-least-32-visible-ASCII-high-entropy-token>' \
go run ./cmd/kairos-server
```

Authenticated Mode 忽略 Trusted Header。业务路由接受 Identity Token、部署 Admin Token 映射的 Human，或绑定 Active Claim 的 Executor Token。身份管理只接受 Admin Token。

`GET /api/v1/auth/config` 无需认证，返回当前模式。`GET /api/v1/session` 返回传输层实际解析的 `id`、`kind`、`role`、可选 `display_name` 和 `can_manage_identities`；客户端不应从 Token 或 ID 前缀推导这些字段。

### Admin Token 业务身份

Admin Token 同时映射为一个稳定、绑定数据库的普通 Human Actor。它的业务权限遵循 Human 规则；管理凭据本身才能管理 Identity。

Token 必须至少 32 个可见 ASCII 字符，不含空白或控制字符。轮换后需重启所有服务实例；同一数据库保留原 Human Actor。备份必须包含整个数据库，不支持手工删除或修改该 Actor 行。

控制台只在当前标签页的 `sessionStorage` 保存凭据。退出或当前凭据收到 `401` 时清除凭据与业务缓存。不得把凭据写入 URL、WorkItem、日志或截图。

### Executor Token

Agent 创建 Task/Coordination Claim 时可附带以 `krs_claim_` 开头的 256 位随机 Token。Core 只保存 SHA-256 hash。该凭据只能在 Claim Active 期间读取绑定 WorkItem 上下文；Task Executor 可额外创建 Artifact 和执行允许的 Blackboard 非终态写入，Coordination Executor 只读。

Claim 结束后 Token 失效。完整匹配 Executor 格式但认证失败的凭据不回退到 Identity 查询。

Authenticated Mode 是同一全局信任域，不是多租户隔离。互不信任的群体必须分别部署 Kairos。

### Identity 管理与控制台

Authenticated Mode 下，配置的 Admin 通过 `/admin/identities` 中的 **Token 管理** 创建 Human 或 Agent Identity，并轮换或撤销 Token。普通 Identity Token 不能管理身份。`/session` 返回 `can_manage_identities`；前端只用它决定是否展示入口，各管理端点仍独立认证 Admin 凭据。

管理页面复用当前标签页登录，不建立第二套管理员会话。新 Token 只存在于页面内存，列表与详情接口不会再次返回明文。关闭结果、开始其他凭据操作、离开或刷新前必须复制保存。Mutation 不自动重试，因为首次请求可能已经提交；应先刷新元数据，再决定是否轮换替代 Token。

Actor ID 必须包含非空白字符，且不能等于 `.` 或 `..`。允许 Unicode 和有意义的首尾空白。HTTP 创建 Identity 时保留原值；Trusted HTTP/MCP 请求头会先去除首尾空白再校验。详情、轮换和撤销 URL 中必须把完整 Actor ID 编码为一个路径参数。

较早的未发布构建可能保存了 `.` 或 `..` ID，这些身份将无法继续认证，系统不提供自动迁移。可丢弃数据应使用新数据库；如需保留历史，必须同时迁移 Identity 与全部历史 Actor 引用。

## HTTP 资源索引

| 领域 | 主要路由 |
| --- | --- |
| 认证 | `/auth/config`、`/session` |
| Identity | `/identities`、`/identities/{kind}/{actor_id}` 及 `/token` |
| Workflow Definition | `/definitions/workflows`、`/{id}`、`/{id}/versions`、`/{id}/versions/{version}` |
| Blackboard Definition | `/definitions/blackboards`、`/{id}`、`/{id}/versions`、`/{id}/versions/{version}` |
| 发现与人工关注 | `/work`、`/human-attention` |
| WorkItem | `/work-items`、`/{id}/context`、`/completion`、`/acceptance`、`/continue`、`/start-over`、`/cancellation` |
| Coordination Claim | `/work-items/{id}/coordination-claims`、`/{claim_id}/heartbeat`、`/{claim_id}` |
| Blackboard 规划 | `/work-items/{id}/tasks`、`/relations`；Task 下的 `/decomposition`、`/children`、`/skip` |
| Task 详情与执行 | `/tasks/{id}`、`/context`、`/claims`、`/submissions`、`/failures`、`/reviews/{review_id}/decision` |
| Artifact | `/work-items/{id}/artifacts`、`/tasks/{id}/artifacts`、`/artifact-uploads`、`/artifacts/{id}/content` |
| Daemon 观测 | `/daemon-instances`、`/{id}`、`/{id}/reports`、`/{id}/events`、`/{id}/dispatches`、`/{id}/health` |

表中路径都相对 `/api/v1`。精确 HTTP 方法与 Schema 见 OpenAPI。

## 关键资源语义

### 人工关注

`GET /human-attention` 包含待审核项、可领取的 Human Task、当前 Human 已领取的执行中 Task，以及人工验收。Human 调用者还会收到 `workflow_recovery`：失败的 Workflow，或包含未被替代的失败 Task 的 Open Workflow，每个 WorkItem 一条。已取消/完成的 WorkItem、Blackboard、已被替代的失败 Task，以及已作为 `start-over` 来源的 WorkItem，不产生恢复项。分组和资格筛选先于分页，Review 保持优先。

恢复项可附带最近更新且未被替代的失败 Task（时间相同按 Task ID 升序选择），没有时为 `task: null`。操作对象是 WorkItem，而不是这个代表性 Task。控制台优先显示 WorkItem 失败说明，其次显示所附 Task 的最新失败原因，并进入现有 WorkItem 恢复入口。`continue` 成功后已解决的失败移出列表；`start-over` 后原 WorkItem 移出列表并保留历史。其他人工任务和 Review 仍独立展示。`human_task` 现在只表示 Pending 或 Working Task，客户端需识别新增的恢复类型。

### Definition 与 WorkItem

Definition ID 只允许小写 ASCII 字母、数字和连字符。创建 ID 时省略 `base_version`；追加版本必须提供当前基线，过期基线返回冲突。Definition 版本不可变。

创建 WorkItem 时用 Definition ID 和 mode 指定协作方案，服务端在事务中绑定最新版本。Workflow 实例化起始 Task；Blackboard 可从空图开始。

### Workflow 恢复

`continue` 保留原 WorkItem、成功分支、汇合和审核，并为当前失败/中断工作创建替代 Task。`start-over` 使用同一 Definition 版本、原始目标和原始输入创建新 WorkItem，并保留来源引用。

两者都不复活旧 Claim、不回放任意阶段、不自动复制旧任务产物、Review 或外部副作用。Human 应在说明中写明新执行者需要的外部成果。恢复是 WorkItem 操作，没有独立 Task 重试管理接口。

### Blackboard 完成

Task 收敛后 WorkItem 仍为 `open`。协作者可以创建后续 Task，或提交持久完成结果。只有提交后才应用 `acceptance_mode`：`none` 立即完成，`agent` 产生 Agent 验收候选，`human` 进入人工验收。

Agent 在处理 `empty_blackboard`、`blackboard_completion` 或 `work_item_acceptance` 前必须建立 Coordination Claim。创建 Task、提交完成或验收完成会在同一事务中消耗该 Claim。

### 失败与取消

`fail_task` 支持 `retry`、`await_human` 和 `fail_work_item`。Workflow `retry` 创建替代 Task，Blackboard `retry` 重新开放原 Task；`await_human` 只适用 Workflow；`fail_work_item` 终止整个 WorkItem 并结束其他 Claim。

`cancellation` 只允许 Human 调用，并要求非空原因。取消会结束 Active Task/Coordination Claim，阻止后续变更，但不改写旧结果或伪造 Task Failure。Agent 收到 `work_item_cancelled` 后必须停止写入。

### 历史与 Detail

`GET /work-items/{id}/context` 在所有生命周期状态下可读，返回规范化 Task/Relation、完整 Claim 历史和当前 Active Claim 投影。

`GET /tasks/{id}` 是查看者 Detail，返回 responsibility、outcome、current review、history、已提交 Artifact 和 capabilities；它不要求执行资格。`GET /tasks/{id}/context` 是受执行权限保护的执行上下文，不用于普通详情页。

### Artifact

#### WorkItem 原始输入

创建工作项时，`POST /work-items` 的 `inputs` 最多可包含 64 份材料。每项需要一个 `name`，去除首尾空白后必须非空且唯一。只提供链接时可用 JSON。`uri` 必须是绝对地址，不能使用 `kairos://` 等托管协议。Kairos 只保存地址。

上传文件时使用 `multipart/form-data`。把创建请求的 JSON 放在 `work_item` 文本字段里，每个文件各占一个表单字段。每项输入在 `file`（文件字段名）和 `uri` 之间选一个，同一请求可以混用文件和链接。

下面的例子假设已有 ID 为 `demo` 的 Blackboard 和本地文件 `brief.md`。将 `KAIROS_URL` 设为服务地址，`TOKEN` 设为身份令牌。这里的 `source` 是表单字段名，`brief` 是执行者看到的材料名称。

```sh
curl --fail-with-body "$KAIROS_URL/api/v1/work-items" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Idempotency-Key: report-001" \
  -F 'source=@brief.md' \
  --form-string 'work_item={
    "definition_id": "demo", "mode": "blackboard",
    "title": "撰写报告", "goal": "根据需求说明和写作指南撰写报告。",
    "inputs": [
      {"name": "brief", "file": "source"},
      {"name": "style", "uri": "https://example.org/style"}
    ]
  }'
```

上传文件必须提供 `Idempotency-Key`。原样重试会返回同一工作项，沿用旧键更改参数或文件内容会返回 `409`。文件总大小受 `KAIROS_ARTIFACT_MAX_UPLOAD_BYTES` 限制（默认 16 MiB）。JSON 最多 1 MiB，整个请求最多为文件总额度加 1 MiB。工作项、输入和起始任务一起生效。

HTTP 和 MCP 的工作项及任务上下文都在 `work_item.inputs` 中返回 `{id, name, uri}` 列表，无输入时为 `[]`。托管文件可按 ID 通过 `GET /artifacts/{id}/content` 或 `read_artifact` 读取。原始输入不能作为任务产物提交，也不计入提交历史。重试和恢复时的 ID 规则见 [Artifact 模型](whitepapers/09-artifacts.zh-CN.md#workitem-原始输入)。

#### 任务产物

HTTP `GET /tasks/{id}/context` 与 MCP `get_task_context` 使用 `staged_artifacts`、`input_artifacts`、`shared_artifacts`，替代旧的扁平 `artifacts` 字段。暂存列表只包含当前执行者拥有的 Active Claim 的未提交产物，Task Executor Credential 也可读取其绑定 Claim 的暂存元数据（任务产物提交后才能用该凭据下载）；输入与共享列表按 Submission 分组，包含 `task_id`、`submission_id`、`submitted_at`、`review_status` 和 `artifacts`。`review_status` 为 `none`（未请求审核）、`pending`、`approved` 或 `rejected`。`input_artifacts` 只列出 Workflow 的直接上游产物，`shared_artifacts` 只列出 Blackboard 的共享历史；空集合均为 `[]`。历史与输入的区别见 [Artifact 模型](whitepapers/09-artifacts.zh-CN.md#后续协作者能看到什么)。WorkItem Context 和产物列表接口仍保留所有已提交历史；查看者 Task Detail 的 `artifacts` 也保持不变。

Workflow Task Definition 可以声明必交 Artifact 名称与说明。执行者可以登记绝对外部 URI，或上传到唯一托管 Store，再在 `submit_task.artifact_ids` 中提交。暂存 Artifact 只属于创建它的 Claim，已提交 Artifact 对整个 WorkItem 可见。

托管上传使用稳定 `kairos://` URI、SHA-256 digest 和先登记后写文件的恢复流程。无引用的 Blob、过期暂存产物、pending 上传和已完成的幂等重放记录按 retention 回收；原始输入和已提交 Artifact 不由该生命周期删除。大文件应使用外部持久存储并登记 URI。

控制台可在原始输入、Task 和 WorkItem 产物历史中按需预览不超过 256 KiB 的托管 UTF-8 文本，支持 Markdown 渲染（含表格、任务列表）与原文切换。预览复用现有认证内容接口，关闭或读取超限时取消请求。这是浏览器预览上限，不改变上传或下载限制。过大或非文本文件仍可下载，外部 URI Artifact 保留为链接。预览忽略原始 HTML 和图片，只启用绝对 HTTP(S) 链接。

## 关键上限

下表便于运营评估；服务端精确校验以 OpenAPI 与实现为准。

| 范围 | 上限 |
| --- | --- |
| Workflow Definition | 100 个 Task Definition，1,000 条 Relation |
| Workflow 节点实例 | 默认每节点/WorkItem 100，可配置上限 500 |
| Blackboard WorkItem | 1,000 个 Task，10,000 条 Relation |
| Claim 历史 | 每 WorkItem 128 条 Coordination Claim；每 Task 128 条 Claim |
| Task 关联历史 | 各 64 条 Submission、Review、普通 Failure、Transition Decision 和 Artifact |
| 历史文本字段 | 32 KiB UTF-8 |
| `find_work` | 每个 candidate kind 默认 5，最大 50 |

达到历史安全上限会使 WorkItem 失败并结束 Active Claim，已接受历史仍完整保留。长内容应存入 Artifact 或外部持久存储，生命周期文本保留摘要和绝对 URI。

## Claim 租约

Agent Task Claim 和 Coordination Claim 使用 lease，Human Claim 不使用。Agent 可请求 15 秒至 30 分钟，省略时使用服务端默认值。

`lease_until` 是 reaper 最早可以回收的时间，不会在该时刻自动撤销执行权。reaper 提交回收前，当前 Agent 仍可续租或执行受保护操作；回收后旧 Claim ID 继续作为 fencing token，不能复活。

## Daemon 平台观测

`kairos-daemon` 每次启动生成新实例 ID，使用 Agent Identity Token 注册，并约每 15 秒上报快照与关键事件。遥测失败不影响调度、Claim、heartbeat 或业务结果。

Core 根据接收时间计算连接状态：45 秒内为 `reporting`，超时为 `stale`，只有明确退出报告才是 `stopped`。失联不等于 Claim 已结束。事件和调度历史按 Core 接收时间查询最近 30 天，包含起始时刻，后台清理延迟不影响查询范围。已停止上报的实例保留 90 天。

上报只允许实例所属 Agent，读取只允许 Human。快照和事件是运行观测，WorkItem、Task 和 Claim 记录才是业务权威。完整契约见[可观测性设计](daemon-observability-design.zh-CN.md)。

控制台 `/daemons` 通过以下 Human 只读接口展示运行情况。它们不增加 MCP 工具。

- `GET /daemon-instances?sort=attention` 将最近上报且暂停接单或近 24 小时有异常的实例前置，再列出上报中断、其余最近上报和已停止实例。默认按最近上报排序。列表按实例统计 24 小时内结束的调度和运行异常。列表和详情的 `active_titles` 按 Dispatch ID 关联当前标题，引用缺失或 Task 不属于该 WorkItem 时对应标题为 `null`。
- 实例列表的 `summary` 在 `agent_id` 和 `include_history` 限定的范围内统计全部实例。状态筛选和翻页只影响 `data`。即使当前筛选无匹配，仍返回完整汇总和空数组。每一页的行与汇总使用同一数据库快照，翻页期间状态可能变化。
- 使用 `status` 按连接状态筛选，默认 `all`。切换筛选时从第一页开始。`paused` 只包括仍在上报、处于运行阶段且暂停接单的实例。`incidents` 包括近 24 小时出现过运行异常的实例，失联和停止后仍可查到，每个实例只计一次。两项都可能与其他分类重叠。
- `summary.active_count` 和 `summary.slots` 只累计最近有上报的实例。前者包括省略了详情的调度。极大总数超出双精度浮点数的精确整数范围时可能取整。
- `GET /daemon-instances/{id}/dispatches` 按 Core 接收时间、实例 ID、事件序号倒序分页。每次调度取该实例和 Dispatch ID 下保留的最早序号 `dispatch_ended`，无 ID 的结束事件逐条展示。没收到结束事件时只保留已有快照和原始事件。用来源实例的 `/events?dispatch_id=...` 展开，按序号倒序分页。开始时间可用结束事件的发生时间减去耗时估算。
- `GET /daemon-instances/{id}/health?window=24h|7d` 在服务端接收时间的滚动窗口内统计。两个端点均计入，内部边界归入后一段。趋势依次返回 24 个一小时段或 7 个连续的 24 小时段。连续异常从窗口内最新一次已结束调度向前计数，到首个非异常为止。最近确认时间也限定在该窗口。重试按尝试超过一次的调度计，暂停与隔离按事件计。
- 历史和健康默认 `scope=instance`。选 `scope=agent` 时涵盖同一 Agent ID 所有保留实例，包括重启前和同时运行的进程。实时负载仍属于当前实例。Core 保留每个实例历次更新快照中的最大 `dropped_events` 值，旧 revision 不更新计数。只要范围内有实例的计数大于零，`has_gaps` 就为真，具体缺失时间未知。无丢弃报告也不保证完整。顺序只表示接收顺序，不推断跨实例因果。

执行丢失一律记为 `incident`。其余情况下，无 Claim 时的 Core 拒绝记为 `declined`，主动停止且结果未确认时记为 `stopped`，其他停止原因记为 `incident`。异常按原因汇总，执行丢失且没有具体故障原因时使用 `lost`。剩余记录中，主动拒接记为 `declined`，已确认写入的结果记为 `applied`，即使在确认过程中收到了退出请求。业务失败、请求重试和人工介入也可以是已确认的结果。其他情况为 `unconfirmed`。这些信号不改变业务状态。

## MCP 工具

MCP 与 HTTP 复用身份解析和应用层授权。身份来自传输层，不作为工具参数。Executor 会话只暴露 Profile 允许的工具，Claim 生命周期由 Agent Daemon 管理。

| 类别 | 工具 |
| --- | --- |
| 发现与上下文 | `find_work`、`get_task_context`、`get_work_item_context`、`read_artifact` |
| Task Claim 与交付 | `claim_task`、`heartbeat_claim`、`create_artifact`、`upload_artifact`、`release_claim`、`submit_task`、`fail_task` |
| Coordination Claim | `claim_work_candidate`、`heartbeat_coordination_claim`、`release_coordination_claim` |
| Blackboard 规划与关闭 | `create_blackboard_task`、`add_blackboard_relation`、`decompose_blackboard_task`、`add_blackboard_child_task`、`skip_blackboard_task`、`submit_blackboard_completion`、`accept_blackboard_completion` |

创建资源的工具要求 `operation_id`：`claim_task`、`claim_work_candidate`、`create_artifact`、`upload_artifact`、`create_blackboard_task`、`decompose_blackboard_task` 和 `add_blackboard_child_task`。相同重试返回原资源，参数改变时必须换 ID。

`read_artifact` 接受上下文中的 `artifact_id` 和可选的字节偏移量 `offset`（默认 0）。每次最多读取 8 KiB 原始字节，结果在 `content` 中。每段按自己的 `encoding` 解码。有效且不含 NUL 的 UTF-8 文本返回 `utf-8`，其他内容返回标准 `base64`。把 `next_offset` 作为下一次的 `offset`，直到其值为 `null`。空文件返回空文本。偏移量为负数，或非零偏移量达到或超过文件长度时，工具返回错误。

每次读取都复用 HTTP 下载的授权规则。Task 与 Coordination Executor Token 只能在 Claim 有效期间读取绑定 WorkItem 内的托管原始输入和已提交文件。暂存文件仅允许持有该活跃 Claim 的普通身份读取。Kairos 不代为访问外部 URI。

`upload_artifact` 接受不带 data URI 前缀的标准 Base64，只适合小文件；大文件应通过 `create_artifact` 登记持久外部 URI。

项目 Codex 配置位于 `.codex/config.toml`，执行指引位于 `.agents/skills/kairos-agent/SKILL.md`。
