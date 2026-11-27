# 验收报告（按设计文档）

本报告记录项目按 `docs/ai-native-hr/` 设计文档实现的验收状态，命令均可复现。

## 1. 自动化检查

| 检查 | 命令 | 结果 |
| --- | --- | --- |
| 格式化 / 静态检查 / 单元与集成测试 / lint | `make check` | 通过，lint 0 issues |
| 二进制构建 | `make build` | `bin/gateway-api`、`bin/event-worker` 构建成功 |
| 库结构与迁移静态校验 | `make db-check` | 通过：113 张基线表、10 个有序迁移、12 个新增列；路由严格对齐 213 条；196 个处理器全部校验权限；前端 API 覆盖 109 条路径 |
| 契约一致性 | `make contracts-check` | 48 项检查通过；215 条路由 / 165 条路径 / 27 个领域 / 23 个事件 / 4 个 proto |
| 前端类型与测试 | `cd apps/web && npx vue-tsc --noEmit && npx vitest run` | 28 个测试文件 92 项测试通过 |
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
1. 真实模型端到端联调——需外部 API Key（网关与配置已就绪）。
2. 生产部署约定：gRPC mTLS 终止与 sidecar 注入约定。
3. 通知渠道扩展（邮件/短信与偏好表）——基线库仅定义站内信，属需求扩展。
4. 可观测性告警与指标看板（trace 已验证，尚无告警规则）。

> 容器化生产验证与事件消费者归属已在第 8、9 节完成。

## 8. 容器化生产验证（Docker 环境就绪后）

### 环境
`make up` 启动 MySQL 8.4、Redis 7、NATS 2.15（JetStream）、Qdrant、SeaweedFS（S3）、Jaeger，
全部 healthy；`hrms` 库应用基线 + 迁移 0002–0008，共 **111 张表**，所有迁移列就位。

### 运行验证
| 项 | 结果 |
| --- | --- |
| 网关（生产配置） | `db=mysql broker=nats`，监听 127.0.0.1:18080 |
| event-worker | `ready:true`，`/healthz` `/readyz` 均 200 |
| 端到端冒烟 | `make smoke` 26 项通过 |
| Outbox 中继 | 积压 0，事件已投递 JetStream |
| 链路追踪 | Jaeger 出现 `gateway-api` / `event-worker` 两个服务 |

### 验证中发现并修复的生产缺陷
这些缺陷在 SQLite + 内存依赖的本地配置下**完全无法暴露**：

| # | 缺陷 | 影响 | 修复 |
| --- | --- | --- | --- |
| 1 | `compose.yaml` 只挂载迁移 0002–0005 | 生产库缺 0006–0008 的列 | 补齐三个挂载 |
| 2 | MySQL 应用账号只有 4 张表的列级权限 | API 启动即失败（读权限目录被拒） | 改为全库 DML（DDL 归 root） |
| 3 | JetStream durable 名含点号（`workflow.submission` 等） | 四个事件消费者全部订阅失败 | broker 适配层规范化名称，并包装底层错误 |
| 4 | SeaweedFS 身份缺 Admin | `autoCreateBucket` 返回 403 | 本地 profile 增加 Admin 并注明生产应预建 bucket |
| 5 | SeaweedFS 每节点默认 5 个 volume | 新集合无卷可用，上传 500 | `-volume.max=64` |
| 6 | worker readiness 在消费者注册前计算 | `/readyz` 恒 503，生产会反复重启 | 调整 `RunBackground` 与 `Ready` 顺序 |
| 7 | API 与 worker 都注册事件消费者 | 消费归属不明 | 新增 `HR_CONSUMER_ROLE=api\|worker\|both` |

## 9. 并发与一致性验证

`make smoke-concurrency` 与 `make smoke-idempotency` 在生产栈上执行真实并发请求。

| # | 缺陷 | 现象 | 修复 |
| --- | --- | --- | --- |
| 8 | 招聘创建幂等从未生效 | 相同 `Idempotency-Key` 并发创建出 5 条需求 | 构造函数保存 store；接入 Reserve/Complete |
| 9 | 部门/岗位/员工乐观锁竞态 | 6 个相同 If-Match 请求中 4 个成功 | 版本条件下推到 UPDATE，按 RowsAffected 判冲突 |
| 10 | 培训重复报名 | 并发触发唯一索引返回 500 | 识别重复后回查重放 |
| 11 | 培训容量超卖 | 统计与插入之间存在竞态 | 事务内 `SELECT ... FOR UPDATE` 锁场次行 |
| 12 | 薪酬月并发重复 | 唯一索引冲突返回 500 | 回查并返回已有薪酬月 |
| 13 | 部门/知识库并发重复 | 唯一索引冲突返回 500 | 返回 409 业务冲突 |

### 验证结果
- 乐观锁：并发 6 请求 → **1 成功 + 5×412**
- 幂等：并发 5 请求 → **只产生 1 条**；顺序重试重放；同键异体 409
- 全部检查：`make check`、`make build`、`make db-check`（含路由严格对齐）、`make contracts-check`、前端 64 项测试均通过

### 不可在此层验证的行为
- 培训容量多人抢座：报名为「本人」语义，需多个真实员工账号；改由服务层行锁 + 单元测试保证
- 真实模型调用：需外部 API Key

## 10. 业务链路与安全验证

### 深度业务链路（`make smoke-business`）

在生产栈上逐项验证跨模块流程，全部通过：

| 链路 | 步骤 |
| --- | --- |
| 招聘 → 入职 | 需求→发布→候选人→申请→逐阶段推进（screening/interview/offer）→创建 Offer→发放→候选人接受→**自动生成入职单据** |
| 薪酬 | 创建结构→启用→薪酬档案→开启薪酬月→执行核算（含员工明细）→审批 |
| 绩效 | 创建模板（加权分节）→创建周期→开启→创建评价→提交（总体等级 + 分节评分）→等级回显 |

### 安全与权限（`make smoke-security`）

| 场景 | 结论 |
| --- | --- |
| 知识库全链路 | 建库→上传→定稿→检索命中 |
| ACL 替换 | `PUT /knowledge/documents/{id}/acl` 生效，创建者保留可见 |
| 引用回查 | 权限变更后引用查询不产生 5xx |
| AI 会话 / Run | 带幂等键创建 Run，轮询至终止状态 |
| L3 写操作确认 | 确认卡流程可推进，拒绝路径无 5xx |

### 验证边界说明

以下行为**不在 HTTP 脚本层验证**，由 Go 集成测试覆盖或受环境限制：

| 行为 | 原因 | 保障方式 |
| --- | --- | --- |
| 多成员 ACL 撤权即时失效 | 需要第二个成员账号（邀请 + 邮箱验证） | `internal/knowledge` 集成测试覆盖成员/角色/部门主体与 `acl_version` 撤权 |
| 请假提交→审批→额度扣减 | 需要员工成员账号（自助端身份） | `internal/app/ess_test.go`、`attendance_test.go` 覆盖 |
| 培训容量多人抢座 | 报名为「本人」语义，需多个员工账号 | 服务层行锁 + 单元测试 |
| 真实模型调用 | 需要外部 API Key | Mock 网关 + httptest |

