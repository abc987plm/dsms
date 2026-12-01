# DSMS 客户端 Linux x86\_64 架构

## 架构

```
dsms_client (Rust 守护进程, root)
  ├── 监控 Worker 存活，崩溃自动重启
  ├── cgroup 资源控制（v1/v2 自适应）
  ├── UDS IPC 服务 /opt/dsms/run/dsms.sock (0600)
  └── 产物: /opt/dsms/dsms_client/dsms_client

dsms_worker (Go 子进程, dsms_client 拉起)
  ├── 认证注册 / 心跳上报 / 任务拉取
  ├── 系统监控 + 负载状态机
  ├── 任务生命周期管理
  └── 产物: /opt/dsms/dsms_worker/dsms_worker
```

## 目录结构

```
/opt/dsms/
├── dsms_client/     Rust 守护进程
├── dsms_worker/     Go Worker
├── tasks/          任务二进制包（dsms_agent 等）
├── run/            PID + Socket
│   ├── dsms_client.pid
│   ├── dsms_worker.pid
│   └── dsms.sock
├── logs/           运行日志
├── dist/           编译产物
└── config/
    └── config      配置文件（无扩展名）
```

## 安装

```bash
# 1. 编译（见 build.sh）
bash deploy/linux-c86/build.sh

# 2. 部署（将二进制与 deploy/linux-c86/ 目录拷到目标机）
bash deploy/linux-c86/install.sh               # 使用默认配置
bash deploy/linux-c86/install.sh --config /path/to/config.toml
```

## 配置文件 /opt/dsms/config/config

```toml
[server]
host = "https://127.0.0.1:8080"         # 服务端地址
insecure = true                         # 内网自签跳过校验

[client]
check_time = 30          # 任务拉取周期(秒)
heartbeat_interval = 60  # 心跳周期(秒)
```

修改配置后自动热更新（fsnotify 监听），无需重启。

## 服务管理

```bash
systemctl start|stop|restart dsms_client
systemctl status dsms_client
journalctl -u dsms_client -f

# 手动停止（优雅）
/opt/dsms/dsms_client/dsms_client --shutdown

# 版本
/opt/dsms/dsms_client/dsms_client --version
/opt/dsms/dsms_worker/dsms_worker --version
```

## 注册流程

1. Worker 启动 → POST /api/v1/client/register（携带主机信息/MAC）
2. 服务端返回 register\_id，状态 pending
3. 管理端审批通过后，Worker 轮询 /client/auth/status 拿到 server\_id
4. server\_id 原子写入 /opt/dsms/config/config（0600）
5. 之后所有请求携带 `X-Server-ID` 头；401/403 自动清除并重新注册

## 日志

- Worker: /opt/dsms/logs/dsms\_worker.log（zap + lumberjack 轮转）
- Daemon: /opt/dsms/logs/（tracing，同目录轮转）
- 敏感值（server\_id/register\_id）自动脱敏为 `***`

## 故障排查

| 现象           | 排查                                                       |
| ------------ | -------------------------------------------------------- |
| 心跳不上报        | `curl -k https://SERVER:8080/api/v1/client/status` 检查服务端 |
| 注册一直 pending | 登录管理端审批服务器                                               |
| 401/403      | server\_id 被吊销，自动重注册；检查服务端 server\_auth 日志               |
| 任务不执行        | `journalctl -u dsms_client` 查 cgroup/资源限制报错              |
| Worker 反复重启  | 检查 /opt/dsms/run/dsms\_worker.pid 是否被占用                  |

## 安全

- 配置/密钥文件 0600
- UDS socket 0600（仅 root）
- TLS 1.2+，可选自定义 CA
- 日志敏感信息脱敏
