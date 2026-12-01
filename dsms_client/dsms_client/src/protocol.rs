//! IPC JSON 行分隔协议（Rust 守护进程 <-> Go Worker）
//! 参考：架构文档 1.4 节 + 12.4 节

use serde::{Deserialize, Serialize};
use serde_json::Value;

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct IpcRequest {
    pub method: String,
    #[serde(default)]
    pub params: Value,
    pub id: i64,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct IpcResponse {
    pub id: i64,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub result: Option<Value>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub error: Option<IpcError>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct IpcError {
    pub code: i64,
    pub message: String,
}

impl IpcResponse {
    pub fn ok(id: i64, result: Value) -> Self {
        Self {
            id,
            result: Some(result),
            error: None,
        }
    }

    pub fn err(id: i64, code: i64, message: impl Into<String>) -> Self {
        Self {
            id,
            result: None,
            error: Some(IpcError {
                code,
                message: message.into(),
            }),
        }
    }
}

/// IPC 错误码（架构 12.1 节）
pub const IPC_ERR_METHOD: i64 = -102;
pub const IPC_ERR_RESOURCE: i64 = -103;
pub const IPC_ERR_PROCESS: i64 = -104;
pub const IPC_ERR_METRICS: i64 = -105;

// ===================== 方法参数/结果结构 =====================

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct HostInfo {
    pub hostname: String,
    pub os: String,
    pub arch: String,
    pub ip: String,
    pub mac: String,
    pub cpu_cores: u32,
    pub mem_total_mb: u64,
    pub disk_total_gb: u64,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct SystemMetrics {
    pub cpu_usage: f64,
    pub mem_usage: f64,
    pub disk_usage: f64,
    pub cpu_cores: u32,
    pub mem_total_mb: u64,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
pub struct SpawnTaskParams {
    pub process_name: String,
    #[serde(default)]
    pub args: Vec<String>,
    pub cpu_max: f64,
    pub mem_max: f64,
    #[serde(default)]
    pub env: Vec<EnvPair>,
    /// 任务标识（用于 cgroup 目录名）
    #[serde(default)]
    pub task_id: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
pub struct EnvPair {
    pub k: String,
    pub v: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
pub struct KillTaskParams {
    pub pid: u32,
    #[serde(default)]
    pub graceful: bool,
    #[serde(default)]
    pub timeout_sec: u64,
    /// 可选：kill 后销毁对应资源组
    #[serde(default)]
    pub destroy_group: bool,
    #[serde(default)]
    pub group_path: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct PidParams {
    pub pid: u32,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
pub struct UpdateLimitsParams {
    pub pid: u32,
    pub cpu_max: f64,
    pub mem_max: f64,
    pub group_path: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct TaskMetrics {
    pub pid: u32,
    pub cpu_usage: f64,
    pub mem_usage_mb: f64,
    pub alive: bool,
}

/// 序列化 IPC 响应为行分隔 JSON
pub fn encode_response(resp: &IpcResponse) -> Vec<u8> {
    let mut s = serde_json::to_string(resp).unwrap_or_else(|_| "{\"error\":{\"code\":-1,\"message\":\"encode error\"}}".to_string());
    s.push('\n');
    s.into_bytes()
}
