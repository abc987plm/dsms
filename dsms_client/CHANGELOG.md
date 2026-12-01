# 版本说明

## v1.1.0

### 变更

- 磁盘使用率改为整机整体测算：`已用空间合计 / 容量合计`，不再只反映单个分区。
  - Linux：遍历本地文件系统挂载点，按 mountinfo 的 `major:minor` 去重后累加容量与空闲空间。
    不依赖设备名，兼容 `sda/sdb/sdc`、`vda/vdb`、`nvme` 等任意命名；
    bind mount / btrfs 子卷 / 重复挂载只统计一次。
  - Linux（ZFS）：多个 dataset 共享同一 pool 容量，按 pool 名去重，只统计一次。
  - Windows：枚举所有固定磁盘盘符（`C:`、`D:`、`E:` ...）累加容量，
    排除网络盘、光驱、移动盘、内存盘；按卷 GUID 去重，避免同一卷被重复统计；
    单个卷读取失败不影响整体结果。
- Windows `disk_total_gb` 同步改为全部固定磁盘容量合计。

### 兼容性

- IPC 方法与心跳字段（`disk_usage`、`disk_total_gb`）不变，新旧组件混部兼容。
- 服务端、TDengine / MariaDB 表结构、前端均无需改动。
- 时序库中升级前后的 `disk_usage` 口径不同，趋势曲线会出现台阶。
- Windows 已注册节点的 `disk_total_gb`（服务器列表中的“磁盘(GB)”）仍为升级前 C 盘容量，
  需重新注册后刷新。

### 版本号

- `dsms_client`：1.0.0 → 1.1.0
- `dsms_worker`：1.0.0 → 1.1.0
- 部署配置 `client_version`：1.0.0 → 1.1.0

## v1.0.0

- 初始版本。
