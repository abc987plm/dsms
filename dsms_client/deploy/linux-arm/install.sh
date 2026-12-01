#!/usr/bin/env bash
# DSMS 客户端 Linux ARM64 架构一键安装脚本
# 适用: 鲲鹏 920、飞腾 FT-2000/2500、银河麒麟 V10 ARM64 等
# 用法: bash install.sh [--config /path/to/config.toml]
set -euo pipefail

# ---------- 常量 ----------
INSTALL_DIR="/opt/dsms"
SERVICE_NAME="dsms_client"
CONFIG_DIR="${INSTALL_DIR}/config"
CONFIG_FILE="${CONFIG_DIR}/config"
DEFAULT_CONFIG="./config.toml.example"

# ---------- 颜色 ----------
RED='\033[0;31m'; GREEN='\033[0;32m'; YELLOW='\033[1;33m'; NC='\033[0m'
info()  { echo -e "${GREEN}[INFO]${NC} $*"; }
warn()  { echo -e "${YELLOW}[WARN]${NC} $*"; }
error() { echo -e "${RED}[ERROR]${NC} $*" >&2; }

# ---------- 参数 ----------
SRC_CONFIG=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --config) SRC_CONFIG="$2"; shift 2 ;;
    --install-dir) INSTALL_DIR="$2"; shift 2 ;;
    *) error "未知参数: $1"; exit 1 ;;
  esac
done

# ---------- 前置检查 ----------
if [[ $EUID -ne 0 ]]; then
  error "请以 root 运行"; exit 1
fi
command -v systemctl >/dev/null 2>&1 || { error "需要 systemd"; exit 1; }

# ARM 架构检测
ARCH=$(uname -m)
if [[ "$ARCH" != "aarch64" ]] && [[ "$ARCH" != "arm64" ]]; then
  warn "当前架构为 ${ARCH}，非 ARM64，请确认使用正确版本"
fi
info "目标架构: ${ARCH}"

# ---------- 创建目录 ----------
mkdir -p "${INSTALL_DIR}/dsms_client" \
         "${INSTALL_DIR}/dsms_worker" \
         "${INSTALL_DIR}/tasks" \
         "${INSTALL_DIR}/run" \
         "${INSTALL_DIR}/logs" \
         "${INSTALL_DIR}/dist" \
         "${CONFIG_DIR}"

# ---------- 拷贝二进制 ----------
SRC_DIR="."
if [[ -d "./aarch64-unknown-linux-gnu" ]]; then
    SRC_DIR="./aarch64-unknown-linux-gnu"
elif [[ -d "./arm64" ]]; then
    SRC_DIR="./arm64"
fi

copy_bin() {
  local src="$1" dst="$2"
  if [[ -f "$src" ]]; then
    install -m 0755 "$src" "$dst"
    info "安装: $dst (ARM64)"
  else
    error "缺少二进制: $src（请先编译 ARM 版本）"; exit 1
  fi
}

copy_bin "${SRC_DIR}/dsms_client"  "${INSTALL_DIR}/dsms_client/dsms_client"
copy_bin "${SRC_DIR}/dsms_worker"  "${INSTALL_DIR}/dsms_worker/dsms_worker"

# 验证二进制架构
file "${INSTALL_DIR}/dsms_client/dsms_client" | grep -q "ARM aarch64" && info "dsms_client: ARM64 ELF ✓" || warn "dsms_client: 架构检测异常"
file "${INSTALL_DIR}/dsms_worker/dsms_worker" | grep -q "ARM aarch64" && info "dsms_worker: ARM64 ELF ✓" || warn "dsms_worker: 架构检测异常"

# ---------- 配置 ----------
if [[ -n "$SRC_CONFIG" && -f "$SRC_CONFIG" ]]; then
  install -m 0600 "$SRC_CONFIG" "${CONFIG_FILE}"
  info "使用用户配置: $SRC_CONFIG -> ${CONFIG_FILE}"
elif [[ -f "${CONFIG_FILE}" ]]; then
  info "保留已有配置: ${CONFIG_FILE}"
else
  install -m 0600 "$DEFAULT_CONFIG" "${CONFIG_FILE}"
  info "使用默认配置: ${CONFIG_FILE}（请按环境修改 server.host）"
fi

# ---------- systemd ----------
install -m 0644 ./dsms_client.service "/etc/systemd/system/${SERVICE_NAME}.service"
systemctl daemon-reload

# ---------- 启动 ----------
systemctl enable "${SERVICE_NAME}" >/dev/null 2>&1 || true
systemctl restart "${SERVICE_NAME}"
sleep 2

if systemctl is-active --quiet "${SERVICE_NAME}"; then
  info "DSMS 客户端已启动 (${SERVICE_NAME})"
  systemctl status "${SERVICE_NAME}" --no-pager -l | head -20
else
  warn "服务启动失败，查看日志: journalctl -u ${SERVICE_NAME} -n 50 --no-pager"
fi

info "ARM64 安装完成。目录结构:"
echo "  ${INSTALL_DIR}/dsms_client/   Rust 守护进程 (ARM64)"
echo "  ${INSTALL_DIR}/dsms_worker/    Go Worker (ARM64)"
echo "  ${INSTALL_DIR}/tasks/         任务二进制包"
echo "  ${INSTALL_DIR}/run/           PID + Socket"
echo "  ${INSTALL_DIR}/logs/          日志"
echo "  ${CONFIG_FILE}               配置文件"
