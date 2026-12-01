# dsms\_agent

CPU + 内存 + 磁盘虚空占用服务器负载工具，基于 Rust 语言开发。零外部依赖，纯标准库 + 平台 FFI 实现。

## 架构定位

- dsms\_cache 负责：**烧 CPU**（`cpu.min` + `cpu.max` 之间随机波动）+ **占内存**（按 `mem` 百分比使系统整体内存使用率达到目标值）+ **占磁盘**（按 `disk` 区间使各磁盘分区使用率维持在目标区间）。
- 从环境变量 `DSMS_CPU`、`DSMS_MEM` 和 `DSMS_DISK` 读取配置。
  - `DSMS_CPU=10,30` 表示 CPU 占用率在 10%\~30% 之间随机波动
  - `DSMS_MEM=60` 表示系统整体内存使用率达到 60%
  - `DSMS_DISK=50,60` 表示各磁盘分区使用率维持在 50%\~60% 区间

## 构建

```bash
# 开发版
cargo build

# 发布版（优化 + 体积小）
cargo build --release
```

产出物位于 `target/debug/dsms_agent`（开发版）或 `target/release/dsms_agent`（发布版）。

- Linux x86\_64 → `dsms_agent-x86`
- Linux ARM64 → `dsms_agent-arm`
- Windows → `dsms_agent-win.exe`

（不同平台下分别构建）

## 运行

直接运行（测试用，无任何资源占用，空转等待信号）：

```bash
./dsms_agent
```

占用内存到 50%（若服务器其他进程已占用 30%，则额外增加 20%）：

```bash
export DSMS_MEM=50
./dsms_agent
```

占用 CPU 到 10%\~60% 随机波动，内存占用到 50%，磁盘分区使用率维持在 50%\~60%：

```bash
export DSMS_CPU=10,60
export DSMS_MEM=50
export DSMS_DISK=50,60
./dsms_agent
```

查看版本：

```bash
./dsms_agent -version
```

优雅停止（Linux）：

```bash
kill -TERM <pid>
```

强制停止（Windows）：

```bat
taskkill /F /T /IM dsms_agent-win.exe
```

## CPU、内存占用机制

### CPU 占用

- CPU 占用率在 `cpu_min` 和 `cpu_max` 之间**随机上下浮动**
- 每 **30 秒** 重新随机一个目标值，保持整个周期内稳定在该目标值
- 通过多线程忙等 + 睡眠的 duty cycle 方式精确控制整体 CPU 占用率
- 每个 CPU 核心对应一个工作线程，协同达到系统级目标占用率

### 内存占用

- 环境变量参数指定**系统整体**内存占用百分比（0 = 不占用，默认 0）
- 程序按 **64MB 块**逐块分配，每块按 **4KB 页间隔写入字节**，确保物理页被实际分配（非 lazy allocation）
- 每 **30 秒**重新评估系统内存情况，**增量调整**占用量：
  - 目标不变 → 不动作
  - 目标增加 → 分配新的 64MB 块
  - 目标减少 → 释放多余的 64MB 块

### 磁盘占用（V1.1.0）

- 环境变量 `DSMS_DISK=min,max` 指定各分区使用率目标区间（不设置则禁用）
- **自动识别分区挂载路径**：
  - Linux：读取 `/proc/mounts`，仅处理真实磁盘文件系统（ext4/xfs/btrfs 等），排除 `/boot`、`/boot/efi`、`/efi` 等系统目录及 tmpfs/overlay/proc 等伪文件系统、只读挂载和同一设备的重复挂载
  - Windows：枚举所有固定磁盘盘符（可移动盘/网络盘/光驱排除；EFI 分区无盘符天然被排除）
- 每个分区在**挂载根目录**创建占用文件 `.agent.temp`：
  - Linux 用 `fallocate`（元数据级分配，速度快），不可用时退化为直接写零
  - Windows 首次用 `fsutil file createnew` 创建，后续扩容在文件末尾直接追加零数据
- 调整策略（每 **60 秒**一步，每步**至多 1GB**）：
  - 使用率 **< 下限**：扩容 `.agent.temp`，锚定区间中点（如 50\~60% 锚定 55%），最后一步自动截断，小分区也不会一步越过上限
  - 使用率 **在区间内**（含原本就超过下限的情况）：不做任何操作
  - 使用率 **> 上限**：下调 `.agent.temp` 大小（只能下调自己的文件；若超限与本程序无关则不动作）
  - 占用文件缩到 0 时自动删除
- 分步长的目的是避免一次性分配大文件造成 IO 突刺；从低使用率补到目标区间需要多步（如 500GB 分区从 10% 补到 55% 约需 3.7 小时）
- 程序退出时**保留** `.agent.temp` 文件；下次启动自动识别并接管已有文件继续管理；不需要占用时手动删除即可

### 主循环

- CPU/内存：每 30 秒为一个周期，每个周期开始时刷新系统资源信息、调整 CPU 目标、调整内存分配；调整是增量式的，不会完全释放后重新分配
- 磁盘：独立线程，每 60 秒为一个步长周期，重新扫描分区（支持热插拔）并按步长调整

## 支持平台

| 平台      | CPU 检测             | 内存检测                     | 磁盘检测                                | 信号处理                      |
| ------- | ------------------ | ------------------------ | ----------------------------------- | ------------------------- |
| Windows | ✅ (GetSystemTimes) | ✅ (GlobalMemoryStatusEx) | ✅ (GetLogicalDrives + GetDiskFreeSpaceEx) | ✅ (SetConsoleCtrlHandler) |
| Linux   | ✅ (/proc/stat)     | ✅ (/proc/meminfo)        | ✅ (/proc/mounts + statvfs)          | ✅ (SIGINT/SIGTERM)        |

## 预期效果

设置 `DSMS_CPU=50,60` 后 CPU 使用率在 50%\~60% 之间随机波动，每 30 秒变化一次目标值。

设置 `DSMS_MEM=45` 后系统整体内存使用率稳定在 45% 左右，随系统其他进程占用变化自动调整。

设置 `DSMS_DISK=50,60` 后各磁盘分区使用率逐步收敛到 50%\~60% 区间并保持：使用率不足 50% 的分区每 60 秒扩容 1GB（最后一步自动截断）；其他进程写入导致使用率超过 60% 时每 60 秒回调 1GB，直到回到区间内。
