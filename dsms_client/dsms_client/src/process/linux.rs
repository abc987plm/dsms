//! Linux 进程管理：spawn / kill / pause / resume / is_alive
//! #[cfg(target_os = "linux")]

use nix::sys::signal::kill as nix_kill;
use nix::sys::signal::Signal;
use nix::sys::wait::WaitStatus;
use nix::unistd::Pid;
use std::os::unix::process::CommandExt;
use std::time::{Duration, Instant};

/// 启动进程，返回 PID。
/// 注意：调用方应立即将 PID 加入 cgroup（IPC spawn_task 流程中由守护进程统一执行），
/// 以尽量缩小"未受限运行窗口"。
pub fn spawn(
    path: &str,
    args: &[String],
    env: &[(String, String)],
) -> Result<u32, String> {
    let mut cmd = std::process::Command::new(path);
    cmd.args(args);
    for (k, v) in env {
        cmd.env(k, v);
    }
    // 独立进程组，便于整组信号
    cmd.process_group(0);

    let child = cmd.spawn().map_err(|e| format!("spawn {}: {}", path, e))?;
    Ok(child.id())
}

/// 优雅停止进程：先 SIGTERM，等待 timeout_sec，超时后 SIGKILL。
/// graceful=false 时直接 SIGKILL。
pub fn kill(pid: u32, graceful: bool, timeout_sec: u64) -> Result<bool, String> {
    let nix_pid = Pid::from_raw(pid as i32);

    if !graceful {
        let _ = nix_kill(nix_pid, Signal::SIGKILL);
        return Ok(true);
    }

    // 先 SIGTERM
    if nix_kill(nix_pid, Signal::SIGTERM).is_err() {
        // 进程可能已不存在
        return Ok(!is_alive(pid));
    }

    let deadline = Instant::now() + Duration::from_secs(timeout_sec.max(1));
    while Instant::now() < deadline {
        if !is_alive(pid) {
            return Ok(true);
        }
        std::thread::sleep(Duration::from_millis(200));
    }

    // 超时强制
    let _ = nix_kill(nix_pid, Signal::SIGKILL);
    Ok(true)
}

/// 优雅停止进程组：先 SIGTERM 整组，等待 timeout_sec，超时后 SIGKILL。
/// graceful=false 时直接对整组 SIGKILL。
///
/// 注意：pgid 必须是独立进程组的 ID（即通过 spawn() 中 process_group(0) 创建的子进程组）。
/// 误传 supervisor 自身的 pgid 会导致 supervisor 被杀。
pub fn kill_process_group(pgid: u32, graceful: bool, timeout_sec: u64) -> Result<bool, String> {
    // 负 PID 表示发送信号给整个进程组
    let nix_pgid = Pid::from_raw(-(pgid as i32));

    if !graceful {
        let _ = nix_kill(nix_pgid, Signal::SIGKILL);
        return Ok(true);
    }

    // 先 SIGTERM 整组
    if nix_kill(nix_pgid, Signal::SIGTERM).is_err() {
        // 进程组可能已不存在
        return Ok(!is_alive(pgid));
    }

    let deadline = Instant::now() + Duration::from_secs(timeout_sec.max(1));
    while Instant::now() < deadline {
        if !is_alive(pgid) {
            return Ok(true);
        }
        std::thread::sleep(Duration::from_millis(200));
    }

    // 超时强制 SIGKILL 整组
    let _ = nix_kill(nix_pgid, Signal::SIGKILL);
    Ok(true)
}

/// 挂起进程（SIGSTOP）
pub fn pause(pid: u32) -> Result<(), String> {
    nix_kill(Pid::from_raw(pid as i32), Signal::SIGSTOP)
        .map_err(|e| format!("SIGSTOP {}: {}", pid, e))
}

/// 恢复进程（SIGCONT）
pub fn resume(pid: u32) -> Result<(), String> {
    nix_kill(Pid::from_raw(pid as i32), Signal::SIGCONT)
        .map_err(|e| format!("SIGCONT {}: {}", pid, e))
}

/// 检测进程是否存活（kill(pid, 0)）
pub fn is_alive(pid: u32) -> bool {
    if pid == 0 {
        return false;
    }
    // 使用 libc::kill(pid, 0) 探测进程是否存在（signal 0 不实际发送信号）
    let rc = unsafe { libc::kill(pid as i32, 0) };
    if rc == 0 {
        return true;
    }
    // EPERM 表示进程存在但无权限；ESRCH 表示进程不存在
    let errno = std::io::Error::last_os_error().raw_os_error().unwrap_or(0);
    errno == libc::EPERM
}

/// 回收子进程（非阻塞），避免僵尸
pub fn waitpid(pid: u32) {
    let _ = nix::sys::wait::waitpid(
        Pid::from_raw(pid as i32),
        Some(nix::sys::wait::WaitPidFlag::WNOHANG),
    );
}

/// 判断进程是否已退出并返回状态（阻塞短超时）
pub fn waitpid_with_timeout(pid: u32, timeout: Duration) -> Option<WaitStatus> {
    let deadline = Instant::now() + timeout;
    loop {
        match nix::sys::wait::waitpid(
            Pid::from_raw(pid as i32),
            Some(nix::sys::wait::WaitPidFlag::WNOHANG),
        ) {
            Ok(WaitStatus::StillAlive) => {
                if Instant::now() >= deadline {
                    return None;
                }
                std::thread::sleep(Duration::from_millis(100));
            }
            Ok(status) => return Some(status),
            Err(_) => return None,
        }
    }
}
