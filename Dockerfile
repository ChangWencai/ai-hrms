# syntax=docker/dockerfile:1
#
# 多阶段构建：Builder 内编译二进制，仅 gateway 镜像安装文档解析工具。
# 通过 BUILD_TARGET 选择产物，使 API 与 worker 共用同一镜像定义、各自独立部署：
#
#   docker build --build-arg BUILD_TARGET=gateway-api -t aihr/hrms-gateway-api  .
#   docker build --build-arg BUILD_TARGET=event-worker -t aihr/hrms-event-worker .
#
# 注意：首次构建需要拉取 golang 基础镜像并编译全部依赖，建议为 Docker
# 分配至少 4 GB 内存，否则编译阶段可能因内存不足失败。
FROM golang:1.27 AS builder

WORKDIR /src

# 先复制依赖清单，命中缓存时可跳过依赖下载。
COPY go.mod go.sum ./
RUN go mod download

COPY apps/gateway-api ./apps/gateway-api
COPY apps/migrate ./apps/migrate
COPY api ./api
COPY internal ./internal
COPY workers ./workers
COPY migrations ./migrations
COPY docs/ai-native-hr/DATABASE_SCHEMA.sql ./docs/ai-native-hr/DATABASE_SCHEMA.sql

ARG BUILD_TARGET=gateway-api

# 用条件分支选择编译目标，非法取值直接失败，避免产出错误镜像。
RUN set -eux; \
    case "$BUILD_TARGET" in \
        gateway-api) target=./apps/gateway-api ;; \
        event-worker) target=./workers/event-worker ;; \
        migrate) target=./apps/migrate ;; \
        *) echo "unknown BUILD_TARGET: $BUILD_TARGET" >&2; exit 1 ;; \
    esac; \
    export CGO_ENABLED=0; \
    go build -trimpath -buildvcs=false -ldflags='-s -w -buildid=' -o /out/service "$target"; \
    mkdir -p /out/helpers; \
    if [ "$BUILD_TARGET" = gateway-api ]; then \
        go build -trimpath -buildvcs=false -ldflags='-s -w -buildid=' \
            -o /out/helpers/hr-document-parser ./internal/platform/documentparser/cmd/hr-document-parser; \
    fi

# 运行镜像：解析器只以非特权方式运行；命名空间不可用时不降级。
FROM alpine:3.21 AS runtime

ARG BUILD_TARGET=gateway-api
RUN set -eux; \
    adduser -D -u 10001 app; \
    apk add --no-cache ca-certificates; \
    if [ "$BUILD_TARGET" = gateway-api ]; then \
        apk add --no-cache bubblewrap cmd:prlimit poppler-utils font-liberation; \
        test -x /usr/bin/bwrap; \
        test -x /usr/bin/prlimit; \
        test -x /usr/bin/pdftotext; \
        chmod 0755 /usr/bin/bwrap /usr/bin/prlimit /usr/bin/pdftotext; \
    fi
WORKDIR /app
COPY --from=builder /out/service /app/service
COPY --from=builder --chmod=0755 /out/helpers/ /usr/local/bin/
COPY --from=builder /src/migrations /app/migrations
COPY --from=builder /src/docs/ai-native-hr/DATABASE_SCHEMA.sql /app/initial-schema.sql
USER app

# 默认监听地址由 HR_HTTP_ADDR / HR_METRICS_ADDR 等环境变量决定，
# 这里仅声明常用端口，不改变服务实际绑定。
EXPOSE 8080 9090

ENTRYPOINT ["/app/service"]

# 测试与生产共用运行层；生产镜像不包含 Go 或测试二进制。
FROM builder AS parser-test-build
RUN CGO_ENABLED=0 go test -c -trimpath -o /out/parser-test ./internal/platform/documentparser

FROM runtime AS parser-test
COPY --from=parser-test-build --chmod=0755 /out/parser-test /usr/local/bin/parser-test
ENTRYPOINT ["/usr/local/bin/parser-test"]

FROM runtime AS production
