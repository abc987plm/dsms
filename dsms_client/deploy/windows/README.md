# DSMS-Client 客户端 Windows x86\_64 架构

## 架构

```
dsms_client.exe (Rust 守护进程, Windows Service)
  ├── 监控 Worker 存活，崩溃自动重启
  ├── Named Pipe IPC 服务 \\.\pipe\dsms
  └── 产物: C:\ProgramData\dsms\bin\dsms_client.exe

dsms_worker.exe (Go 子进程, dsms_client 拉起)
  ├── 认证注册 / 心跳上报 / 任务拉取
  ├── 系统监控 + 负载状态机
  ├── 任务生命周期管理
  └── 产物: C:\ProgramData\dsms\bin\dsms_worker.exe
```

## 目录结构

```
C:\ProgramData\dsms\
├── bin\
│   ├── dsms_client.exe   守护进程
│   └── dsms_worker.exe    Worker
├── tasks\               任务二进制包
├── run\
│   ├── dsms_client.pid
│   └── dsms_worker.pid
├── logs\                运行日志
└── config\
    └── config           配置文件（无扩展名）
```

## 安装

```powershell
# 1. 编译（在开发机上）
bash deploy/windows/build.sh
or
.\deploy\windows\build.bat


# 2. 部署（将产物解压到目标 Windows 机器后，以管理员身份运行）
powershell -ExecutionPolicy Bypass -File install.ps1
powershell -ExecutionPolicy Bypass -File install.ps1 -Config C:\path\to\config.toml
```

## 配置文件 C:\ProgramData\dsms\config\config

```toml
[server]
host = "https://127.0.0.1:8080"   # 服务端地址
insecure = true                         # 内网自签跳过校验

[client]
check_time = 30          # 任务拉取周期(秒)
heartbeat_interval = 60  # 心跳周期(秒)
```

修改配置后自动热更新（fsnotify 监听），无需重启。

## 服务管理

```powershell
sc.exe start DSMS           # 启动服务
sc.exe stop DSMS            # 停止服务
sc.exe query DSMS           # 查询状态
Get-Service DSMS            # 查询状态（PowerShell）

# 手动停止（优雅）
& "C:\ProgramData\dsms\bin\dsms_client.exe" --shutdown

# 版本
& "C:\ProgramData\dsms\bin\dsms_client.exe" --version
& "C:\ProgramData\dsms\bin\dsms_worker.exe" --version

# 卸载服务
& "C:\ProgramData\dsms\bin\dsms_client.exe" --uninstall
```

## 注册流程

1. Worker 启动 → POST /api/v1/client/register（携带主机信息/MAC）
2. 服务端返回 register\_id，状态 pending
3. 管理端审批通过后，Worker 轮询 /client/auth/status 拿到 server\_id
4. server\_id 原子写入 C:\ProgramData\dsms\config\config（0600）
5. 之后所有请求携带 `X-Server-ID` 头；401/403 自动清除并重新注册

## 日志

- Worker: C:\ProgramData\dsms\logs\dsms\_worker.log（zap + lumberjack 轮转）
- Daemon: C:\ProgramData\dsms\logs\（tracing，同目录轮转）
- 敏感值（server\_id/register\_id）自动脱敏为 `***`

## 故障排查

| 现象           | 排查                                                          |
| ------------ | ----------------------------------------------------------- |
| 服务启动失败       | `Get-EventLog -LogName Application -Source DSMS -Newest 20` |
| 心跳不上报        | `curl -k https://SERVER:8080/api/v1/client/status` 检查服务端    |
| 注册一直 pending | 登录管理端审批服务器                                                  |
| 401/403      | server\_id 被吊销，自动重注册；检查服务端 server\_auth 日志                  |
| Worker 反复重启  | 检查 C:\ProgramData\dsms\run\dsms\_worker.pid 是否被占用           |

## 安全

- 配置/密钥文件 0600
- Named Pipe 仅本机通信
- TLS 1.2+，可选自定义 CA
- 日志敏感信息脱敏
