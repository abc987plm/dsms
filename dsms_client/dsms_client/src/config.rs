//! dsms_client 守护进程配置（仅解析 [daemon] [log] 段 + 路径）
//!
//! 路径常量按平台条件编译：
//! - Linux: /opt/dsms/config/config, /opt/dsms/run/dsms_worker.sock
//! - Windows: C:\ProgramData\dsms\config\config, \\.\pipe\dsms

use serde::{Deserialize, Serialize};
use std::path::{Path, PathBuf};

/// 默认配置路径（按平台）
#[cfg(target_os = "linux")]
pub fn default_config_path() -> &'static str {
    "/opt/dsms/config/config"
}
#[cfg(target_os = "windows")]
pub fn default_config_path() -> &'static str {
    r"C:\ProgramData\dsms\config\config"
}

/// 默认 Socket/Pipe 路径
#[cfg(target_os = "linux")]
pub fn default_socket_path() -> &'static str {
    "/opt/dsms/run/dsms_worker.sock"
}
#[cfg(target_os = "windows")]
pub fn default_socket_path() -> &'static str {
    r"\\.\pipe\dsms"
}

/// 默认 Worker PID 文件路径
#[cfg(target_os = "linux")]
pub fn default_pid_file() -> &'static str {
    "/opt/dsms/run/dsms_worker.pid"
}
#[cfg(target_os = "windows")]
pub fn default_pid_file() -> &'static str {
    r"C:\ProgramData\dsms\run\dsms_worker.pid"
}

/// 默认守护进程 PID 文件路径
#[cfg(target_os = "linux")]
pub fn default_daemon_pid_file() -> &'static str {
    "/opt/dsms/run/dsms_client.pid"
}
#[cfg(target_os = "windows")]
pub fn default_daemon_pid_file() -> &'static str {
    r"C:\ProgramData\dsms\run\dsms_client.pid"
}

/// 默认任务进程目录
#[cfg(target_os = "linux")]
pub fn default_task_dir() -> &'static str {
    "/opt/dsms/tasks"
}
#[cfg(target_os = "windows")]
pub fn default_task_dir() -> &'static str {
    r"C:\ProgramData\dsms\tasks"
}

/// 默认日志目录
#[cfg(target_os = "linux")]
pub fn default_log_dir() -> &'static str {
    "/opt/dsms/logs"
}
#[cfg(target_os = "windows")]
pub fn default_log_dir() -> &'static str {
    r"C:\ProgramData\dsms\logs"
}

/// 默认安装目录
#[cfg(target_os = "linux")]
pub fn default_install_dir() -> &'static str {
    "/opt/dsms"
}
#[cfg(target_os = "windows")]
pub fn default_install_dir() -> &'static str {
    r"C:\ProgramData\dsms"
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(default)]
pub struct DaemonConfig {
    /// 检查 worker 存活间隔（秒）
    pub worker_check_interval: u64,
    /// 重启最小间隔（秒），防雪崩
    pub worker_restart_min_interval: u64,
    /// 窗口内最大重启次数
    pub worker_max_restart_in_window: u32,
    /// 重启统计窗口（秒）
    pub worker_restart_window: u64,
    /// worker 二进制路径（默认与守护进程同目录 dsms_worker）
    pub worker_path: String,
    /// worker PID 文件
    pub pid_file: String,
    /// 守护进程自身 PID 文件
    pub daemon_pid_file: String,
    /// IPC Unix Socket / Named Pipe 路径
    pub socket_path: String,
    /// 任务进程目录
    pub task_process_dir: String,
    #[serde(skip)]
    pub log: LogConfig,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(default)]
pub struct LogConfig {
    pub level: String,
    pub dir: String,
    pub max_size_mb: u64,
    pub max_files: u32,
    pub retention_days: u32,
}

impl Default for DaemonConfig {
    fn default() -> Self {
        Self {
            worker_check_interval: 10,
            worker_restart_min_interval: 30,
            worker_max_restart_in_window: 3,
            worker_restart_window: 300,
            worker_path: String::new(),
            pid_file: default_pid_file().to_string(),
            daemon_pid_file: default_daemon_pid_file().to_string(),
            socket_path: default_socket_path().to_string(),
            task_process_dir: default_task_dir().to_string(),
            log: LogConfig::default(),
        }
    }
}

impl Default for LogConfig {
    fn default() -> Self {
        Self {
            level: "info".to_string(),
            dir: default_log_dir().to_string(),
            max_size_mb: 50,
            max_files: 10,
            retention_days: 30,
        }
    }
}

/// 从 [daemon] 段解析（TOML 全量配置文件中取 daemon/log 两段即可）
#[derive(Debug, Deserialize)]
struct RawFile {
    daemon: Option<toml::Value>,
    log: Option<toml::Value>,
}