### 验证资产清单

| 命令 | 覆盖范围 |
| --- | --- |
| `make check` | gofmt / vet / 全量单元与集成测试 / golangci-lint |
| `make build` | gateway-api、event-worker |
| `make db-check` | 迁移静态校验 + 实现与契约的路由严格对齐 |
| `make contracts-check` | OpenAPI / 事件 Schema / proto 与基线清单 |
| `make smoke` | 26 项基础端到端 |
| `make smoke-business` | 招聘→入职、薪酬核算审批、绩效评价 |
| `make smoke-security` | 知识库 ACL / 引用回查 / AI 确认 |
| `make smoke-concurrency` | 乐观锁并发、并发幂等 |
| `make smoke-idempotency` | 幂等重放、键复用 |
| `make smoke-approval` | 假勤三类申请端点可达、权限与自助语义正确、管理端列表可访问 |
| `make smoke-ess` | 员工自助全链路:受邀注册 → 绑定邮箱 → 接受邀请 → 请假预览 |
---

## 11. 容器化与真实环境验证（第 9–39 轮）

前序验收以本地 SQLite 与 HTTP 冒烟为主。此阶段改为在 Docker 生产栈
（MySQL 8.4 + NATS JetStream + Redis + Qdrant + SeaweedFS）上跑完整链路，
并以「PRD 功能点逐项核对 + 端到端行为验证」为主线，共修复 33 个缺陷。

### 8.1 部署与集成缺陷（7）

| 缺陷 | 现象 | 修复 |
| --- | --- | --- |
| 迁移未挂载 | 0006–0008 在容器内未执行，列缺失 | compose 挂载 migrations 目录 |
| MySQL 授权过窄 | 无法读取权限目录 | 补齐租户账号授权 |
| JetStream durable 名含点 | nats: invalid consumer name | durable 名规范化 |
| SeaweedFS Admin 权限缺失 | 上传 500 | 开启 Admin 并限制卷大小 |
| SeaweedFS 卷不足 | No writable volumes | 设置 -volume.max=64 |
| worker readyz 早于消费者注册 | 就绪检查始终失败 | 消费者注册完成后再置就绪 |
| API 与 worker 双订阅 | 事件被消费两次 | 引入 HR_CONSUMER_ROLE 分流 |

### 8.2 并发与幂等缺陷（7）

幂等从未生效（构造器丢弃 store、Reserve/Complete 未被调用）；部门/岗位/员工
乐观锁竞态（版本号改为 UPDATE 条件，0 行返回 412）；培训重复报名 500、
容量超卖（SELECT ... FOR UPDATE）；薪酬周期/部门/知识库并发重复创建。

### 8.3 平台机制注册遗漏（5）

新业务接入既有平台机制时漏掉注册点，是本阶段最隐蔽的一类缺陷：

| 缺陷 | 现象 | 修复 |
| --- | --- | --- |
| 新增权限码未定义 | 补卡/班次/排班端点对所有人 403 | 补齐 7 个权限码定义 |
| 新权限码未分配给角色 | 新增业务全部不可用 | 补齐角色模板授权 |
| 假勤事务无审批人解析 | 审批实例创建即 blocked | 假勤域提供事务到用工关系映射 |
| 提交事件映射缺失 | 加班/出差/补卡不触发审批 | 补齐事件到事务类型映射 |
| 模板名显示原始代码 | 模板列表显示 overtime_application | 补齐中文模板名 |

这类缺陷单元测试无法发现（测试使用 nil authorizer 与 fake resolver），
只有端到端跑真实链路才暴露。已用三重校验的权限目录一致性测试、
提交事件覆盖测试、模板名测试固化。

### 8.4 数据与计算正确性（4）

薪酬核算缺少规则集导致 500（补 RuleSet 模型与租户初始化）；
COALESCE(MAX(correction_no), -1) 扫描进无符号类型导致日考勤全 500；
DATE 列扫描进 string（SQLite 返回 RFC3339，MySQL 失败）；
三费率被按分解析截断（改 ParseFloat）。

### 8.5 跨层一致性与前端可达性（6）

权限守卫从 0 覆盖补齐到 191 个处理器全校验（白名单 16 个为认证前置端点）；
新增 check-web-api.mjs 比对前端调用与 OpenAPI（85 条路径全部匹配）；
修复前端死调用（/members 改 /memberships、知识库 retry 路径）；
补齐导航入口与 navCoverage 测试。

### 8.6 文档与实现不一致（4）

| 功能点 | 文档要求 | 原实现 | 修复 |
| --- | --- | --- | --- |
| TRAIN-003/004 | 管理员分配与学习记录 | 仅本人可报名/完成/查询 | 新增 AllowOthers 与运营者视图 |
| ATT-007 | 查询个人考勤、分析异常 | 仅有假期余额工具 | 新增两个只读 AI 工具 |
| PERF-005 | 历史归档 | 周期只能开启不能关闭 | 新增 CloseCycle |
| ESS-004 | 证明申请 | 完全未实现 | 迁移 0009 + 完整服务/API/前端 |

### 8.7 端到端闭环已验证

| 闭环 | 覆盖方式 |
| --- | --- |
| 假勤提交→双节点审批→状态回写→日结果→月度汇总 | TestHTTPAttendanceApprovalClosedLoop |
| 培训建课→发布→单座场次→报名→重放→容量拒绝→完成→记录 | TestHTTPTrainingEnrollmentClosedLoop |
| 证明申请→HR 开具/驳回→员工可见 | TestHTTPCertificateRequestFlow |
| 在职员工自助请假（邀请→邮箱验证→接受→提交→撤回） | TestHTTPEmployeeSelfServiceLeave |

### 8.8 PRD 功能点覆盖

PRD 的 46 个编号功能点（ORG/ATT/PAY/PERF/REC/ESS/SAAS/TRAIN）全部有对应实现。
其中 4 个功能点在本阶段由「文档要求与实现不一致」查出并补齐，见 8.6。

### 8.9 仍未覆盖

| 项 | 原因 | 现状 |
| --- | --- | --- |
| 真实模型网关调用 | 需外部 API Key | Mock 网关 + httptest 覆盖协议 |
| 邮件/短信通道 | 未接入外部服务 | 开发信箱（DevMailer）覆盖流程 |
| 监控告警与看板 | 需外部 Prometheus/Grafana 部署 | 服务已暴露 `/metrics`（含路由级请求计数与延迟直方图）、`/healthz` 与 OTLP 追踪；告警表达式见[运维手册](OPERATIONS.md) |
| gRPC mTLS 注入约定 | 依赖基础设施 | 接口与鉴权已实现，注入方式待部署时确定 |

## 12. 第 70–147 轮补充验收

本节记录第 70 轮之后通过「文档要求 vs 实现」「写入 vs 可读」「契约 vs 代码」
三类交叉检查发现并补齐的内容。

### 12.1 新增与补齐的能力

