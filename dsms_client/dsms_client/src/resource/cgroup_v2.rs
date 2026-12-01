//! cgroups v2 资源控制实现（备选，检测到 v2 时启用）
//! 路径：/sys/fs/cgroup/dsms/<group>/
//! #[cfg(target_os = "linux")]

use super::{cpu_quota_us, mem_limit_bytes, mem_total_bytes};
use std::path::PathBuf;
use std::thread::sleep;
use std::time::Duration;

pub const CGROUP_V2_ROOT: &str = "/sys/fs/cgroup";
pub const DSMS_NS: &str = "dsms";
const CPU_PERIOD_US: u64 = 100_000;

fn group_dir(group_path: &str) -> PathBuf {
    PathBuf::from(CGROUP_V2_ROOT).join(DSMS_NS).join(group_path)
}

fn write_file(path: &str, content: &str) -> Result<(), String> {
    std::fs::write(path, content).map_err(|e| format!("write {}: {}", path, e))
}

pub fn create_group(group_name: &str, cpu_max_pct: f64, mem_max_pct: f64) -> Result<String, String> {
    let safe: String = group_name
        .chars()
        .filter(|c| c.is_ascii_alphanumeric() || *c == '-' || *c == '_')
        .collect();
    if safe.is_empty() {
        return Err("invalid group name".to_string());
    }

    let dir = group_dir(&safe);
    std::fs::create_dir_all(&dir).map_err(|e| format!("mkdir cgroup v2: {}", e))?;

    // CPU: quota period
    let quota = cpu_quota_us(cpu_max_pct, super::cpu_cores(), CPU_PERIOD_US);
    let cpu_val = format!("{} {}", quota, CPU_PERIOD_US);
    write_file(dir.join("cpu.max").to_str().unwrap(), &cpu_val)?;

    // 内存
    let mem_limit = mem_limit_bytes(mem_max_pct, mem_total_bytes());
    write_file(dir.join("memory.max").to_str().unwrap(), &mem_limit.to_string())?;

    Ok(safe)
}

pub fn add_pid(group_path: &str, pid: u32) -> Result<(), String> {
    write_file(
        group_dir(group_path).join("cgroup.procs").to_str().unwrap(),
        &pid.to_string(),
    )
}

pub fn update_limits(group_path: &str, cpu_max_pct: f64, mem_max_pct: f64) -> Result<(), String> {
    let quota = cpu_quota_us(cpu_max_pct, super::cpu_cores(), CPU_PERIOD_US);
    let cpu_val = format!("{} {}", quota, CPU_PERIOD_US);
    write_file(group_dir(group_path).join("cpu.max").to_str().unwrap(), &cpu_val)?;
    let mem_limit = mem_limit_bytes(mem_max_pct, mem_total_bytes());
    write_file(group_dir(group_path).join("memory.max").to_str().unwrap(), &mem_limit.to_string())?;
    Ok(())
}

pub fn destroy_group(group_path: &str) -> Result<(), String> {
    let dir = group_dir(group_path);

    // 优先使用 cgroup v2 原生的 cgroup.kill：一次性杀死组内所有进程，
    // 避免逐个发信号时的竞态（新进程在扫描与发信号之间加入组内）。
    let _ = std::fs::write(dir.join("cgroup.kill"), "1");

    // 兜底：逐个 SIGKILL cgroup.procs 中残留进程。
    // 关键原则：绝不停留在受限组内，也绝不能把存活进程迁往无限制的父组
    // （那正是"任务脱离 cgroup、CPU 跑满"的根因）。
    if let Ok(content) = std::fs::read_to_string(dir.join("cgroup.procs")) {
        for line in content.lines() {
            if let Ok(pid) = line.trim().parse::<i32>() {
                if pid > 0 {
                    let _ = unsafe { libc::kill(pid, libc::SIGKILL) };
                }
            }
        }
    }

    // 重试 rmdir：被杀进程需先被内核回收（残留僵尸会触发 EBUSY），故短暂退避后重试。
    let mut last_err = String::new();
    for _ in 0..20 {
        match std::fs::remove_dir(&dir) {
            Ok(_) => return Ok(()),
            Err(e) => {
                last_err = e.to_string();
                sleep(Duration::from_millis(50));
            }
        }
    }
    // 即便最终 rmdir 失败，也绝不回退到"迁往父组"——宁可遗留一个空目录，不可造成资源逃逸。
    Err(format!(
        "destroy cgroup v2 '{}' failed after retries: {}",
        group_path, last_err
    ))
}

/// 读取 cpu.stat usage_usec 增量计算使用率
pub fn group_cpu_usage_percent(group_path: &str) -> Result<f64, String> {
    use std::time::{Duration, Instant};

    let stat_file = group_dir(group_path).join("cpu.stat");
    let read_usage = || -> Result<u64, String> {
        let content = std::fs::read_to_string(&stat_file)
            .map_err(|e| format!("read cpu.stat: {}", e))?;
        for line in content.lines() {
            if let Some(rest) = line.strip_prefix("usage_usec") {
                return rest
                    .trim()
                    .parse::<u64>()
                    .map_err(|e| format!("parse usage_usec: {}", e));
            }
        }
        Err("usage_usec not found".to_string())
    };

    let t0 = Instant::now();
    let u0 = read_usage()?;
    std::thread::sleep(Duration::from_millis(200));
    let t1 = Instant::now();
    let u1 = read_usage()?;

    let delta_us = t1.duration_since(t0).as_micros().max(1) as f64;
    let delta_cpu = (u1.saturating_sub(u0)) as f64;
    let cores = super::cpu_cores() as f64;
    Ok((delta_cpu / delta_us / cores * 100.0).min(1000.0))
}
