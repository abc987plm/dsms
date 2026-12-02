<div align="center">

# DSMS

**Distributed Scheduling Management System**

分布式调度管理系统 — 面向大规模云服务器集群的统一任务调度与资源管理平台

[![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL--3.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.25%2B-cyan.svg)](https://go.dev/)
[![Rust](https://img.shields.io/badge/Rust-1.75%2B-orange.svg)](https://www.rust-lang.org/)
[![React](https://img.shields.io/badge/React-18%2B-61dafb.svg)](https://react.dev/)
[![Platform](https://img.shields.io/badge/Platform-Windows%20%7C%20Linux-green.svg)](#)

</div>

---

## 目录

- [项目背景](#项目背景)
- [项目简介](#项目简介)
- [系统架构](#系统架构)
- [核心特性](#核心特性)
- [仓库结构](#仓库结构)
- [技术栈](#技术栈)
- [快速开始](#快速开始)
- [部署](#部署)
- [开源协议](#开源协议)

---

## 项目背景

企业通常持有成百上千台云服务器，但**大部分时间这些机器的 CPU、内存、磁盘使用率都处于低位**，资源大量闲置。与此同时，企业内部有大量离线检测、批处理、数据加工等任务需要执行，却缺乏一个统一的平台来：

1. **统一纳管**这些分散的服务器资产；
2. **动态感知**每台机器的实时负载；
3. **智能调度**任务到合适的空闲节点执行；
4. **在节点负载升高时自动摘除**，避免拖垮生产业务；
5. **在节点空闲时自动重新加入任务池**，最大化资源利用率。

**DSMS（Distributed Scheduling Management System）** 正是为解决这一问题而设计的分布式统一任务调度管理系统。它把闲置的云服务器变成一个可调度、可隔离、可回收的"任务资源池"，让低使用率的机器也能产出价值，同时通过资源限额与负载保护确保不影响其上的生产业务。

## 项目简介

系统界面展示

<img src="https://github.com/abc987plm/dsms/blob/master/doc/.screenshots/.tmp/ScreenShot_2026-12-02_034414_457.png" alt="ScreenShot_2026-12-02_034414_457" style="zoom:50%;" />

<img src="https://github.com/abc987plm/dsms/blob/master/doc/.screenshots/.tmp/ScreenShot_2026-12-02_034601_102.png" alt="ScreenShot_2026-12-02_034414_457" style="zoom:50%;" />

<img src="https://github.com/abc987plm/dsms/blob/master/doc/.screenshots/.tmp/ScreenShot_2026-12-02_034634_305.png" alt="ScreenShot_2026-12-02_034634_305" style="zoom:50%;" />

DSMS 是一套面向大规模云服务器集群的分布式任务调度与资源管理平台，核心能力：

- **设备统一管理**：服务器自动注册、审批纳管、资产清单、在线状态、远程批量安装客户端
- **动态资源感知**：节点实时上报 CPU / 内存 / 磁盘 / 网络负载，基于滑动窗口均值判断节点健康度
- **任务自动调度**：管理端下发任务包，调度到符合条件的空闲节点执行，支持任务的启动 / 暂停 / 恢复 / 停止
- **负载自适应调度**：节点负载连续超阈值自动从任务池**摘除**（停止其上任务），负载回落自动**重新加入**（触发任务拉取）
- **资源强制隔离**：每个任务通过 cgroup / Job Object 强制约束 CPU 与内存限额，单任务异常不会拖垮整机
- **权限与审计**：RBAC 角色体系、操作审计日志、登录安全策略、客户端身份认证

## 系统架构

```
┌──────────────────────────────────────────────────────────────────┐
│                         管理端（浏览器）                            │
│                     ┌──────────────────┐                         │
│                     │  dsms-web (React)│  调度控制台 UI            │
│                     └────────┬─────────┘                         │
└──────────────────────────────┼───────────────────────────────────┘
                               │ HTTPS / RESTful API
                    ┌──────────▼─────────────┐
                    │   dsms_server (Go)     │  调度中心
                    │  Gin + JWT + RBAC      │
                    │  ┌──────┐ ┌────────┐   │
                    │  │MySQL │ │TDengine│   │  资产/任务业务数据 + 时序负载指标
                    │  └──────┘ └────────┘   │
                    │  ┌──────┐              │
                    │  │Redis │  缓存 / 心跳 / 限流 │
                    │  └──────┘              │
                    └──────────┬─────────────┘
                               │ 客户端 API（注册 / 心跳 / 任务拉取）
              ┌────────────────┼────────────────┐
              │                │                │
    ┌─────────▼──────┐  ┌──────▼───────┐ ┌──────▼───────┐
    │   Windows 节点  │ │ Linux x86_64  │ │ Linux ARM64  │
    │   任务资源池     │ │   任务资源池   │  │   任务资源池  │
    │  dsms_client   │ │ dsms_client  │  │ dsms_client  │
    │  (Rust + Go)   │ │ (Rust + Go)  │  │ (Rust + Go)  │
    └────────────────┘ └──────────────┘  └──────────────┘

    dsms_agent（Rust）— 资源占用模拟工具，用于调度策略的测试与演练
```

### 节点内双进程架构（客户端）

```
                     ┌──────────────────────┐
                     │   dsms_worker (Go)     │  业务逻辑（普通权限）
                     │  注册 / 心跳 / 任务轮询 │
                     │  负载采样 + 状态机     │
                     └──────────┬───────────┘
                                │ IPC：JSON 行分隔
                                │ Linux UDS / Windows Named Pipe
                     ┌──────────▼───────────┐
                     │  dsms_client (Rust)    │  守护进程（root / SYSTEM）
                     │  Worker 看护 / 特权操作   │
                     │  指标采集 / cgroup 隔离  │
                     └──────────────────────┘
```

**设计要点：**

- **特权隔离**：`dsms_client` 以 root / SYSTEM 常驻，负责进程控制、cgroup / Job Object、系统指标采集等特权操作；`dsms_worker` 以普通权限运行，仅处理注册、心跳、任务轮询等业务。
- **调度闭环**：Worker 持续采样负载 → 判定节点状态（normal / overloaded / paused）→ 上报给调度中心 → 调度中心据此决定是否向该节点下发任务。
- **节点摘除 / 重入**：节点 CPU / 内存连续 `overload_confirm` 次超阈值 → 自动停止其上任务并标记为过载；连续 `recovery_confirm` 次回落 → 自动恢复任务并立即触发一次任务拉取。

## 核心特性

### 动态任务池调度

| 机制 | 说明 |
|------|------|
| **负载采样** | 按 `sample_interval`（默认 15s）采样 CPU / 内存使用率 |
| **滑动均值防抖** | 取 `avg_window`（默认 4）个采样点的短期均值，避免单次抖动误判 |
| **节点摘除** | CPU / 内存连续 `overload_confirm`（默认 3）次超水位 → `overloaded`，不再下发新任务并停止当前任务 |
| **节点重入** | 连续 `recovery_confirm`（默认 5）次低于低水位 → `paused` → 恢复任务并立即拉取 |
| **外部负载扣除** | 判定时可扣除任务自身 cgroup 的占用，只反映"生产业务负载"，避免任务自己触发摘除 |

### 任务执行与隔离

| 机制 | 说明 |
|------|------|
| **任务包下发** | 调度中心下发任务二进制包，客户端下载到 `tasks_dir` 后以绝对路径启动 |
| **资源限额** | 通过 cgroup v1/v2（Linux）或 Job Object（Windows）强制约束 CPU / 内存 |
| **热更新限额** | 同一任务参数变更时不重启进程，热更新 cgroup / Job Object 限额 |
| **崩溃保护** | 任务异常退出有重启保护；任务结束后释放资源组并删除二进制包 |

### 设备纳管

| 机制 | 说明 |
|------|------|
| **自动注册** | 客户端启动后自动上报主机信息（主机名 / OS / IP / MAC / CPU / 内存 / 磁盘） |
| **审批纳管** | 管理端审批通过后分配 `server_id`，客户端后续请求携带身份头 |
| **批量安装** | 通过 SSH / WinRM 远程批量部署客户端到目标节点，支持并发控制 |
| **身份吊销** | 收到 401 / 403 视为身份被吊销，自动停止所有任务并重新注册 |

## 仓库结构

```
dsms/
├── dsms_server/              调度中心（Go 后端）
│   ├── cmd/server/           入口
│   ├── internal/
│   │   ├── controller/       控制器（admin 管理端 + client 客户端接入）
│   │   ├── service/           业务逻辑（服务器 / 任务 / 包 / 批量安装 / 监控）
│   │   ├── dao/               数据访问（MySQL + TDengine + Redis）
│   │   ├── model/             数据模型
│   │   ├── middleware/        中间件（JWT / RBAC / 限流 / 审计 / CORS）
│   │   ├── router/            路由（admin / client / web）
│   │   ├── pkg/               工具包（JWT / 加密 / SSH / WinRM / 分页）
│   │   └── initialize/        基础设施初始化（DB / Redis / TDengine / 日志）
│   ├── configs/              配置文件模板
│   ├── deployments/          部署脚本、SQL DDL、systemd unit
│   ├── docs/                 Swagger 文档
│   └── web/                  嵌入的前端静态资源
│
├── dsms-web/                 调度控制台（React 前端）
│   ├── src/
│   │   ├── pages/            页面（服务器 / 任务 / 任务包 / 用户 / 角色 / 审计 / 批量安装 / 品牌化）
│   │   ├── components/       通用组件（EChart 图表 / 布局 / 搜索选择器）
│   │   ├── contexts/         全局状态（品牌化 / 主题）
│   │   ├── hooks/            自定义 Hooks（轮询）
│   │   └── api.ts           API 封装
│   ├── mock/                 本地开发 Mock 数据
│   └── vite.config.ts       Vite 构建配置
│
├── dsms_client/             节点客户端
│   ├── dsms_client/          Rust 守护进程（特权操作）
│   │   └── src/
│   │       ├── ipc/         UDS / Named Pipe 服务端
│   │       ├── metrics/      CPU / 内存 / 磁盘指标采集
│   │       ├── resource/    cgroup v1/v2 / Job Object 资源限制
│   │       └── process/     进程管理（启动 / 暂停 / 恢复 / 停止）
│   ├── dsms_worker/        Go Worker（业务逻辑）
│   │   └── internal/
│   │       ├── auth/        注册与认证
│   │       ├── heartbeat/  心跳上报
│   │       ├── monitor/    指标采样 + 负载状态机
│   │       ├── poller/     任务轮询
│   │       └── task/       任务生命周期
│   └── deploy/             多平台构建与安装脚本
│       ├── windows/       Windows x86_64
│       ├── linux-x86/     Linux x86_64
│       └── linux-arm/     Linux ARM64
│
├── dsms_agent/            资源占用模拟工具（Rust）
│   └── src/
│       └── main.rs        CPU / 内存 / 磁盘占用控制（用于调度策略演练）
│
└── README.md              本文档
```

## 技术栈

| 模块 | 技术 |
|------|------|
| **dsms-server** | Go 1.25 + Gin + JWT + TDengine Driver + Redis + Viper + Swagger + Excelize |
| **dsms-web** | React 18 + TypeScript + Vite + MUI + ECharts + TanStack Query + react-grid-layout |
| **dsms_client (守护)** | Rust 2021 edition + tokio + nix / windows-sys（cgroup / Job Object） |
| **dsms_worker** | Go 1.22 + zap + lumberjack + fsnotify |
| **dsms_agent** | Rust 纯标准库 + 平台 FFI（零外部依赖） |
| **数据存储** | MySQL（资产 / 任务 / 用户业务数据）+ TDengine（节点时序负载指标）+ Redis（心跳缓存 / 限流） |

## 快速开始

### 环境依赖

| 组件 | 版本要求 |
|------|----------|
| Go | 1.25+ |
| Rust | 1.75+（stable） |
| Node.js | 18+（前端构建） |
| pnpm | 12+ |
| MySQL | 8.0+ |
| TDengine | 3.x |
| Redis | 6.0+ |



### 1. 启动调度控制台（前端）

```bash
cd dsms-web

# 构建前端
npm run build

# 将前端运行包移动到后端统一编译打包
mv dist/* ../dsms_server/web/login/
```

### 2.启动调度中心（后端）

```bash
cd dsms_server

# 需提前安装好 MySQL / TDengine / Redis
# 复制配置模板并修改
cp configs/config.example.yaml configs/config.yaml
# 编辑 config.yaml，填入 MySQL / TDengine / Redis 连接信息与 JWT 密钥

# 初始化数据库（首次）
mysql -u root -p < deployments/sql/mariadb_schema.sql
mysql -u root -p dsms < deployments/sql/seed.sql
taos -s "CREATE DATABASE IF NOT EXISTS dsms_metrics;"
taos -s "USE dsms_metrics; SOURCE deployments/sql/tdengine_schema.sql"

# 运行
go run cmd/server/main.go
# 或构建二进制运行文件
CGO_ENABLED=1 GOOS=linux GOARCH=amd64   go build -ldflags '-s -w' -o build/dsms-server ./cmd/server/
```

服务默认监听 `:8080`，Swagger 文档位于 `/swagger/index.html`。

### 3. 构建节点客户端

```bash
# Windows x86_64
bash dsms_client/deploy/windows/build.sh

# Linux x86_64
bash dsms_client/deploy/linux-x86/build.sh

# Linux ARM64
bash dsms_client/deploy/linux-arm/build.sh
```

构建产物输出到 `dsms_client/dist/` 目录，包含压缩包与安装脚本。

### 4. 资源模拟工具（用于调度演练）

```bash
cd dsms_agent
cargo build --release

# 占用 CPU 10%~30% 随机波动，内存到 50%，磁盘分区维持 50%~60%
# 用于模拟"节点负载升高"场景，验证调度摘除/重入策略
export DSMS_CPU=10,30
export DSMS_MEM=50
export DSMS_DISK=50,60
./target/release/dsms_agent
```

## 部署

### 调度中心生产部署（Linux 服务器）

```bash
cd dsms_server/deployments/scripts

# 安装
sudo bash install.sh

# 升级
sudo bash upgrade.sh

# 卸载
sudo bash uninstall.sh
```

服务以 systemd 管理：`systemctl {start|stop|restart} dsms-server`

### 节点客户端部署

| 平台 | 安装方式 |
|------|----------|
| Windows | 解压 zip，管理员运行 `install.ps1` |
| Linux x86_64 | 解压 tar.gz，root 运行 `install.sh` |
| Linux ARM64 | 同上 |

客户端安装后自动向调度中心注册，在管理端审批通过后即纳入任务资源池。详见 [dsms_client/README.md](dsms_client/README.md)。

## 开源协议

本项目采用 **GNU Affero 通用公共许可证 v3.0（AGPL-3.0）** 开源协议。

- 你可以自由地使用、修改和分发本软件，但必须遵守 AGPL-3.0 的条款。
- 如果你通过网络向他人提供基于本软件的服务（SaaS），你必须向用户提供完整的对应源代码。
- 详细协议文本请见 [LICENSE](LICENSE) 文件。

</div>
