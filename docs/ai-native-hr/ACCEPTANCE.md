# 验收报告（按设计文档）

本报告记录项目按 `docs/ai-native-hr/` 设计文档实现的验收状态，命令均可复现。

## 1. 自动化检查

| 检查 | 命令 | 结果 |
| --- | --- | --- |
| 格式化 / 静态检查 / 单元与集成测试 / lint | `make check` | 通过，lint 0 issues |
| 二进制构建 | `make build` | `bin/gateway-api`、`bin/event-worker` 构建成功 |
| 库结构与迁移静态校验 | `make db-check` | 通过：111 张基线表、7 个有序迁移、10 个新增列 |
| 契约一致性 | `make contracts-check` | 42 项检查通过；171 个操作 / 133 条路径 / 15 个事件 / 4 个 proto |
| 前端类型与测试 | `cd apps/web && npx vue-tsc --noEmit && npx vitest run` | 14 个测试文件 60 项测试通过 |
| 前端构建 | `cd apps/web && npx vite build` | 构建成功 |
| 真实后端端到端 | 启动网关 + 冒烟脚本 | 26 项检查全部通过 |

## 2. 功能范围

### 平台底座
租户与成员、角色权限与数据范围、审计、幂等、事务性 Outbox/Inbox、CloudEvents、统一问题详情（RFC 9457）、ETag/If-Match 乐观并发、游标分页、加密（AES-GCM + 字段级密文）。

### 组织人事
法人主体、部门树、岗位、职级；员工档案与字段级授权；用工关系与任职关系（含主职约束）；入职/转正/离职单据与工作流联动。

### 假勤
规则版本、假期类型与额度台账、请假预览/提交/撤回、审批联动、额度占用与回滚、自助查询。

### 知识库与 RAG
知识库与文档、上传会话（HMAC 上传令牌）、定稿索引、片段加密存储、文档 ACL（成员/角色/部门 + acl_version）、授权检索与引用回查、片段向量持久化与混合检索、Qdrant 外部索引同步与后台对账。

### AI 运行时
会话、异步 Run、SSE（Last-Event-ID 续传）、确认卡（一次性令牌 + 动作哈希）、记忆、工具注册与权限校验、Mock 与 OpenAI 兼容网关、失败降级、用量计量、回答反馈、护栏事件、评测执行与记录。

### 通知与分析
站内信收件箱（未读数/已读/全部已读）、工作流事件通知；员工规模、入职离职、假期等指标。

### P1 业务域
招聘（需求/岗位/候选人/申请/面试/Offer 与阶段流转）、薪酬（结构版本、有效期档案、核算、审批发布工资单、自助查看）、绩效（周期、模板、多来源评价、等级分布、目标）、培训（课程、场次、报名、完成与成绩密文）。

### 跨域联动
候选人接受 Offer 后自动创建入职单据，并回写候选人转换字段；需求未指定岗位时跳过并告警。

### 内部 gRPC
4 个服务（Employee/Attendance/Workflow/Knowledge，11 个 RPC）实现、身份拦截器（fail-closed）、可选监听与优雅关闭、bufconn 测试。

## 3. 待补齐接口（交叉校验发现）

\`scripts/contracts/check-routes.mjs\` 将实现与契约逐条比对，以下 5 条契约已定义但 REST 尚未实现：

| 路由 | 说明 |
| --- | --- |
| \`GET /v1/tenants/{tenantId}/departments/{departmentId}\` | 部门详情 |
| \`GET /v1/tenants/{tenantId}/positions/{positionId}\` | 岗位详情 |
| \`GET /v1/tenants/{tenantId}/attendance/records\` | 考勤记录查询 |
| \`GET /v1/tenants/{tenantId}/payroll/payslips/{id}\` | 管理侧工资单详情 |
| \`POST /v1/tenants/{tenantId}/workflows/tasks/{id}/actions/act\` | 流程任务动作（gRPC 已实现） |

另外 4 条实现侧路由的差异来自自定义动作写法（\`...:confirm\`、\`:preview\`、\`:upload\`）的归一化差异，非真实缺口；脚本的归一化规则待完善后再启用 \`--strict\`。

## 4. 未覆盖项

1. **容器化生产验证**：MySQL 8.4/Redis/NATS/Qdrant/S3 编排、生产 profile 启动与迁移 0002–0008 执行，需具备容器运行环境。
2. **真实模型联调**：网关已实现并可配置，端到端联调需要外部模型 API Key。
3. **生产约定**：gRPC mTLS 终止与 sidecar 注入、事件消费者归属与分区策略需按部署环境确定。
4. **通知渠道扩展**：基线库仅定义站内信；如需邮件/短信与偏好设置属需求扩展（需新增表与迁移）。

## 5. 复现方式

```sh
make init && make up            # 需要 Docker
make check && make build && make contracts-check
make run-api-dev                # 无 Docker：SQLite + 内存缓存/消息
cd apps/web && pnpm install && pnpm dev
```

修改模型列后需 `make dev-reset` 重建内嵌库。


## 6. 路由交叉校验结论（第 63–65 轮）

`scripts/contracts/check-routes.mjs` 将实现侧路由与 OpenAPI 契约逐条比对。首轮报告 5 条「契约有、实现无」，逐条核实结果：

| 路由 | 结论 |
| --- | --- |
| `GET /departments/{departmentId}` | 已补齐（此前确实缺失） |
| `GET /positions/{positionId}` | 已补齐（此前确实缺失） |
| `POST /workflows/tasks/{id}/actions/act` | 已实现；契约用 `{id}`、代码用 `{taskId}`，参数名差异导致误报 |
| `GET /payroll/payslips/{id}` | 已实现；代码用 `{payslipId}`，同上属误报 |
| `GET /attendance/records` | 确未实现：当前考勤仅覆盖规则、假期类型、额度与请假，无打卡/考勤记录表 |

因此真实缺口只剩 `attendance/records`，它需要新增考勤记录表与迁移，属独立范围。脚本的路径参数名归一化待完善，完善前保持建议模式（不加 `--strict`）。


## 7. 收尾更新（第 66–68 轮）

### 已补齐
- **考勤打卡记录**：`attendance_punches` 模型、`GET /v1/tenants/{tenantId}/attendance/records`（按用工关系、日期范围、条数过滤），含服务测试与 HTTP 冒烟覆盖。
- **部门/岗位详情**：`GET /departments/{departmentId}`、`GET /positions/{positionId}`。
- **手机验证码接口**纳入契约：`POST /v1/session/phone-verifications`（202，含完整的 4xx/5xx 响应声明）。

### 校验能力增强
| 检查 | 命令 | 状态 |
| --- | --- | --- |
| 路由实现与契约逐条比对 | `make db-check`（含 `check-routes.mjs --strict`） | 170 / 170 操作，零差异 |
| 库结构与迁移静态校验 | `make db-check` | 111 张基线表、7 个迁移、10 个新增列 |

路径参数命名差异（`:taskId` / `:id`、`:payslipId` / `:id`）已在校验脚本中归一化，不再产生误报；该脚本以严格模式接入检查链路，防止后续契约漂移。

### 契约规模
172 个操作 / 134 条路径 / 27 个领域 / 15 个事件 / 4 个 proto，`make contracts-check` 42 项全部通过。

### 仍未覆盖
1. 容器化生产验证（MySQL/Redis/NATS/Qdrant/S3 编排、生产 profile、迁移执行）——需容器环境。
2. 真实模型端到端联调——需外部 API Key（网关与配置已就绪）。
3. 生产部署约定：gRPC mTLS 终止与 sidecar 注入、事件消费者归属与分区策略。
