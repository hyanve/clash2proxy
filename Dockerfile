# Stage 1: Build React + Ant Design v6 Web UI (runs natively on builder host)
FROM --platform=$BUILDPLATFORM node:22-alpine AS web-builder
ARG NPM_REGISTRY=https://registry.npmjs.org
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN --mount=type=cache,target=/root/.npm \
    npm install --registry=${NPM_REGISTRY}
COPY web/index.html web/tsconfig.json web/vite.config.ts ./
COPY web/public ./public
COPY web/src ./src
RUN npm run build

# Stage 2: Cross-compile Go Single Binary natively on builder host (fast multi-arch)
FROM --platform=$BUILDPLATFORM golang:alpine AS go-builder
ARG TARGETOS=linux
ARG TARGETARCH
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
ENV GOTOOLCHAIN=auto
WORKDIR /src

# 仅依赖 go.mod/go.sum，改动业务代码或前端时完全命中缓存
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

# 仅拷贝 Go 源码（不拷贝 web/src、README 等无关文件，避免改前端/文档触发无关层失效）
COPY cmd ./cmd
COPY internal ./internal
COPY web/embed.go ./web/embed.go
COPY --from=web-builder /src/web/dist ./web/dist

# 挂载 Go 编译缓存，原生交叉编译目标架构
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -ldflags="-s -w" -o /out/clash2proxy ./cmd/clash2proxy

# Stage 3: Minimal Runtime Image
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=go-builder /out/clash2proxy /usr/local/bin/clash2proxy

ENV CLASH2PROXY_DATA_DIR=/data
ENV CLASH2PROXY_ADMIN_ADDR=:9090

VOLUME ["/data"]
EXPOSE 9090 10800

ENTRYPOINT ["clash2proxy"]
