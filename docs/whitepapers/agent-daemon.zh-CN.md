# Kairos Agent Daemon

Agent Daemon 是代表一个 Agent 身份长期运行的进程。它从 Kairos Core 获取候选工作，领取任务或协调工作，通过适配器（Adapter）启动执行程序（Harness），再将执行结果提交给 Core。

Core 决定哪些工作可以领取、谁承担执行责任以及结果是否生效。Daemon 负责本地调度、进程管理和结果核对。Harness 在本次领取授予的权限范围内执行工作。

## 架构边界

```text
Kairos Core
  候选 / Claim / 生命周期 / 持久上下文
            ↑ Identity Token
Agent Daemon
  调度 / 执行跟踪 / 心跳续租 / 结果核对
            ↓ Executor Token
Adapter → Harness / Provider / process / workspace
```

每个 Daemon 实例绑定一个 Agent 身份及其角色，使用一套 Adapter 配置。任务和协调工作共用同一个并发上限，每次调度占用一个执行槽位。

Core 不启动模型或管理工作区，也不根据遥测推断 Claim 状态。任务、审核、失败处理以及 Workflow 和 Blackboard 的规则均由 Core 执行。

## Dispatch 与 Claim

一次调度（Dispatch）跟踪一个候选从申请领取到核对最终结果的全过程。候选类型决定了需要申请的 Claim。

```text
Dispatch
├── Task Dispatch → Task Claim
└── Coordination Dispatch → Coordination Claim
      ├── empty_blackboard
      ├── blackboard_completion
      └── work_item_acceptance
```

如果领取请求的响应丢失，Daemon 沿用原 `operation_id` 核对领取结果，避免重复领取。领取成功后，Daemon 通过独立的心跳机制续租，直到 Harness 启动、执行、重试和结果确认等阶段结束。

同一次 Dispatch 可以在同一 Claim 下多次尝试运行 Harness。一旦进入 `finalizing` 状态，Daemon 就固定要提交的结果，即使响应丢失也不能改报其他结果。

## Harness 的权限

Daemon 使用身份令牌（Identity Token）领取工作，并在领取时生成高熵执行令牌（Executor Token）。Core 只保存执行令牌的哈希值。Harness 仅获得执行令牌，其权限由 Claim、操作者、工作项和权限类型共同限定。

| 权限类型 | 允许的操作 |
| --- | --- |
| `task_executor` | 读取授权范围内的上下文、原始输入和已提交产物，创建任务产物，执行获准的 Blackboard 规划操作 |
| `coordination_executor` | 读取授权范围内的上下文、原始输入和已提交产物 |

Harness 不能直接提交任务、报告任务失败、释放 Claim 或完成工作项。这些操作由 Daemon 根据执行结果使用身份令牌发起。Core 拒绝超出授权范围的请求。Claim 结束或工作项进入终态后，执行令牌立即失效。

## Adapter 边界

Adapter 负责启动和管理具体的 Harness。两个 Daemon 可以分别使用不同的 CLI 执行同一 Workflow 中的相邻任务。双方通过任务上下文、提交记录和产物交接工作，无需共享 CLI 会话或工作区。

Adapter 的四个方法都必须响应取消请求。

| 方法 | 约定 |
| --- | --- |
| `Probe` | 检查基本可用性。检查通过不保证下一次启动成功。 |
| `Start` | 成功时返回有效的 `RunRef`。只有确认本次启动没有留下仍在运行的进程后，才能返回错误。 |
| `Observe` | 返回运行状态快照。查询失败不能证明运行已经结束。 |
| `Stop` | 幂等地请求停止运行。Adapter 尽力执行，Daemon 仍需通过 `Observe` 确认运行已经结束。 |

`RunRef` 不含密钥，只在当前 Daemon 进程内使用。Adapter 可以在运行结束后清理跟踪记录。清理记录本身不会终止进程。

## 执行结果与 Core 操作

Daemon 在调用 Core 前校验结果的结构、协调模式和候选类型。下表列出各类任务结果对应的操作。

| 任务结果 | Daemon 调用 |
| --- | --- |
| `completed` | `submit_task`，提交结果及适用的产物 ID、审核请求和 Workflow 推进决策 |
| `decomposed` | `decompose_blackboard_task`，仅限 Blackboard |
| `retryable_failure` | `fail_task(action=retry)` |
| `human_intervention_required` | `fail_task(action=await_human)`，仅限 Workflow |
| `work_item_failure` | `fail_task(action=fail_work_item)` |
| `candidate_declined` | `release_claim` |

协调工作允许的决策取决于候选类型。

| 协调决策 | 适用的候选 | Daemon 调用 |
| --- | --- | --- |
| `create_task` | 三种候选 | `create_blackboard_task` |
| `submit_completion` | `empty_blackboard`、`blackboard_completion` | `submit_blackboard_completion` |
| `accept_completion` | `work_item_acceptance` | `accept_blackboard_completion` |
| `candidate_declined` | 三种候选 | `release_coordination_claim` |

