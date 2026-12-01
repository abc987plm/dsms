//! Worker 子进程监控与重启
//!
//! 核心职责：
//! 1. 监控 Worker 存活，退出后自动重启
//! 2. **重启前必须先 kill 旧 Worker 进程 + waitpid 回收**，确保同一时刻只有 1 个 Worker
//! 3. 指数退避：连续失败时重启间隔指数增长（1s → 2s → 4s → 8s → 16s → 30s max）
//! 4. 雪崩保护：滑动窗口内重启次数超限则暂停
//! 5. 僵尸回收：每次检查周期 waitpid(WNOHANG) 回收已退出的子进程
//! 6. 最大重试限制：连续失败达上限后进入冷却期，避免无限空转

use crate::config::DaemonConfig;
use crate::process;
use std::collections::VecDeque;
use std::path::Path;
use std::sync::Arc;
use std::time::{Duration, Instant};
use tracing::{error, info, warn};

/// 指数退避基础间隔（秒）：第 1 次失败后等待 1s
const BACKOFF_BASE_SECS: u64 = 1;
/// 指数退避最大间隔（秒）
const BACKOFF_MAX_SECS: u64 = 30;
/// 连续失败最大次数，达到后进入冷却期（防止无限空转）
const MAX_CONSECUTIVE_FAILURES: u32 = 10;
/// 冷却时间（秒），达到最大失败次数后等待此时间再重试
const COOLDOWN_SECS: u64 = 300;
/// Worker 稳定运行时间阈值（秒），超过则重置退避计数器
const STABLE_THRESHOLD_SECS: u64 = 60;
/// kill 旧 Worker 的优雅超时（秒）：SIGTERM → 等待 → SIGKILL（Linux）/ TerminateProcess（Windows）
const KILL_GRACE_SECS: u64 = 3;

pub struct Supervisor {
    cfg: Arc<DaemonConfig>,
    /// 重启历史时间戳（滑动窗口，用于雪崩保护）
    restart_history: VecDeque<Instant>,
    /// 上次重启时间（用于指数退避计算）
    last_restart: Option<Instant>,
    /// 当前 Worker 的 PID（spawn 时记录，用于精确 kill + waitpid 回收）
    current_worker_pid: Option<u32>,
    /// 连续失败次数（Worker 启动后很快退出时累加，用于指数退避）
    consecutive_failures: u32,
    /// Worker 上次 spawn 时间（用于判断是否稳定运行以重置退避）
    worker_spawn_time: Option<Instant>,
    /// 配置文件路径（用于读取 server_id 状态诊断 + 传递给 Worker）
    config_path: String,
}

impl Supervisor {
    pub fn new(cfg: Arc<DaemonConfig>, config_path: String) -> Self {
        Self {
            cfg,
            restart_history: VecDeque::new(),
            last_restart: None,
            current_worker_pid: None,
            consecutive_failures: 0,
            worker_spawn_time: None,
            config_path,
        }
    }

    /// 主监控循环
    pub async fn run(&mut self, mut shutdown: tokio::sync::watch::Receiver<bool>) {
        let interval = Duration::from_secs(self.cfg.worker_check_interval.max(1));
        info!(interval_secs = interval.as_secs(), "supervisor loop started");

        // 启动时立即检查一次（首次拉起 worker）
        self.check_and_restart();

        loop {
            tokio::select! {
                _ = shutdown.changed() => {
                    if *shutdown.borrow() {
                        info!("supervisor shutting down");
                        // 守护进程退出前优雅停止 worker
                        self.stop_worker();
                        break;
                    }
                }
                _ = tokio::time::sleep(interval) => {
                    self.check_and_restart();
                }
            }
        }
    }

    /// 检查 Worker 存活状态并在需要时重启
    fn check_and_restart(&mut self) {
        // 1. 回收可能存在的僵尸子进程（非阻塞 waitpid）
        self.reap_zombies();

        // 2. 检查 Worker 是否存活
        if self.check_worker_alive() {
            // Worker 存活：检查是否需要重置退避计数器
            if let Some(spawn_time) = self.worker_spawn_time {
                if spawn_time.elapsed() >= Duration::from_secs(STABLE_THRESHOLD_SECS)
                    && self.consecutive_failures > 0
                {
                    info!(
                        stable_secs = STABLE_THRESHOLD_SECS,
                        failures = self.consecutive_failures,
                        "worker stable, resetting backoff counter"
                    );
                    self.consecutive_failures = 0;
                }
            }
            return;
        }

        // 3. Worker 不存活，尝试重启（内部含指数退避 + 雪崩保护 + kill 旧进程）
        self.restart_worker();
    }