/// 加载守护进程配置。缺失/非法时回退安全默认值并告警（F7.6 / F9.5）。
pub fn load_daemon_config(path: &str) -> Result<DaemonConfig, String> {
    let mut cfg = DaemonConfig::default();

    let content = match std::fs::read_to_string(path) {
        Ok(c) => c,
        Err(e) => {
            eprintln!(
                "[dsms_client] config {} unreadable ({}), using safe defaults",
                path, e
            );
            return Ok(cfg);
        }
    };

    let raw: Result<RawFile, _> = toml::from_str(&content);
    match raw {
        Ok(r) => {
            if let Some(d) = r.daemon {
                apply_daemon_table(&mut cfg, &d);
            }
            if let Some(l) = r.log {
                apply_log_table(&mut cfg.log, &l);
            }
        }
        Err(e) => {
            eprintln!(
                "[dsms_client] config {} parse failed ({}), using safe defaults",
                path, e
            );
        }
    }

    // 默认 worker 路径：守护进程同目录下 dsms_worker
    if cfg.worker_path.is_empty() {
        if let Ok(exe) = std::env::current_exe() {
            if let Some(dir) = exe.parent() {
                #[cfg(target_os = "windows")]
                let worker_name = "dsms_worker.exe";
                #[cfg(not(target_os = "windows"))]
                let worker_name = "dsms_worker";
                cfg.worker_path = dir.join(worker_name).to_string_lossy().to_string();
            }
        }
        if cfg.worker_path.is_empty() {
            #[cfg(target_os = "windows")]
            {
                cfg.worker_path = r"C:\ProgramData\dsms\bin\dsms_worker.exe".to_string();
            }
            #[cfg(not(target_os = "windows"))]
            {
                cfg.worker_path = "/opt/dsms/dsms_worker/dsms_worker".to_string();
            }
        }
    }

    Ok(cfg)
}

fn apply_daemon_table(cfg: &mut DaemonConfig, v: &toml::Value) {
    if let Some(t) = v.as_table() {
        if let Some(x) = t.get("worker_check_interval").and_then(|v| v.as_integer()) {
            cfg.worker_check_interval = x.max(1) as u64;
        }
        if let Some(x) = t.get("worker_restart_min_interval").and_then(|v| v.as_integer()) {
            cfg.worker_restart_min_interval = x.max(1) as u64;
        }
        if let Some(x) = t.get("worker_max_restart_in_window").and_then(|v| v.as_integer()) {
            cfg.worker_max_restart_in_window = x.max(1) as u32;
        }
        if let Some(x) = t.get("worker_restart_window").and_then(|v| v.as_integer()) {
            cfg.worker_restart_window = x.max(1) as u64;
        }
        if let Some(x) = t.get("worker_path").and_then(|v| v.as_str()) {
            cfg.worker_path = x.to_string();
        }
        if let Some(x) = t.get("pid_file").and_then(|v| v.as_str()) {
            cfg.pid_file = x.to_string();
        }
        if let Some(x) = t.get("daemon_pid_file").and_then(|v| v.as_str()) {
            cfg.daemon_pid_file = x.to_string();
        }
        if let Some(x) = t.get("socket_path").and_then(|v| v.as_str()) {
            cfg.socket_path = x.to_string();
        }
        if let Some(x) = t.get("task_process_dir").and_then(|v| v.as_str()) {
            cfg.task_process_dir = x.to_string();
        }
    }
}

fn apply_log_table(cfg: &mut LogConfig, v: &toml::Value) {
    if let Some(t) = v.as_table() {
        if let Some(x) = t.get("level").and_then(|v| v.as_str()) {
            cfg.level = x.to_string();
        }
        if let Some(x) = t.get("dir").and_then(|v| v.as_str()) {
            cfg.dir = x.to_string();
        }
        if let Some(x) = t.get("max_size_mb").and_then(|v| v.as_integer()) {
            cfg.max_size_mb = x.max(1) as u64;
        }
        if let Some(x) = t.get("max_files").and_then(|v| v.as_integer()) {
            cfg.max_files = x.max(1) as u32;
        }
        if let Some(x) = t.get("retention_days").and_then(|v| v.as_integer()) {
            cfg.retention_days = x.max(1) as u32;
        }
    }
}

/// 确保日志目录存在
pub fn ensure_log_dir(cfg: &LogConfig) {
    if !cfg.dir.is_empty() {
        let _ = std::fs::create_dir_all(Path::new(&cfg.dir));
    }
}

/// 解析日志级别字符串
pub fn parse_level(s: &str) -> tracing::Level {
    match s.to_lowercase().as_str() {
        "error" => tracing::Level::ERROR,
        "warn" => tracing::Level::WARN,
        "debug" => tracing::Level::DEBUG,
        "trace" => tracing::Level::TRACE,
        _ => tracing::Level::INFO,
    }
}

/// 写入守护进程自身 PID 文件（原子）
pub fn write_daemon_pid(path: &str) -> std::io::Result<()> {
    let p = PathBuf::from(path);
    if let Some(dir) = p.parent() {
        let _ = std::fs::create_dir_all(dir);
    }
    let tmp = p.with_extension("pid.tmp");
    std::fs::write(&tmp, format!("{}\n", std::process::id()))?;
    std::fs::rename(&tmp, &p)
}

/// 清理守护进程 PID 文件
pub fn remove_daemon_pid(path: &str) {
    let _ = std::fs::remove_file(path);
}