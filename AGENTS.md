# AI Native HR 开发指引

## 按任务查阅设计

- 产品范围和验收查 [PRD](docs/ai-native-hr/PRD.md)。涉及租户、员工、用工关系或任职关系时，沿用[领域术语表](GLOSSARY.md)。
- 服务边界和审批流程查[系统架构](docs/ai-native-hr/SYSTEM_ARCHITECTURE.md)。REST、gRPC 和事件变更查 [API 设计](docs/ai-native-hr/API_DESIGN.md)。
- 表结构和迁移查[数据库设计](docs/ai-native-hr/DATABASE_DESIGN.md)，结合建表基线和 `migrations/` 中的有序迁移确认当前结构。
- 改动模型调用、工具授权、RAG 或记忆时查 [AI Agent 设计](docs/ai-native-hr/AI_AGENT_DESIGN.md)。改动页面、交互或权限呈现时查[前端设计](docs/ai-native-hr/FRONTEND_DESIGN.md)。
- Go 代码、本地环境和审计查 [Go 工程约定](docs/ai-native-hr/GO_ENGINEERING_DESIGN.md)。文档间有差异时，按[文档索引](docs/ai-native-hr/README.md)核对当前基线。历史对话仅用于追溯讨论。

## 实现与验证

- 从已认证且校验过成员关系的上下文获取租户身份。租户业务查询、写入和锁定显式限定 `tenant_id`，通过所属领域的接口访问跨领域数据。
- AI 写操作通过已注册的领域工具执行，按风险等级做权限校验与人工确认。业务审批由 Workflow 执行，业务状态和账本由所属领域服务更新。
- 写操作和事件消费沿用现有审计、幂等和 Outbox/Inbox 约定。日志使用脱敏信息和关联 ID。
- 生产数据库结构变更使用有序 SQL 迁移。行为或契约有变化时，同步更新受影响的设计文档与接口示例。
- Go 变更使用根目录 `Makefile` 的检查入口。`make check` 会格式化 Go 文件并执行静态检查、测试和 lint。构建入口用 `make build` 验证，依赖变更可用 `make security` 检查。
