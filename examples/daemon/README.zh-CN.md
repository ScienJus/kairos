# Agent Daemon 示例

[English](README.md)

此示例启动独立的 Authenticated Core/SQLite，创建 Workflow 和 Blackboard WorkItem，
再启动单 slot 的 Codex Daemon。原生 MCP [quickstart](https://github.com/ScienJus/kairos/blob/main/examples/quickstart/README.zh-CN.md) 保持独立。

需要 Linux/macOS、curl、jq、openssl、Perl（自带 POSIX 模块）、Codex CLI 0.146.0+ 和专用的 Codex 登录目录。
支持高于该最低版本的预发布构建（如 0.154.0-alpha.6.2），预发布标识和构建元数据也可含连字符（如 0.154.0-alpha-6+build-macos），仍须通过相同的执行参数和登录状态预检。
源码构建还需要 Go/Node。发布包同时提供 `kairos-server`、`kairos-daemon`，不打包 Codex
或模型凭据。先按正常 Codex 登录流程配置专用目录，然后：

```sh
KAIROS_DAEMON_CODEX_HOME=/absolute/path/codex-auth \
KAIROS_DAEMON_MODEL=your-model make daemon-example
```

此命令会启动真实模型并消耗额度。解压发布包后，使用相同环境变量执行
`sh examples/daemon/run.sh`，无需 Make。Workflow 上传一份托管文本 Artifact；Blackboard
完成单 Task 的规划、执行、completion 和 acceptance。Harness 只使用 Executor Token，
Claim 生命周期与结果提交由 Daemon 管理。示例无需读取仓库，每个候选代次只允许一次失败
Dispatch，每个 Dispatch 只启动一次 Harness。

默认绑定 `127.0.0.1:18082`，可用 `KAIROS_DAEMON_EXAMPLE_ADDR` 修改端口；继承的
PostgreSQL DSN 会被清空。凭据不会打印或出现在命令参数中。程序打印独立的私有临时目录，
保留 Core 数据及 workspace；Core 位于独立进程组，终端 SIGINT/SIGTERM 不会绕过 launcher
的清理顺序。Ctrl-C 先停止 Daemon 再停止 Core，清理期间重复信号不会中断等待，之后可手动
检查并删除目录。

Task Harness 先从 `work_item.inputs` 获取原始材料，使用 `input_artifacts` 读取本次 Workflow 直接输入，使用 `shared_artifacts` 查看 Blackboard 共享证据，使用 `staged_artifacts` 找到当前 Claim 的待提交产物。不要从同名历史文件中按时间猜输入；字段说明见 [API 参考](../../docs/api-reference.zh-CN.md#artifact)。

## 让两种 CLI 协作

在同一个 Core 中为两个 Agent 配置不同的 Role。让 `writer` 使用 Claude Code 调用 MCP 上传 Artifact，让 `checker` 使用 Codex 下载并验证直接输入。反向交接时，Claude Code 从 `get_task_context` 的 `input_artifacts` 取得 ID，调用 `read_artifact` 读取 Codex 提交的文件。两个 Daemon 分别使用各自的 Identity Token 和私有工作目录，按 [CLI 适配器指南](../../internal/daemon/cliadapter/README.md) 启动。上面的 `run.sh` 仍是单个 Codex Daemon 示例。

以下测试用两个模拟 CLI、独立身份和真实 SQLite、HTTP、MCP 检查交接，不消耗模型额度。

```sh
go test ./internal/daemon/cliadapter -run '^TestProcessAdapterWithCoreHTTPMCPAndArtifacts$/^(claude-transition|codex-to-claude)$' -count=1
```

## 不调用模型的验证

```sh
make daemon-e2e
```

该命令编译并运行真实 Core/Daemon 二进制，以脚本式假 Codex 进程执行两种示例，并验证
取消、失败抑制、崩溃后 lease/reaper 回收，以及向示例整个前台进程组发送信号时的停机顺序：
Daemon 清理期间 Core 仍可用，退出后 Claim 已释放。不调用模型。普通 `make go-test` 跳过该套
显式启用的测试，CI 单独执行。`KAIROS_DAEMON_EXAMPLE_SMOKE=1 sh examples/daemon/run.sh`
只检查示例初始化，之后退出，不启动 Harness。

运行边界见 [Adapter 指南](../../internal/daemon/cliadapter/README.md) 和
[Scheduler 指南](../../internal/daemon/README.md)。Probe 不验证模型配额；健康恢复不清空
quarantine，候选代次变化或重启才解除。撤销 Agent Identity Token 不立即撤销 Active
Executor Token，其有效性由 Claim 生命周期控制。Stop 是尽力请求；Daemon 崩溃后 Core
只回收 Claim，不清理外部进程。不可信工作应使用独立 OS 用户或容器隔离。

接入经反向代理连接 loopback 的 Core 时，在代理中将上游 Host 配置为 loopback 目标地址，规则见 [API 参考](../../docs/api-reference.zh-CN.md)。Host 拒绝属于基础设施问题，不是 Token 或 Task 失败。恢复执行前检查私有 `run-*/outcome.json` 中的运行失败原因；CLI preflight 不验证浏览器能否启动。

Workflow 示例中的 `max_task_instances_per_node` 为单节点上限，各节点分别计数，不是整个 WorkItem 的总次数。

Workflow 失败时，等待人类选择继续执行或从头执行，再重新发现并认领任务。操作入口和上下文保留规则见 [API 参考](../../docs/api-reference.zh-CN.md#workflow-恢复)。
