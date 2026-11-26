# AI Native HR

面向 SMB 企业的 AI Native HR SaaS 设计与工程仓库。

- [产品与系统设计文档](docs/ai-native-hr/README.md)
- [Go 工程结构、本地运行、审计与合规约定](docs/ai-native-hr/GO_ENGINEERING_DESIGN.md)
- [对外契约源（OpenAPI / 事件 Schema / Proto）](contracts/openapi.yaml)

## 快速启动

完整基础设施（MySQL 8.4、Redis、NATS、Qdrant、对象存储）：

```sh
make init
make up
make run-api
make run-worker
```

本地密钥保存在未跟踪的 `.env`。

## 无 Docker 的本地开发

不依赖 Docker 时使用内嵌配置（SQLite + 进程内缓存与消息）：

```sh
make run-api-dev     # http://127.0.0.1:18080
make dev-reset       # 删除 .local/hrms.db 后重新开始
```

开发模式下，手机号验证码是 `.env` 中的 `HR_DEV_VERIFICATION_CODE`，邀请与邮箱验证码会以 WARN 日志打印（`HR_DEV_MAILBOX=1`）。该内嵌配置只用于本地开发和测试，生产必须使用 MySQL 有序迁移与外部依赖。

## 前端

```sh
cd apps/web
pnpm install
pnpm dev      # http://127.0.0.1:5173
pnpm build
pnpm test
```

## 检查

```sh
make check        # gofmt、go vet、go test、golangci-lint
make build        # 构建 gateway-api 与 event-worker
make security     # 依赖漏洞检查
node scripts/contracts/check.mjs   # 校验 OpenAPI / 事件 Schema / Proto 契约源
```

当前已实现的 P0 能力与未完成项见 [工程设计文档第 8 节](docs/ai-native-hr/GO_ENGINEERING_DESIGN.md#8-运行入口与当前范围)。
