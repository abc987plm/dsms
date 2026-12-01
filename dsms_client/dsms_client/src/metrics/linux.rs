//! Linux 系统指标采集：/proc 解析 + uname
//! #[cfg(target_os = "linux")]

use crate::protocol::{HostInfo, SystemMetrics, TaskMetrics};
use std::collections::HashSet;
use std::fs;

/// 读取 CPU 使用率（%）：基于 /proc/stat 两次采样
pub fn collect_system() -> Result<SystemMetrics, String> {
    let cores = crate::resource::cpu_cores();
    let cpu_usage = cpu_usage_percent()?;
    let mem = memory_usage_percent()?;
    let disk = disk_usage_percent()?;
    let mem_total_mb = crate::resource::mem_total_bytes() / 1024 / 1024;

    Ok(SystemMetrics {
        cpu_usage,
        mem_usage: mem,
        disk_usage: disk,
        cpu_cores: cores,
        mem_total_mb,
    })
}

fn read_proc_stat() -> Result<(u64, u64), String> {
    // 返回 (total, idle)
    let content = fs::read_to_string("/proc/stat").map_err(|e| format!("read /proc/stat: {}", e))?;
    let line = content.lines().next().ok_or("empty /proc/stat")?;
    let parts: Vec<u64> = line
        .split_whitespace()
        .skip(1)
        .filter_map(|s| s.parse::<u64>().ok())
        .collect();
    if parts.len() < 4 {
        return Err("bad /proc/stat cpu line".to_string());
    }
    // user nice system idle iowait irq softirq steal guest guest_nice
    let idle = parts[3] + parts.get(4).copied().unwrap_or(0);
    let total: u64 = parts.iter().sum();
    Ok((total, idle))
}

fn cpu_usage_percent() -> Result<f64, String> {
    let (t0, i0) = read_proc_stat()?;
    std::thread::sleep(std::time::Duration::from_millis(200));
    let (t1, i1) = read_proc_stat()?;

    let dt = t1.saturating_sub(t0);
    let di = i1.saturating_sub(i0);
    if dt == 0 {
        return Ok(0.0);
    }
    let usage = (1.0 - di as f64 / dt as f64) * 100.0;
    Ok(usage.clamp(0.0, 100.0))
}

fn memory_usage_percent() -> Result<f64, String> {
    let content =
        fs::read_to_string("/proc/meminfo").map_err(|e| format!("read /proc/meminfo: {}", e))?;
    let mut total = 0u64;
    let mut available = 0u64;
    for line in content.lines() {
        if let Some(rest) = line.strip_prefix("MemTotal:") {
            total = rest.split_whitespace().next().and_then(|s| s.parse().ok()).unwrap_or(0);
        } else if let Some(rest) = line.strip_prefix("MemAvailable:") {
            available = rest.split_whitespace().next().and_then(|s| s.parse().ok()).unwrap_or(0);
        }
    }
    if total == 0 {
        return Ok(0.0);
    }
    let usage = (1.0 - available as f64 / total as f64) * 100.0;
    Ok(usage.clamp(0.0, 100.0))
}

/// 判定是否为需要统计的本地真实文件系统（排除伪文件系统/网络文件系统/只读介质）
fn is_local_fs(fstype: &str) -> bool {
    matches!(fstype,
        "ext2" | "ext3" | "ext4" | "xfs" | "btrfs" | "f2fs" | "jfs" |
        "reiserfs" | "vfat" | "exfat" | "ntfs" | "zfs")
}

/// 还原 mountinfo 中被转义的挂载点字符（如空格 \040）
fn unescape_mount_path(s: &str) -> String {
    if !s.contains('\\') {
        return s.to_string();
    }
    s.replace("\\040", " ")
        .replace("\\011", "\t")
        .replace("\\012", "\n")
        .replace("\\134", "\\")
}

/// 枚举本地文件系统挂载点（按 mountinfo 的 major:minor 去重）
///
/// 用 major:minor 而不是设备名，避免 /dev/root 与 /dev/sda1 之类别名重复统计，
/// 同时兼容 sda/vda/nvme 等任意磁盘命名；
/// ZFS 多个 dataset 共享同一 pool 容量，按 pool 名去重。
fn local_mounts() -> Vec<String> {
    let mut seen_dev = HashSet::new();
    let mut seen_pool = HashSet::new();
    let mut mounts = Vec::new();
    if let Ok(content) = fs::read_to_string("/proc/self/mountinfo") {
        for line in content.lines() {
            // 格式：36 25 8:1 / / rw,relatime shared:1 - ext4 /dev/sda1 rw
            let (left, right) = match line.split_once(" - ") {
                Some(v) => v,
                None => continue,
            };
            let left_fields: Vec<&str> = left.split_whitespace().collect();
            if left_fields.len() < 5 {
                continue;
            }
            let dev_id = left_fields[2];
            let mount = unescape_mount_path(left_fields[4]);

            let mut right_fields = right.split_whitespace();
            let fstype = right_fields.next().unwrap_or("");
            let source = right_fields.next().unwrap_or("");
            if mount.is_empty() || !is_local_fs(fstype) {
                continue;
            }

            // ZFS 多 dataset 共享同一 pool 容量，只统计一次
            if fstype == "zfs" {
                let pool = source.split('/').next().unwrap_or(source);
                if !seen_pool.insert(pool.to_string()) {
                    continue;
                }
            } else if !seen_dev.insert(dev_id.to_string()) {
                // 同一文件系统（bind mount / btrfs 子卷 / 重复挂载）只统计一次
                continue;
            }

            mounts.push(mount);
        }
    }
    if mounts.is_empty() {
        mounts.push("/".to_string());
    }
    mounts
}

