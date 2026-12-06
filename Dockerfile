# ============ 构建阶段：Go 后端 ============
FROM golang:1.20-bookworm AS builder

# 国内模块代理（服务器访问 goproxy.cn 稳定）
ENV GOPROXY=https://goproxy.cn,direct
ENV CGO_ENABLED=1

WORKDIR /src
COPY backend/ ./
RUN go mod tidy && go build -o /tutupic-server ./cmd/server

# ============ 运行阶段：Debian + dcraw ============
# dcraw 用于 CR2 原始格式转码；ca-certificates/tzdata 常规依赖
FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
    dcraw ca-certificates tzdata \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY --from=builder /tutupic-server /app/tutupic-server

# main.go 里静态目录 = exeDir/../frontend/dist，故放到 /frontend/dist
COPY frontend/dist/ /frontend/dist/

EXPOSE 1025
CMD ["/app/tutupic-server", "-config", "/app/config.json"]
