#!/usr/bin/env bash
# DSMS 客户端 Linux ARM64 编译脚本
# 产出: dist/aarch64-unknown-linux-gnu/{dsms_client, dsms_worker}
# 用法: bash build.sh
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
DIST="${ROOT}/dist"
TARGET="aarch64-unknown-linux-gnu"
GO_TARGET="linux/arm64"

info()  { echo -e "\033[0;32m[INFO]\033[0m $*"; }
warn()  { echo -e "\033[1;33m[WARN]\033[0m $*"; }
error() { echo -e "\033[0;31m[ERROR]\033[0m $*" >&2; }

OUT="${DIST}/${TARGET}"
mkdir -p "${OUT}"

# ---------- 前置检查 ----------
info "检查 Rust ARM target"
if ! rustup target list --installed | grep -q "${TARGET}"; then
  info "安装 Rust target: ${TARGET}"
  rustup target add "${TARGET}"
fi

info "检查 Go 版本"
command -v go >/dev/null 2>&1 || { error "需要 Go 1.22+"; exit 1; }
command -v cargo >/dev/null 2>&1 || { error "需要 Rust 工具链"; exit 1; }

# ---------- 代理配置 ----------
# 如果内网编译需要代理，取消注释：
# export http_proxy=http://127.0.0.1
# export https_proxy=https://127.0.0.1

# ---------- Rust 守护进程 ----------
# 静态链接（需求要求纯静态二进制，无外部 .so 依赖）:
# aarch64-unknown-linux-gnu 默认 glibc 动态，需 RUSTFLAGS 强制 +crt-static
# （若编译报找不到静态库，可改用 musl target: aarch64-unknown-linux-musl，需 rustup target add）
info "编译 dsms_client (target=${TARGET}, 静态链接 crt-static)"
pushd "${ROOT}/dsms_client" >/dev/null

RUSTFLAGS="-C target-feature=+crt-static" \
  cargo build --release --target "${TARGET}" 2>&1 | tail -20

BIN="target/${TARGET}/release/dsms_client"
if [[ -f "$BIN" ]]; then
  install -m 0755 "$BIN" "${OUT}/dsms_client"
  info "OK: ${OUT}/dsms_client ($(du -h "${OUT}/dsms_client" | cut -f1))"
  file "${OUT}/dsms_client" | grep -q "ARM aarch64" && info "  架构: ARM64 (aarch64) ✓" || warn "  ⚠ 架构检测未匹配 ARM64，请确认"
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
  go build -trimpath -ldflags "-s -w" -o "${OUT}/dsms_worker" ./cmd/dsms_worker

if [[ -f "${OUT}/dsms_worker" ]]; then
  info "OK: ${OUT}/dsms_worker ($(du -h "${OUT}/dsms_worker" | cut -f1))"
  file "${OUT}/dsms_worker" | grep -q "ARM aarch64" && info "  架构: ARM64 (aarch64) ✓" || warn "  ⚠ 架构检测未匹配 ARM64，请确认"
else
  error "dsms_worker 编译失败"
  popd >/dev/null; exit 1
fi
popd >/dev/null

# ---------- 拷贝部署文件 ----------
cp "${ROOT}/deploy/linux-arm/install.sh" "${OUT}/install.sh"
cp "${ROOT}/deploy/linux-arm/dsms_client.service" "${OUT}/dsms_client.service"
cp "${ROOT}/deploy/linux-arm/config.toml.example" "${OUT}/config.toml.example"
chmod +x "${OUT}/install.sh"

# ---------- 打包 ----------
PKG="${DIST}/dsms-client-arm64.tar.gz"
tar -C "${DIST}/${TARGET}" -czvf "$PKG" .
info "打包: ${PKG}"
info "部署: tar -xzf dsms-client-arm64.tar.gz -C /tmp && cd /tmp/${TARGET##*/} && bash install.sh"
echo "完成。"
