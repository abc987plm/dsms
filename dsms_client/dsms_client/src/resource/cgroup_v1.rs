//! cgroups v1 资源控制实现（麒麟 V10 默认路径）
//! 路径：/sys/fs/cgroup/{cpu,memory}/dsms/<group>/
//! #[cfg(target_os = "linux")]

use super::{cpu_quota_us, mem_limit_bytes, mem_total_bytes};
use std::path::PathBuf;
use std::thread::sleep;
use std::time::Duration;

pub const CGROUP_ROOT: &str = "/sys/fs/cgroup";
pub const DSMS_NS: &str = "dsms";
const CPU_PERIOD_US: u64 = 100_000;

/// 探测 cpu 子系统实际挂载目录（可能为 cpu,cpuacct）
fn cpu_base() -> String {
    let candidates = ["cpu", "cpu,cpuacct"];
    for c in candidates {
        let p = format!("{}/{}", CGROUP_ROOT, c);
        if std::path::Path::new(&p).exists() {
            return p;
        }
    }
    format!("{}/cpu", CGROUP_ROOT)
}

/// 探测 memory 子系统实际挂载目录
fn mem_base() -> String {
    let candidates = ["memory"];
    for c in candidates {
        let p = format!("{}/{}", CGROUP_ROOT, c);
        if std::path::Path::new(&p).exists() {
            return p;
        }
    }
    format!("{}/memory", CGROUP_ROOT)
}

fn cpu_dir(group_path: &str) -> PathBuf {
    PathBuf::from(cpu_base()).join(DSMS_NS).join(group_path)
}

fn mem_dir(group_path: &str) -> PathBuf {
    PathBuf::from(mem_base()).join(DSMS_NS).join(group_path)
}

fn write_file(path: &str, content: &str) -> Result<(), String> {
    std::fs::write(path, content).map_err(|e| format!("write {}: {}", path, e))
}

pub fn create_group(group_name: &str, cpu_max_pct: f64, mem_max_pct: f64) -> Result<String, String> {
    // 组名只允许字母数字与 -_，避免路径穿越
    let safe: String = group_name
        .chars()
        .filter(|c| c.is_ascii_alphanumeric() || *c == '-' || *c == '_')
        .collect();
    if safe.is_empty() {
        return Err("invalid group name".to_string());
    }

    let cpu_p = cpu_dir(&safe);
    let mem_p = mem_dir(&safe);
    std::fs::create_dir_all(&cpu_p).map_err(|e| format!("mkdir cpu cgroup: {}", e))?;
    std::fs::create_dir_all(&mem_p).map_err(|e| format!("mkdir mem cgroup: {}", e))?;

    // CPU 配额
    let quota = cpu_quota_us(cpu_max_pct, super::cpu_cores(), CPU_PERIOD_US);
    write_file(cpu_p.join("cpu.cfs_period_us").to_str().unwrap(), &CPU_PERIOD_US.to_string())?;
    write_file(cpu_p.join("cpu.cfs_quota_us").to_str().unwrap(), &quota.to_string())?;

    // 内存上限
    let mem_limit = mem_limit_bytes(mem_max_pct, mem_total_bytes());
    write_file(mem_p.join("memory.limit_in_bytes").to_str().unwrap(), &mem_limit.to_string())?;

    Ok(safe)
}

pub fn add_pid(group_path: &str, pid: u32) -> Result<(), String> {
    let pid_s = pid.to_string();
    // 先写 cpu tasks，再写 memory tasks
    write_file(cpu_dir(group_path).join("tasks").to_str().unwrap(), &pid_s)?;
    write_file(mem_dir(group_path).join("tasks").to_str().unwrap(), &pid_s)?;
    Ok(())
}

pub fn update_limits(group_path: &str, cpu_max_pct: f64, mem_max_pct: f64) -> Result<(), String> {
    let quota = cpu_quota_us(cpu_max_pct, super::cpu_cores(), CPU_PERIOD_US);
    write_file(cpu_dir(group_path).join("cpu.cfs_quota_us").to_str().unwrap(), &quota.to_string())?;
    let mem_limit = mem_limit_bytes(mem_max_pct, mem_total_bytes());
    write_file(mem_dir(group_path).join("memory.limit_in_bytes").to_str().unwrap(), &mem_limit.to_string())?;
    Ok(())
}

/// 销毁资源组：先确保组内进程全部被杀，再 rmdir
pub fn destroy_group(group_path: &str) -> Result<(), String> {
    let cpu_p = cpu_dir(group_path);
    let mem_p = mem_dir(group_path);

    // 杀死组内所有残留进程。cgroup v1 无 cgroup.kill，逐个 SIGKILL。
    // 关键原则：绝不停留在受限组内，也绝不能把存活进程迁往无限制的父组
    // （那正是"任务脱离 cgroup、CPU 跑满"的根因）。
    let kill_survivors = |tasks: &std::path::Path| {
        if let Ok(content) = std::fs::read_to_string(tasks) {
            for line in content.lines() {
                if let Ok(pid) = line.trim().parse::<i32>() {
                    if pid > 0 {
                        let _ = unsafe { libc::kill(pid, libc::SIGKILL) };
                    }
                }
            }
        }
    };
    kill_survivors(&cpu_p.join("tasks"));
    kill_survivors(&mem_p.join("tasks"));

    // 重试 rmdir：被杀进程需先被内核回收（残留僵尸会触发 EBUSY），故短暂退避后重试。
    let mut last_err = String::new();
    for _ in 0..20 {
        let a = std::fs::remove_dir(&cpu_p).is_ok();
        let b = std::fs::remove_dir(&mem_p).is_ok();
        if a && b {
            return Ok(());
        }
        last_err = format!("cpu_removed={} mem_removed={}", a, b);
        sleep(Duration::from_millis(50));
    }
    // 即便最终 rmdir 失败，也绝不回退到"迁往父组"——宁可遗留空目录，不可造成资源逃逸。
    Err(format!(
        "destroy cgroup v1 '{}' failed after retries: {}",
        group_path, last_err
    ))
}

/// 读取 cgroup cpuacct.usage 计算使用率（%）
/// 方案：记录两次读取的增量 / 时间差，再除以核心数归一
pub fn group_cpu_usage_percent(group_path: &str) -> Result<f64, String> {
    use std::time::{Duration, Instant};

    let usage_file = cpu_dir(group_path).join("cpuacct.usage");
    let read_usage = || -> Result<u64, String> {
        let content = std::fs::read_to_string(&usage_file)
            .map_err(|e| format!("read cpuacct.usage: {}", e))?;
        content
            .trim()
            .parse::<u64>()
            .map_err(|e| format!("parse cpuacct.usage: {}", e))
    };

    let t0 = Instant::now();
    let u0 = read_usage()?;
    std::thread::sleep(Duration::from_millis(200));
    let t1 = Instant::now();
    let u1 = read_usage()?;

    let delta_us = t1.duration_since(t0).as_micros().max(1) as f64;
    let delta_cpu = (u1.saturating_sub(u0)) as f64;
    let cores = super::cpu_cores() as f64;
    let pct = delta_cpu / delta_us / cores * 100.0;
    Ok(pct.min(1000.0))
}