较长的日志、补丁和文件应作为 Artifact 交付。服务提供方的认证或配额错误、进程崩溃、输出格式错误和 Adapter 故障属于运行时故障。Daemon 不会据此创建提交记录或将任务、工作项标记为失败。

## 运行状态与结果确认

RunState 描述一次 Harness 运行的状态，取值为 `starting`、`running`、`outcome_ready`、`runtime_failed`、`stopped` 或 `lost`。DispatchState 覆盖整个调度过程，包括领取、运行、重试和结果确认。

```text
prepared → claimed → starting → running → finalizing → finished
                       ↑          │
                       └─ retry ──┘

starting / running / finalizing → stopping → finished | lost
```

领取成功后，Dispatch 要等到 Harness 已结束或被判定为 `lost`，并且 Core 确认 Claim 已结束，才能释放槽位。`lost` 表示 Daemon 已无法确认运行状态，进程可能仍在执行。

请求超时、服务端返回 5xx 或心跳响应丢失时，Daemon 在租约的安全窗口内重试。无法及时续租时，Daemon 请求停止运行，等待 Core 恢复后核对状态。如果 Core 确认 Claim 已结束、Claim ID 已失效、持有者不匹配或工作项已取消，Daemon 立即停止续租和后续业务写入。

例如，Core 可能已经保存提交记录并结束 Claim，但提交响应在传输途中丢失。Daemon 会核对 Claim 的结束原因和对应的提交、失败、任务拆分或工作项历史。只要无法确认 Claim 是否结束，Daemon 就继续核对。确认 Claim 已结束后，Daemon 还要根据记录判断原定结果是否生效。

## 调度与重试

Daemon 在任务和协调候选之间轮转。`find_work` 的返回顺序不代表全局优先级，单个 Daemon 的轮转也不保证多个 Daemon 之间的公平性。

如果 Adapter 或服务提供方的故障影响多个候选，Daemon 会暂停领取新工作，按有上限的退避间隔调用 `Probe` 检查恢复情况。

Daemon 根据业务状态、计划和结果区分同一候选的不同版本（generation），为每个版本分别记录失败次数和领取限制。

- 在一次 Claim 内达到运行重试上限后，候选进入冷却期。多次领取后，累计失败次数达到上限时，Daemon 隔离当前版本，停止领取。
- `candidate_declined` 会释放 Claim 并直接隔离当前版本。
- 候选发生变化并生成新版本时，旧版本的限制失效。
- 健康检查恢复后，Daemon 恢复领取新工作，保留已有的冷却期、失败计数和隔离记录。

这些限制只保存在当前 Daemon 的内存中，不影响其他 Daemon 领取工作。

## 停机与崩溃恢复

Daemon 在内存中维护 Dispatch，重启后不会接管旧的运行。正常停机时，Daemon 尽力停止已知的 Harness 并释放 Claim。进程崩溃后，Core 会回收租约过期的 Claim，使对应的执行令牌失效。

租约回收只能保护 Kairos 内部状态。遗留进程可能仍在运行，工作区和外部操作的影响也可能保留。每次调度应使用独立工作区。执行不可信的工作还需要独立的操作系统用户、cgroup、容器或 Kubernetes Pod 等隔离措施。

跨进程接管还需要持久化的调度日志、独立的运行时监管机制，以及 Adapter 重新连接、观察和停止运行的能力。仅保存 `RunRef` 无法安全接管。

## 平台观测

Daemon 使用 Agent 身份令牌向 Core 上报实例快照和关键事件。上报采用尽力交付方式，失败不影响调度、领取、续租或结果处理。业务状态以 Core 的记录为准。

同一 Agent 的历史可以跨进程汇总。连接状态和当前负载按实例记录，总容量只统计最近仍在上报的实例。运行异常与业务失败分别统计。例如，Daemon 成功报告一次任务失败，说明这次结果已送达。

实例状态、事件、保留周期和控制台展示规则见[平台可观测性设计](../daemon-observability-design.zh-CN.md)。

## Agent Daemon 不变量

- 候选资格、Claim 状态和最终业务结果均以 Core 的记录为准。
- Harness 只使用本次 Claim 授予的短期凭据，且只能在授权范围内操作。
- 运行时故障不能直接记为业务失败。
- 未确认上一次 Harness 运行结束前，不能在同一 Claim 下启动替代运行。
- 领取成功后，只有在 Harness 已结束或被标记为 `lost`，且 Core 确认 Claim 已结束时，Dispatch 才能释放槽位。
- Core 的业务规则不依赖遥测、日志或 Daemon 内存中的调度状态。
