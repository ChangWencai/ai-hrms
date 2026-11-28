# syntax=docker/dockerfile:1
#
# 多阶段构建：Builder 内编译二进制，运行镜像只带二进制与 CA 证书。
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

COPY . .

ARG BUILD_TARGET=gateway-api

# 用条件分支选择编译目标，非法取值直接失败，避免产出错误镜像。
RUN set -eux; \
    case "$BUILD_TARGET" in \
        gateway-api) target=./apps/gateway-api ;; \
        event-worker) target=./workers/event-worker ;; \
        migrate) target=./apps/migrate ;; \
        *) echo "unknown BUILD_TARGET: $BUILD_TARGET" >&2; exit 1 ;; \
    esac; \
    CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags='-s -w -buildid=' -o /out/service "$target"

# 运行镜像：仅含二进制与根证书，以非 root 用户运行。
FROM alpine:3.21

RUN adduser -D -u 10001 app && apk add --no-cache ca-certificates && rm -rf /var/cache/apk/*
WORKDIR /app
COPY --from=builder /out/service /app/service
COPY --from=builder /src/migrations /app/migrations
USER app

# 默认监听地址由 HR_HTTP_ADDR / HR_METRICS_ADDR 等环境变量决定，
# 这里仅声明常用端口，不改变服务实际绑定。
EXPOSE 8080 9090

ENTRYPOINT ["/app/service"]
