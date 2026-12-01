package service

import (
	"fmt"
	"os"
	"path/filepath"
)

// InstallService 客户端一键安装服务
type InstallService struct {
	packagesDir string // static/client/packages — 预编译二进制包存放目录
}

// NewInstallService 创建安装服务
func NewInstallService(packagesDir string) *InstallService {
	return &InstallService{packagesDir: packagesDir}
}

// InstallScript 生成一键安装脚本
//
// 脚本行为：
//  1. 自动检测 CPU 架构 (x86_64 / aarch64)
//  2. 从服务端下载对应架构的压缩包
//  3. 解压并执行 install.sh
//
// serverURL 由请求的 Host 头推断（https://host:port），
// 由 Controller 传入。
func (s *InstallService) InstallScript(serverURL string) string {
	// 如果有预置的 install.sh 模板，直接读取并替换 {{.SERVER_URL}} 占位符
	tmplPath := filepath.Join(s.packagesDir, "install.sh.tmpl")
	if data, err := os.ReadFile(tmplPath); err == nil {
		return replacePlaceholders(string(data), serverURL)
	}

	// 否则动态生成
	return generateInstallScript(serverURL)
}

// replacePlaceholders 替换模板中的占位符
func replacePlaceholders(tmpl, serverURL string) string {
	result := tmpl
	result = replaceAll(result, "{{.SERVER_URL}}", serverURL)
	return result
}

// replaceAll 简单字符串替换（避免引入 strings 包额外依赖）
func replaceAll(s, old, new string) string {
	result := ""
	for {
		idx := indexOf(s, old)
		if idx < 0 {
			result += s
			break
		}
		result += s[:idx] + new
		s = s[idx+len(old):]
	}
	return result
}

func indexOf(s, substr string) int {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}

// generateInstallScript 动态生成安装脚本
func generateInstallScript(serverURL string) string {
	return fmt.Sprintf(`#!/usr/bin/env bash
# =============================================================================
# DSMS Client 一键安装脚本
# 用法: curl -k -fsSL %s/service/download/install.sh | bash
# =============================================================================
set -euo pipefail

# ---------- 服务端地址 ----------
SERVER_URL="%s"

# ---------- 颜色 ----------
RED='\033[0;31m'; GREEN='\033[0;32m'; YELLOW='\033[1;33m'; CYAN='\033[0;36m'; NC='\033[0m'
info()  { echo -e "${GREEN}[DSMS]${NC} $*"; }
warn()  { echo -e "${YELLOW}[DSMS]${NC} $*"; }
error() { echo -e "${RED}[DSMS]${NC} $*" >&2; exit 1; }

# ---------- 参数 ----------
INSTALL_DIR="/opt/dsms"
CONFIG_URL=""
while [[ $# -gt 0 ]]; do
	case "$1" in
		--install-dir) INSTALL_DIR="$2"; shift 2 ;;
		--config-url)  CONFIG_URL="$2"; shift 2 ;;
		-h|--help)
			echo "DSMS 客户端一键安装"
			echo "用法: curl -k -fsSL %s/service/download/install.sh | bash"
			echo "选项:"
			echo "  --install-dir DIR    安装目录 (默认: /opt/dsms)"
			echo "  --config-url URL     自定义配置文件下载地址"
			exit 0
			;;
		*) error "未知参数: $1" ;;
	esac
done

# ---------- 前置检查 ----------
[[ $EUID -ne 0 ]] && error "请以 root 用户运行 (sudo)"

# ---------- 架构检测 ----------
ARCH=$(uname -m)
case "$ARCH" in
	x86_64|amd64)   PKG_ARCH="x86_64" ;;
	aarch64|arm64)  PKG_ARCH="aarch64" ;;
	*) error "不支持的 CPU 架构: ${ARCH} (仅支持 x86_64 / aarch64)" ;;
esac

# ---------- OS 检测 ----------
OS="linux"
if [[ -f /etc/os-release ]]; then
	source /etc/os-release
	case "$ID" in
		kylin|uos) OS="linux" ;;
		*) OS="linux" ;;  # 其他 Linux 发行版也支持
	esac
fi

info "检测到系统: ${OS} / ${ARCH} → 安装包: dsms-client-${PKG_ARCH}.tar.gz"

# ---------- 下载 ----------
TMP_DIR=$(mktemp -d)
trap "rm -rf ${TMP_DIR}" EXIT
cd "${TMP_DIR}"

PKG_URL="${SERVER_URL}/service/download/packages/dsms-client-${PKG_ARCH}.tar.gz"
info "下载安装包: ${PKG_URL}"

if command -v curl >/dev/null 2>&1; then
	curl -k -fsSL -o dsms-client.tar.gz "${PKG_URL}" || error "下载失败: ${PKG_URL}"
elif command -v wget >/dev/null 2>&1; then
	wget -q -O dsms-client.tar.gz "${PKG_URL}" || error "下载失败: ${PKG_URL}"
else
	error "需要 curl 或 wget"
fi

# ---------- 解压 ----------
info "解压安装包..."
tar -xzf dsms-client.tar.gz

# ---------- 安装 ----------
if [[ ! -f install.sh ]]; then
	error "安装包中缺少 install.sh"
fi

# 生成配置文件（如果指定了 config-url 则下载）
if [[ -n "${CONFIG_URL}" ]]; then
	info "下载自定义配置: ${CONFIG_URL}"
	curl -k-fsSL -o config.toml "${CONFIG_URL}" || warn "配置下载失败，使用默认配置"
	bash install.sh --config config.toml
else
	bash install.sh
fi

# ---------- 验证 ----------
sleep 2
if systemctl is-active --quiet dsms_client 2>/dev/null; then
	info "✅ DSMS 客户端安装成功！守护进程已启动"
	info "   查看状态: systemctl status dsms_client"
	info "   查看日志: journalctl -u dsms_client -f"
	info "   配置文件: /opt/dsms/config/config"
else
	warn "⚠ 安装完成但服务未启动，请检查日志:"
	warn "   journalctl -u dsms_client -n 50 --no-pager"
fi

info "安装目录: ${INSTALL_DIR}"
`, serverURL, serverURL, serverURL)
}