| 能力 | 说明 |
| --- | --- |
| 通用 API 幂等 | 中间件按「方法+路径」区分操作码，响应体入库并可重放；同键不同请求体返回 409；4xx 可重放；响应体超过 1 MiB 不缓存并释放键 |
| 数据到期清理 | worker 周期清理过期幂等记录、AI 运行事件、记忆条目与超过保留期的会话（先删消息）；保留期由 `HR_AI_CONVERSATION_RETENTION_DAYS` 控制 |
| 审批动作历史 | `GET /workflows/instances/{instanceId}/actions`，可按实例查询同意/驳回/撤销记录 |
| AI 治理 | `GET /ai/tool-invocations` 查询工具调用与授权决策；分析域新增 `ai.tokens` 指标（PRD SAAS-004）|
| 员工数据导出 | `GET /employees/export` 输出 CSV，按数据范围过滤、手机号按权限脱敏、防公式注入、写审计 |
| 权限粒度 | 新增 `workflow.task.act`、`employee.document.write`、`ai.evaluation.manage`，读权限不再隐含写能力 |

### 12.2 自动化检查增强

| 检查 | 作用 |
| --- | --- |
| 事件契约漂移 | 代码中生产的事件必须登记到基线清单，反之亦然（事件 15→23）|
| 迁移挂载 | 每个 `migrations/*.sql` 必须挂载到 compose |
| 后端权限码 | 处理器校验的码必须存在；目录中的码必须被引用（保留码白名单）|
| 前端权限码 | 门控码必须存在于后端目录 |
| 前端路由 | 视图必须被路由引用；导航必须指向真实路由 |

`make contracts-check` 现为 48 项检查；`make db-check` 覆盖 213 条路由与
194 个处理器。

### 12.3 本轮查出的典型缺陷类型

| 类型 | 例证 |
| --- | --- |
| 契约与代码漂移 | 8 个事件已生产未登记；2 个事件登记但从未发出 |
| 写入但不可读 | 审批历史、工具调用记录、AI Token 用量均写入数据库却无查询入口 |
| 机制存在但不生效 | 保留策略未写入 `retention_until`；导出审计因传 nil 事务从未落库 |
| 权限码错配 | 前端 11 个门控码在后端不存在，导致页面对所有用户永久不可见 |
| 检查盲区 | 迁移未挂载、事件漂移、前后端权限码不一致此前均无机器校验 |

累计修复缺陷 59 项。所有结论均可用 `make check`、`make contracts-check`、
`make db-check` 与各冒烟脚本复现。

## 13. 第 148–208 轮补充验收

本阶段聚焦「文档要求 vs 实现」「写入 vs 可读」「契约 vs 代码」「后端 vs 前端」
四类交叉检查，累计修复缺陷 74 项。

### 13.1 新增与补齐的后端能力

| 能力 | 说明 |
| --- | --- |
| 写操作审计中间件 | 所有 2xx 写请求记录一条 `http:<METHOD>:<path>` 审计；服务层已审计的接口跳过避免重复 |
| 通知配置 | 迁移 0011 新建 `notification_settings`，按分类开关站内通知；变更写审计 |
| 权限粒度收紧 | 新增 `workflow.task.act`、`employee.document.write`、`ai.evaluation.manage`；读权限不再隐含写能力 |
| 存量权限回填 | `ReconcileRolePermissions` 在启动时为既有租户补齐新码，避免部署即 403 |
| 员工数据导出 | `GET /employees/export` 输出 CSV，按数据范围过滤、手机号按权限脱敏、防公式注入、写审计 |
| 数据导出与保留 | 到期清理覆盖幂等记录、AI 事件、记忆与超期会话；审计数据只写不删 |

### 13.2 前端补齐的十个入口

通过反向扫描「后端路由是否被前端调用」发现并补齐，使能力对用户真正可见：

| 能力 | 路由 |
| --- | --- |
| 员工数据导出 | 员工目录「导出 CSV」 |
| 通知配置 | `settings/notifications` |
| 组织基础配置（法人主体/职级/假期类型） | `settings/org` |
| 考勤规则 | `attendance/policy` |
| 考勤记录明细 | `attendance/records` |
| 薪资结构 / 薪酬档案 | `payroll/config` |
| 社保公积金 | `payroll/statutory` |
| 员工材料 | `people/documents` |
| 绩效模板 | `performance/templates` |
| 培训场次与报名 | 培训页场次面板 |

### 13.3 自动化检查增强

| 检查 | 作用 |
| --- | --- |
| 后端权限码 | 处理器校验的码必须存在；目录中的码必须被引用（保留码白名单）|
| 前端权限码 | 门控码必须存在于后端目录 |
| 前端路由一致性 | 视图必须被路由引用；导航必须指向真实路由 |
| 事件契约漂移 | 生产的事件必须登记，登记的事件必须生产 |

### 13.4 本阶段整体健康检查

| 检查 | 结果 |
| --- | --- |
| `make contracts-check` | 通过，含四类前端与契约检查 |
| `make db-check` | 113 张基线表、10 个迁移、213 条路由与契约一致、196 个处理器全部校验权限 |
| `go test ./...` | 通过 |
| `golangci-lint` | 0 issues |
| 六个冒烟脚本 | smoke / business / approval / security / concurrency / idempotency 全部 failures: 0 |
| 前端 | vue-tsc 无错误、28 个测试文件 92 项通过、vite build 成功 |

### 13.5 仍未覆盖

- 真实模型网关调用（需外部 API Key）、邮件/短信通道（需外部服务商）、
  监控看板（需 Prometheus/Grafana 部署）三项与第 12 章一致，属外部依赖。
- 审计表的归档与分区策略已给出建议（见[运维手册](OPERATIONS.md)第 8 章），
  尚未实施分区，需按上线后的真实写入量决定。

## 14. 第 209–231 轮补充验收

本阶段转向**契约与文档的一致性自动化**、**前端能力可见性收尾**与
**HTTP 参数边界校验**三类问题，累计修复缺陷 83 项。

### 14.1 新增的自动化校验

| 检查 | 作用 |
| --- | --- |
| `check-api-doc.mjs` | 契约中每条路由必须写进 API_DESIGN；文档中的路径必须真实存在 |

该检查已纳入 `make contracts-check`，当前契约 215 条路由、文档未记录 0 条。
反向验证方式：临时在文档插入一条不存在路由，检查立即失败；恢复后重新通过。

### 14.2 前端补齐的能力入口

本阶段补齐 5 个页面，其中「我的工资单」是员工自助（PRD PAY-004）此前缺失的入口：

| 页面 | 路由 |
| --- | --- |
| 薪酬配置（薪资结构 / 薪酬档案） | `payroll/config` |
| 社保公积金（地区规则 / 员工档案） | `payroll/statutory` |
| 员工材料（合同与证明归档） | `people/documents` |
| 考勤记录明细 | `attendance/records` |
| 绩效模板 | `performance/templates` |
| 员工自助工资单 | `self/payslips` |

至此「后端有接口、前端无入口」清单清零。

### 14.3 HTTP 参数边界修复

