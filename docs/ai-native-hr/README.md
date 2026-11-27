# AI Native HR 设计文档

本目录整理自 ChatGPT 对话“设计AI原生HR系统”。

## 文档权威顺序

实现和评审以当前设计文档为准，按 PRD → 系统架构 → 数据库与 API 契约 → Agent、前端和工程约定逐层展开。遇到冲突时，先以更新且更具体的契约文档为准，并在本次修改中同步相关文档。

`SOURCE_CONVERSATION.md` 仅用于追溯讨论背景，不是产品或技术规范。它包含不同时期的草案，不能据此新增或覆盖需求。当前状态以本索引所列文档及仓库实际代码为准。

## 文件

- [产品需求文档（PRD）](PRD.md)：产品范围、角色、用户场景、AI 需求和 MVP 计划。
- [系统总体架构设计](SYSTEM_ARCHITECTURE.md)：技术分层、服务边界、Agent、Workflow 和部署架构。
- [数据库完整设计](DATABASE_DESIGN.md)：领域关系、租户隔离、数据保护、索引策略和实施约定。
- [MySQL 8 建表脚本](DATABASE_SCHEMA.sql)：各业务域的表结构、主键、索引和同域约束。
- [AI Agent 详细设计](AI_AGENT_DESIGN.md)：Runtime、Tool Registry、Context Builder、RAG、Memory、安全、评测和运行流程。
- [API 设计](API_DESIGN.md)：REST、gRPC/Proto、NATS CloudEvents、事件 Schema、幂等与错误约定。
- [前端设计](FRONTEND_DESIGN.md)：管理端与员工 H5 页面、组件职责、关键交互、AI Run 状态及权限控制。
- [Go 工程初始化](GO_ENGINEERING_DESIGN.md)：Monorepo、依赖版本、代码检查、本地基础设施、审计和合规边界。
- [领域术语表](../../GLOSSARY.md)：统一租户、员工、用工关系和任职关系等概念。
- [运维手册](OPERATIONS.md)：可观测性（指标/追踪/健康检查）、告警建议、备份恢复、迁移升级与常见故障排查。
- [验收报告](ACCEPTANCE.md)：自动化检查、功能范围、容器化阶段缺陷记录与端到端闭环验证。
- [历史对话摘录](SOURCE_CONVERSATION.md)：仅作背景留档，不作为实现依据。
- [契约源与校验说明](../../scripts/contracts/README.md)：契约源目录、各项校验脚本职责与失败时的处理方式。
- [冒烟脚本说明](../../scripts/smoke/README.md)：七条冒烟脚本的覆盖范围、前置条件与运行方式。

数据库方案沿用 PRD 和架构文档中的共享 Schema、租户隔离、领域服务边界、AI 通过业务工具访问数据等约束。

Go 工程根目录提供 `make init`、`make up`、`make check`、`make security` 和 `make build` 工作流。详见 [Go 工程初始化文档](GO_ENGINEERING_DESIGN.md)。
