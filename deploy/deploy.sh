#!/usr/bin/env bash
# 打包并部署前后端，保留服务器上的配置和数据库。
# 用法 deploy/deploy.sh <用户@服务器地址>
set -euo pipefail

HOST="${1:-}"
if [[ -z "$HOST" ]]; then
  echo "用法: $0 <用户@服务器地址>" >&2
  exit 1
fi

BACKEND_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
FRONTEND_DIR="${FRONTEND_DIR:-$BACKEND_DIR/../../frontend/dst-go-frontend}"
STAGE="$(mktemp -d)"
OUT="$(mktemp -d)"
PACKAGE="$OUT/game-panel-deploy.tar.gz"
trap 'rm -rf "$STAGE" "$OUT"' EXIT

echo "==> 构建前端"
(cd "$FRONTEND_DIR" && npm run build)
cp -r "$FRONTEND_DIR/dist" "$STAGE/web"

echo "==> 构建平台和 Agent"
mkdir -p "$STAGE/agent"
(
  cd "$BACKEND_DIR"
  export CGO_ENABLED=0 GOOS=linux
  GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o "$STAGE/game-panel" ./cmd/server
  for arch in amd64 arm64; do
    GOARCH=$arch go build -trimpath -ldflags "-s -w" -o "$STAGE/agent/dst-agent-linux-$arch" ./cmd/agent
  done
)
cp "$BACKEND_DIR/scripts/dst.sh" "$STAGE/dst.sh"

echo "==> 上传到 $HOST"
tar -czf "$PACKAGE" -C "$STAGE" .
scp "$PACKAGE" "$BACKEND_DIR/deploy/update.sh" "$HOST:/tmp/"

echo "==> 更新并重启"
ssh "$HOST" bash /tmp/update.sh /tmp/game-panel-deploy.tar.gz

echo "==> 部署完成"
