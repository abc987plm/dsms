#!/bin/bash
# ============================================================
# DSMS Server 一键安装脚本（银河麒麟 V10 SP3 / CentOS 系）
#
# 用法:
#   sudo ./install.sh [选项]
#
# 选项:
#   --bin <path>      二进制文件路径（默认: ../build/dsms-server 或 ./build/dsms-server）
#   --config <path>   配置文件路径（默认: ../configs/config.yaml）
#   --tls             安装后生成自签证书并启用 HTTPS
#   --skip-db         跳过数据库初始化提示（默认会提示执行 SQL）
#
# 安装布局:
#   /opt/dsms/bin/dsms-server      二进制
#   /opt/dsms/configs/config.yaml  配置
#   /opt/dsms/configs/.env         密钥环境变量（JWT secret 等）
#   /opt/dsms/ssl/server.crt|key   TLS 证书（--tls）
#   /data/dsms/packages            任务包存储
#   /var/log/dsms                  日志
# ============================================================
set -euo pipefail

APP_NAME="dsms-server"
INSTALL_ROOT="/opt/dsms"
BIN_DIR="$INSTALL_ROOT/bin"
CONF_DIR="$INSTALL_ROOT/configs"
SSL_DIR="$INSTALL_ROOT/ssl"
DATA_DIR="/data/dsms"
LOG_DIR="/var/log/dsms"
RUN_USER="dsms"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BIN_SRC=""
CONF_SRC=""
GEN_TLS=0
SKIP_DB=0

# ---------- 参数解析 ----------
while [[ $# -gt 0 ]]; do
  case "$1" in
    --bin) BIN_SRC="$2"; shift 2 ;;
    --config) CONF_SRC="$2"; shift 2 ;;
    --tls) GEN_TLS=1; shift ;;
    --skip-db) SKIP_DB=1; shift ;;
    *) echo "未知参数: $1"; exit 1 ;;
  esac
done

# 默认二进制路径
if [[ -z "$BIN_SRC" ]]; then
  for cand in "$SCRIPT_DIR/../build/$APP_NAME" "$SCRIPT_DIR/build/$APP_NAME"; do
    if [[ -f "$cand" ]]; then BIN_SRC="$cand"; break; fi
  done
fi
[[ -z "$BIN_SRC" || ! -f "$BIN_SRC" ]] && { echo "[错误] 未找到二进制文件，请用 --bin 指定"; exit 1; }

# 默认配置路径
if [[ -z "$CONF_SRC" ]]; then
  for cand in "$SCRIPT_DIR/../configs/config.yaml" "$SCRIPT_DIR/configs/config.yaml"; do
    if [[ -f "$cand" ]]; then CONF_SRC="$cand"; break; fi
  done
fi
[[ -z "$CONF_SRC" || ! -f "$CONF_SRC" ]] && { echo "[错误] 未找到配置文件，请用 --config 指定"; exit 1; }

# ---------- 权限检查 ----------
if [[ "$(id -u)" -ne 0 ]]; then
  echo "[错误] 请使用 root 或 sudo 执行"
  exit 1
fi

echo "==============================================="
echo " DSMS Server 安装程序"
echo "==============================================="
echo "二进制: $BIN_SRC ($(du -h "$BIN_SRC" | cut -f1))"
echo "配置:   $CONF_SRC"

# ---------- 1. 创建运行用户 ----------
if ! id "$RUN_USER" &>/dev/null; then
  echo "[1/7] 创建运行用户 $RUN_USER ..."
  useradd --system --no-create-home --shell /sbin/nologin "$RUN_USER" || useradd --system --no-create-home "$RUN_USER"
else
  echo "[1/7] 运行用户 $RUN_USER 已存在"
fi

# ---------- 2. 创建目录 ----------
echo "[2/7] 创建目录结构 ..."
mkdir -p "$BIN_DIR" "$CONF_DIR" "$SSL_DIR" "$DATA_DIR/packages" "$DATA_DIR/web" "$LOG_DIR"
chown -R "$RUN_USER:$RUN_USER" "$INSTALL_ROOT" "$DATA_DIR" "$LOG_DIR"

# ---------- 3. 安装二进制 ----------
echo "[3/7] 安装二进制 ..."
install -o "$RUN_USER" -g "$RUN_USER" -m 0755 "$BIN_SRC" "$BIN_DIR/$APP_NAME"

# ---------- 4. 安装配置 ----------
echo "[4/7] 安装配置 ..."
if [[ -f "$CONF_DIR/config.yaml" ]]; then
  # 保留已有配置，生成差异提醒
  echo "  config.yaml 已存在，跳过覆盖（如需更新请手动比对）"
