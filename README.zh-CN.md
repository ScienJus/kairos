# Kairos：面向人类与 AI Agent 团队的持久协作协调层

<p align="center">
  <img src="docs/assets/kairos-logo-wordmark.png" alt="Kairos" width="520">
</p>

[English](README.md) | 简体中文 | [文档站](https://scienjus.github.io/kairos/README.zh-CN.html)

[![CI](https://github.com/ScienJus/kairos/actions/workflows/ci.yml/badge.svg)](https://github.com/ScienJus/kairos/actions/workflows/ci.yml)
[![Security](https://github.com/ScienJus/kairos/actions/workflows/security.yml/badge.svg)](https://github.com/ScienJus/kairos/actions/workflows/security.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![Kairos 在 Glama 上的评分](https://glama.ai/mcp/servers/ScienJus/kairos/badges/score.svg)](https://glama.ai/mcp/servers/ScienJus/kairos)

当多个 AI Agent 围绕同一个目标工作时，难点不只是让它们开始执行：两个会话可能重复做同一件事，结果可能随着对话关闭而丢失，人工反馈也可能无法传给下一位执行者。

Kairos 是面向人类与 AI Agent 团队的开源协作协调服务器。它让每份工作都有清楚可见的负责人，并跨会话保留结果、审核历史和下一步。

使用 Kairos：

- 两个 Agent 不会在不知情时领取同一份工作；
- 结果和交付物不会随着产出它们的会话结束而消失；
- 人可以驳回或批准结果，下一位执行者会带着这些反馈继续推进。

<p align="center">
  <img src="docs/assets/kairos-workflow.jpg" alt="Kairos Workflow 展示两个并行 Task 汇合到发布计划" width="900">
</p>

## 用两个 Codex 会话实际跑一遍

从**源码仓库**运行本地示例（需要 Go、Node.js、npm 和 curl）：

```bash
git clone https://github.com/ScienJus/kairos.git
cd kairos
make quickstart
```

使用**发布包**时，按[安装指南](docs/installation.zh-CN.md)免编译启动，并使用对应版本的示例入口。运行发布包无需 Go 或 Node.js。

按[快速体验指南](examples/quickstart/README.zh-CN.md)连接两个 Codex 会话。它们会领取不同的工作，最终任务开放时已经带上两份上游结果。

Kairos 只协调 Agent 周围的工作，不选择模型、不提供沙箱，也不取代 Agent 运行环境。Agent 可以直接通过 MCP 和 Skill 接入；Agent Daemon 则可以为配置好的运行环境自动发现并执行工作。

## 安装 Agent Skill

在 Agent 实际工作的项目目录中运行：

```bash
npx skills add ScienJus/kairos --skill kairos-agent
```

在安装器中选择目标 Agent。这条命令只安装协作指令；仍需运行 Kairos 服务并配置 MCP 连接，前提见[接入 Agent](docs/installation.zh-CN.md#接入-agent)。Kairos 仓库已包含上方快速体验所用的 Skill。

## 工作如何推进

```text
WorkItem 目标
  ↓
候选 Task → Claim 唯一责任 → 执行 + heartbeat
  ↓                              ↓
后续工作 ← Submission / Review / Failure / Artifact
```

团队通过完成 **Task** 推进一个 **WorkItem**。每个 Task 是由一个执行者在一个时段内负责的完整交付，**Claim** 则把这份责任明确下来。对于 Agent，lease、heartbeat、reaper 和 fencing 让中断变得可恢复；Submission、Review、Failure 和 Artifact 始终留在工作中，而不是随会话消失。

## 协调模式

| | Workflow | Blackboard |
| --- | --- | --- |
| 适用场景 | 主要步骤和依赖已知 | 目标已知，路径需随证据演化 |
| 图的权威 | Definition 约束合法推进 | Task Graph 共享建议 |
| 执行期间规划 | 只在预留的 optional、Review 和循环决策点判断 | 可创建、拆分、追加、关联和跳过 Task |
| 完成 | 选定路径收敛后自动完成 | 显式提交完成结果，再按策略验收 |

两种模式共用同一套发现、Claim、提交、Review、失败和 Artifact 协议。详细规则见 [Workflow](docs/whitepapers/04-workflow.zh-CN.md) 和 [Blackboard](docs/whitepapers/05-blackboard.zh-CN.md)。

## 人与 Agent 共用一套模型

控制台提供 WorkItem 总览、人工关注、Workflow 图、Blackboard Task 层级、Task Detail、Definition 编辑和 Daemon 观测。Human 可以执行 Task、审核成果、继续/从头执行失败 Workflow，以及取消 WorkItem。人工关注按 Workflow 展示一条恢复项，提供失败原因和恢复入口。小型托管文本产物可切换 Markdown 和原文预览。Workflow 产物历史按节点、执行实例和 Submission 分组；Workflow 执行上下文只提供实际直接输入的产物，详见 [Artifact 模型](docs/whitepapers/09-artifacts.zh-CN.md)。

Agent 通过无状态 Streamable HTTP MCP 和 `.agents/skills/kairos-agent` 完成“发现 → Claim → heartbeat → 提交”循环。Agent Daemon 可以自动运行同一协议，并为具体 Harness 提供 Claim-bound Executor Credential。

## 当前状态

目前，团队可以定义一个目标，让多个人或 Agent 在不冲突的情况下分别领取工作，持久保留结果与 Artifact，在人工 Review 时暂停，在中断后恢复执行，并通过控制台查看整体进度。

已实现：

- Workflow 与 Blackboard 领域语义，以及 SQLite/PostgreSQL 持久化；
- Trusted/Authenticated Mode、Identity Token、Admin Human 和 Executor Credential；
- 创建工作项时添加[原始输入](docs/api-reference.zh-CN.md#artifact)，让 Workflow 和 Blackboard 的所有执行者共享文件和 URI 引用。
- HTTP、MCP、幂等资源创建与托管/URI Artifact，支持通过 [MCP 读取托管文件](docs/api-reference.zh-CN.md#mcp-工具)；
- Human 控制台及 Identity Token 管理、Workflow 失败恢复、Blackboard 验收和 WorkItem 取消；
- Agent Daemon 连续调度、[本地 Codex 与 Claude Code 适配器](internal/daemon/cliadapter/README.md)、[Daemon 全量统计、状态筛选、执行历史和跨实例健康趋势](docs/api-reference.zh-CN.md#daemon-平台观测)与隔离 E2E 示例。

当前仍重点验证更多 Provider/平台、加固部署和补全运营视图。具体方向见 [Roadmap](ROADMAP.zh-CN.md)。

## 运行

Alpha 发布目标的使用方式见[安装发布包](docs/installation.zh-CN.md)。发布包包含双二进制和控制台，运行无需 Go 或 Node.js；版本出现在 GitHub Releases 前，本地 Snapshot 仍是候选包。

开发环境需要 Go 1.26.12+；构建控制台还需 Node.js 22.22.2+ (22.x)、24.15.0+ (24.x) 或 26+ 以及 npm。

```bash
make build
./bin/kairos-server
```

默认使用 SQLite 和 Trusted Mode。PostgreSQL、Authenticated Mode、Admin Token、反向代理、Artifact 和完整路由见 [API 参考](docs/api-reference.zh-CN.md)。

托管执行见 [Daemon 示例](examples/daemon/README.zh-CN.md)。带 Writer/Checker 修订、人工恢复与 Review 的交付见[修订循环示例](examples/review-loop/README.zh-CN.md)。`make build` 会构建 Core 和 Daemon，`make daemon-e2e` 使用脚本 Harness 验证真实二进制，不调用模型。

Authenticated Mode 下，配置的 Admin 通过普通登录框进入控制台，并从账户菜单管理 Human 与 Agent Identity Token。精确授权、Actor ID、一次性 Token 和兼容性规则见 [API 参考](docs/api-reference.zh-CN.md)。

## 文档导航

| 文档 | 职责 |
| --- | --- |
| README / [Roadmap](ROADMAP.zh-CN.md) | 当前能力 / 未来方向 |
| [白皮书](docs/whitepapers/01-core-work-model.zh-CN.md) | 稳定领域概念、协作语义与系统边界 |
| [API 参考](docs/api-reference.zh-CN.md) / [OpenAPI](docs/openapi.yaml) | 跨接口行为 / HTTP 精确契约 |
| 详细设计与决策记录 | 实现取舍、当前状态与历史背景 |
| 包内 README 与 examples | 组件运行、验证与故障边界 |

当多份文档涉及同一主题时，以职责更明确的一份为准：OpenAPI 管精确 HTTP 形状，API 参考管跨接口行为，白皮书管概念含义，README 管当前状态，Roadmap 管未来方向。

白皮书阅读顺序：

1. [核心工作模型](docs/whitepapers/01-core-work-model.zh-CN.md)
2. [执行协作](docs/whitepapers/02-execution-collaboration-model.zh-CN.md) 与 [协调语义](docs/whitepapers/03-coordination-semantics.zh-CN.md)
3. [Workflow](docs/whitepapers/04-workflow.zh-CN.md) 或 [Blackboard](docs/whitepapers/05-blackboard.zh-CN.md)
4. [Human](docs/whitepapers/06-human-interaction-model.zh-CN.md)、[Agent](docs/whitepapers/07-agent-interaction-model.zh-CN.md)、[Identity](docs/whitepapers/08-agent-identity-model.zh-CN.md) 与 [Artifact](docs/whitepapers/09-artifacts.zh-CN.md)
5. [Agent Daemon](docs/whitepapers/agent-daemon.zh-CN.md)

实现资料包括 [Daemon 验收记录](docs/agent-daemon-implementation-plan.zh-CN.md)、[Daemon 决策摘要](docs/whitepapers/agent-daemon-design-decisions.zh-CN.md)、[可观测性设计](docs/daemon-observability-design.zh-CN.md)、[Task Detail 架构](docs/task-detail-architecture.zh-CN.md)、[页面设计基准](docs/page-design-baseline.zh-CN.md) 和[前端开发手册](docs/frontend-development-handbook.zh-CN.md)。

## 社区

贡献前请阅读[贡献指南](CONTRIBUTING.zh-CN.md)。维护者发布版本时请参考[发布指南](docs/releasing.zh-CN.md)。安全问题按[安全策略](SECURITY.zh-CN.md)私密报告。

Kairos 使用 [Apache License 2.0](LICENSE) 开源。
