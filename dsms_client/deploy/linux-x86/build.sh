#!/usr/bin/env bash
# DSMS 客户端 Linux x86_64 编译脚本
# 产出: dist/x86_64-unknown-linux-gnu/{dsms_client, dsms_worker}
# 用法: bash build.sh
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
DIST="${ROOT}/dist"
TARGET="x86_64-unknown-linux-gnu"
GO_TARGET="linux/amd64"
EXE_EXT=""

info()  { echo -e "\033[0;32m[INFO]\033[0m $*"; }
warn()  { echo -e "\033[1;33m[WARN]\033[0m $*"; }
error() { echo -e "\033[0;31m[ERROR]\033[0m $*" >&2; }

OUT="${DIST}/${TARGET}"
mkdir -p "${OUT}"

# ---------- 前置检查 ----------
info "检查 Go 版本"
command -v go >/dev/null 2>&1 || { error "需要 Go 1.22+"; exit 1; }
command -v cargo >/dev/null 2>&1 || { error "需要 Rust 工具链"; exit 1; }

# ---------- 代理配置 ----------
# 如果内网编译需要代理，取消注释：
# export http_proxy=http://127.0.0.1
# export https_proxy=https://127.0.0.1

# ---------- Rust 守护进程 ----------
# 静态链接（需求要求纯静态二进制，无外部 .so 依赖）:
# x86_64-unknown-linux-gnu 是 glibc target，需 RUSTFLAGS 强制 +crt-static
info "编译 dsms_client (target=${TARGET}, 静态链接 crt-static)"
pushd "${ROOT}/dsms_client" >/dev/null

RUSTFLAGS="-C target-feature=+crt-static" \
  cargo build --release --target "${TARGET}" 2>&1 | tail -20

BIN="target/${TARGET}/release/dsms_client"
if [[ -f "$BIN" ]]; then
  install -m 0755 "$BIN" "${OUT}/dsms_client"
  info "OK: ${OUT}/dsms_client ($(du -h "${OUT}/dsms_client" | cut -f1))"
  file "${OUT}/dsms_client" | grep -q "x86-64" && info "  架构: x86_64 ✓" || warn "  ⚠ 架构检测未匹配 x86_64，请确认"
  # 静态链接校验：不应出现 "dynamically linked"
  if ldd "${OUT}/dsms_client" 2>&1 | grep -q "not a dynamic executable"; then
    info "  静态链接 ✓ (not a dynamic executable)"
  else
    warn "  ⚠ ldd 显示动态依赖，静态链接未生效："
    ldd "${OUT}/dsms_client" 2>&1 | head -5
    warn "  请检查 RUSTFLAGS 是否被 cargo 配置覆盖（.cargo/config.toml）"
  fi
else
  error "dsms_client 编译失败"
  popd >/dev/null; exit 1
fi
popd >/dev/null

# ---------- Go Worker ----------
info "编译 dsms_worker (GOOS/GOARCH=${GO_TARGET})"
pushd "${ROOT}/dsms_worker" >/dev/null

CGO_ENABLED=0 GOOS="${GO_TARGET%/*}" GOARCH="${GO_TARGET#*/}" \
  go build -trimpath -ldflags "-s -w" -o "${OUT}/dsms_worker${EXE_EXT}" ./cmd/dsms_worker

if [[ -f "${OUT}/dsms_worker${EXE_EXT}" ]]; then
  info "OK: ${OUT}/dsms_worker${EXE_EXT} ($(du -h "${OUT}/dsms_worker${EXE_EXT}" | cut -f1))"
  file "${OUT}/dsms_worker${EXE_EXT}" | grep -q "x86-64" && info "  架构: x86_64 ✓" || warn "  ⚠ 架构检测未匹配 x86_64，请确认"
else
  error "dsms_worker 编译失败"
  popd >/dev/null; exit 1
fi
popd >/dev/null

# ---------- 拷贝部署文件 ----------
cp "${ROOT}/deploy/linux-c86/install.sh" "${OUT}/install.sh"
cp "${ROOT}/deploy/linux-c86/dsms_client.service" "${OUT}/dsms_client.service"
cp "${ROOT}/deploy/linux-c86/config.toml.example" "${OUT}/config.toml.example"
chmod +x "${OUT}/install.sh"

# ---------- 打包 ----------
PKG="${DIST}/dsms-client-x86_64.tar.gz"
tar -C "${DIST}/${TARGET}" -czvf "$PKG" .
info "打包: ${PKG}"
info "部署: tar -xzf dsms-client-x86_64.tar.gz -C /tmp && cd /tmp/${TARGET##*/} && bash install.sh"
echo "完成。"
