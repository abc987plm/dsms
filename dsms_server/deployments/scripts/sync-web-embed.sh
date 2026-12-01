#!/usr/bin/env bash
#
# sync-web-embed.sh — 把前端构建产物同步到 Go embed 目录
#
# 背景（事故根因）：
#   vite build 只更新 dsms-web/dist/，但服务端 embed 的是 dsms-server/web/login/。
#   漏同步 => 部署出去的二进制里嵌的仍是旧前端（2026-09-01「批量安装入口丢失」事故）。
#   又因 vite.config.ts 里 emptyOutDir:false，dist/ 会累积历史 chunk，不能整目录盲拷，
#   必须按 index.html 的引用清单精确拷贝，并清理孤儿 chunk。
#
# 用法：
#   ./sync-web-embed.sh                同步（默认）
#   ./sync-web-embed.sh --dry-run      只打印将执行的动作，不落盘
#   ./sync-web-embed.sh --check        只校验是否已同步，未同步则退出码 1（适合 CI / 发版前自检）
#   ./sync-web-embed.sh --build        同步前先跑 vite build（需要 dsms-web/node_modules）
#   ./sync-web-embed.sh --verify-go    同步后跑 GOOS=linux go build ./... 验证 embed 可编译
#
# 退出码：0 成功 / 1 校验未通过 / 2 参数或路径错误
#
set -euo pipefail

# ---------- 路径推导 ----------
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SERVER_DIR="$(cd "$SCRIPT_DIR/../.." && pwd)"   # dsms-server
ROOT_DIR="$(cd "$SERVER_DIR/.." && pwd)"        # 仓库根

DIST_DIR="$ROOT_DIR/dsms-web/dist"
EMBED_DIR="$SERVER_DIR/web/login"
EMBED_ASSETS="$EMBED_DIR/assets"

# ---------- 参数 ----------
DRY_RUN=0
CHECK_ONLY=0
DO_BUILD=0
VERIFY_GO=0

for arg in "$@"; do
  case "$arg" in
    --dry-run)   DRY_RUN=1 ;;
    --check)     CHECK_ONLY=1 ;;
    --build)     DO_BUILD=1 ;;
    --verify-go) VERIFY_GO=1 ;;
    -h|--help)   sed -n '2,19p' "${BASH_SOURCE[0]}"; exit 0 ;;
    *) echo "未知参数: $arg（用 --help 查看用法）" >&2; exit 2 ;;
  esac
done

log()  { printf '%s\n' "$*"; }
info() { printf '  %s\n' "$*"; }
die()  { printf '错误: %s\n' "$*" >&2; exit 1; }

log "== 前端产物 -> Go embed 同步 =="
info "源:   $DIST_DIR"
info "目标: $EMBED_DIR"

# ---------- 可选：先构建 ----------
if [ "$DO_BUILD" -eq 1 ]; then
  if [ "$DRY_RUN" -eq 1 ]; then
    info "[dry-run] 将执行: cd $ROOT_DIR/dsms-web && npm run build"
  else
    [ -d "$ROOT_DIR/dsms-web/node_modules" ] || die "dsms-web/node_modules 不存在，请先 npm install"
    log "-- 构建前端 (npm run build) --"
    (cd "$ROOT_DIR/dsms-web" && npm run build)
  fi
fi

# ---------- 前置校验 ----------
[ -f "$DIST_DIR/index.html" ] || die "找不到 $DIST_DIR/index.html，请先构建前端（npm run build 或加 --build）"
[ -d "$EMBED_DIR" ] || die "找不到 embed 目录 $EMBED_DIR"

# ---------- 解析 index.html 引用的资源清单 ----------
# index.html 中引用形如 /login/assets/index-XXXX.js（base: '/login'）
REFS="$(grep -oE '/login/assets/[A-Za-z0-9._-]+' "$DIST_DIR/index.html" \
        | sed 's|/login/assets/||' | sort -u)"

REF_COUNT="$(printf '%s' "$REFS" | grep -c . || true)"
[ "$REF_COUNT" -gt 0 ] || die "index.html 中未解析到任何 /login/assets/ 引用，构建产物可能异常"

