#!/usr/bin/env bash
# ============================================================
# update-package-hash.sh — 对实际就位的 dsms_agent 二进制自动计算
#                          sha256 与文件大小，并更新 task_packages 表
# 用途: 补全 seed.sql 中 file_size=0 / sha256='' 的内置包记录（待办 #9）
#
# 用法（在二进制所在机器上执行，需可连 MariaDB）:
#   ./update-package-hash.sh <二进制绝对路径> <os_arch> [mysql连接参数...]
# 示例:
#   ./update-package-hash.sh /opt/dsms/packages/builtin/dsms_agent-1.0.0-linux-arm64 linux-arm64 -u dsms -p'<密码>' -h 127.0.0.1
#
# 判定 os_arch: 由调用者传入（linux-arm64 / linux-amd64 / windows-amd64），
#               也可用 file 命令核对: ARM=aarch64, AMD64=x86-64
# 幂等: 可重复执行，直接覆盖同记录的 sha256/file_size
# ============================================================
set -euo pipefail

BIN_PATH="${1:?用法: $0 <二进制路径> <os_arch> [mysql参数...]}"
OS_ARCH="${2:?缺少 os_arch（linux-arm64 / linux-amd64 / windows-amd64）}"
shift 2
# 剩余参数全部透传给 mysql（-u -p -h 等）
MYSQL_ARGS=("$@")

[[ -f "$BIN_PATH" ]] || { echo "错误: 文件不存在 $BIN_PATH"; exit 1; }

# 架构核对（防手滑把 arm64 哈希写到 amd64 记录上）
FILE_INFO="$(file -b "$BIN_PATH" 2>/dev/null || true)"
echo "文件类型: $FILE_INFO"
case "$OS_ARCH" in
  linux-arm64)  echo "$FILE_INFO" | grep -qi 'aarch64\|ARM aarch64' || { echo "错误: 目标记录是 linux-arm64，但文件不是 aarch64"; exit 1; } ;;
  linux-amd64)  echo "$FILE_INFO" | grep -qi 'x86-64\|ELF 64-bit'   || { echo "错误: 目标记录是 linux-amd64，但文件不是 x86-64"; exit 1; } ;;
  windows-amd64) echo "$FILE_INFO" | grep -qi 'PE32+\|(sysv)'       || { echo "警告: 未能确认是 Windows PE，请人工核对"; } ;;
esac

SHA256="$(sha256sum "$BIN_PATH" | awk '{print $1}')"
SIZE="$(stat -c%s "$BIN_PATH")"

echo "sha256 : $SHA256"
echo "size   : $SIZE bytes"

# 更新数据库（表主键定位: package_name+version+source+os_arch）
mysql "${MYSQL_ARGS[@]}" dsms -e "
UPDATE task_packages
SET sha256='$SHA256', file_size=$SIZE
WHERE package_name='dsms_agent' AND version='1.0.0'
  AND source='builtin' AND os_arch='$OS_ARCH';
SELECT id, package_name, os_arch, file_size, sha256 FROM task_packages
WHERE package_name='dsms_agent';"

echo "✅ task_packages 记录已更新（$OS_ARCH）"