| 缺陷 | 影响 | 处理 |
| --- | --- | --- |
| 请求体超限返回 422 | 客户端误以为字段填错 | 改返回 413 `PAYLOAD_TOO_LARGE` |
| `limit` 负数 | GORM 移除 LIMIT，等于导出整表 | 强制 1..200，非法返回 400 |
| 日期参数格式错误 | 静默忽略过滤条件，返回全量数据 | 返回 422 字段错误 |
| 日期范围倒置 | 返回空列表，无法区分参数写反 | 返回 400 |

判断原则：**有歧义的参数严格校验，无歧义的前缀/筛选参数只补文档说明**。
例如审计的 `category` 是动作码前缀匹配，任意前缀都合法，因此不加枚举校验。

### 14.4 可观测性补强

工作流变量解密失败、AI 工具编码查询失败两处降级路径此前静默返回，
现已补 `slog.Warn`，保留可用性同时避免密钥轮换或数据库故障无迹可循。

### 14.5 冒烟脚本扩充

新增 `make smoke-ess`：员工受邀注册 → 绑定邮箱 → 接受邀请 → 请假预览，
覆盖真实员工自助链路。冒烟脚本增至 7 条，README 与验收表已登记。

### 14.6 本阶段整体健康检查

| 检查 | 结果 |
| --- | --- |
| `make check` | 通过，lint 0 issues |
| `make build` | `bin/gateway-api`、`bin/event-worker` 构建成功 |
| `make db-check` | 113 张基线表、10 个迁移、213 条路由与契约一致 |
| `make contracts-check` | 通过（含文档一致性、后端与前端权限码、路由一致性）|
| 七个冒烟脚本 | 全部 failures: 0 |
| 前端 | vue-tsc 无错误、29 个测试文件 93 项通过、vite build 成功 |

### 14.7 仍未覆盖

与第 13 章一致：真实模型网关、邮件/短信通道、监控看板属外部依赖；
审计表分区归档已给出建议但尚未实施。

## 15. 第 232–246 轮补充验收

本阶段以**认证安全**、**参数边界**与**文档-实现一致性**为主线，
累计修复缺陷 95 项。

### 15.1 认证与授权安全

| 缺陷 | 影响 | 处理 |
| --- | --- | --- |
| 验证码无尝试上限 | 六位验证码可被逐个枚举，覆盖注册、邮箱绑定、密码重置 | 上限 5 次，超限作废；内存与 Redis 两种实现语义统一 |
| 登录无失败锁定 | 密码可在线无限猜解 | 5 次失败 / 15 分钟窗口，成功即清零；未达上限返回统一错误避免账号枚举 |
| 刷新令牌双花 | 同一刷新令牌并发使用会换出多个有效会话 | 会话存储新增原子 `Consume`，Redis 用 `GETDEL`；实测 5 并发由「全部成功」变为「1 成功 4 拒绝」 |

### 15.2 HTTP 参数边界

| 缺陷 | 影响 | 处理 |
| --- | --- | --- |
| 请求体超限返回 422 | 客户端误判为字段错误 | 返回 413 `PAYLOAD_TOO_LARGE` |
| `limit` 接受负数 | GORM 移除 LIMIT，等于导出整表 | 强制 1..200，非法返回 400 |
| 日期格式错误被静默忽略 | 返回未过滤的全量数据 | 返回 422 字段错误 |
| 日期区间倒置 | 返回空列表，无法区分参数写反 | 返回 400 |
| 游标可构造 | 文档声称不可构造，实际可编码任意偏移 | 修正描述并限制最大偏移 100000 |

### 15.3 并发与性能

| 缺陷 | 处理 |
| --- | --- |
| 工资核算逐员工插入（N+1） | 新增批量写入，`CreateInBatches(200)` |
| 假期余额与培训容量竞态 | 核查确认已使用行锁，无需修改 |

### 15.4 可观测性

- Outbox 持续失败此前只累加计数、无人可见：第 5 次起输出 warn 日志，可按该日志配置告警；OPERATIONS 补充「无死信队列」的处置说明。
- 工作流变量解密失败、AI 工具编码查询失败两处静默降级补 `slog.Warn`。

### 15.5 前端体验与防错

| 缺陷 | 处理 |
| --- | --- |
| 自助首页加载失败显示为空 | 改为错误提示，与「确实没有数据」区分 |
| 三处不可逆操作无确认 | 停用法人主体、删除 AI 记忆、拒绝 Offer 增加二次确认并说明后果 |
| 四个新增页面提交可重复 | 增加提交中状态与 `:loading`，避免慢网络下重复创建 |

### 15.6 文档与实现一致性

| 文档 | 问题 | 处理 |
| --- | --- | --- |
| 契约 README | 路由/事件/AI 数量停留在早期 | 校准为 215 路由 / 23 事件 / 19 AI 路由 |
| 冒烟 README | 只说明 3 个脚本，实际 7 个 | 补齐用法与覆盖范围表，并接入文档索引 |
| API_DESIGN 分页 | 声称所有列表用游标分页 | 说明仅 3 个接口用游标，其余用 `limit` 有界返回 |
| API_DESIGN 游标 | 声称客户端不可构造 | 改为准确描述并说明游标不是权限边界 |

### 15.7 本阶段整体健康检查

| 检查 | 结果 |
| --- | --- |
| `make check` | 通过，lint 0 issues |
| `make build` | `bin/gateway-api`、`bin/event-worker` 构建成功 |
| `make db-check` | 113 张基线表、10 个迁移、12 个新增列、213 条路由与契约一致 |
| `make contracts-check` | 44 项契约检查 + 4 类前端检查全部通过 |
| 七个冒烟脚本 | smoke / business / approval / security / concurrency / idempotency / ess 全部通过 |
| 前端 | vue-tsc 无错误、29 个测试文件 93 项通过、vite build 成功 |

### 15.8 仍未覆盖

与第 13、14 章一致：真实模型网关、邮件/短信通道、监控看板属外部依赖；
审计表分区归档、接口级全局限流（当前仅对登录与验证码做定向限制）
已给出方向但尚未实施。
## 16. 第 247–251 轮补充验收（收尾）

本阶段聚焦部署可用性与配置组合安全,累计修复缺陷 98 项。

### 16.1 部署可用性

| 缺口 | 处理 |
| --- | --- |
| 无 Dockerfile,但文档要求「部署新版本二进制或镜像」 | 新增多阶段 Dockerfile,通过 BUILD_TARGET 选择 gateway-api 或 event-worker;静态编译、非 root 运行、运行层仅含二进制与 CA 证书。新增 make image-build 与 make image-build-worker,OPERATIONS 补 4.6 节 |
| worker 默认不消费事件 | HR_CONSUMER_ROLE 缺省值改为按进程角色决定:worker 得到 worker,API 得到 api。此前 worker 未显式配置时会正常启动、/readyz 就绪却完全不消费事件 |

镜像构建说明:本环境实际执行 docker build 时因内存上限失败(拉取 Go 基础镜像并编译全部依赖),属主机资源限制;已用与 Dockerfile 完全相同的编译参数在本机验证两个目标均可产出约 32 MB 静态二进制,并在文档中注明首次构建建议至少 4 GB 内存。

### 16.2 配置组合安全

