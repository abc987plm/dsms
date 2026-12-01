#!/usr/bin/env bash
# DSMS 客户端 Windows x86_64 编译脚本
# 产出: dist/x86_64-pc-windows-msvc/{dsms_client.exe, dsms_worker.exe}
# 用法: bash build.sh
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
DIST="${ROOT}/dist"
TARGET="x86_64-pc-windows-msvc"
GO_TARGET="windows/amd64"
EXE_EXT=".exe"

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
# 静态链接 CRT（需求要求无外部 .so/.dll 依赖）:
# MSVC target 默认动态链接 vcruntime140.dll，Server 2012/2016 常缺 VC++ 运行库，
# 用 +crt-static 静态编入，免部署运行库
info "编译 dsms_client (target=${TARGET}, 静态链接 crt-static)"
pushd "${ROOT}/dsms_client" >/dev/null

RUSTFLAGS="-C target-feature=+crt-static" \
  cargo build --release --target "${TARGET}" 2>&1 | tail -20

BIN="target/${TARGET}/release/dsms_client${EXE_EXT}"
if [[ -f "$BIN" ]]; then
  install -m 0755 "$BIN" "${OUT}/dsms_client${EXE_EXT}"
  info "OK: ${OUT}/dsms_client${EXE_EXT}"
  # 静态校验：不应依赖 vcruntime140.dll / ucrtbase.dll（纯静态时仅系统库）
  if command -v objdump >/dev/null 2>&1; then
    DEPS="$(objdump -p "${OUT}/dsms_client${EXE_EXT}" 2>/dev/null | grep "DLL Name" | grep -iv "kernel32\|advapi32\|ws2_32\|ntdll\|userenv\|bcrypt\|crypt32\|secur32" || true)"
    if [[ -z "$DEPS" ]]; then
      info "  CRT 静态 ✓（无 vcruntime/ucrt 运行库依赖）"
    else
      warn "  ⚠ 存在额外 DLL 依赖，crt-static 可能未生效："
      echo "$DEPS"
      warn "  请检查 .cargo/config.toml 是否覆盖了 RUSTFLAGS"
    fi
  else
    warn "  无 objdump，跳过 DLL 依赖检查（可人工用 dumpbin /dependents 确认）"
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
  info "OK: ${OUT}/dsms_worker${EXE_EXT}"
else
  error "dsms_worker 编译失败"
  popd >/dev/null; exit 1
fi
popd >/dev/null

# ---------- 拷贝部署文件 ----------
cp "${ROOT}/deploy/windows/install.ps1" "${OUT}/install.ps1" 2>/dev/null || true

# ---------- 打包 ----------
PKG="${DIST}/dsms-client-windows.zip"
(cd "${DIST}" && zip -r "${PKG}" "${TARGET##*/}/")
info "打包: ${PKG}"
echo "完成。"
