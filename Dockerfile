# ============ 构建阶段：Go 后端 ============
FROM golang:1.20-bookworm AS builder

# 国内模块代理（服务器访问 goproxy.cn 稳定）
ENV GOPROXY=https://goproxy.cn,direct
ENV CGO_ENABLED=1

WORKDIR /src
COPY backend/ ./
RUN go mod tidy && go build -o /tutupic-server ./cmd/server

# ============ 运行阶段：Debian + dcraw + ffmpeg ============
FROM debian:bookworm-slim

# 系统工具独立成层并置于源码复制前：正常构建命中 Docker 层缓存，不重复下载 ffmpeg。
# 与 aphrodite 一样使用 USTC 源；镜像源写死，避免 ARG 在某些构建环境中展开为空。
RUN set -eux; \
    MIRROR='mirrors.ustc.edu.cn'; \
    if [ -f /etc/apt/sources.list.d/debian.sources ]; then \
        sed -i "s|deb.debian.org|$MIRROR|g" /etc/apt/sources.list.d/debian.sources; \
    fi; \
    if [ -f /etc/apt/sources.list ]; then \
        sed -i "s|deb.debian.org|$MIRROR|g" /etc/apt/sources.list; \
    fi; \
    apt-get update; \
    apt-get install -y --no-install-recommends dcraw ffmpeg libheif-examples libjpeg-turbo-progs libimage-exiftool-perl ca-certificates tzdata; \
    rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY --from=builder /tutupic-server /app/tutupic-server

# main.go 里静态目录 = exeDir/../frontend/dist，故放到 /frontend/dist
COPY frontend/dist/ /frontend/dist/

EXPOSE 1025
CMD ["/app/tutupic-server", "-config", "/app/config.json"]