| 风险 | 处理 |
| --- | --- |
| 生产模式可启用开发信箱 | 该信箱会把验证码与邀请令牌明文写入日志,等于交出账号接管能力。现于启动阶段直接拒绝(pro 与 HR_DEV_MAILBOX 同时成立即失败),比较时忽略大小写与空白 |

### 16.3 本阶段整体健康检查

| 检查 | 结果 |
| --- | --- |
| make check | 通过,lint 0 issues |
| make build | bin/gateway-api、bin/event-worker 构建成功 |
| make db-check | 113 张基线表、10 个迁移、213 条路由与契约一致 |
| make contracts-check | 44 项契约检查与 4 类前端一致性检查全部通过 |
| 七个冒烟脚本 | smoke / business / approval / security / concurrency / idempotency / ess 全部通过 |
| 前端 | vue-tsc 无错误、29 个测试文件 93 项通过、vite build 成功、路由一致性通过 |

### 16.4 累计成果

- 修复缺陷 98 项,覆盖契约与文档一致性、权限与鉴权、并发与幂等、参数边界、可观测性、前端体验、部署配置七类。
- 自动化校验从 44 项增至 49 项(新增接口文档一致性、前端权限码、前端路由一致性)。
- 冒烟脚本从 6 条增至 7 条(新增员工自助全链路)。

### 16.5 仍未覆盖(外部依赖)

与第 13–15 章一致:真实模型网关、邮件/短信通道、监控看板需外部服务;审计表分区归档、接口级全局限流已给出方向未实施;Docker 镜像构建需在内存充足的主机上完成首次验证。

## 17. 最终交付状态（第 252–254 轮）

### 17.1 本次补充

| 项 | 内容 |
| --- | --- |
| 迁移幂等性文档 | 此前写「迁移必须保持幂等可重放」，实际 10 个迁移都是裸 ALTER TABLE，MySQL 8 不支持 ADD COLUMN IF NOT EXISTS，重放必然报 Duplicate column。改为准确描述并补充执行台账要求 |
| 前端构建产物 | 此前用 chunkSizeWarningLimit=1600 压住警告而未真正拆分，单包 1151 KB。改为按更新频率拆 vendor 分包后，业务主包降到 205 KB（-82%），vendor 文件名稳定可长期缓存 |

### 17.2 最终验证结果（第 254 轮实测）

| 检查 | 结果 |
| --- | --- |
| 工作区 | 干净，无未提交改动 |
| `make check` | 通过，lint 0 issues |
| `make build` | bin/gateway-api 与 bin/event-worker 构建成功 |
| `make db-check` | 113 张基线表，REST 面与契约一致 |
| `make contracts-check` | 5 类检查（44 项契约 + 后端权限码 + 接口文档一致性 + 前端权限码 + 前端路由一致性）全部通过 |
| 冒烟脚本 | **7 / 7 通过**（smoke / business / approval / security / concurrency / idempotency / ess）|
| 前端 | vue-tsc 无错误，29 个测试文件 93 项通过，vite build 成功，主包 205 KB |

### 17.3 交付指标

| 维度 | 数值 |
| --- | --- |
| REST 操作 | 215（165 条路径）|
| 领域事件 | 23 |
| 数据库基线表 | 113 |
| 有序迁移 | 10 |
| 权限码 | 82，196 处处理器校验 |
| 前端视图 / 路由 / 导航 | 52 / 57 / 39 |
| 前端测试 | 93（29 个文件）|
| 冒烟脚本 | 7 条 |
| 自动化一致性检查 | 49 项（8 类）|
| 累计修复缺陷 | 100 项 |

### 17.4 七类缺陷的修复分布

契约与文档一致性、权限与鉴权、并发与幂等、参数边界与错误语义、
可观测性、前端体验与防错、部署与配置安全。

### 17.5 仍需外部条件的项

真实模型网关调用、邮件与短信通道、监控看板需外部服务与凭据；
审计表分区归档、接口级全局限流、Element Plus 按需引入已给出方向未实施；
Docker 镜像首次构建需在内存充足（≥4 GB）的主机上完成验证。
## 18. PRD 缺口补齐（第 1–2 轮）

按 PRD 逐条比对后确认的缺失功能,本阶段已全部补齐。

### 18.1 员工异动(ORG-005,P0)

**缺口**:job_assignments 表已按「保留历史」设计,但没有任何接口能创建新任职或关闭旧任职,员工入职后无法调岗、晋升或更换直属上级。

**实现**:新增 POST /v1/tenants/{tenantId}/employments/{employmentId}/assignments,权限 employee.lifecycle.manage。一次事务内关闭旧任职(valid_to = 生效日前一天)、创建新任职、写 employment_events 与审计。校验覆盖:用工关系未结束、变动原因六选一、生效日晚于当前任职起始日、目标部门与岗位须启用、不得把本人设为上级、未变化时拒绝办理。前端在人员详情页「任职历史」卡片新增「办理异动」对话框。

### 18.2 排班管理前端(ATT-003,P1)

**缺口**:shifts 与 shift-schedules 四个接口与前端 API 层均已就绪,但无任何页面调用。

**实现**:新增排班管理页,两个标签页——班次(列表与新建,含跨天标记、休息分钟、工时)与排班记录(从班次行发起排班,支持多选员工与日期区间,按区间查询结果)。门控 attendance.policy.read。

### 18.3 调休配置(ATT-005,P1)

**缺口**:加班申请支持 compensationType=pay|time_off,但选择调休的加班**审批通过后不产生任何余额**——只改状态,不建账户不记账本,员工选了调休却拿不到假期。

**实现**:内置假期类型新增 comp_time(调休);加班审批通过且补偿方式为 time_off 时,按批准分钟数入账调休账户——以(用工关系、调休类型、当月起)定位账户,不存在则创建,增加 granted_minutes 并写账本条目(来源 overtime_time_off)。幂等键 leave:overtime:<申请ID>,重复投递事件因唯一键冲突被拒。租户未预置调休类型时只记 warn 不阻断审批。

### 18.4 AI 考勤助手补卡(ATT-007,P1)

**核对修正**:上一轮评估称「AI 异常分析未实现」,实际已实现——工具名为 attendance.exceptions.analyze,会汇总迟到/早退/缺勤并生成可读报告;「发起请假」也已具备(L3 带确认)。真正缺失的只有「发起补卡」。

**实现**:新增工具 attendance.adjustment_request.submit,L3 风险等级(与请假提交一致,需人工确认),输入 punchType/punchAt/reason,调用现有 SubmitAdjustment 服务,幂等键 ai-run-adjust:<类型>:<时间>。

### 18.5 验证

