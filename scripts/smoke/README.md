# 端到端与并发验证脚本

这些脚本针对**运行中的网关**执行真实 HTTP 调用，用于在没有单元测试覆盖的场景
（真实 MySQL、真实 NATS、并发）下验证行为。

## 前置条件

1. 依赖已启动：`make up`（MySQL / Redis / NATS / Qdrant / SeaweedFS）
2. 网关已启动（生产配置）：`make run-api`；如需验证消费者归属，另起 `make run-worker`
3. 已生成 `.env`：`make init`

## 用法

```sh
make smoke              # 26 项端到端冒烟
make smoke-concurrency  # 乐观锁 + 并发幂等
make smoke-idempotency  # 幂等重放 / 键复用
make smoke-approval     # 假勤申请端点、权限与自助语义
make smoke-ess          # 员工自助全链路:邀请 → 绑定邮箱 → 接受邀请 → 请假预览
make smoke-business     # 深度业务链路(招聘/入职/薪酬/绩效/离职)
make smoke-security     # 知识库 ACL/引用回查/AI 确认流程
```

脚本会自行注册一次性租户，因此可反复执行，不依赖既有数据。

`make smoke-business` 使用开发信箱邀请独立的 Offer 审批人；运行时请启用网关的开发邮件日志，并设置 `HR_SMOKE_LOG` 指向该日志（默认 `/tmp/api.log`）。

## 各脚本覆盖范围

| 脚本 | 覆盖 |
| --- | --- |
| `smoke.py` | 注册/登录/会话、组织与员工、分析指标、通知、知识库上传→定稿→检索→引用、AI 会话/Run/事件流、假勤与流程模板预置 |
| `concurrency.py` | 相同 `If-Match` 并发 PATCH 只有一个成功且其余 412；相同 `Idempotency-Key` 并发创建只产生一个资源 |
| `idempotency.py` | 并发同键只产生一个资源、顺序重试重放同一资源、同键不同请求体返回 409 |
| `approval.py` | 假勤三类申请端点可达、自助语义正确、审批人缺失时返回可解释的业务规则、管理端台账可访问 |
| `business.py` | 招聘需求→候选人→面试→Offer 提交、审批与发放→入职→薪酬结构/档案/核算/审批→绩效模板/周期/评价→离职办理创建与提交 |
| `security.py` | 知识库 ACL 越权、引用回查、AI 工具确认流程 |
| `ess_flow.py` | 员工受邀注册、绑定邮箱、接受邀请、以本人身份请假预览 |

## 为什么需要它们

这些问题在 SQLite + 内存依赖的本地配置下**无法暴露**：

- 乐观锁需要真实并发事务才能观察到 check-then-write 竞态
- 幂等需要真实唯一索引与并发插入
- NATS/IPC 与对象存储的配置问题只在容器栈出现

历史上这些脚本发现了：招聘幂等从未生效、部门/岗位/员工乐观锁竞态、
培训重复报名 500、培训容量超卖、NATS durable 名非法、SeaweedFS 权限与卷上限。

## 无法在此层验证的行为

- **培训场次容量超卖**：报名是「本人」语义，管理员不能替他人报名，因此需要多个
  真实员工账号才能并发抢座。该场景改由服务层保证：事务内 `SELECT ... FOR UPDATE`
  锁定场次行后再统计容量（见 `internal/hr/training`）。
- **真实模型调用**：需要外部 API Key，本地使用 Mock 网关。