/// statvfs 返回 (total_bytes, free_bytes)
fn statvfs_bytes(path: &str) -> Option<(f64, f64)> {
    let mut c = path.as_bytes().to_vec();
    c.push(0);
    unsafe {
        let mut st: libc::statvfs = std::mem::zeroed();
        if libc::statvfs(c.as_ptr() as *const libc::c_char, &mut st) != 0 {
            return None;
        }
        let total = st.f_blocks as f64 * st.f_frsize as f64;
        let free = st.f_bfree as f64 * st.f_frsize as f64;
        Some((total, free))
    }
}

/// 汇总所有本地文件系统容量：返回 (总容量, 总空闲)
fn disk_totals() -> (f64, f64) {
    let mut total = 0.0f64;
    let mut free = 0.0f64;
    for m in local_mounts() {
        if let Some((t, f)) = statvfs_bytes(&m) {
            if t > 0.0 {
                total += t;
                free += f;
            }
        }
    }
    (total, free)
}

/// 整体磁盘使用率：所有本地文件系统已用空间之和 / 容量之和
fn disk_usage_percent() -> Result<f64, String> {
    let (total, free) = disk_totals();
    if total <= 0.0 {
        return Ok(0.0);
    }
    let usage = (1.0 - free / total) * 100.0;
    Ok(usage.clamp(0.0, 100.0))
}

/// 采集主机信息（注册用）
pub fn collect_host_info() -> Result<HostInfo, String> {
    let hostname = hostname();
    let os = os_info();
    let arch = arch();
    let (ip, mac) = primary_ip_mac();
    let cpu_cores = crate::resource::cpu_cores();
    let mem_total_mb = (crate::resource::mem_total_bytes() / 1024 / 1024) as u64;
    let disk_total_gb = disk_total_gb();

    Ok(HostInfo {
        hostname,
        os,
        arch,
        ip,
        mac,
        cpu_cores,
        mem_total_mb,
        disk_total_gb,
    })
}

fn hostname() -> String {
    let mut buf = [0u8; 256];
    unsafe {
        if libc::gethostname(buf.as_mut_ptr() as *mut libc::c_char, buf.len()) == 0 {
            let end = buf.iter().position(|&b| b == 0).unwrap_or(buf.len());
            return String::from_utf8_lossy(&buf[..end]).to_string();
        }
    }
    "unknown".to_string()
}

fn os_info() -> String {
    // 优先 /etc/os-release
    if let Ok(content) = fs::read_to_string("/etc/os-release") {
        for line in content.lines() {
            if let Some(rest) = line.strip_prefix("PRETTY_NAME=") {
                return rest.trim_matches('"').to_string();
            }
        }
    }
    // uname -r
    let mut uts: libc::utsname = unsafe { std::mem::zeroed() };
    unsafe {
        if libc::uname(&mut uts) == 0 {
            let s = std::ffi::CStr::from_ptr(uts.release.as_ptr());
            return format!("Linux {}", s.to_string_lossy());
        }
    }
    "Linux".to_string()
}

fn arch() -> String {
    let mut uts: libc::utsname = unsafe { std::mem::zeroed() };
    unsafe {
        if libc::uname(&mut uts) == 0 {
            let s = std::ffi::CStr::from_ptr(uts.machine.as_ptr());
            return s.to_string_lossy().to_string();
        }
    }
    if cfg!(target_arch = "aarch64") {
        "aarch64".to_string()
    } else {
        "x86_64".to_string()
    }
}