log "-- 引用清单（$REF_COUNT 个）--"
printf '%s\n' "$REFS" | while read -r f; do [ -n "$f" ] && info "$f"; done

# ---------- 校验源文件齐全 ----------
MISSING=0
while read -r f; do
  [ -n "$f" ] || continue
  if [ ! -f "$DIST_DIR/assets/$f" ]; then
    info "缺失源文件: $f"
    MISSING=$((MISSING + 1))
  fi
done <<< "$REFS"
[ "$MISSING" -eq 0 ] || die "dist/assets 下缺失 $MISSING 个文件，请重新构建前端"

# ---------- --check 模式：比对后退出 ----------
if [ "$CHECK_ONLY" -eq 1 ]; then
  log "-- 校验同步状态 --"
  DRIFT=0
  if ! cmp -s "$DIST_DIR/index.html" "$EMBED_DIR/index.html"; then
    info "index.html 不一致"
    DRIFT=$((DRIFT + 1))
  fi
  while read -r f; do
    [ -n "$f" ] || continue
    if [ ! -f "$EMBED_ASSETS/$f" ]; then
      info "embed 缺失: $f"
      DRIFT=$((DRIFT + 1))
    fi
  done <<< "$REFS"
  # 孤儿 chunk（embed 里有但 index.html 没引用）
  if [ -d "$EMBED_ASSETS" ]; then
    while IFS= read -r -d '' f; do
      base="$(basename "$f")"
      if ! printf '%s\n' "$REFS" | grep -qx "$base"; then
        info "孤儿 chunk: $base"
        DRIFT=$((DRIFT + 1))
      fi
    done < <(find "$EMBED_ASSETS" -maxdepth 1 -type f -print0)
  fi
  if [ "$DRIFT" -eq 0 ]; then
    log "✔ 已同步，无漂移"
    exit 0
  fi
  log "✘ 存在 $DRIFT 处漂移，请执行同步"
  exit 1
fi

# ---------- 执行同步 ----------
if [ "$DRY_RUN" -eq 1 ]; then
  log "-- [dry-run] 将清空 $EMBED_ASSETS 下的文件 --"
  log "-- [dry-run] 将拷贝 $REF_COUNT 个资源 + index.html --"
else
  log "-- 清空旧 assets --"
  mkdir -p "$EMBED_ASSETS"
  # 只清文件，保留目录本身
  find "$EMBED_ASSETS" -maxdepth 1 -type f -delete

  log "-- 拷贝资源 --"
  while read -r f; do
    [ -n "$f" ] || continue
    cp "$DIST_DIR/assets/$f" "$EMBED_ASSETS/$f"
    info "copied $f"
  done <<< "$REFS"

  cp "$DIST_DIR/index.html" "$EMBED_DIR/index.html"
  info "copied index.html"
fi

# ---------- 同步后校验 ----------
if [ "$DRY_RUN" -eq 0 ]; then
  BAD=0
  while read -r f; do
    [ -n "$f" ] || continue
    cmp -s "$DIST_DIR/assets/$f" "$EMBED_ASSETS/$f" || { info "校验失败: $f"; BAD=$((BAD + 1)); }
  done <<< "$REFS"
  cmp -s "$DIST_DIR/index.html" "$EMBED_DIR/index.html" || { info "校验失败: index.html"; BAD=$((BAD + 1)); }
  [ "$BAD" -eq 0 ] || die "同步后校验失败（$BAD 处不一致）"

  ACTUAL="$(find "$EMBED_ASSETS" -maxdepth 1 -type f | wc -l | tr -d ' ')"
  [ "$ACTUAL" -eq "$REF_COUNT" ] || die "embed/assets 文件数($ACTUAL)与引用清单($REF_COUNT)不符"
  log "✔ 同步完成：$ACTUAL 个资源 + index.html"
fi

# ---------- 可选：Go 编译验证 embed ----------
if [ "$VERIFY_GO" -eq 1 ] && [ "$DRY_RUN" -eq 0 ]; then
  log "-- 验证 embed 可编译 (GOOS=linux go build ./...) --"
  (cd "$SERVER_DIR" && GOOS=linux go build ./...)
  log "✔ Go 编译通过"
fi

log "完成。"
