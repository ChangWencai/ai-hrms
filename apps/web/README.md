# Web 前端开发说明

## 运行模式

前端默认使用内置 Mock 适配器（无需后端即可开发与测试）：

```bash
cd apps/web
pnpm install
pnpm dev            # VITE_USE_MOCK 未设置时默认 mock
pnpm test           # vitest
pnpm build          # vue-tsc 类型检查 + 生产构建
```

## 连接真实后端

```bash
# 终端 1：启动本地网关（内嵌 sqlite profile）
make dev            # 或 HR_DB_DRIVER=sqlite ... go run ./apps/gateway-api

# 终端 2：真实 API 模式
cd apps/web
VITE_USE_MOCK=false pnpm dev
```

- `vite.config.ts` 已把 `/v1` 代理到 `http://127.0.0.1:18080`，可用 `VITE_API_PROXY_TARGET` 覆盖目标地址；SSE（AI Run 事件流）同样走该代理。
- 认证使用 Bearer 令牌，前端在 `src/api/client.ts` 注入 `Authorization`、`X-Request-ID`，写操作自动带 `Idempotency-Key`，版本更新带 `If-Match`。
- 动作类接口统一使用 `/{resourceId}/actions/{action}`（如 `/leave-applications/{id}/actions/withdraw`、`/ai/runs/{id}/actions/cancel`、`/knowledge/documents/{id}/actions/finalize`），集合级动作保持 `/leave-applications:preview`、`/knowledge/documents:upload` 形式。
- 自助类权限（`notification.read`、`attendance.leave.*_self`、`ai.memory.manage` 等）由所有活动成员隐式持有，Mock 与后端语义一致。