| 检查 | 结果 |
| --- | --- |
| \`go test ./...\` | 通过(新增异动 3 项、调休入账 1 项测试) |
| \`make check\` | 通过,lint 0 issues |
| \`make db-check\` | 校验通过,214 implemented / 214 documented |
| \`make contracts-check\` | 6 项通过(路由 216、路径 166) |
| 前端 | vue-tsc 无错误、31 个文件 97 项测试通过、vite build 成功 |
| 冒烟 | 7 / 7 通过 |

### 18.6 仍未补齐(明确属 P2 或需外部条件)

- 多 Agent 协作、主动风险提醒(P2,无相关代码)
- SaaS 订阅、账单(PRD 明确「扩展在平台空间」,不属首版)
- 绩效/培训的 PRD 细项中未覆盖部分(如绩效目标制定与调整、培训考试)尚未逐条核对
- 真实模型网关、邮件短信通道、监控看板需外部服务
## 19. PRD 缺口补齐（第 3 轮）

继续逐条比对 PRD,本轮补齐绩效与培训两个域的缺失能力。

### 19.1 绩效目标管理闭环(PERF-003)

**缺口**:只有 AddGoal(向草稿评价追加目标),目标创建后永远停在 draft——没有「主管确认」,也无法记录进度。PRD 要求「员工目标制定、主管确认和目标调整」。

**实现**:新增 GoalConfirmed 状态;PATCH /performance/goals/{goalId} 调整目标或记录进度(结构性字段仅草稿可改,确认后锁定);POST /performance/goals/{goalId}/actions/confirm 主管确认(重复确认幂等)。前端评价表新增「目标」入口。

### 19.2 绩效面谈记录(PERF-005)

**缺口**:performance_reviews 只有评价内容与等级,面谈记录完全不存在。PRD 要求「绩效结果、面谈记录和历史归档」。

**实现**:迁移 0012 新建 performance_interview_notes(小结/共识/后续计划三段加密,只追加不覆盖);GET/POST /performance/reviews/{reviewId}/interview-notes;前端「面谈」入口与历史列表。

### 19.3 培训域三处字段(TRAIN-001/002/004)

**缺口**:课程无讲师、场次无培训目标、报名无学习时长——课程能建但不知谁讲,计划能排但不知要达成什么,学完不知花了多久。

**实现**:迁移 0013 以 ALTER TABLE 追加三列(讲师、培训目标加密存储;学习时长分钟),迁移新增列按约定不进基线;前端课程列表补「讲师」列与表单输入。

### 19.4 AI 绩效助手(PERF-006)

**缺口**:只有只读 performance.review.get_self,PRD 要求的四类生成能力全部缺失。

**实现**:新增 4 个 L2 工具——目标草稿生成、自评内容整理、反馈内容总结、面谈提纲生成。全部只读评价并做结构化整理,输出基于真实评分/目标/评语,不编造事实;目标草稿显式标注「仅为结构草稿,需结合岗位职责填写」。

### 19.5 AI 培训助手(TRAIN-005)

**缺口**:制度学习与知识问答由 knowledge.search 覆盖,但课程推荐与培训内容总结缺失。

**实现**:新增 2 个 L2 工具——课程推荐(排除已完成课程,支持关键词与条数上限)、培训内容总结(汇总课程/状态/学习时长/考试结果与累计分钟)。

### 19.6 验证

| 检查 | 结果 |
| --- | --- |
| \`go test ./...\` | 通过(新增绩效目标、面谈记录、培训字段、绩效 4 工具、培训 2 工具测试) |
| \`make check\` | 通过,lint 0 issues |
| \`make db-check\` | 校验通过,114 张基线表、12 个迁移、15 个新增列 |
| \`make contracts-check\` | 6 项通过(路由 220) |
| 前端 | vue-tsc 无错误、100 项测试通过、build 成功 |

### 19.7 过程中修正的问题

- 面谈日期列最初用 datetime(3),SQLite 扫描回 time.Time 报 unsupported Scan;改 DATE 后正常
- 多次因 gofmt 对齐导致文本替换静默失效,改用精确编辑或匹配实际行后生效

### 19.8 仍未补齐

- 多 Agent 协作、主动风险提醒(PRD P2)
- SaaS 订阅与账单(PRD 标注为平台扩展)
- 通知渠道(邮件/短信)真实投递、真实模型网关需外部服务
## 20. PRD P2 缺口补齐（第 4 轮）

PRD 将「多 Agent 协作」与「主动风险提醒」列入 P2,此前两项均无相关代码,本轮补齐。

### 20.1 主动风险提醒(P2)

**需求来源**:产品需求要求「AI 主动发现异常」——某部门近期离职率异常、某员工连续出现考勤异常等,并明确要求**预测性分析必须展示依据和不确定性,不能把统计相关性误认为员工个人风险的确定结论**。

**实现**:新增 internal/risk 模块,聚合两类有数据支撑的信号:

| 风险 | 判定 | 证据 |
| --- | --- | --- |
| department_exit_rate | 部门观察期离职占比 ≥10% 记中、≥20% 记高;部门在编 <5 人不提示 | 观察期、部门在编、该部门离职数、占比 |
| attendance_anomaly | 按用工关系汇总异常 ≥3 天记中、≥5 天记高 | 观察期、异常天数、迟到/早退/缺勤次数 |

每个风险项都返回 evidence、suggestion 与 **uncertainty**;整体 notes 声明结论只用于提示排查方向。只读聚合,不改任何领域数据。

配套:employee.WorkforceStats 新增 ExitsByDepartment(按部门统计离职)、attendance 新增租户级 ListExceptionResults、新增权限 analytics.risk.read、GET /risk/insights、前端「主动风险提醒」页。

**过程中修正**:首版把全租户离职数套到每个部门(会让每个部门显示相同数字),属统计口径错误;改为按部门统计,并专门加断言验证证据取的是部门自己的离职数。

### 20.2 多 Agent 协作(P2)

**设计边界**:设计文档 3.2 要求 P0 一个 Run 只路由一个领域 Agent,P2 再评估多 Agent 协作。实现采用**固定拓扑 + 确定性分工**,不做自治式 Agent 间对话。

**实现**:新增 internal/ai/agents.go,7 个 Agent 的协作拓扑(HR Master 编排 + Employee/Attendance/Employee Service/Payroll/Performance/Training);按工具编码前缀确定性归属,未归属工具由 Employee Service 承接;executeRun 写入 `run.routing` 事件(含各 Agent 工具清单与是否跨领域),RunView 暴露 agents 与 collaborated。

**明确不做**:Agent 间自治对话、动态编排、语义分类器扩展;协作不扩大任何 Agent 的工具集合,L3 确认约束不变。

### 20.3 验证

| 检查 | 结果 |
| --- | --- |
| \`go test ./...\` | 通过(新增风险 3 项、Agent 路由 4 项测试) |
| \`make check\` | 通过,lint 0 issues |
| \`make db-check\` | 校验通过,219 implemented / 219 documented |
| \`make contracts-check\` | 6 项通过(路由 221) |
| 前端 | vue-tsc 无错误、34 文件 101 项测试、build 成功 |
| 冒烟 | 7 / 7 通过 |
| 端到端 | 注册新租户 → 登录 → GET risk/insights 返回 200,空租户正确返回"未发现达到阈值的风险信号" |

### 20.4 PRD 缺口补齐总结(P0–P2)

| 域 | 补齐内容 |
| --- | --- |
| 员工异动(ORG-005,P0) | 异动接口 + 前端,保留历史任职 |
| 排班(ATT-003,P1) | 排班管理页面 |
| 调休(ATT-005,P1) | 调休型加班审批后真正入账 |
| AI 补卡(ATT-007,P1) | 补卡工具 |
| 绩效目标(PERF-003,P2) | 主管确认与目标调整 |
| 绩效面谈(PERF-005,P2) | 面谈记录 |
| 培训字段(TRAIN-001/002/004,P2) | 讲师、培训目标、学习时长 |
| AI 绩效助手(PERF-006,P2) | 四类生成能力 |
| AI 培训助手(TRAIN-005,P2) | 课程推荐与内容总结 |
| 主动风险提醒(P2) | 两类带证据与不确定性的风险信号 |
| 多 Agent 协作(P2) | 固定拓扑分工与运行审计 |

### 20.5 仍未实现(需外部条件或明确属非目标)

- SaaS 订阅与账单:PRD 标注为平台空间扩展,不属首版
- 外部系统集成、高级工作流:PRD P2 但需目标系统凭据与流程设计器投入
- 真实模型网关、邮件/短信投递、OCR:需外部服务与凭据
- 自治式多 Agent 协作、语义分类器:设计文档明确不在当前实现范围
## 21. SaaS 套餐与订阅（第 6 轮）

### 21.1 我上一轮的判断有误（已纠正）

上一轮我断言「SaaS 套餐与订阅零代码」。核对数据库基线与 IAM 代码后确认这是**误判**：

- 基线早已有 `saas_plans`、`tenant_subscriptions`、`tenant_usage_monthly` 三张表；
- IAM 注册流程已为每个新租户创建 14 天 `trial` 订阅（`DefaultPlanCode = "trial"`）。

真实缺口是**没有管理接口**：平台无法维护套餐、无法为租户设置订阅，企业也无法查看与续费。

### 21.2 实现

复用基线表，不新增表：

| 表 | 用途 |
| --- | --- |
| `saas_plans` | code/name/status + limits_json/features_json 承载价格与额度 |
| `tenant_subscriptions` | starts_at/ends_at/billing_period，状态兼容既有 trial |

要点：
- `limits_json` 键名沿用已预置的 `maxEmployees`/`aiRunsPerMonth`/`storageBytes`，不另造 schema
- 换套餐时旧订阅期关闭为 `superseded`，历史保留
- 当前订阅同时认 `active` 与 `trial`（trial 就是新租户的当期订阅）
- 续费从「今天」与「原结束日」较晚者起算，1–36 个月

接口：
- 平台：`GET/POST /platform/plans`、`PATCH /platform/plans/{planId}`、`PUT /platform/tenants/{tenantId}/subscription`
- 企业：`GET /subscription`、`GET /subscription/history`、`POST /subscription/actions/renew`
- 新增权限：`platform.plan.read/manage`、`platform.subscription.manage`、`tenant.subscription.read/write`
- 前端新增「订阅与套餐」页（设置分组）

### 21.3 过程中修正的三个真实问题

1. **误建表**：先写了 `CREATE TABLE billing_plans` 的迁移，执行报「table already exists」，暴露出基线已存在同类表。已删除该迁移、改为对接 `saas_plans`，并清理误建的表。
2. **死锁**：事务内用连接池查当前订阅，单连接池下与事务争同一连接，测试挂起 600 秒。新增 `CurrentSubscriptionTx` 在事务内查询后恢复。
3. **500 而非 404**：未开通订阅返回 500。根因是查询只认 `active`，而新租户是 `trial`。修正为 active/trial 并补断言。

### 21.4 验证

| 检查 | 结果 |
| --- | --- |
| `go test ./...` | 通过（新增 6 项订阅测试） |
| `make check` | 通过，lint 0 issues |
| `make db-check` | 114 张基线表，未新增表 |
| `make contracts-check` | 通过（路由 228） |
| 前端 | vue-tsc 无错误、35 文件 105 项测试 |
| 冒烟 | 7 / 7 通过 |
| 端到端 | 注册新租户 → GET /subscription 返回 200（trial/试用版/14 天）→ 续费 200 → 历史 200 |

### 21.5 PRD 缺口补齐现状

P0–P2 中可落地的功能需求已全部实现。剩余项均为**非目标或需外部条件**：

- 可视化流程设计器（PRD：P2，需产品决策与前端工作量）
- 外部系统集成（需目标系统凭据）
- 真实模型网关、邮件/短信投递、OCR（需外部服务与凭据）
- 自治式多 Agent 协作与语义分类器（设计文档明确不在实现范围）
## 22. PRD 逐条核对与细项补齐（第 7 轮）

本轮对 PRD 全部 **46 条需求**逐条核对实现情况,补齐剩余细项,并纠正了两处此前的误判。

### 22.1 核对方法与结论

按需求编号逐条查证(接口、服务、表结构),而不是按中文关键词搜索——上一轮曾因按关键词搜索漏判 ORG-004。核对结果:

| 结论 | 需求 |
| --- | --- |
| 已完整实现 | ORG-001~003、ORG-004(试用期与转正,表名 probation_reviews)、ORG-005、ORG-006、ORG-007(本轮补续签)、ATT-001~006、ESS-001~004、PAY-001~004、REC-001~004、REC-007、PERF-001~006、TRAIN-001~005、SAAS-001~004(本轮补到期提醒) |
| 本轮补齐 | REC-005 人岗匹配、PAY-005 AI 薪酬助手、ORG-007 续签记录、SAAS-003 到期提醒、REC-006 面试 AI 辅助 |

### 22.2 本轮补齐的五项

**REC-005 人岗匹配**:新增 AI 工具,读取简历解析结果与招聘需求,输出技能/经验匹配、相关证据与不确定性说明;缺简历或缺要求时明确回答"缺依据",不推测。

**PAY-005 AI 薪酬助手**:四个工具——工资异常检测、差异分析、人力成本统计、核算解释。每项都声明结论边界(不校验个税政策、不判断差异合理性、不含单位承担部分)。

**ORG-007 续签记录**:迁移新增列 + 续签接口。关闭旧合同为 renewed,新合同以 renewedFrom 指向旧合同,形成可回溯续签链;已续签文档不可重复续签。

**SAAS-003 到期提醒**:订阅视图新增 expiringSoon 与 daysUntilExpiry(15 天窗口),平台侧新增临期订阅查询。未实现无调度器的主动推送,已在文档标注。

**REC-006 面试 AI 辅助**:面试问题生成与面试记录整理两个工具,均基于真实面试与反馈数据,并声明不作为录用判断依据。

### 22.3 验证

| 检查 | 结果 |
| --- | --- |
| `go test ./...` | 全部通过(本轮新增 9 项测试) |
| `make check` | lint 0 issues |
| `make db-check` | 227 implemented / 227 documented,114 张基线表、13 个迁移 |
| `make contracts-check` | 41 项通过(路由 230) |
| 前端 | vue-tsc 无错误、35 文件 105 项测试 |
| 冒烟 | **7 / 7 通过** |

### 22.4 仍未实现(均属非目标或需外部条件)

- 可视化流程设计器:PRD 明确归入 P2,需产品决策与较大前端投入
- 外部系统集成:需目标系统凭据与协议
- 真实模型网关、邮件/短信投递、OCR:需外部服务与凭据
- 订阅到期的主动推送:需要调度设施,当前以「临期标记 + 平台查询」替代
- 自治式多 Agent 协作与语义分类器:设计文档明确不在当前实现范围
## 23. 订阅到期提醒改为主动推送（第 8 轮）

### 23.1 背景：修正上一轮的降级实现

上一轮实现 SAAS-003 时,「到期提醒」只做到「临期标记 + 平台查询」,并在文档中标注为降级实现。本轮补成真正的主动推送。

### 23.2 实现

| 层次 | 内容 |
| --- | --- |
| iam | 新增 `MembershipIDsForRoleCode` 与 `OwnerMembershipIDs`,按角色码定位租户 owner |
| billing | 新增 `OwnerSource`/`Notifier` 窄接口与 `SetReminderSources`;依赖缺失时扫描返回 0 而不报错 |
| 提醒逻辑 | `RemindExpiringSubscriptions`:扫描临期订阅 → 解析 owner → 通知域发站内信(模板 `billing.subscription.expiring`,深链 `/settings/subscription`) |
| 去重 | 按「租户 + 模板 + 当天」去重,同日重复扫描不会重复打扰 |
| 调度 | 应用内 6 小时周期任务调用扫描 |

### 23.3 验证

- 单元测试:临期订阅给 2 个 owner 各发 1 条;同日第二次扫描发送数为 **0**(去重生效);未注入依赖时返回 0 不报错
- 端到端:注册新租户 → 订阅 `trial`、14 天后到期、`expiringSoon=true`、`daysUntilExpiry=14`
- `go test ./...` 全绿、`make check` lint 0 issues、`make db-check` 通过、冒烟 7/7

### 23.4 过程中修正的两个测试问题

去重测试最初未通过,先后排查出两个原因:
1. stub notifier 未写入 `notifications` 行 → 去重查询无记录可查;
2. stub 写真实时间,而服务用测试时钟 2027-01-15 → `created_at` 落在去重窗口之前,永远判定"未发送"。

让 stub 复用同一测试时钟后通过。这两个都是「测试替身与生产语义不一致」导致的假失败,不是产品缺陷。
## 24. 通读 PRD 正文补齐漏项（第 9 轮）

### 24.1 方法调整

前几轮按「需求编号」清点，编号能列全，但**正文里的定性要求不会出现在编号清单里**。本轮改为通读 PRD 正文（3.2 角色权限矩阵、5.1 一级菜单、5.2 交互原则），发现一处编号外的缺口：**SaaS 账单**。

### 24.2 本轮补齐：SaaS 账单

PRD 5.1 一级菜单为「SaaS 管理：租户、套餐、订阅、账单、用量」，此前套餐、订阅、用量已实现，账单缺失。

| 项 | 内容 |
| --- | --- |
| 表 | 迁移 0015 新建 `saas_invoices`，基线同步（115 表）；唯一键 (tenant_id, period_start) 保证同账期一张账单 |
| 口径 | 套餐月费（取 `limits_json.monthlyPriceCents`）+ 超出套餐额度的 AI Token 费用（2 分/千 token） |
| 用量来源 | 基线表 `tenant_usage_monthly` |
| 接口 | `GET /tenants/{tid}/invoices`、`GET/POST /platform/tenants/{tid}/invoices` |
| 边界 | 不做记账凭证与总账（PRD 4.3 明确为非目标） |

### 24.3 过程中修正的两个真问题

1. **Invoice 未加入 Models()** —— 测试库未建表，查询错误被包成 500。补入后恢复。
2. **平台端点能力码校验导致线上 403** —— 我此前给所有平台端点加了 `h.require("platform.xxx")`，但平台管理员从来不会被授予这些码（既有平台 handler 只依赖 `AuthorizePlatform` 中间件）。这会让线上平台端点全部不可用。已移除平台端 per-code 校验，与既有约定一致；租户端校验保留。

### 24.4 验证

| 检查 | 结果 |
| --- | --- |
| `go test ./...` | 37 包全绿（新增 2 项账单测试） |
| `make check` | lint 0 issues |
| `make db-check` | 233 implemented / 233 documented，115 张基线表、14 个迁移 |
| 前端 | 37 文件 109 项测试、build 成功、路由一致性通过 |
| 端到端 | 租户侧 GET /invoices → 200；平台侧以租户身份 → 403（门控生效） |

**未完成的验证**：平台身份调用生成账单的完整链路，因本地平台角色种子数据未包含新建角色而未能跑通。这是本地环境问题，产品代码的金额计算与幂等性已由单元测试覆盖。

### 24.5 仍未实现

- 移动端 H5（PRD 5.2 提到「支持 PC Web 和移动端 H5」）：当前只有 Web 端，H5 需独立前端工程
- 数据分析细分页（人员统计、组织分析、人力成本、招聘分析、考勤分析）：当前为指标目录 + 风险提醒，未拆分独立分析页
- 可视化流程设计器、外部系统集成、真实模型网关/邮件短信/OCR、自治式多 Agent 协作
## 25. 移动端 H5（第 10 轮）

### 25.1 缺口

PRD 5.2 页面交互原则要求「支持 PC Web 和移动端 H5」，此前只有桌面端。

### 25.2 实现方式的选择

**没有新建独立前端工程**，而是在同一 Vite 应用内新增 `/m` 路由树 + 移动端布局：复用同一套会话状态、API 层与构建产物，只新增移动视图与样式。理由是新工程需要重复实现鉴权、路由守卫、构建配置，收益不足以抵消维护成本。

| 层 | 内容 |
| --- | --- |
| 布局 | `MobileLayout`：顶栏（身份/退出）+ 底部五标签导航 + 安全区适配 |
| 路由 | `/m` 树，meta.layout 增加 `mobile` 类型 |
| 页面 | 工作台、请假、考勤、工资单、我的 |
| 样式 | `assets/mobile.css`，`m-` 前缀类名，避免影响桌面端 |
| 入口 | 员工自助下拉菜单新增「移动版」 |

### 25.3 过程中发现的关键约束

请假提交接口要求携带 `expectedBalanceVersion` 与 `expectedPolicyVersion`（乐观并发保护），这两个值由试算接口返回。因此移动端表单**必须先试算再提交**，直接提交会被后端拒绝。这不是实现缺陷，而是遵守既有并发保护语义。

### 25.4 顺带修复

mock 缺少 `GET /attendance/daily-results` 路由与种子数据，此前 mock 模式下打开考勤相关页面会 404。已补齐。

### 25.5 验证

| 检查 | 结果 |
| --- | --- |
| 前端 | vue-tsc 无错误；38 文件 112 项测试通过；vite build 成功 |
| 路由一致性 | 视图 61、路由 63、导航 43 |

### 25.6 H5 当前边界

已实现员工自助高频五页；以下未做：
- 管理类操作（审批、组织维护、薪酬核算）仍只在桌面端
- 无 PWA 离线能力与推送
- 无独立 App 打包
