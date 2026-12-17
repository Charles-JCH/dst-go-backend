#!/usr/bin/env bash
# 仅更新发布包中包含的组件。
# 用法 update.sh <发布包路径>
# 保留 config/config.yaml 和 storage/data/。
set -euo pipefail

if [[ "$(id -u)" != 0 ]]; then
  exec sudo -n bash "$0" "$@"
fi

APP=/opt/game-panel
PKG="${1:?用法: update.sh <发布包路径>}"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP" "$PKG"' EXIT
tar -xzf "$PKG" -C "$TMP"

if [[ -f "$TMP/game-panel" && ! -f "$APP/config/config.yaml" ]]; then
  echo "缺少 $APP/config/config.yaml，请先在服务器上创建配置文件" >&2
  exit 1
fi

if [[ -f "$TMP/dst.sh" ]]; then
  mkdir -p "$APP/scripts"
  install -m 0755 "$TMP/dst.sh" "$APP/scripts/dst.sh"
fi

if [[ -d "$TMP/agent" ]]; then
  mkdir -p "$APP/storage/agent"
  install -m 0644 "$TMP"/agent/* "$APP/storage/agent/"
fi

# 整体替换前端目录，清除旧静态资源。
if [[ -d "$TMP/web" ]]; then
  rm -rf "$APP/web.new" "$APP/web.old"
  cp -r "$TMP/web" "$APP/web.new"
  chmod -R a+rX "$APP/web.new"
  if [[ -d "$APP/web" ]]; then
    mv "$APP/web" "$APP/web.old"
  fi
  mv "$APP/web.new" "$APP/web"
  rm -rf "$APP/web.old"
  echo "前端已更新"
fi

if [[ -f "$TMP/game-panel" ]]; then
  # 原子替换运行中的程序，避免 Text file busy。
  install -m 0755 "$TMP/game-panel" "$APP/game-panel.new"
  mv -f "$APP/game-panel.new" "$APP/game-panel"

  systemctl restart game-panel
  sleep 2
  if ! systemctl is-active --quiet game-panel; then
    echo "game-panel 启动失败，最近日志：" >&2
    journalctl -u game-panel -n 30 --no-pager >&2
    exit 1
  fi
  echo "game-panel 已更新并启动"
fi
