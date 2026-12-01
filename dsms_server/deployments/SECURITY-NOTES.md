# DSMS 部署安全边界说明

本文档声明 DSMS 批量安装功能在远程执行链路上的安全取舍，供部署与运维人员评估风险并落实配套措施。

## 批量安装远程执行安全边界

### 1. WinRM 使用 HTTP 明文 5985 端口

- **现状**：`internal/pkg/remote/winrm_exec.go`（`winrm.NewEndpoint` 调用，约 30 行附近）以 `https=false` 强制 HTTP 明文连接目标 Windows 主机的 5985 端口，认证凭据与 PowerShell 脚本内容在网络中以明文传输（NTLM 质询响应保护密码本身，但会话内容不加密）。
- **原因**：目标环境为政务内网，普遍使用自签证书，且部分目标机为 Windows Server 2012，HTTPS 5986 端口需要逐台配置证书监听，批量场景下不具备可行性。
- **升级计划**：TODO 位于 `internal/pkg/remote/winrm_exec.go` 约 30 行（`winrm.NewEndpoint` 第三个参数），后续可在服务端统一分发自签证书并开启 5986（HTTPS）支持。
- **风险缓解**：见下文「部署侧配套建议」，管理网段隔离是该取舍成立的前提。

### 2. SSH 连接不校验主机指纹（InsecureIgnoreHostKey）

- **现状**：`internal/pkg/remote/ssh_exec.go` 约 39 行将 `HostKeyCallback` 设为 `ssh.InsecureIgnoreHostKey()`，不校验目标主机公钥指纹，理论上存在中间人攻击风险。
- **原因**：批量安装面向首次接触的大量新主机，无法预分发 known_hosts 主机指纹清单；逐台采集指纹的运维成本在当前场景不可接受。
- **建议**：若部署环境主机清单相对稳定（二次安装/重装场景），建议改造为已知主机校验（`knownhosts` 回调 + 预分发指纹文件），改造点即 `ssh_exec.go` 的 `HostKeyCallback` 配置处。

### 3. 密码生命周期管理

批量安装涉及的目标机登录密码按以下策略处理，全流程不留明文残留：

- **加密落库**：创建任务时密码经 AES-256-GCM 加密（密钥由配置或 JWT secret 派生，见 `internal/pkg/crypto/dsms.go`）后写入目标表，明文仅在请求体与内存中短暂存在。
- **自动清除**：任务到达终态（completed / partial / failed）收尾时自动清除该任务全部密码字段（`batch_install_service.go` 的 `finalizeJob` → `ClearJobPasswords`）；密码已清除的任务不支持重试，需重新导入创建。
- **脱敏输出**：密码不写入任何日志与审计记录；导入预览接口仅返回 `has_password` 布尔标志，绝不回传明文。

### 4. 部署侧配套建议

上述远程执行取舍建立在受控网络前提下，部署时应同步落实：

- **管理网段隔离**：DSMS 服务端与目标主机间的管理流量（5985/5986、SSH 22 或自定义端口）应限制在专用管理网段或 VLAN 内，通过防火墙/ACL 禁止业务网段访问，降低明文传输与中间人风险。
- **Redis 访问控制**：自动审批白名单等安全相关数据存于 Redis，Redis 应仅监听内网管理地址，启用密码认证（`requirepass`），禁止匿名访问；有条件时开启 TLS。
- **数据库访问控制**：存储加密密码的 MariaDB 应仅允许 DSMS 服务端地址连接，使用独立账号并最小化授权；加密密钥（`install.encrypt_key`）与数据库分开放置，避免同时泄露。

---

*覆盖代码位置：`internal/pkg/remote/winrm_exec.go`、`internal/pkg/remote/ssh_exec.go`、`internal/service/batch_install_service.go`、`internal/dao/cache/redis_cache.go`*
