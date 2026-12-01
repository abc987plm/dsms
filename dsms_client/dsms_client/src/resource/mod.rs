//! 资源控制抽象层：cgroups v2 / v1（Linux）/ Job Object（Windows）

#[cfg(target_os = "linux")]
pub mod cgroup_v1;
#[cfg(target_os = "linux")]
pub mod cgroup_v2;
#[cfg(target_os = "windows")]
pub mod job_object;

#[cfg(target_os = "linux")]
use std::path::Path;

/// 读取 CPU 核心数
pub fn cpu_cores() -> u32 {
    let n = std::thread::available_parallelism().map(|n| n.get()).unwrap_or(1);
    n.max(1) as u32
}

/// 读取总物理内存字节数
#[cfg(target_os = "linux")]
pub fn mem_total_bytes() -> u64 {
    // /proc/meminfo MemTotal kB
    if let Ok(content) = std::fs::read_to_string("/proc/meminfo") {
        for line in content.lines() {
            if let Some(rest) = line.strip_prefix("MemTotal:") {
                let kb: u64 = rest
                    .split_whitespace()
                    .next()
                    .and_then(|s| s.parse().ok())
                    .unwrap_or(0);
                if kb > 0 {
                    return kb * 1024;
                }
            }
        }
    }
    // 兜底：2GB
    2 * 1024 * 1024 * 1024
}

/// 读取总物理内存字节数（Windows）
#[cfg(target_os = "windows")]
pub fn mem_total_bytes() -> u64 {
    use windows_sys::Win32::System::SystemInformation::{GlobalMemoryStatusEx, MEMORYSTATUSEX};
    use windows_sys::Win32::Foundation::FALSE;

    unsafe {
        let mut mem: MEMORYSTATUSEX = std::mem::zeroed();
        mem.dwLength = std::mem::size_of::<MEMORYSTATUSEX>() as u32;
        if GlobalMemoryStatusEx(&mut mem) != FALSE {
            mem.ullTotalPhys
        } else {
            // 兜底：2GB
            2 * 1024 * 1024 * 1024
        }
    }
}

/// CPU 配额计算（cgroup v1/v2 通用）：quota_us = (cpu_max% /100) * cores * period_us
pub fn cpu_quota_us(cpu_max_pct: f64, cores: u32, period_us: u64) -> i64 {
    let pct = cpu_max_pct.clamp(1.0, 100.0 * cores as f64);
    let quota = (pct / 100.0) * cores as f64 * period_us as f64;
    (quota.max(1000.0)) as i64
}

/// 内存上限计算：bytes = (mem_max% /100) * total
pub fn mem_limit_bytes(mem_max_pct: f64, total: u64) -> u64 {
    let pct = mem_max_pct.clamp(1.0, 100.0);
    let limit = (pct / 100.0) * total as f64;
    // 至少 1MB
    (limit.max(1024.0 * 1024.0)) as u64
}

/// 创建资源控制组并返回组路径（用于 IPC spawn_task）
pub fn create_group(group_name: &str, cpu_max_pct: f64, mem_max_pct: f64) -> Result<String, String> {
    #[cfg(target_os = "linux")]
    {
        match detect_cgroup_version() {
            "v2" => cgroup_v2::create_group(group_name, cpu_max_pct, mem_max_pct),
            "v1" => cgroup_v1::create_group(group_name, cpu_max_pct, mem_max_pct),
            _ => Err("no usable cgroup filesystem".to_string()),
        }
    }
    #[cfg(target_os = "windows")]
    {
        job_object::create_group(group_name, cpu_max_pct, mem_max_pct)
    }
    #[cfg(not(any(target_os = "linux", target_os = "windows")))]
    {
        let _ = (group_name, cpu_max_pct, mem_max_pct);
        Err("unsupported platform".to_string())
    }
}

/// 将进程纳入资源组
pub fn add_pid(group_path: &str, pid: u32) -> Result<(), String> {
    #[cfg(target_os = "linux")]
    {
        match detect_cgroup_version() {
            "v2" => cgroup_v2::add_pid(group_path, pid),
            "v1" => cgroup_v1::add_pid(group_path, pid),
            _ => Err("no usable cgroup filesystem".to_string()),
        }
    }
    #[cfg(target_os = "windows")]
    {
        job_object::add_pid(group_path, pid)
    }
    #[cfg(not(any(target_os = "linux", target_os = "windows")))]
    {
        let _ = (group_path, pid);
        Err("unsupported platform".to_string())
    }
}

/// 销毁资源组
pub fn destroy_group(group_path: &str) -> Result<(), String> {
    #[cfg(target_os = "linux")]
    {
        match detect_cgroup_version() {
            "v2" => cgroup_v2::destroy_group(group_path),
            "v1" => cgroup_v1::destroy_group(group_path),
            _ => Err("no usable cgroup filesystem".to_string()),
        }
    }
    #[cfg(target_os = "windows")]
    {
        job_object::destroy_group(group_path)
    }
    #[cfg(not(any(target_os = "linux", target_os = "windows")))]
    {
        let _ = group_path;
        Err("unsupported platform".to_string())
    }
}

/// 热更新资源限制
pub fn update_limits(group_path: &str, cpu_max_pct: f64, mem_max_pct: f64) -> Result<(), String> {
    #[cfg(target_os = "linux")]
    {
        match detect_cgroup_version() {
            "v2" => cgroup_v2::update_limits(group_path, cpu_max_pct, mem_max_pct),
            "v1" => cgroup_v1::update_limits(group_path, cpu_max_pct, mem_max_pct),
            _ => Err("no usable cgroup filesystem".to_string()),
        }
    }
    #[cfg(target_os = "windows")]
    {
        job_object::update_limits(group_path, cpu_max_pct, mem_max_pct)
    }
    #[cfg(not(any(target_os = "linux", target_os = "windows")))]
    {
        let _ = (group_path, cpu_max_pct, mem_max_pct);
        Err("unsupported platform".to_string())
    }
}

/// 读取 cgroup/Job Object 内进程 CPU 使用率
pub fn group_cpu_usage_percent(group_path: &str) -> Result<f64, String> {
    #[cfg(target_os = "linux")]
    {
        match detect_cgroup_version() {
            "v2" => cgroup_v2::group_cpu_usage_percent(group_path),
            "v1" => cgroup_v1::group_cpu_usage_percent(group_path),
            _ => Err("no usable cgroup filesystem".to_string()),
        }
    }
    #[cfg(target_os = "windows")]
    {
        job_object::group_cpu_usage_percent(group_path)
    }
    #[cfg(not(any(target_os = "linux", target_os = "windows")))]
    {
        let _ = group_path;
        Err("unsupported platform".to_string())
    }
}

/// 检测 cgroup 版本（Linux only）
#[cfg(target_os = "linux")]
pub fn detect_cgroup_version() -> &'static str {
    if Path::new("/sys/fs/cgroup/cgroup.controllers").exists() {
        return "v2";
    }
    if Path::new("/sys/fs/cgroup/cpu").exists() || Path::new("/sys/fs/cgroup/memory").exists() {
        return "v1";
    }
    "none"
}