/// 使用 getifaddrs 一次性获取所有接口的 IP 和 MAC，返回 (primary_ip, primary_mac)
fn primary_ip_mac() -> (String, String) {
    // 先读取所有接口的 MAC 地址（/sys/class/net/<iface>/address）
    let mut mac_map: std::collections::HashMap<String, String> = std::collections::HashMap::new();
    if let Ok(entries) = std::fs::read_dir("/sys/class/net") {
        for entry in entries.flatten() {
            let name = entry.file_name().to_string_lossy().to_string();
            if name == "lo" {
                continue;
            }
            let addr_path = entry.path().join("address");
            if let Ok(mac) = std::fs::read_to_string(&addr_path) {
                let mac = mac.trim().to_string();
                if !mac.is_empty() {
                    mac_map.insert(name, mac.to_uppercase());
                }
            }
        }
    }

    // 使用 getifaddrs 获取 IP，匹配第一个非回环 IPv4 地址
    let mut primary_ip = "127.0.0.1".to_string();
    let mut primary_mac = String::new();

    unsafe {
        let mut ifaddr: *mut libc::ifaddrs = std::ptr::null_mut();
        if libc::getifaddrs(&mut ifaddr) == 0 {
            let mut cur = ifaddr;
            while !cur.is_null() {
                let ifa = &*cur;
                let ifname_cstr = std::ffi::CStr::from_ptr(ifa.ifa_name);
                let ifname = ifname_cstr.to_string_lossy().to_string();
                if ifname == "lo" {
                    cur = ifa.ifa_next;
                    continue;
                }

                let sa = ifa.ifa_addr;
                if !sa.is_null() && (*sa).sa_family as i32 == libc::AF_INET {
                    let sin: &libc::sockaddr_in = &*(sa as *const libc::sockaddr_in);
                    let ip = std::net::Ipv4Addr::from(u32::from_be(sin.sin_addr.s_addr));
                    let ip_str = ip.to_string();
                    if ip_str != "127.0.0.1" {
                        // 选第一个非回环 IP 作为主 IP
                        primary_ip = ip_str;
                        primary_mac = mac_map.get(&ifname).cloned().unwrap_or_default();
                        break;
                    }
                }
                cur = ifa.ifa_next;
            }
            libc::freeifaddrs(ifaddr);
        }
    }

    (primary_ip, primary_mac)
}

fn disk_total_gb() -> u64 {
    // 所有本地文件系统容量之和（按文件系统去重）
    let (total, _) = disk_totals();
    (total / 1024.0 / 1024.0 / 1024.0) as u64
}

/// 采集指定进程 CPU/内存（基于 /proc/<pid>/stat 与 /proc/<pid>/status）
pub fn collect_process(pid: u32) -> Result<TaskMetrics, String> {
    let stat_path = format!("/proc/{}/stat", pid);
    let content = fs::read_to_string(&stat_path)
        .map_err(|_| format!("process {} not found", pid))?;

    // 解析 utime(14) stime(15)，注意 comm 可能含空格，从最后一个 ')' 后取
    let end = content.rfind(')').ok_or("bad stat format")?;
    let after = &content[end + 1..];
    let fields: Vec<&str> = after.split_whitespace().collect();
    // after 首字段是 state(3)，后续从 4 开始对应原第 4 字段
    let utime: u64 = fields.get(1).and_then(|s| s.parse().ok()).unwrap_or(0);
    let stime: u64 = fields.get(2).and_then(|s| s.parse().ok()).unwrap_or(0);

    let clock_ticks = unsafe { libc::sysconf(libc::_SC_CLK_TCK) }.max(100) as f64;

    // 读取两次算 CPU 百分比
    let t0 = std::time::Instant::now();
    let cpu_usage = {
        let (u1, s1) = (utime, stime);
        std::thread::sleep(std::time::Duration::from_millis(200));
        let content2 = fs::read_to_string(&stat_path)
            .map_err(|_| format!("process {} gone", pid))?;
        let end2 = content2.rfind(')').ok_or("bad stat format")?;
        let after2 = &content2[end2 + 1..];
        let f2: Vec<&str> = after2.split_whitespace().collect();
        let u2: u64 = f2.get(1).and_then(|s| s.parse().ok()).unwrap_or(0);
        let s2: u64 = f2.get(2).and_then(|s| s.parse().ok()).unwrap_or(0);
        let delta_ticks = (u2.saturating_sub(u1) + s2.saturating_sub(s1)) as f64;
        let delta_sec = t0.elapsed().as_secs_f64().max(0.001);
        let cores = crate::resource::cpu_cores() as f64;
        delta_ticks / clock_ticks / delta_sec / cores * 100.0
    };

    // 内存：/proc/<pid>/status VmRSS
    let mem_usage_mb = {
        let status_path = format!("/proc/{}/status", pid);
        let mut rss_kb = 0u64;
        if let Ok(scontent) = fs::read_to_string(&status_path) {
            for line in scontent.lines() {
                if let Some(rest) = line.strip_prefix("VmRSS:") {
                    rss_kb = rest.split_whitespace().next().and_then(|s| s.parse().ok()).unwrap_or(0);
                    break;
                }
            }
        }
        rss_kb as f64 / 1024.0
    };

    Ok(TaskMetrics {
        pid,
        cpu_usage: cpu_usage.clamp(0.0, 1000.0),
        mem_usage_mb,
        alive: true,
    })
}