    /// 回收僵尸子进程（非阻塞 waitpid）
    #[cfg(target_os = "linux")]
    fn reap_zombies(&self) {
        // 回收所有已退出的子进程
        loop {
            match nix::sys::wait::waitpid(None, Some(nix::sys::wait::WaitPidFlag::WNOHANG)) {
                Ok(nix::sys::wait::WaitStatus::StillAlive) => break,
                Ok(_) => {
                    // 成功回收一个僵尸进程，继续尝试
                    continue;
                }
                Err(_) => break, // ECHILD（无子进程）或其他错误，停止
            }
        }

        // 定向回收当前 tracked worker（确保不遗漏）
        if let Some(pid) = self.current_worker_pid {
            if pid > 0 && !process::is_alive(pid) {
                process::waitpid(pid);
            }
        }
    }

    #[cfg(target_os = "windows")]
    fn reap_zombies(&self) {
        // Windows 上进程退出后句柄会自动释放，无需显式回收
        // 但检查 tracked worker 是否存活
        if let Some(pid) = self.current_worker_pid {
            if pid > 0 && !process::is_alive(pid) {
                process::waitpid(pid);
            }
        }
    }

    #[cfg(not(any(target_os = "linux", target_os = "windows")))]
    fn reap_zombies(&self) {
        if let Some(pid) = self.current_worker_pid {
            if pid > 0 && !process::is_alive(pid) {
                process::waitpid(pid);
            }
        }
    }

    /// 检查 Worker 是否存活
    fn check_worker_alive(&self) -> bool {
        // 1. 检查 tracked PID（首选）
        if let Some(pid) = self.current_worker_pid {
            if pid > 0 && process::is_alive(pid) {
                return true;
            }
        }

        // 2. 检查 PID 文件中的 PID（supervisor 重启后恢复监控的场景）
        let pid_path = Path::new(&self.cfg.pid_file);
        if let Ok(s) = std::fs::read_to_string(pid_path) {
            if let Ok(pid) = s.trim().parse::<u32>() {
                if pid > 0 && process::is_alive(pid) {
                    // PID 文件中的进程存活，但 tracked PID 已失效
                    warn!(pid, "worker alive via pid file but not tracked, will adopt on next spawn");
                    return true;
                }
            }
        }

        false
    }

    /// 重启 Worker
    fn restart_worker(&mut self) {
        let now = Instant::now();

        // 1. 指数退避检查
        if !self.should_retry_now(now) {
            return;
        }

        // 从冷却期恢复时重置计数器
        if self.consecutive_failures >= MAX_CONSECUTIVE_FAILURES {
            warn!("cooldown expired, resetting failure counter for retry");
            self.consecutive_failures = 0;
        }

        // 2. 雪崩保护：窗口内重启次数超限则暂停
        if self.is_avalanche() {
            error!(
                "worker crash loop detected: >= {} restarts in {}s, pausing restarts",
                self.cfg.worker_max_restart_in_window, self.cfg.worker_restart_window
            );
            return;
        }

        // 3. 诊断：检查 server_id 状态
        let server_id = self.read_server_id();
        if server_id.is_none() {
            warn!(
                "server_id is empty in config; worker will start in registration mode \
                 (this is normal for first-time enrollment, not an error)"
            );
        }

        // 4. kill 旧 Worker 进程（确保同一时刻只有 1 个 Worker）
        self.kill_existing_worker();

        // 5. 清理旧 PID 文件
        let _ = std::fs::remove_file(&self.cfg.pid_file);

        // 6. 重置 tracked PID（稍后由新 spawn 设置）
        self.current_worker_pid = None;

        // 7. spawn 新 Worker
        let path = self.cfg.worker_path.clone();

        // 将配置文件路径传递给 Worker，确保 daemon 和 worker 使用同一份配置
        let args: Vec<String> = if self.config_path.is_empty() {
            Vec::new()
        } else {
            vec!["--config".to_string(), self.config_path.clone()]
        };

        match process::spawn(&path, &args, &[]) {
            Ok(pid) => {
                info!(
                    pid = pid,
                    path = %path,
                    failures = self.consecutive_failures,
                    "worker spawned"
                );
                self.current_worker_pid = Some(pid);
                self.worker_spawn_time = Some(now);
                self.last_restart = Some(now);
                self.consecutive_failures = self.consecutive_failures.saturating_add(1);
                self.restart_history.push_back(now);
                self.trim_history(now);
            }
            Err(e) => {
                error!(path = %path, "failed to spawn worker: {}", e);
            }
        }
    }

