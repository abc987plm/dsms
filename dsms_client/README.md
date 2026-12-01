<div align="center">

# DSMS Client — 终端客户端

> 本项目是 [DSMS 分布式安全管理系统](../README.md) 的终端端组件

由 Rust 守护进程与 Go Worker 组成，负责主机注册、状态上报、系统监控与检测任务执行。

[![Rust](https://img.shields.io/badge/Rust-1.75%2B-orange.svg)](https://www.rust-lang.org/)
[![Go](https://img.shields.io/badge/Go-1.22%2B-cyan.svg)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Platform-Windows%20%7C%20Linux%20x86%5F64%20%7C%20Linux%20ARM64-green.svg)](#)

</div>

---

## 目录

- [项目简介](#项目简介)
- [架构](#架构)
- [功能特性](#功能特性)
- [仓库结构](#仓库结构)
- [快速开始](#快速开始)
- [构建](#构建)
- [部署](#部署)
- [配置说明](#配置说明)
- [IPC 协议](#ipc-协议)
- [安全说明](#安全说明)
- [故障排查](#故障排查)
- [版本历史](#版本历史)
- [开源协议](#开源协议)

---

## 项目简介

DSMS Client 是 DSMS（Distributed Security Management System）平台的终端代理，运行于被监控主机上，通过 HTTPS 与 DSMS 服务端通信，完成以下核心职责：

- **主机注册与认证**：自动向服务端上报主机信息，等待管理端审批后获得身份标识
- **心跳与监控上报**：周期性上报 CPU / 内存 / 磁盘 / 网络负载与当前任务状态
- **任务调度执行**：从服务端拉取检测任务包，在受控资源组中运行并回传结果
- **负载自适应**：基于滑动窗口均值的负载状态机，过载时自动暂停任务以保护主机

客户端采用**双进程隔离架构**：需要 root / SYSTEM 特权的操作由 Rust 守护进程执行，业务逻辑由普通权限的 Go Worker 承载，两者通过 UDS / Named Pipe 进行 JSON-RPC 风格的 IPC 通信。

## 架构

```
                        DSMS 服务端
                            ▲
                            │ HTTPS（注册 / 心跳 / 任务拉取 / 包下载）
                            │
                    ┌───────┴────────┐
                    │   dsms_worker   │  Go 子进程（业务逻辑）
                    │  注册 / 心跳 /  │
                    │  监控 / 任务轮询 │
                    └───────┬────────┘
                            │ IPC：JSON 行分隔
                            │ Linux UDS / Windows Named Pipe
                    ┌───────┴────────┐
                    │   dsms_client   │  Rust 守护进程（root / SYSTEM）
                    │  Worker 看护 /  │
                    │  特权操作执行     │
                    └───────┬────────┘
                            │
         ┌──────────────────┼──────────────────┐
         │                  │                  │
   系统指标采集         任务进程管理        cgroup / Job Object
   CPU / 内存 / 磁盘    启动 / 暂停 / 停止    CPU / 内存限额隔离
```

**设计要点：**

- **特权隔离**：`dsms_client` 以 root / SYSTEM 常驻，负责所有需要特权的操作（进程控制、cgroup / Job Object、系统指标采集）；`dsms_worker` 以普通权限运行，仅处理业务逻辑。
- **守护看护**：守护进程按 `worker_check_interval` 检查 Worker 存活状态，异常退出后自动拉起，连续失败进入指数退避冷却。
- **安全降级**：Worker 收到 401 / 403 时判定身份被吊销，自动停止所有任务并清除本地身份，触发重新注册流程。

## 功能特性

| 类别 | 能力 | 说明 |
|------|------|------|
| **注册认证** | 自动注册 + 审批轮询 | 上报主机信息（含 MAC），轮询审批状态，`server_id` 原子写回配置（0600 权限） |
| **心跳上报** | 全量状态推送 | 周期上报在线状态、资源使用率、当前任务、网络流量、负载均值 |
| **监控采样** | 整机磁盘口径 | 磁盘使用率为所有本地磁盘的「已用合计 / 容量合计」，兼容 ZFS、btrfs、bind mount |
| **负载状态机** | normal → overloaded → paused | 滑动窗口均值防抖，过载时自动停止任务，恢复后自动继续 |
| **任务执行** | 资源隔离运行 | 通过 cgroup v1/v2（Linux）或 Job Object（Windows）强制 CPU / 内存限额 |
| **热更新** | 配置热应用 | 服务端下发的 `config_update` 自动应用，无需重启进程 |
| **多平台** | Windows / Linux x86_64 / Linux ARM64 | 静态链接产物，无运行时依赖；ARM64 适配鲲鹏、飞腾、统信 UOS |
| **日志安全** | 敏感字段脱敏 | `server_id`、`register_id` 等自动脱敏为 `***`，zap + lumberjack 轮转 |

## 仓库结构

```
dsms_client/
├── dsms_client/                  Rust 守护进程
│   ├── src/
│   │   ├── main.rs               入口（--version / --config / --install / --shutdown）
│   │   ├── supervisor.rs          Worker 存活监控与重启（指数退避）
│   │   ├── service_windows.rs    Windows 服务注册与控制
│   │   ├── config.rs              [daemon] / [log] 配置与平台默认路径
│   │   ├── protocol.rs            IPC 请求 / 响应结构定义
│   │   ├── ipc/                   UDS / Named Pipe 服务端（10 个方法）
│   │   │   ├── mod.rs
│   │   │   ├── unix.rs            Linux UDS 实现
│   │   │   └── named_pipe.rs       Windows Named Pipe 实现
│   │   ├── metrics/               CPU / 内存 / 磁盘 / 进程指标采集
│   │   │   ├── mod.rs
│   │   │   ├── linux.rs
│   │   │   └── windows.rs
│   │   ├── resource/              cgroup v1/v2、Job Object 资源限制
│   │   │   ├── mod.rs
│   │   │   ├── cgroup_v1.rs
│   │   │   ├── cgroup_v2.rs
│   │   │   └── job_object.rs
│   │   └── process/               进程启动、信号、暂停 / 恢复
│   │       ├── mod.rs
│   │       ├── linux.rs
│   │       └── windows.rs
│   └── Cargo.toml
├── dsms_worker/                   Go Worker
│   ├── cmd/dsms_worker/           入口点
│   │   ├── main.go                主入口、装配
│   │   ├── main_unix.go           Unix 平台信号 / PID 处理
│   │   └── main_shutdown.go       优雅停止处理
│   ├── internal/
│   │   ├── auth/                  注册与认证态管理
│   │   ├── client/                HTTP 客户端、任务包下载
│   │   ├── config/                 配置加载、热更新、原子写回
│   │   ├── heartbeat/             心跳上报、config_update 应用
│   │   ├── ipc/                   IPC 客户端
│   │   ├── monitor/               指标采样 + 负载状态机
│   │   ├── pidfile/               单实例 PID 文件
│   │   ├── poller/                任务轮询与协调
│   │   ├── task/                  任务生命周期管理
│   │   └── logger/                zap + lumberjack 日志与脱敏
│   ├── pkg/
│   │   ├── errors/                错误码定义
│   │   └── models/               公共数据结构
│   └── go.mod
├── deploy/
│   ├── windows/                   Windows x86_64 构建 / 安装 / 配置模板
│   ├── linux-c86/                 Linux x86_64 构建 / 安装 / systemd unit
│   └── linux-arm/                 Linux ARM64 构建 / 安装 / systemd unit
├── config_20261021150644.toml     配置模板（Windows 示例）
├── CHANGELOG.md                   版本变更记录
└── README.md                       本文档
```

## 快速开始

### 前置要求

| 平台 | 运行要求 |
|------|----------|
| Windows | Windows 10 / Server 2016+（x86_64） |
| Linux x86_64 | 内核 4.19+（支持 cgroup v2 可选） |
| Linux ARM64 | 鲲鹏 920 / 飞腾 FT-2000 / 统信 UOS ARM64 等 |

### 获取安装包

从 [Releases](https://github.com/your-org/dsms_client/releases) 下载对应平台的安装包，或自行构建（见下文）。

### 安装

**Windows（管理员 PowerShell）：**

```powershell
# 解压后运行安装脚本
powershell -ExecutionPolicy Bypass -File install.ps1

# 指定自定义配置
powershell -ExecutionPolicy Bypass -File install.ps1 -Config C:\path\to\config.toml
```

**Linux（root）：**

```bash
# 解压后运行安装脚本
bash install.sh

# 指定自定义配置
bash install.sh --config /path/to/config.toml
```

安装完成后，服务会自动启动。首次启动后客户端进入注册流程，需在 DSMS 管理端审批通过后方可正常上报与执行任务。

## 构建

### 前置工具链

- **Rust**：稳定版工具链（edition 2021），建议 1.75+
- **Go**：1.22+
- **构建环境**：bash、zip、tar（Windows 上建议使用 Git Bash 或 WSL）
- **交叉编译**：Linux 目标需先 `rustup target add` 对应 target

### 一键构建

| 平台 | 命令 | 产物目录 | 打包文件 |
|------|------|----------|----------|
| Windows x86_64 | `bash deploy/windows/build.sh` 或 `.\deploy\windows\build.bat` | `dist/x86_64-pc-windows-msvc/` | `dist/dsms-client-windows.zip` |
| Linux x86_64 | `bash deploy/linux-c86/build.sh` | `dist/x86_64-unknown-linux-gnu/` | `dist/dsms-client-x86_64.tar.gz` |
| Linux ARM64 | `bash deploy/linux-arm/build.sh` | `dist/aarch64-unknown-linux-gnu/` | `dist/dsms-client-aarch64.tar.gz` |

### 构建特性说明

- **Rust**：使用 `+crt-static` 静态链接，Windows 产物不依赖 VC++ 运行库，Linux 产物为纯静态二进制。
- **Go**：`CGO_ENABLED=0` 编译，`-trimpath -ldflags "-s -w"` 去除符号表与路径信息。
- **Linux ARM64**：目标为 `aarch64-unknown-linux-gnu`，兼容鲲鹏、飞腾、统信 UOS ARM64 平台。

## 部署

### 目录结构

**Windows** — 默认安装目录 `C:\ProgramData\dsms\`：

```
C:\ProgramData\dsms\
├── bin\       dsms_client.exe、dsms_worker.exe
├── tasks\     任务二进制包
├── run\       PID 文件、IPC socket
├── logs\      运行日志
└── config\    config（无扩展名的 TOML 文件）
```

**Linux** — 默认安装目录 `/opt/apps/com.sangfor.xdr/files/sangfor/dsms/`：

```
/opt/apps/com.sangfor.xdr/files/sangfor/dsms/
├── dsms_client/    Rust 守护进程二进制
├── dsms_worker/   Go Worker 二进制
├── tasks/         任务二进制包
├── run/           PID 文件、UDS socket
├── logs/          运行日志
└── config/        config（无扩展名的 TOML 文件）
```

### 服务管理

**Windows：**

```powershell
# 服务启停
sc.exe start DSMS
sc.exe stop DSMS
sc.exe query DSMS

# 优雅停止（发送 shutdown 信号）
& "C:\ProgramData\dsms\bin\dsms_client.exe" --shutdown

# 卸载服务
& "C:\ProgramData\dsms\bin\dsms_client.exe" --uninstall
```

**Linux：**

```bash
# 服务启停
systemctl start dsms_client
systemctl stop dsms_client
systemctl restart dsms_client
systemctl status dsms_client

# 实时日志
journalctl -u dsms_client -f

# 优雅停止
/opt/apps/com.sangfor.xdr/files/sangfor/dsms/dsms_client/dsms_client --shutdown
```

### 版本查看

```bash
# Linux
/opt/apps/com.sangfor.xdr/files/sangfor/dsms/dsms_client/dsms_client --version
/opt/apps/com.sangfor.xdr/files/sangfor/dsms/dsms_worker/dsms_worker --version
```

```powershell
# Windows
& "C:\ProgramData\dsms\bin\dsms_client.exe" --version
& "C:\ProgramData\dsms\bin\dsms_worker.exe" --version
```

## 配置说明

配置文件为 **TOML** 格式，安装时由模板生成。配置缺失或解析失败时使用安全默认值并输出告警，不会导致进程退出。

### [server] — 服务端连接

| 键 | 默认值 | 说明 |
|----|--------|------|
| `host` | `https://127.0.0.1:8080` | DSMS 服务端地址 |
| `api_base` | `/api/v1` | API 路径前缀 |
| `ca_cert` | 空 | 自定义 CA 证书路径（自签环境使用） |
| `insecure` | `true` | 跳过 TLS 校验（**生产环境建议设为 false 并配置 ca_cert**） |

### [client] — 客户端身份与行为

| 键 | 默认值 | 说明 |
|----|--------|------|
| `server_id` | 空 | 由注册流程原子写入，**请勿手工编辑** |
| `register_id` | 空 | 注册过程中的临时 ID |
| `task_url` | `/client/task` | 任务拉取地址 |
| `check_time` | `30` | 任务拉取周期（秒） |
| `heartbeat_interval` | `60` | 心跳上报周期（秒） |
| `client_version` | `1.1.0` | 客户端版本号 |
| `tasks_dir` | 平台默认 | 任务二进制包存储目录 |

### [resource] — 负载判定阈值

| 键 | 默认值 | 说明 |
|----|--------|------|
| `cpu_high` / `cpu_low` | `80` / `30` | CPU 高 / 低水位（%） |
| `mem_high` / `mem_low` | `85` / `40` | 内存高 / 低水位（%） |
| `disk_warn` | `90` | 磁盘告警阈值（%，当前仅记录不参与状态机） |
| `overload_confirm` | `3` | 进入过载状态的连续确认次数（防抖） |
| `recovery_confirm` | `5` | 恢复正常状态的连续确认次数（防抖） |
| `sample_interval` | `15` | 监控采样间隔（秒） |
| `avg_window` | `4` | 滑动均值窗口采样个数（`1` 表示关闭均值） |

### [daemon] — 守护进程（启动时读取，修改需重启）

| 键 | 说明 |
|----|------|
| `worker_check_interval` | Worker 存活检查周期（秒） |
| `worker_path` | Worker 二进制路径 |
| `pid_file` / `daemon_pid_file` | Worker / 守护进程 PID 文件路径 |
| `socket_path` | IPC 路径（Windows Named Pipe / Linux UDS） |
| `task_process_dir` | 任务进程工作目录 |

### [log] — 日志（启动时读取，修改需重启）

| 键 | 默认值 | 说明 |
|----|--------|------|
| `level` | `info` | 日志级别（`debug` / `info` / `warn` / `error`） |
| `dir` | 平台默认 | 日志存储目录 |
| `max_size_mb` | `50` | 单文件大小上限（MB） |
| `max_files` | `10` | 保留历史文件数 |
| `retention_days` | `30` | 日志保留天数 |

### 配置热更新

- 服务端每次心跳可下发全量配置，Worker 自动应用 `[client]`、`[resource]` 段的变更，仅在值实际变化时落盘。
- `[daemon]`、`[log]` 段在守护进程启动时读取，修改后需重启服务生效。

## IPC 协议

守护进程与 Worker 之间通过 **JSON 行分隔**（每行一个 JSON 对象）的请求-响应协议通信，Linux 使用 Unix Domain Socket，Windows 使用 Named Pipe。

| 方法 | 请求参数 | 响应 | 用途 |
|------|----------|------|------|
| `ping` | — | `{ "version": "..." }` | 连通性探测，返回守护进程版本 |
| `collect_host_info` | — | 主机名、OS、架构、IP、MAC、CPU 核数、内存 / 磁盘容量 | 采集主机硬件信息 |
| `get_system_metrics` | — | CPU / 内存 / 磁盘使用率 | 整机资源快照 |
| `spawn_task` | 任务 ID、二进制路径、CPU / 内存限额 | PID | 创建资源组并启动任务进程 |
| `kill_task` | 任务 ID、是否优雅 | — | 结束任务并销毁资源组 |
| `pause_task` | 任务 ID | — | 暂停任务进程（SIGSTOP / Job Object） |
| `resume_task` | 任务 ID | — | 恢复任务进程（SIGCONT / Job Object） |
| `update_limits` | 任务 ID、新的 CPU / 内存限额 | — | 不重启进程热更新资源限额 |
| `get_task_metrics` | 任务 ID | CPU / 内存使用率、存活状态 | 单个任务的资源快照 |
| `shutdown` | — | — | 通知守护进程优雅退出 |

## 安全说明

- **配置文件权限**：TOML 配置文件与 `server_id` 等密钥文件权限为 `0600`，仅所有者可读。
- **IPC 隔离**：Linux UDS socket 文件权限 `0600`，仅 root 可访问；Windows Named Pipe 限制为本机通信。
- **传输加密**：与 DSMS 服务端的通信使用 TLS 1.2+，支持自定义 CA 证书。
- **日志脱敏**：`server_id`、`register_id` 等敏感字段在日志中自动脱敏为 `***`。
- **资源强制隔离**：任务进程通过 cgroup v1/v2（Linux）或 Job Object（Windows）强制限制 CPU 与内存占用，防止单个任务拖垮主机。

## 故障排查

| 现象 | 排查方向 |
|------|----------|
| 服务启动失败 | Windows：`Get-EventLog -LogName Application -Source DSMS -Newest 20`；Linux：`journalctl -u dsms_client` |
| 心跳不上报 | 检查 `host` / `api_base` 配置、网络连通性、TLS 证书配置 |
| 注册一直 pending | 登录 DSMS 管理端审批该主机 |
| 返回 401 / 403 | `server_id` 被吊销，客户端会自动重新注册；检查服务端认证日志 |
| 任务不执行 | 查看负载状态是否为 `overloaded`、任务包是否下载成功、cgroup 创建是否报错 |
| Worker 反复重启 | 检查 `run/` 目录下 PID 文件是否被占用、配置文件是否可读 |
| 磁盘使用率与预期不符 | 当前为整机聚合口径；已注册 Windows 节点的 `disk_total_gb` 需重新注册后刷新 |

## 版本历史

详见 [CHANGELOG.md](CHANGELOG.md)。

**当前版本：v1.1.0**

- 磁盘使用率改为整机整体测算（已用空间合计 / 容量合计）
- 兼容 ZFS、btrfs 子卷、bind mount 等复杂挂载场景
- IPC 协议与心跳字段向后兼容，新旧组件可混部

## 开源协议

本项目采用 **GNU Affero 通用公共许可证 v3.0（AGPL-3.0）** 开源协议。

- 你可以自由地使用、修改和分发本软件，但必须遵守 AGPL-3.0 的条款。
- 如果你通过网络向他人提供基于本软件的服务（SaaS），你必须向用户提供完整的对应源代码。
- 详细协议文本请见 [LICENSE](LICENSE) 文件。

</div>
