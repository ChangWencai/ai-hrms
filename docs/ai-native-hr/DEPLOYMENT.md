# 上线部署指南

本文件记录把系统部署到生产环境的步骤与前置条件。配套产物:
`.github/workflows/ci.yml`、`deploy/k8s/`、`apps/migrate`、`scripts/ops/verify-restore.sh`。

## 一、部署前必须完成

| # | 事项 | 说明 |
| --- | --- | --- |
| 1 | 配置密钥 | 按 `deploy/k8s/secrets.example.yaml` 的键准备,放入密钥管理系统 |
| 2 | 域名的 TLS 证书 | Ingress 需 `cert-manager` 或已有证书 |
| 3 | 阿里云短信 | 开通服务、申请签名与模板;验证码模板变量须为 `${code}`,入职模板须为 `${name}`、`${company}` |
| 4 | 邮箱 SMTP | QQ 邮箱需开启 SMTP 并使用**授权码**(非登录密码) |
| 5 | 模型网关 | 配置 `HR_MODEL_PROVIDER`、`HR_MODEL_BASE_URL`、`HR_MODEL_API_KEY`、`HR_MODEL_NAME`；接 DeepSeek 时另设 `HR_MODEL_THINKING=disabled`（其思考模式默认开启，会挤占输出） |
| 6 | 等保与合规 | 按客户与行业要求评估(见文末) |
| 7 | 数据库账号与对象存储 | 为 API、worker 和迁移 Job 分设账号；准备 API 与 worker 可访问的 S3 兼容地址和桶 |
| 8 | 集群与域名 | 清单依赖 StatefulSet 的 `apps.kubernetes.io/pod-index` 标签；使用 Kubernetes 1.32 或以上。Web 入口单独提供 SPA 和 `/join` 回退 |

## 二、部署顺序

```bash
# 1. 构建镜像
docker build --build-arg BUILD_TARGET=gateway-api -t aihr/hrms-gateway-api:<tag> .
docker build --build-arg BUILD_TARGET=event-worker -t aihr/hrms-event-worker:<tag> .
docker build --build-arg BUILD_TARGET=migrate      -t aihr/hrms-migrate:<tag> .
```

网关镜像包含以非 root 身份运行的 `/usr/local/bin/hr-document-parser`、Bubblewrap、
`prlimit` 和 PDF 提取运行时。worker 与迁移镜像不包含这些解析工具。文档解析使用
独立用户、PID/IPC/网络等命名空间和只读文件系统边界，且不提供未隔离回退。容器平台
必须允许 Bubblewrap 创建所需用户命名空间。若平台默认 seccomp 拒绝相关系统调用，
文本知识文件仍可用，PDF/DOCX/XLSX 的最终处理会失败关闭。

发布前在与网关相同的运行时及安全策略下验证解析器：

```sh
make image-test-parser
```

该目标默认使用容器运行时策略。只有平台安全负责人提供了经审查、与目标运行时匹配的
seccomp 配置时，才通过 `PARSER_SECCOMP_PROFILE=/absolute/path/profile.json` 显式运行
同一测试。验证不会更改生产镜像的安全配置。不要通过提升容器权限、关闭 seccomp 或使用
非受限配置绕过失败。Kubernetes 命名空间策略和集群兼容性尚未在本项目环境验证，须在
目标集群单独验证后才能作为已支持部署方式。

```bash
# 2. 先应用配置与密钥，再执行迁移。Job 的数据库必须先创建。
kubectl apply -f deploy/k8s/config.yaml
kubectl apply -f deploy/k8s/migrate-job.yaml

# 2'. 若旧库通过 initdb 装好但没有迁移历史，在保留原参数的基础上，
#     加上 "-baseline-through", "0016"（按库实际已应用的版本调整）。
#     Job 先核对所选版本要求的表、列、索引和约束，再执行后续迁移。

# 3. 验证迁移结果
kubectl wait --for=condition=complete job/hrms-migrate --timeout=10m
kubectl logs job/hrms-migrate

# 4. 旧部署首次切换至 StatefulSet 时，先缩容旧的同名 Deployment，
#    确认旧 Pod 已退出再启用新副本，避免 ID 节点号复用。
kubectl apply -f deploy/k8s/base.yaml
kubectl rollout status statefulset/hrms-event-worker
kubectl rollout status statefulset/hrms-gateway-api
```

Job 把初始 MySQL 建表脚本登记为 `0001`，再按顺序执行增量迁移。迁移账号分别通过 `hrms-migrate-secrets` 提供，其 DDL 权限不授予应用。DDL 失败时检查已完成的语句与迁移记录再恢复；不要盲目登记未应用的版本。API 与 worker 的 ID 节点号分别来自 Pod 序号和 `512 + Pod 序号`。`/healthz` 检查进程存活，`/readyz` 检查依赖连接；负责消费事件的进程若未注册所有订阅则启动失败。

## 三、发布前检查

- [ ] `make check` 通过(lint 0 issues)
- [ ] `make db-check` 通过(表/迁移计数、路由一致)
- [ ] `make contracts-check` 通过
- [ ] 前端 `vue-tsc`、`vitest`、`vite build` 通过
- [ ] `scripts/ops/verify-restore.sh` 演练通过
- [ ] 生产模式启动日志出现 `smtp mailer configured` / `sms sender configured` / `model gateway configured mode=remote`
- [ ] 从 Web 注册页发码，用真实手机收码并开户；刷新和退出后可重新进入同一企业
- [ ] 从真实邮箱打开邀请链接，验证邮箱并加入原企业；Web 主机应把 `/join` 路径交给前端路由

## 四、生产模式的启动校验

`HR_SERVICE_MODE=pro` 时以下缺失会**直接启动失败**,这是有意的——避免静默上线个收不到验证码的系统:

- `HR_SMTP_ADDR`、`HR_SMTP_FROM`
- `HR_WEB_PUBLIC_ORIGIN`：收件人可访问的 **Web 前端 HTTPS 地址**，仅含协议、主机和可选端口，不含路径。若网关和前端分域名，填写前端域名，而非 API 域名。
- `HR_SMS_PROVIDER`、`HR_SMS_ACCESS_KEY_ID`、`HR_SMS_ACCESS_KEY_SECRET`、`HR_SMS_SIGN_NAME`、`HR_SMS_TEMPLATE_CODE`
- `HR_DEV_MAILBOX` 必须为关闭状态

## 五、限流分层

| 层 | 位置 | 作用 |
| --- | --- | --- |
| 边缘 | Ingress `limit-rps` | 容量防护、防刷 |
| 应用 | `internal/platform/ratelimit` | 认证接口针对性防护(登录 10 次/分,验证码与注册 5 次/分) |

多实例部署时应用层限流必须走 Redis(代码已实现 Redis 版本并在无 Redis 时退回进程内计数并告警)。

## 六、尚未覆盖、需要人工决策

- 等保 2.0 测评等级与整改
- 个人信息保护影响评估(PIA)、隐私政策、数据留存期限
- 数据备份保留周期与异地备份
- 灰度发布与回滚策略(清单已支持滚动更新,但未配置金丝雀)
- 容量压测基线(当前无压测报告)
