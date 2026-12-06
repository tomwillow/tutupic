#!/bin/bash
# tutupic 一键部署（Docker Compose）：构建镜像 + 启动容器 + 健康检查
# 用法：bash scripts/deploy.sh [--rebuild-index]
#   --rebuild-index  删除索引库让容器启动时全量重建（会重扫 25k 文件，慎用）
set -e

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

echo "=== [1/4] 准备显眼目录 ==="
mkdir -p config data/cache data/trash
if [ ! -f config/config.json ]; then
  cp config/config.example.json config/config.json
  echo "已生成 config/config.json（从 example 复制）"
fi

if [ "$1" = "--rebuild-index" ]; then
  rm -f data/tutupic.db data/tutupic.db-shm data/tutupic.db-wal
  echo "已删除索引库，容器启动将全量重建"
fi

echo "=== [2/4] 构建镜像 ==="
docker compose build

echo "=== [3/4] 启动容器 ==="
docker compose up -d

echo "=== [4/4] 健康检查 ==="
sleep 3
if curl -sf http://127.0.0.1:1025/api/stats >/dev/null; then
  echo "✅ 健康检查通过"
  curl -s http://127.0.0.1:1025/api/stats
  echo
else
  echo "⚠️  健康检查未通过，查看日志："
  docker compose logs --tail=30 tutupic
fi
echo "访问: http://192.168.2.6:1025"