else
  install -o "$RUN_USER" -g "$RUN_USER" -m 0640 "$CONF_SRC" "$CONF_DIR/config.yaml"
fi

# ---------- 5. 生成密钥环境文件 ----------
echo "[5/7] 生成密钥环境文件 .env ..."
ENV_FILE="$CONF_DIR/.env"
if [[ ! -f "$ENV_FILE" ]]; then
  umask 077
  JWT_SECRET="$(openssl rand -hex 32)"
  cat > "$ENV_FILE" <<EOF
# DSMS 密钥环境文件（权限 600，勿提交版本库）
# 覆盖 config.yaml 中的敏感项，优先级: 环境变量 > yaml
DSMS_JWT_SECRET=$JWT_SECRET
# 以下密码按需配置（也可直接写在 config.yaml）:
# DSMS_MYSQL_PASSWORD=
# DSMS_TDENGINE_PASSWORD=
# DSMS_REDIS_PASSWORD=
EOF
  chown "$RUN_USER:$RUN_USER" "$ENV_FILE"
  chmod 0600 "$ENV_FILE"
  echo "  已生成随机 JWT secret（32 字节 hex）"
else
  echo "  .env 已存在，跳过生成"
fi

# ---------- 6. 安装 systemd 单元 ----------
echo "[6/7] 注册 systemd 服务 ..."
UNIT_SRC="$SCRIPT_DIR/../deployments/systemd/$APP_NAME.service"
if [[ ! -f "$UNIT_SRC" ]]; then
  UNIT_SRC="$SCRIPT_DIR/../systemd/$APP_NAME.service"
fi
if [[ -f "$UNIT_SRC" ]]; then
  install -m 0644 "$UNIT_SRC" "/etc/systemd/system/$APP_NAME.service"
  systemctl daemon-reload
  systemctl enable "$APP_NAME"
  echo "  已启用 systemd 服务 $APP_NAME"
else
  echo "  [警告] 未找到 systemd 单元文件，跳过注册"
fi

# ---------- 7. TLS 证书（可选） ----------
if [[ "$GEN_TLS" -eq 1 ]]; then
  echo "[7/7] 生成自签 TLS 证书 ..."
  if [[ -f "$SSL_DIR/server.crt" && -f "$SSL_DIR/server.key" ]]; then
    echo "  证书已存在，跳过"
  else
    CERT_SH="$SCRIPT_DIR/gen-cert.sh"
    if [[ -f "$CERT_SH" ]]; then
      bash "$CERT_SH" "$SSL_DIR"
    else
      # 兜底：直接生成
      openssl req -x509 -nodes -newkey rsa:2048 -days 3650 \
        -keyout "$SSL_DIR/server.key" -out "$SSL_DIR/server.crt" \
        -subj "/CN=dsms-server" -addext "subjectAltName=IP:127.0.0.1,IP:$(hostname -I 2>/dev/null | awk '{print $1}')"
      chown -R "$RUN_USER:$RUN_USER" "$SSL_DIR"
      chmod 0600 "$SSL_DIR/server.key"
    fi
    # 启用 TLS（把 config.yaml 的 tls.enabled 置 true）
    if command -v sed &>/dev/null; then
      sed -i 's/^\(\s*enabled:\s*\)false\(\s*#.*\)\?$/\1true\2/; s/^\(\s*enabled:\s*\)false$/\1true/' "$CONF_DIR/config.yaml" 2>/dev/null || true
    fi
    echo "  证书已生成并启用 HTTPS"
  fi
else
  echo "[7/7] 跳过 TLS 配置（可用 --tls 启用）"
fi

echo ""
echo "==============================================="
echo " 安装完成！"
echo "==============================================="
echo " 启动服务:   systemctl start $APP_NAME"
echo " 查看状态:   systemctl status $APP_NAME"
echo " 查看日志:   journalctl -u $APP_NAME -f"
echo " 配置文件:   $CONF_DIR/config.yaml"
echo " 密钥文件:   $ENV_FILE"
echo " 访问入口:   http://<服务器IP>:8080  (默认端口见 config.yaml)"
echo " 默认账号:   admin（密码见 seed.sql 或首次初始化说明）"
echo ""
if [[ "$SKIP_DB" -eq 0 ]]; then
  echo " [提示] 若数据库尚未初始化，请执行:"
  echo "   mysql -u root -p < deployments/sql/mariadb_schema.sql"
  echo "   mysql -u root -p dsms < deployments/sql/seed.sql"
  echo "   taos -f deployments/sql/tdengine_schema.sql"
  echo "   taos -f deployments/sql/tdengine_streams.sql"
fi
