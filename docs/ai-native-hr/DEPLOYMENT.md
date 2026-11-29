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

## 二、部署顺序

```bash
# 1. 构建镜像
docker build --build-arg BUILD_TARGET=gateway-api -t aihr/hrms-gateway-api:<tag> .
docker build --build-arg BUILD_TARGET=event-worker -t aihr/hrms-event-worker:<tag> .
docker build --build-arg BUILD_TARGET=migrate      -t aihr/hrms-migrate:<tag> .

# 2. 首次部署(空库):执行全部迁移
kubectl apply -f deploy/k8s/base.yaml
kubectl apply -f deploy/k8s/migrate-job.yaml

# 2'. 已有数据的环境(此前通过 initdb 建好):先登记已有版本
#     把 Job 的 args 改为 ["-dir","/app/migrations","-baseline"] 执行一次,
#     之后恢复为正常模式

# 3. 验证迁移结果
kubectl logs job/hrms-migrate

# 4. 滚动发布应用
kubectl apply -f deploy/k8s/base.yaml
kubectl rollout status deployment/hrms-gateway-api
```

## 三、发布前检查

- [ ] `make check` 通过(lint 0 issues)
- [ ] `make db-check` 通过(表/迁移计数、路由一致)
- [ ] `make contracts-check` 通过
- [ ] 前端 `vue-tsc`、`vitest`、`vite build` 通过
- [ ] `scripts/ops/verify-restore.sh` 演练通过
- [ ] 生产模式启动日志出现 `smtp mailer configured` / `sms sender configured` / `model gateway configured mode=remote`
- [ ] 真实手机号收到验证码、真实邮箱收到验证邮件

## 四、生产模式的启动校验

`HR_SERVICE_MODE=pro` 时以下缺失会**直接启动失败**,这是有意的——避免静默上线个收不到验证码的系统:

- `HR_SMTP_ADDR`、`HR_SMTP_FROM`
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
