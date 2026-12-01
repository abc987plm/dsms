#!/bin/bash
# ============================================================
# DSMS Server 自签 TLS 证书生成脚本
#
# 用法:
#   ./gen-cert.sh [输出目录] [IP...]
#   ./gen-cert.sh /opt/dsms/ssl 192.168.52.194 10.0.0.5
#
# 说明:
#   - 生成 2048 位 RSA 私钥 + 10 年有效期自签证书
#   - SAN 自动包含 127.0.0.1、localhost、服务器本机 IP 与传入 IP
#   - 生产环境建议替换为 CA 签发证书（把 .crt/.key 放到输出目录即可）
# ============================================================
set -euo pipefail

OUT_DIR="${1:-./ssl}"
shift || true

# 收集 SAN IP
IPS=(127.0.0.1)
HOST_IPS="$(hostname -I 2>/dev/null | awk '{print $1}')"
[[ -n "$HOST_IPS" ]] && IPS+=("$HOST_IPS")
for ip in "$@"; do
  IPS+=("$ip")
done

# 去重
UNIQUE_IPS=()
for ip in "${IPS[@]}"; do
  seen=0
  for u in "${UNIQUE_IPS[@]:-}"; do
    [[ "$u" == "$ip" ]] && seen=1
  done
  [[ "$seen" -eq 0 ]] && UNIQUE_IPS+=("$ip")
done

mkdir -p "$OUT_DIR"
CERT="$OUT_DIR/server.crt"
KEY="$OUT_DIR/server.key"

if [[ -f "$CERT" && -f "$KEY" ]]; then
  echo "[信息] 证书已存在，跳过: $CERT / $KEY"
  exit 0
fi

SAN="DNS:localhost"
for ip in "${UNIQUE_IPS[@]}"; do
  SAN="$SAN,IP:$ip"
done

echo "[1/2] 生成私钥与自签证书 ..."
openssl req -x509 -nodes -newkey rsa:2048 -days 3650 \
  -keyout "$KEY" -out "$CERT" \
  -subj "/CN=dsms-server" \
  -addext "subjectAltName=$SAN"

chmod 0600 "$KEY"
chmod 0644 "$CERT"

# 证书属主跟随输出目录属主（install.sh 场景下目录属 dsms，确保 systemd 可读）
if command -v stat &>/dev/null; then
  DIR_OWNER="$(stat -c "%U:%G" "$OUT_DIR" 2>/dev/null || true)"
  if [[ -n "$DIR_OWNER" ]]; then
    chown -R "$DIR_OWNER" "$OUT_DIR"
  fi
fi

echo "[2/2] 证书信息:"
openssl x509 -in "$CERT" -noout -subject -dates -ext subjectAltName 2>/dev/null | head -8
echo ""
echo "证书: $CERT"
echo "私钥: $KEY"
echo "包含 SAN: $SAN"
echo "将 config.yaml 中 server.tls.enabled 置为 true 后重启服务生效"