    /// 判断当前是否允许重试（指数退避）
    fn should_retry_now(&self, now: Instant) -> bool {
        // 达到最大连续失败次数：进入冷却期
        if self.consecutive_failures >= MAX_CONSECUTIVE_FAILURES {
            if let Some(last) = self.last_restart {
                let cooldown = Duration::from_secs(COOLDOWN_SECS);
                if now.duration_since(last) < cooldown {
                    warn!(
                        failures = self.consecutive_failures,
                        cooldown_secs = COOLDOWN_SECS,
                        "max consecutive failures reached, in cooldown"
                    );
                    return false;
                }
            }
            // 冷却结束，允许重试（restart_worker 中重置计数器）
            return true;
        }

        // 指数退避：距离上次重启的时间必须 >= 当前退避值
        if let Some(last) = self.last_restart {
            let backoff = Duration::from_secs(self.current_backoff_secs());
            let elapsed = now.duration_since(last);
            if elapsed < backoff {
                info!(
                    backoff_secs = backoff.as_secs(),
                    elapsed_secs = elapsed.as_secs(),
                    "waiting for backoff before restart"
                );
                return false;
            }
        }

        true
    }

    /// 计算当前指数退避间隔（秒）
    fn current_backoff_secs(&self) -> u64 {
        let exp = self.consecutive_failures.min(5) as u32;
        let secs = BACKOFF_BASE_SECS << exp;
        secs.min(BACKOFF_MAX_SECS)
    }

    /// kill 旧 Worker 进程并 waitpid 回收
    fn kill_existing_worker(&mut self) {
        // 收集所有可能存活的 Worker PID
        let mut pids_to_kill: Vec<u32> = Vec::new();

        // 1. tracked PID
        if let Some(pid) = self.current_worker_pid {
            if pid > 0 && process::is_alive(pid) {
                pids_to_kill.push(pid);
            }
        }

        // 2. PID 文件中的 PID（可能不同于 tracked PID）
        let pid_path = Path::new(&self.cfg.pid_file);
        if let Ok(s) = std::fs::read_to_string(pid_path) {
            if let Ok(pid) = s.trim().parse::<u32>() {
                if pid > 0 && process::is_alive(pid) && !pids_to_kill.contains(&pid) {
                    pids_to_kill.push(pid);
                }
            }
        }

        // 3. kill + reap 每个 PID
        for pid in pids_to_kill {
            warn!(pid, "killing old worker before spawning new one");
            let _ = process::kill(pid, true, KILL_GRACE_SECS);
            process::waitpid(pid);
            info!(pid, "old worker killed and reaped");
        }
    }

    /// 读取配置文件中的 server_id（诊断用）
    fn read_server_id(&self) -> Option<String> {
        if self.config_path.is_empty() {
            return None;
        }
        let content = std::fs::read_to_string(&self.config_path).ok()?;
        let raw: toml::Value = toml::from_str(&content).ok()?;
        let client = raw.get("client")?.as_table()?;
        let server_id = client.get("server_id")?.as_str()?;
        if server_id.is_empty() {
            return None;
        }
        Some(server_id.to_string())
    }

    /// 雪崩保护：滑动窗口内重启次数是否超限
    fn is_avalanche(&self) -> bool {
        let now = Instant::now();
        let window = Duration::from_secs(self.cfg.worker_restart_window.max(1));
        let max = self.cfg.worker_max_restart_in_window.max(1);
        let count = self
            .restart_history
            .iter()
            .filter(|t| now.duration_since(**t) <= window)
            .count();
        count as u32 >= max
    }

    /// 裁剪滑动窗口外的历史记录
    fn trim_history(&mut self, now: Instant) {
        let window = Duration::from_secs(self.cfg.worker_restart_window.max(1));
        while let Some(front) = self.restart_history.front() {
            if now.duration_since(*front) > window {
                self.restart_history.pop_front();
            } else {
                break;
            }
        }
    }

    /// 优雅停止 Worker（守护进程退出时调用）
    pub fn stop_worker(&self) {
        // 收集需要停止的 PID
        let mut pids: Vec<u32> = Vec::new();

        // 1. tracked PID
        if let Some(pid) = self.current_worker_pid {
            if pid > 0 && !pids.contains(&pid) {
                pids.push(pid);
            }
        }

        // 2. PID 文件中的 PID
        let pid_path = Path::new(&self.cfg.pid_file);
        if let Ok(s) = std::fs::read_to_string(pid_path) {
            if let Ok(pid) = s.trim().parse::<u32>() {
                if pid > 0 && !pids.contains(&pid) {
                    pids.push(pid);
                }
            }
        }

        // 3. kill + reap 每个 PID
        for pid in pids {
            if process::is_alive(pid) {
                warn!(pid, "stopping worker on shutdown");
                let _ = process::kill(pid, true, KILL_GRACE_SECS);
                process::waitpid(pid);
            }
        }

        // 4. 清理 PID 文件
        let _ = std::fs::remove_file(pid_path);
    }
}