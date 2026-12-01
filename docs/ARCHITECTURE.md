# DSMS 架构设计文档

> 版本：v1.1.0
> 最后更新：2026-12-02
> 适用范围：DSMS 全部四个子模块（dsms-server / dsms-web / dsms_client / dsms_agent）

---

## 目录

1. [设计目标与约束](#1-设计目标与约束)
2. [总体架构](#2-总体架构)
3. [调度中心（dsms-server）](#3-调度中心dsms-server)
4. [调度控制台（dsms-web）](#4-调度控制台dsms-web)
5. [节点客户端（dsms_client）](#5-节点客户端dsms_client)
6. [资源模拟工具（dsms_agent）](#6-资源模拟工具dsms_agent)
7. [核心调度机制](#7-核心调度机制)
8. [数据模型](#8-数据模型)
9. [安全设计](#9-安全设计)
10. [可靠性设计](#10-可靠性设计)
11. [部署架构](#11-部署架构)

---

## 1. 设计目标与约束

### 1.1 业务目标

| 目标 | 量化指标 |
|------|----------|
| 纳管规模 | 单调度中心支持 **1000+** 在线节点 |
| 任务调度延迟 | 从管理端下发到节点开始执行 **< 60s**（受轮询周期限制） |
| 负载感知精度 | 节点负载采样间隔 **15s**，状态迁移防抖窗口 **4 个采样点** |
| 资源隔离 | 单任务 CPU / 内存限额强制生效，不依赖任务自觉 |
| 高可用 | 调度中心单点部署，节点客户端断网后本地状态保持，恢复后自动续传 |

### 1.2 约束条件

- **不影响生产业务**：节点上通常运行生产业务，任务负载必须与生产负载隔离。判定节点是否可调度时，需扣除任务自身占用，只看"外部负载"。
- **异构节点**：同时存在 Windows Server、Linux x86_64、Linux ARM64（鲲鹏 / 飞腾 / UOS）三种平台。
- **特权操作**：进程控制、cgroup / Job Object、系统指标采集必须在 root / SYSTEM 上下文中执行。
- **网络受限**：节点与调度中心之间可能仅 HTTPS 出方向可达，不接受入方向连接。

---

## 2. 总体架构

### 2.1 逻辑分层

```
┌─────────────────────────────────────────────────────────────┐
│  接入层   │  浏览器 ── HTTPS ──► 调度中心（Gin）             │
│            │                    │                            │
│            │                    ├─ /api/v1/admin/*  管理端   │
│            │                    ├─ /api/v1/client/* 节点端  │
│            │                    └─ /swagger/*          文档    │
├────────────┼─────────────────────────────────────────────────┤
│  业务层   │  调度中心（Go）                                   │
│            │  ┌─────────┐ ┌─────────┐ ┌─────────┐            │
│            │  │ 服务器   │ │ 任务    │ │ 批量安装 │            │
│            │  │ 纳管    │ │ 调度    │ │         │            │
│            │  └─────────┘ └─────────┘ └─────────┘            │
│            │  ┌─────────┐ ┌─────────┐ ┌─────────┐            │
│            │  │ 监控    │ │ RBAC   │ │ 审计    │            │
│            │  │ 告警    │ │        │ │         │            │
│            │  └─────────┘ └─────────┘ └─────────┘            │
├────────────┼─────────────────────────────────────────────────┤
│  数据层   │  MySQL（业务数据）  TDengine（时序指标）  Redis │
├────────────┼─────────────────────────────────────────────────┤
│  节点层   │  dsms_client（每台节点）                            │
│            │  ┌──────────────┐      ┌──────────────┐         │
│            │  │ dsms_client  │◄────►│ dsms_worker  │         │
│            │  │ (Rust 守护)  │ IPC  │ (Go 业务)    │         │
│            │  └──────┬───────┘      └──────┬───────┘         │
│            │         │ 特权操作              │ HTTPS            │
│            │  ┌──────▼───────┐      ┌──────▼───────┐         │
│            │  │ cgroup /     │      │ 注册/心跳/   │         │
│            │  │ Job Object   │      │ 任务轮询     │         │
│            │  └──────────────┘      └──────────────┘         │
└─────────────────────────────────────────────────────────────┘
```

### 2.2 物理部署拓扑

```
                    ┌──────────────────┐
                    │   调度中心服务器   │
                    │  (Linux 1 台)    │
                    │  dsms-server    │
                    │  MySQL           │
                    │  TDengine        │
                    │  Redis           │
                    └────────▲─────────┘
                             │ HTTPS (443/8080)
              ┌──────────────┼──────────────┐
              │              │              │
     ┌────────▼──────┐ ┌─────▼──────┐ ┌─────▼──────┐
     │  Windows 节点  │ │ Linux x86  │ │ Linux ARM64 │
     │  dsms_client   │ │ dsms_client│ │ dsms_client │
     └───────────────┘ └────────────┘ └────────────┘
```

---

## 3. 调度中心（dsms-server）

### 3.1 模块划分

| 层 | 目录 | 职责 |
|----|------|------|
| 入口 | `cmd/server/` | 启动 HTTP 服务，装配依赖容器 |
| 控制器 | `internal/controller/admin/` | 管理端 RESTful API（JWT + RBAC） |
| 控制器 | `internal/controller/client/` | 节点接入 API（ServerID 鉴权） |
| 业务逻辑 | `internal/service/` | 服务器 / 任务 / 包 / 监控 / 批量安装 / 认证 |
| 数据访问 | `internal/dao/mysql/` | MySQL 表操作 |
| 数据访问 | `internal/dao/tsdb/` | TDengine 时序指标写入与查询 |
| 数据访问 | `internal/dao/cache/` | Redis 缓存（心跳、限流计数） |
| 中间件 | `internal/middleware/` | JWT / RBAC / 限流 / 审计 / CORS / Recovery |
| 工具包 | `internal/pkg/` | JWT 签发、AES 加密、SSH / WinRM 远程执行、分页 |
| 基础设施 | `internal/initialize/` | MySQL / Redis / TDengine / 日志初始化与迁移 |

### 3.2 API 路由

#### 节点接入 API（`/api/v1/client/*`）

| 方法 | 路径 | 鉴权 | 用途 |
|------|------|------|------|
| GET | `/health` | 无 | 健康检查 |
| POST | `/register` | 无 | 节点注册（上报主机信息） |
| GET | `/auth/status` | 无 | 查询注册审批状态（轮询） |
| GET | `/task` | ServerID | 拉取当前节点应执行的任务 |
| POST | `/status` | ServerID | 上报心跳（指标 + 当前任务） |
| GET | `/package/download` | ServerID | 下载任务二进制包 |

#### 管理端 API（`/api/v1/admin/*`）

按资源域划分，每个域遵循标准 CRUD + RBAC 权限点：

| 资源域 | 权限点 | 关键端点 |
|--------|--------|----------|
| 认证 | `auth:view` / `auth:approve` | 登录、刷新、审批列表、审批 / 拒绝 / 吊销 |
| 服务器 | `server:view` / `server:create` / `server:edit` / `server:delete` | 服务器列表、分组管理、批量分组 |
| 任务 | `task:view` / `task:create` / `task:edit` / `task:delete` / `task:bind` | 任务 CRUD、绑定 / 解绑、暂停 / 恢复 |
| 任务包 | `package:view` / `package:upload` / `package:delete` | 上传、列表、删除 |
| 监控 | `monitor:view` | 总览、实时列表、负载事件、单节点趋势、告警 |
| 用户 | `user:view` / `user:create` / `user:edit` / `user:delete` | 用户 CRUD、重置密码 |
| 角色 | `role:view` / `role:manage` | 角色 CRUD、权限点列表 |
| 审计 | `audit:view` | 审计日志查询 |
| 配置 | `config:view` / `config:edit` | 系统配置、品牌化图片上传 |
| 批量安装 | `install:view` / `install:manage` | CSV 模板下载、解析预览、创建任务、重试 |

### 3.3 关键业务流程

#### 3.3.1 节点注册与纳管

```
节点                                调度中心
 │  POST /client/register               │
 │  {hostname, os, arch, ip, mac, ...} │
 │ ──────────────────────────────────►  │
 │                                      │  1. 写入 auth_requests
 │  ◄───── register_id (pending) ────  │     状态 pending
 │                                      │
 │  GET /client/auth/status?register_id │
 │ ──────────────────────────────────►  │
 │  ◄───── {status: pending} ────────  │     （管理端审批中）
 │                                      │
 │            （管理端在控制台审批）      │
 │                                      │
 │  GET /client/auth/status?register_id │
 │ ──────────────────────────────────►  │
 │  ◄───── {status: approved,          │     审批通过
 │           server_id: "srv-xxx"} ──  │     1. 写入 servers 表
 │                                      │     2. 状态置为 approved
 │  本地原子写回 server_id 到配置文件   │
 │  （0600 权限 + fsync + rename）      │
```

#### 3.3.2 任务调度分发

```
管理端                                调度中心                              节点
  │ POST /admin/tasks                   │                                      │
  │ {task_name, package_id, ...}        │                                      │
  │ ───────────────────────────────────► │  1. 写入 tasks 表                  │
  │ ◄───── task_id "t-xxx" ──────────  │                                      │
  │                                      │                                      │
  │ POST /admin/tasks/:id/bind           │                                      │
  │ {server_id: "srv-yyy"}              │                                      │
  │ ───────────────────────────────────► │  2. 写入 task_bindings            │
  │                                      │     （单设备单任务约束）            │
  │                                      │                                      │
  │                                      │  GET /client/task                   │
  │                                      │ ◄─────────────────────────────  │  3. 节点轮询
  │                                      │  ──── 命中 task_bindings ────► │
  │                                      │  ──── 返回任务详情 ──────────► │
  │                                      │                                      │  4. 下载任务包
  │                                      │  GET /client/package/download    │
  │                                      │ ◄─────────────────────────────  │
  │                                      │  ──── 返回二进制流 ──────────►  │
  │                                      │                                      │  5. 启动任务进程
  │                                      │                                      │    （cgroup 隔离）
```

---

## 4. 调度控制台（dsms-web）

### 4.1 技术栈

- **框架**：React 18 + TypeScript + Vite
- **UI**：MUI（Material UI）
- **图表**：ECharts（配合 react-grid-layout 可拖拽布局）
- **数据请求**：TanStack Query（缓存 + 轮询）
- **路由**：react-router-dom v7

### 4.2 页面结构

| 页面 | 路由 | 功能 |
|------|------|------|
| 登录 | `/login` | 管理员登录 |
| 总览大屏 | `/` | 集群总览、实时负载、趋势图（可拖拽布局） |
| 服务器 | `/servers` | 节点列表、分组、详情、审批入口 |
| 任务 | `/tasks` | 任务 CRUD、绑定管理、暂停 / 恢复 |
| 任务包 | `/packages` | 二进制包上传与管理 |
| 批量安装 | `/installs` | CSV 导入、安装任务进度、单台重试 |
| 用户 | `/users` | 用户管理 |
| 角色 | `/roles` | 角色与权限配置 |
| 审计 | `/audit` | 操作日志查询 |
| 品牌化 | `/branding` | 登录页 Logo / 图标定制 |

### 4.3 构建产物嵌入

`dsms-web` 构建后的静态资源（`dist/`）通过 `go:embed` 嵌入到 `dsms-server` 二进制中（见 `dsms-server/web/embed.go`），调度中心单二进制即可对外提供控制台服务，无需独立的 Nginx 静态服务器。

---

## 5. 节点客户端（dsms_client）

### 5.1 双进程架构

节点上运行两个进程，通过 **JSON 行分隔**的 IPC 协议通信：

```
┌─────────────────────────────┐         ┌─────────────────────────────┐
│   dsms_worker (Go)           │         │   dsms_client (Rust)         │
│   权限：普通用户               │  IPC    │   权限：root / SYSTEM        │
│                              │ ◄─────► │                              │
│  ┌─────────────────────────┐ │ UDS /   │  ┌─────────────────────────┐│
│  │ auth      注册与认证     │ │ Named   │  │ supervisor  Worker 看护  ││
│  │ heartbeat 心跳上报       │ │ Pipe    │  │ ipc/       IPC 服务端     ││
│  │ monitor   负载采样       │ │         │  │ metrics/   指标采集      ││
│  │ poller    任务轮询       │ │ JSON    │  │ resource/ cgroup/JobObj ││
│  │ task      任务生命周期   │ │ 行分隔  │  │ process/  进程管理      ││
│  └─────────────────────────┘ │         │  └─────────────────────────┘│
└─────────────────────────────┘         └─────────────────────────────┘
```

**为什么要分两个进程？**

- 业务逻辑（Go）需要频繁升级迭代，若与特权操作耦合，每次升级都要重新获取 root 权限，风险大。
- 进程隔离后，Worker 崩溃不会直接影响特权守护进程；守护进程可独立看门狗重启 Worker。
- 普通权限运行业务逻辑，缩小攻击面——即使任务包被投毒，也只能拿到普通用户权限。

### 5.2 IPC 协议

守护进程与 Worker 之间采用 **JSON-RPC 风格**的请求-响应协议，单行 JSON（每行一个对象，UTF-8）。

#### 消息格式

```jsonc
// 请求（Worker → 守护进程）
{ "method": "spawn_task", "params": { ... }, "id": 1 }

// 响应（守护进程 → Worker）
{ "id": 1, "result": { "pid": 12345 } }
// 或
{ "id": 1, "error": { "code": -104, "message": "spawn failed" } }
```

#### 错误码

| 错误码 | 含义 |
|--------|------|
| -102 | 未知方法 |
| -103 | 资源组错误（cgroup / Job Object） |
| -104 | 进程操作错误 |
| -105 | 指标采集错误 |

#### 方法清单

| 方法 | 参数 | 返回 | 用途 |
|------|------|------|------|
| `ping` | — | `{version}` | 连通性探测 |
| `collect_host_info` | — | `{hostname, os, arch, ip, mac, cpu_cores, mem_total_mb, disk_total_gb}` | 主机硬件信息 |
| `get_system_metrics` | — | `{cpu_usage, mem_usage, disk_usage, ...}` | 整机资源快照 |
| `spawn_task` | `{process_name, args, cpu_max, mem_max, env, task_id}` | `{pid}` | 创建资源组 + 启动任务进程 |
| `kill_task` | `{pid, graceful, timeout_sec, destroy_group, group_path}` | — | 结束任务并销毁资源组 |
| `pause_task` | `{pid}` | — | 暂停进程（SIGSTOP / Job Object） |
| `resume_task` | `{pid}` | — | 恢复进程（SIGCONT / Job Object） |
| `update_limits` | `{pid, cpu_max, mem_max, group_path}` | — | 热更新限额（不重启进程） |
| `get_task_metrics` | `{pid}` | `{pid, cpu_usage, mem_usage_mb, alive}` | 单任务资源快照 |
| `shutdown` | — | — | 通知守护进程优雅退出 |

### 5.3 传输实现

| 平台 | 实现 | 路径 |
|------|------|------|
| Linux | Unix Domain Socket | `/opt/apps/.../run/dsms_worker.sock`（权限 0600） |
| Windows | Named Pipe | `\\.\pipe\dsms` |

### 5.4 资源隔离实现

| 平台 | 机制 | 限额维度 |
|------|------|----------|
| Linux | cgroup v1 / v2 自适应 | `cpu.max`（CPU 带宽）、`memory.max`（内存上限） |
| Windows | Job Object | CPU 速率控制、内存提交上限 |

守护进程在 `spawn_task` 时创建独立资源组，将任务进程纳入其中；`update_limits` 时直接改写 cgroup / Job Object 参数，无需重启进程。

---

## 6. 资源模拟工具（dsms_agent）

### 6.1 定位

这是一个**测试与演练工具**，不是生产组件。用于在测试环境模拟"节点负载升高 / 降低"场景，验证 DSMS 的负载感知与任务调度策略是否符合预期。

### 6.2 工作机制

通过环境变量配置目标负载水平：

```bash
export DSMS_CPU=10,30   # CPU 在 10%~30% 随机波动（每 30s 重新随机）
export DSMS_MEM=50     # 系统整体内存使用率维持在 50%
export DSMS_DISK=50,60 # 各磁盘分区使用率维持在 50%~60%
```

- **CPU 占用**：多线程忙等 + 睡眠 duty cycle，按核心数协同达到系统级目标。
- **内存占用**：按 64MB 块逐块分配，每块按 4KB 页间隔写入字节（确保物理页真正分配），增量调整。
- **磁盘占用**：在各分区根目录创建 `.agent.temp`，Linux 用 `fallocate`，Windows 用 `fsutil createnew`，每 60s 一步（≤1GB）逼近目标区间。

---

## 7. 核心调度机制

### 7.1 负载状态机

节点客户端的 `dsms_worker` 内部维护一个三态有限状态机：

```
                 外部负载连续 ≥ high
        ┌──────────────────────────────────┐
        │                                    ▼
   ┌─────────┐   连续 < low   ┌──────────────┐   连续 < low   ┌─────────┐
   │ normal  │ ────────────► │  overloaded  │ ────────────► │ paused  │
   │ (在任务) │ ◄──────────── │  (摘除任务)   │                │ (恢复)  │
   └─────────┘               └──────────────┘                └─────────┘
        ▲                                                            │
        └──────────────── 连续 recovery_confirm ─────────────────────┘
```

| 状态 | 含义 | 行为 |
|------|------|------|
| `normal` | 节点空闲，可调度 | 正常轮询任务、执行任务 |
| `overloaded` | 外部负载超阈值 | **停止当前任务**，不再拉取新任务 |
| `paused` | 负载已回落但未完全恢复 | 任务已停止，等待连续恢复确认 |

### 7.2 防抖机制

为避免单次采样抖动导致状态频繁切换，采用两层防抖：

1. **滑动均值窗口**（`avg_window`，默认 4 个采样点）：状态判定使用窗口内的短期均值，而非瞬时值。
2. **连续确认次数**：
   - 进入 `overloaded` 需连续 `overload_confirm`（默认 3）次超阈值。
   - 从 `overloaded` 进入 `paused` 需连续 `recovery_confirm`（默认 5）次低于低水位。
   - 从 `paused` 恢复到 `normal` 需再次连续 `recovery_confirm` 次达标。

### 7.3 外部负载扣除（关键设计）

判定节点是否过载时，**不能用整机负载**，因为整机负载包含了任务自身的占用。如果任务跑满 CPU，会立刻触发节点过载，然后任务被摘除，然后负载下降，任务又被调度回来——形成震荡。

解决方案（见 `monitor.go` 的 `evaluate` 函数）：

```
外部负载 = 整机负载 - 任务自身 cgroup 占用
```

- Worker 通过 IPC 调用 `get_task_metrics` 拿到当前任务的 CPU / 内存占用。
- 用整机指标减去任务自身占用，得到"生产业务负载"。
- 只基于外部负载判定是否摘除任务。

这样，即使任务本身跑满 CPU，只要生产业务没超阈值，节点就不会被摘除。

### 7.4 节点摘除与重入闭环

```
节点外部负载升高
    │
    ▼
overload_confirm 次超 high
    │
    ▼
状态切换 overloaded
    │
    ├──► 停止当前任务（IPC: kill_task）
    ├──► 不再拉取新任务（poller 跳过）
    └──► 上报心跳时标记 load_status=overloaded
    │
    ▼
（生产负载回落）
    │
recovery_confirm 次低于 low
    │
    ▼
状态切换 paused → normal
    │
    ├──► 触发 poller.TriggerPoll() 立即拉取一次任务
    └──► 上报心跳时标记 load_status=normal
```

### 7.5 任务调度约束

- **单设备单任务**：`task_bindings` 表对 `server_id` 建唯一索引（`uk_server_task`），确保一台节点同一时刻只跑一个任务。这是为了简化资源估算与故障隔离。
- **任务包版本**：`task_packages` 表通过 `is_latest` 标记当前版本，节点下载时获取最新包。
- **任务时长控制**：任务定义中包含 `duration`（秒），到期自动结束。

---

## 8. 数据模型

### 8.1 MySQL 业务库（`dsms`）

#### 核心表关系

```
server_groups ──┐
                │ 1:N
                ▼
             servers ──── N:1 ──── task_bindings ──── N:1 ──── tasks ──── N:1 ──── task_packages
                │                                                   │
                │                                                   │
                └─── N:1 ──── auth_requests（注册审批）              │
                                                                    │
             users ──── N:M ──── roles ──── N:M ──── permissions     │
               │            │                                        │
               │            └─── N:M ──── server_groups（数据范围）  │
               │                                                     │
               └─── 1:N ──── audit_logs                              │
                                                                    │
             sys_configs（系统配置）                                  │
             alerts（告警记录）                                       │
```

#### 关键表说明

| 表 | 用途 | 关键字段 |
|----|------|----------|
| `servers` | 已纳管节点 | `server_id`（srv-<32hex>）、`mac`、`last_heartbeat_at`、`group_id` |
| `auth_requests` | 注册审批流 | `register_id`、`status`(pending/approved/rejected)、`server_id` |
| `tasks` | 任务定义 | `task_id`、`package_id`、`cpu_min/max`、`mem_min/max`、`duration` |
| `task_bindings` | 任务-节点绑定 | `(task_id, server_id)` 唯一；`(server_id)` 唯一（单设备单任务） |
| `task_packages` | 任务二进制包 | `package_name + version + os_arch` 唯一、`sha256`、`is_latest` |
| `users` / `roles` / `permissions` / `role_permissions` / `user_roles` | RBAC | 标准 5 表模型 |
| `role_server_groups` | 角色数据范围 | 角色只能管理指定分组内的服务器 |
| `audit_logs` | 操作审计 | `user_id`、`action`、`target_type/id`、`source_ip`、`request_id` |
| `alerts` | 告警 | `alert_type`、`server_id`、`severity`、`acknowledged` |

### 8.2 TDengine 时序库（`dsms_metrics`）

#### 超级表设计

| 超级表 | 数据内容 | 采样间隔 | Tag |
|--------|----------|----------|-----|
| `st_server_metrics` | 节点原始指标（CPU / 内存 / 磁盘 / 网络 / load avg / 进程数 / 负载状态） | 15s | `server_id`, `hostname`, `group_id` |
| `st_server_heartbeat` | 节点心跳元数据（客户端版本、运行时长、硬件总量） | 每次心跳 | `server_id`, `hostname` |
| `st_task_exec_status` | 任务执行状态（任务 ID、进程名、状态、CPU / 内存、PID） | 每次任务状态变化 | `server_id`, `task_name` |
| `st_load_events` | 负载事件（进入 / 退出过载、告警触发） | 事件触发 | `server_id`, `hostname` |

#### 降采样流水线

为控制存储成本，TDengine Stream 自动做三级降采样：

```
原始 15s 数据  ──►  1 分钟聚合（avg/max/sum）  ──►  1 小时聚合  ──►  1 天聚合
st_server_metrics      st_metrics_1m               st_metrics_1h    st_metrics_1d
```

- 原始数据保留 **365 天**（`KEEP 365`）。
- 降采样后的数据用于控制台趋势图查询，避免扫原始表。

---

## 9. 安全设计

### 9.1 身份认证体系

| 主体 | 认证方式 | 凭证 |
|------|----------|------|
| 管理员（控制台） | JWT | 用户名 / 密码 → access_token（2h）+ refresh_token（7d） |
| 节点（客户端） | ServerID 头 | 审批通过后由调度中心分配，客户端在后续请求中携带 `X-Server-ID` |
| 节点注册 | 无鉴权 | 通过 MAC 去重 + 管理端审批防止任意接入 |

### 9.2 授权

- **RBAC 模型**：用户 ↔ 角色 ↔ 权限点（如 `server:view`、`task:bind`）。
- **数据范围**：角色可绑定到服务器分组（`role_server_groups`），用户只能看到 / 管理其角色授权分组内的节点。

### 9.3 传输安全

- 调度中心与节点之间强制 **HTTPS（TLS 1.2+）**。
- 支持自定义 CA 证书（自签环境）。
- 可配置 `insecure=false` 严格校验。

### 9.4 密钥与敏感数据

| 数据 | 存储位置 | 保护措施 |
|------|----------|----------|
| 管理员密码 | MySQL | bcrypt 哈希 + 密码复杂度策略（最小长度 / 大小写 / 数字） |
| 节点 server_id | 节点本地配置文件 | 原子写（临时文件 + fsync + rename），权限 0600 |
| JWT 签名密钥 | 环境变量 `DSMS_JWT_SECRET` | 不落地到配置文件 |
| 批量安装 SSH / WinRM 密码 | 调度中心内存 | AES-256 加密，不落盘 |
| 日志中的敏感字段 | 日志文件 | zap 自动脱敏为 `***` |

### 9.5 限流

| 接口 | 限流策略 |
|------|----------|
| 管理端全局 | 120 次 / 分钟 / IP |
| 登录接口 | 30 次 / 分钟 / IP（独立计数） |
| 节点心跳上报 | 6 次 / 分钟 / server_id |
| 节点任务拉取 | 4 次 / 分钟 / server_id |

### 9.6 登录安全策略

- 连续失败 **5 次**锁定 **15 分钟**（可配置）。
- 首次登录强制修改默认密码。

---

## 10. 可靠性设计

### 10.1 客户端高可用

#### Worker 看护（supervisor.rs）

Rust 守护进程负责看护 Go Worker，确保业务进程始终在线：

| 机制 | 参数 | 说明 |
|------|------|------|
| 存活检查 | `worker_check_interval`（默认 10s） | 周期性检查 Worker 进程 |
| 指数退避 | 1s → 2s → 4s → 8s → 16s → 30s（max） | 连续失败时重启间隔指数增长 |
| 雪崩保护 | 滑动窗口内重启次数超限 | 防止疯狂重启 |
| 最大失败 | 连续 10 次失败 → 冷却 300s | 避免无限空转 |
| 稳定判定 | Worker 稳定运行 60s 后重置退避计数 | |
| 优雅 kill | SIGTERM → 3s → SIGKILL | 避免僵尸进程 |

#### 单实例约束

- Worker 通过 PID 文件（`dsms_worker.pid`）保证单实例运行。
- 启动时检查 PID 文件，如果对应进程仍存活则拒绝启动。

### 10.2 网络异常处理

| 场景 | 行为 |
|------|------|
| 调度中心不可达 | Worker 持续重试心跳，本地状态保持不变 |
| 节点重启 | Worker 自动从配置文件读取 server_id，无需重新注册 |
| server_id 被吊销（401/403） | Worker 自动停止所有任务，清除本地身份，触发重新注册 |
| 任务包下载失败 | 本次轮询跳过，下个周期重试 |

### 10.3 数据可靠性

- **MySQL**：业务数据持久化，审计日志异步写入（不阻塞主流程）。
- **Redis**：仅作缓存与限流计数，宕机不影响业务（限流退化为放行）。
- **TDengine**：时序数据批量写入（`batch_update_size=10`），降低写入压力。

---

## 11. 部署架构

### 11.1 调度中心部署

```
/etc/systemd/system/dsms-server.service
/opt/dsms/
├── dsms-server              主二进制（含前端静态资源）
├── configs/config.yaml      配置文件
├── packages/                 任务包存储
└── ssl/                      TLS 证书
/var/log/dsms/                日志
```

依赖外部组件：MySQL、TDengine、Redis（可同机部署，也可独立部署）。

### 11.2 节点部署

| 平台 | 安装目录 | 安装方式 |
|------|----------|----------|
| Windows | `C:\ProgramData\dsms\` | `install.ps1` 注册为 Windows 服务（服务名 `DSMS`） |
| Linux x86_64 | `/opt/apps/com.sangfor.xdr/files/sangfor/dsms/` | `install.sh` 注册为 systemd 服务（`dsms_client.service`） |
| Linux ARM64 | 同上 | 同上 |

### 11.3 批量安装流程

调度中心支持通过 SSH（Linux）/ WinRM（Windows）远程批量部署客户端：

1. 管理端上传 CSV（含目标 IP、账号、密码、平台）。
2. 调度中心解析 CSV，创建批量安装任务。
3. 按配置的并发数（默认 10）并发执行：
   - 通过 SSH / WinRM 连接目标机。
   - 上传客户端二进制 + 配置模板。
   - 远程执行安装脚本。
   - 等待客户端注册上报。
4. 失败目标支持单独重试。

---

## 附录 A：版本兼容性

- IPC 协议版本与心跳字段向后兼容，新旧组件可混部。
- 调度中心 API 版本化（`/api/v1`），未来破坏性变更升级为 `/api/v2`。
- TDengine schema 变更通过迁移脚本管理（见 `deployments/sql/migration_*.sql`）。

## 附录 B：相关文档

- [README.md](../README.md) — 项目总览与快速开始
- [dsms_client/README.md](../dsms_client/README.md) — 客户端详细配置与 IPC 协议
- [dsms_agent/README.md](../dsms_agent/README.md) — 资源模拟工具使用说明
- [Swagger 文档](../dsms-server/docs/swagger.yaml) — 完整 API 定义
