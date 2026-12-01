#!/bin/bash
# ============================================================
# DSMS Server 升级脚本（备份 → 替换 → 健康检查 → 失败回滚）
#
# 用法:
#   sudo ./upgrade.sh [--bin <path>] [--keep-config]
#
# 选项:
#   --bin <path>    新二进制路径（默认: ../build/dsms-server 或 ./build/dsms-server）
#   --keep-config   升级时不备份/不还原 configs（仅替换二进制）
#
# 回滚: 升级失败时自动从 /opt/dsms/backup/<时间戳>/ 恢复
# ============================================================
set -euo pipefail

APP_NAME="dsms-server"
INSTALL_ROOT="/opt/dsms"
BIN_DIR="$INSTALL_ROOT/bin"
CONF_DIR="$INSTALL_ROOT/configs"
BACKUP_ROOT="$INSTALL_ROOT/backup"
RUN_USER="dsms"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BIN_SRC=""
KEEP_CONFIG=0

# ---------- 参数解析 ----------
while [[ $# -gt 0 ]]; do
  case "$1" in
    --bin) BIN_SRC="$2"; shift 2 ;;
    --keep-config) KEEP_CONFIG=1; shift ;;
    *) echo "未知参数: $1"; exit 1 ;;
  esac
done

if [[ -z "$BIN_SRC" ]]; then
  for cand in "$SCRIPT_DIR/../build/$APP_NAME" "$SCRIPT_DIR/build/$APP_NAME"; do
    if [[ -f "$cand" ]]; then BIN_SRC="$cand"; break; fi
  done
fi
[[ -z "$BIN_SRC" || ! -f "$BIN_SRC" ]] && { echo "[错误] 未找到新二进制，请用 --bin 指定"; exit 1; }
[[ "$(id -u)" -ne 0 ]] && { echo "[错误] 请使用 root 或 sudo 执行"; exit 1; }
[[ ! -f "$BIN_DIR/$APP_NAME" ]] && { echo "[错误] 未检测到已安装的 $APP_NAME，请先运行 install.sh"; exit 1; }

TS="$(date +%Y%m%d%H%M%S)"
BACKUP_DIR="$BACKUP_ROOT/$TS"
OLD_BIN="$BIN_DIR/$APP_NAME"
NEW_BIN="$(readlink -f "$BIN_SRC")"
CUR_VER="$("$OLD_BIN" -version 2>/dev/null || echo "unknown")"
NEW_VER="$("$NEW_BIN" -version 2>/dev/null || echo "unknown")"

echo "==============================================="
echo " DSMS Server 升级程序"
echo "==============================================="
echo "当前版本: $CUR_VER  ($OLD_BIN)"
echo "新版本:   $NEW_VER  ($NEW_BIN)"
echo "备份目录: $BACKUP_DIR"

# ---------- 1. 备份 ----------
echo "[1/4] 备份当前版本 ..."
mkdir -p "$BACKUP_DIR"
cp -a "$OLD_BIN" "$BACKUP_DIR/dsms-server"
if [[ "$KEEP_CONFIG" -eq 0 ]]; then
  cp -a "$CONF_DIR" "$BACKUP_DIR/configs" 2>/dev/null || true
  echo "  已备份二进制 + configs"
else
  echo "  已备份二进制（--keep-config）"
fi

# ---------- 2. 替换二进制 ----------
echo "[2/4] 替换二进制 ..."
systemctl stop "$APP_NAME" 2>/dev/null || true
install -o "$RUN_USER" -g "$RUN_USER" -m 0755 "$NEW_BIN" "$BIN_DIR/$APP_NAME"

# ---------- 3. 启动 ----------
echo "[3/4] 启动服务 ..."
systemctl start "$APP_NAME"
sleep 3

# ---------- 4. 健康检查（失败自动回滚） ----------
echo "[4/4] 健康检查 ..."
HEALTH_OK=0
for i in 1 2 3 4 5; do
  PORT="$(awk '/^server:/{f=1} f&&/port:/{print $2; exit}' "$CONF_DIR/config.yaml" 2>/dev/null)"
  PORT="${PORT:-8080}"
  # 先试 HTTPS（TLS 启用场景），再试 HTTP
  BODY="$(curl -sk --max-time 3 "https://127.0.0.1:$PORT/health" 2>/dev/null || true)"
  if ! echo "$BODY" | grep -q '"status":"ok"'; then
    BODY="$(curl -s --max-time 3 "http://127.0.0.1:$PORT/health" 2>/dev/null || true)"
  fi
  if echo "$BODY" | grep -q '"status":"ok"'; then
    HEALTH_OK=1
    break
  fi
  sleep 2
done

if [[ "$HEALTH_OK" -eq 1 ]]; then
  echo "  健康检查通过 ✓"
  echo ""
  echo "==============================================="
  echo " 升级成功！(备份保留在 $BACKUP_DIR)"
  echo "==============================================="
  # 清理 30 天前的备份
  find "$BACKUP_ROOT" -maxdepth 1 -type d -mtime +30 -exec rm -rf {} + 2>/dev/null || true
else
  echo "  [错误] 健康检查失败，开始回滚 ..."
  systemctl stop "$APP_NAME" 2>/dev/null || true
  install -o "$RUN_USER" -g "$RUN_USER" -m 0755 "$BACKUP_DIR/dsms-server" "$BIN_DIR/$APP_NAME"
  if [[ "$KEEP_CONFIG" -eq 0 && -d "$BACKUP_DIR/configs" ]]; then
    rm -rf "$CONF_DIR"
    cp -a "$BACKUP_DIR/configs" "$CONF_DIR"
    chown -R "$RUN_USER:$RUN_USER" "$CONF_DIR"
  fi
  systemctl start "$APP_NAME"
  sleep 2
  echo "  已回滚到升级前版本"
  echo "  回滚备份保留在: $BACKUP_DIR"
  exit 1
fi
