#!/bin/bash
# ============================================================
# DSMS Server 卸载脚本
#
# 用法:
#   sudo ./uninstall.sh [--purge]
#
# 默认行为: 停止并禁用服务、删除 /opt/dsms（保留 /data/dsms 数据与日志）
# --purge:   同时删除 /data/dsms 与 /var/log/dsms（不可恢复！）
#
# 卸载前自动备份 /opt/dsms 至 /opt/dsms-backup-<时间戳>
# ============================================================
set -euo pipefail

APP_NAME="dsms-server"
INSTALL_ROOT="/opt/dsms"
DATA_DIR="/data/dsms"
LOG_DIR="/var/log/dsms"
PURGE=0

[[ "$(id -u)" -ne 0 ]] && { echo "[错误] 请使用 root 或 sudo 执行"; exit 1; }

for arg in "$@"; do
  case "$arg" in
    --purge) PURGE=1 ;;
    *) echo "未知参数: $arg"; exit 1 ;;
  esac
done

if [[ ! -d "$INSTALL_ROOT" && ! -f "/etc/systemd/system/$APP_NAME.service" ]]; then
  echo "[信息] 未检测到 DSMS 安装，无需卸载"
  exit 0
fi

echo "==============================================="
echo " DSMS Server 卸载程序"
echo "==============================================="
echo "将执行:"
echo "  1. 停止并禁用 systemd 服务"
echo "  2. 备份 $INSTALL_ROOT → $INSTALL_ROOT-backup-<时间戳>"
echo "  3. 删除 $INSTALL_ROOT"
if [[ "$PURGE" -eq 1 ]]; then
  echo "  4. [--purge] 删除数据目录 $DATA_DIR 与日志 $LOG_DIR"
  echo "  ⚠️  --purge 将永久删除全部数据（数据库除外）！"
else
  echo "  4. 保留数据目录 $DATA_DIR 与日志 $LOG_DIR"
fi

read -r -p "确认继续? (yes/no): " CONFIRM
[[ "$CONFIRM" != "yes" ]] && { echo "已取消"; exit 0; }

# ---------- 1. 停止并禁用服务 ----------
echo "[1/4] 停止并禁用服务 ..."
systemctl stop "$APP_NAME" 2>/dev/null || true
systemctl disable "$APP_NAME" 2>/dev/null || true
rm -f "/etc/systemd/system/$APP_NAME.service"
systemctl daemon-reload

# ---------- 2. 备份 ----------
TS="$(date +%Y%m%d%H%M%S)"
BACKUP_DIR="${INSTALL_ROOT}-backup-$TS"
echo "[2/4] 备份到 $BACKUP_DIR ..."
if [[ -d "$INSTALL_ROOT" ]]; then
  cp -a "$INSTALL_ROOT" "$BACKUP_DIR"
  chmod -R u+rw "$BACKUP_DIR"
  echo "  备份完成: $BACKUP_DIR"
fi

# ---------- 3. 删除安装目录 ----------
echo "[3/4] 删除安装目录 ..."
rm -rf "$INSTALL_ROOT"

# ---------- 4. 数据目录 ----------
if [[ "$PURGE" -eq 1 ]]; then
  echo "[4/4] 删除数据目录 ..."
  rm -rf "$DATA_DIR" "$LOG_DIR"
  echo "  数据已清除"
else
  echo "[4/4] 保留数据目录（$DATA_DIR、$LOG_DIR）"
fi

echo ""
echo "==============================================="
echo " 卸载完成"
echo " 备份位置: $BACKUP_DIR"
echo " 如需恢复: 将备份目录改回 $INSTALL_ROOT 并重新 install"
echo "==============================================="
