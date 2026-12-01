# DSMS 客户端 Linux ARM64 架构

## 适用平台

| 芯片                        | 架构       | 操作系统                 | 内核    | cgroup     |
| ------------------------- | -------- | -------------------- | ----- | ---------- |
| 鲲鹏 920 (Kunpeng/TaiShan)  | ARMv8.2+ | 银河麒麟 V10 / openEuler | 4.19+ | v1/v2 自动检测 |
| 飞腾 FT-2000/2500 (Phytium) | ARMv8    | 银河麒麟 V10             | 4.19+ | 默认 v1      |
| 飞腾 S2500                  | ARMv8.2  | 银河麒麟 V10             | 4.19+ | v1/v2      |
| 统信 UOS ARM64              | ARMv8    | 统信 UOS 20            | 4.19+ | v2 可选      |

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

## 快速开始

### 1. 编译（在 x86 开发机上交叉编译）

```bash
# 安装 ARM 交叉编译工具链
rustup target add aarch64-unknown-linux-gnu

# 编译
cd dsms-client/deploy/linux-arm
bash build.sh
```

产物输出到 `dist/aarch64-unknown-linux-gnu/`：

- `dsms_client` — Rust 守护进程（ARM64 ELF）
- `dsms_worker` — Go Worker（ARM64 ELF，静态链接）
- `install.sh` — 安装脚本
- `dsms_client.service` — systemd 单元
- `config.toml.example` — 配置模板

### 2. 部署

```bash
# 上传到目标 ARM 服务器
scp dist/dsms-client-arm64.tar.gz root@<arm-server>:/tmp/

# SSH 到 ARM 服务器
ssh root@<arm-server>
cd /tmp
tar -xzf dsms-client-arm64.tar.gz
cd aarch64-unknown-linux-gnu

# 安装
bash install.sh
```

### 3. 配置

编辑 `/opt/dsms/config/config`，修改 `server.host` 指向 DSMS 服务端。

### 4. 验证

```bash
# 检查服务状态
systemctl status dsms_client

# 查看日志
journalctl -u dsms_client -f

# 测试 IPC 连通性
echo '{"method":"ping","params":{},"id":1}' | nc -U /opt/dsms/run/dsms.sock
```

## 与 x86 版本的差异

| 方面           | 说明                                                   |
| ------------ | ---------------------------------------------------- |
| 源码           | 完全相同，零修改。ARM 架构复用全部 Linux 代码                         |
| 编译目标         | `aarch64-unknown-linux-gnu`（Rust）+ `linux/arm64`（Go） |
| cgroup       | 自动检测 v1/v2，与 x86 逻辑一致                                |
| `/proc` 文件系统 | ARM Linux 内核兼容，指标采集逻辑不变                              |
| 二进制大小        | ARM 指令密度更高，通常比 x86 小 10-20%                          |
| 性能           | ARM 核心 IPC 较低，建议 `cpu_high` 阈值适当降低                   |

## 交叉编译注意事项

1. **Rust 静态链接**：ARM 交叉编译时 `crt-static` 需要 `glibc-static`（aarch64），否则退化为动态链接
2. **Go 静态链接**：`CGO_ENABLED=0` 确保纯静态，无需 ARM 交叉编译工具链
3. **代理**：内网编译需 `export http_proxy=http://127.0.0.1`
4. **验证架构**：`file dist/aarch64-unknown-linux-gnu/dsms_client` 应输出 `ARM aarch64`
