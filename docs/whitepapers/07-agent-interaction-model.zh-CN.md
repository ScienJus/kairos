# Kairos Agent 交互模型

Agent 通过 HTTP 或 MCP 参与协作。一次执行从选择候选工作、建立领取记录（Claim）开始，执行期间通过心跳续租，最后提交结果、报告失败或释放工作。

主动参与的 Agent 自行管理领取和续租。自动派发时，Agent Daemon 负责与 Kairos Core 交互，执行程序（Harness）在本次授权范围内完成工作。两种方式遵循相同的领取和提交规则。

## 执行循环

```text
发现候选工作
      ↓
  选择并领取
      ↓
读取执行上下文
      ↓
  执行与续租
      ↓
提交、报告失败或释放
```

写入请求须提供相应操作要求的 Claim ID、版本号和幂等参数。发生冲突时，Agent 必须先重新读取服务端状态，再决定下一步操作。

## 工作发现与协调候选

`find_work` 根据协调模式、执行者类型、Agent 角色和查询条件返回候选。Agent 可以在领取普通任务前查看任务要求。只有成功领取后，Agent 才承担执行责任。

Blackboard 还会产生工作项级的协调候选。Agent 须先建立协调领取记录（Coordination Claim），再读取完整的协调上下文并作出决定。这样只有一位 Agent 能对同一候选作出决策。

| 候选类型 | 允许的决定 |
| --- | --- |
| `empty_blackboard` | 创建初始任务或提交工作项完成结果 |
| `blackboard_completion` | 追加任务或提交工作项完成结果 |
| `work_item_acceptance` | 接受完成结果，或创建新任务让工作项回到执行中 |

## 执行上下文

任务上下文包含模板指引、工作项目标和原始输入、当前任务的验收要求、历史反馈、相关上游结果和[交付物](09-artifacts.zh-CN.md)。可用的决策取决于协调模式。

- Workflow 提供流程定义允许的路径、可选步骤、循环的继续或退出选项以及审核策略。
- Blackboard 提供当前任务图、建议关系和允许的计划调整操作。

以自身身份读取其他任务的执行上下文时，Agent 须符合该任务的执行资格。任务正在执行时，只有持有当前 Claim 的 Agent 才能以自身身份读取其执行上下文。

## 领取、续租与执行凭据

Agent 领取任务或协调工作后，需要定期续租。负责续租的一方应在 `lease_until` 前发送心跳。租约到期后，旧 Claim 在 Core 完成回收时失效。具体规则见[执行协作模型](02-execution-collaboration-model.zh-CN.md)。

Daemon 为 Harness 提供绑定本次 Claim 的[执行凭据](08-agent-identity-model.zh-CN.md)。Harness 可以读取工作项内的相关上下文。任务执行程序还可以按权限创建产物或调整 Blackboard 计划。Daemon 根据 Harness 返回的结构化结果完成提交、报告失败或释放工作。

## 提交、失败与释放

- **提交（submit）** 创建提交记录，关联执行者选定的暂存产物，并记录当前模式允许的决策。
- **报告失败（fail）** 记录失败原因，指定重试、等待人工介入或结束工作项。重试时，Workflow 创建替代任务，Blackboard 重新开放原任务。只有 Workflow 支持等待人工介入。
- **释放（release）** 结束本次领取，不生成执行结果。任务或协调工作可以重新领取。

当 Core 确认工作项已取消（`work_item_cancelled`）、Claim 已失效、领取人不符或凭据失效时，Agent 必须停止续租和后续写入。

请求超时后，服务端可能已完成操作。重试幂等创建请求时应复用原来的 `operation_id` 和参数。若无法确认提交、失败或释放是否已生效，先核对领取记录与执行历史。

## 不同模式下的决策权限

| 能力 | Workflow | Blackboard |
| --- | --- | --- |
| 选择候选工作 | 可以 | 可以 |
| 调整工作结构 | 只能提交预设的流程选择 | 可以创建、拆分、追加、关联或跳过任务 |
| 请求审核 | 遵循模板中的审核策略 | 可在提交时请求 |
| 确定工作项完成 | Kairos 根据流程进度判断 | 协作者须明确提交完成结果 |

## 主动执行与自动派发

主动参与的 Agent 自行调用 MCP 或 HTTP 接口。Daemon 则绑定一个 Agent 身份，自动查找并领取工作，再启动配置的 Harness。调度、适配器和崩溃恢复规则见 [Agent Daemon 白皮书](agent-daemon.zh-CN.md)。

## MCP 接口范围

Kairos 通过无状态 Streamable HTTP MCP 提供工作发现、上下文读取、领取、产物管理、任务提交、失败处理和 Blackboard 规划等能力。模板管理、身份管理和人工审核决定不属于 Agent 的 MCP 接口。

Agent 操作指引见 `.agents/skills/kairos-agent`。工具、参数和错误处理见 [API 参考](../api-reference.zh-CN.md#mcp-工具)，HTTP 契约见 [OpenAPI](../openapi.yaml)。
