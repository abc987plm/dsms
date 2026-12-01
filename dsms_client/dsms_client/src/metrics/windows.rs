//! Windows 系统指标采集：Win32 API
//!
//! 采集方式：
//! - CPU 使用率：GetSystemTimes() 两次采样计算增量
//! - 内存使用率：GlobalMemoryStatusEx()
//! - 磁盘使用率：枚举固定磁盘盘符，累加各卷容量与空闲空间后整体测算
//! - 主机信息：GetComputerNameExW、GetNativeSystemInfo、GetAdaptersAddresses

use crate::protocol::{HostInfo, SystemMetrics, TaskMetrics};
use std::collections::HashSet;
use std::sync::Mutex;
use windows_sys::Win32::Foundation::{FALSE, FILETIME};
use windows_sys::Win32::System::SystemInformation::{
    ComputerNameDnsHostname, GetComputerNameExW, GetNativeSystemInfo,
    GlobalMemoryStatusEx, MEMORYSTATUSEX,
};
use windows_sys::Win32::System::Threading::GetSystemTimes;
use windows_sys::Win32::System::Registry::{
    RegCloseKey, RegOpenKeyExW, RegQueryValueExW, HKEY_LOCAL_MACHINE, KEY_READ,
};
use windows_sys::Win32::Storage::FileSystem::{
    GetDiskFreeSpaceExW, GetDriveTypeW, GetLogicalDriveStringsW,
    GetVolumeNameForVolumeMountPointW,
};
use windows_sys::Win32::System::WindowsProgramming::DRIVE_FIXED;
use windows_sys::Win32::NetworkManagement::IpHelper::{
    GetAdaptersAddresses, GAA_FLAG_SKIP_ANYCAST, GAA_FLAG_SKIP_MULTICAST,
    GAA_FLAG_SKIP_DNS_SERVER, GAA_FLAG_INCLUDE_PREFIX,
};
use windows_sys::Win32::Networking::WinSock::AF_UNSPEC;

/// Windows 系统指标采集器
pub struct WindowsMetricsCollector {
    last_idle: Mutex<u64>,
    last_kernel: Mutex<u64>,
    last_user: Mutex<u64>,
    total_mem: u64,
    cpu_cores: u32,
}

impl WindowsMetricsCollector {
    pub fn new() -> Self {
        let cpu_cores = crate::resource::cpu_cores();
        let total_mem = crate::resource::mem_total_bytes();

        Self {
            last_idle: Mutex::new(0),
            last_kernel: Mutex::new(0),
            last_user: Mutex::new(0),
            total_mem,
            cpu_cores,
        }
    }
}

/// 采集系统指标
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

/// 采集主机信息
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

/// 采集进程指标
pub fn collect_process(pid: u32) -> Result<TaskMetrics, String> {
    use windows_sys::Win32::System::Threading::{
        OpenProcess, GetProcessTimes, GetExitCodeProcess, PROCESS_QUERY_INFORMATION,
        PROCESS_VM_READ,
    };
    use windows_sys::Win32::System::ProcessStatus::{
        GetProcessMemoryInfo, PROCESS_MEMORY_COUNTERS,
    };
    use windows_sys::Win32::Foundation::STILL_ACTIVE;

    let h = unsafe {
        OpenProcess(
            PROCESS_QUERY_INFORMATION | PROCESS_VM_READ,
            FALSE,
            pid,
        )
    };

    if h.is_null() {
        return Err(format!("process {} not found", pid));
    }

    // 检查进程是否存活
    let mut exit_code: u32 = 0;
    let alive = unsafe {
        GetExitCodeProcess(h, &mut exit_code) != FALSE && exit_code == STILL_ACTIVE as u32
    };

    if !alive {
        unsafe { windows_sys::Win32::Foundation::CloseHandle(h); }
        return Ok(TaskMetrics {
            pid,
            cpu_usage: 0.0,
            mem_usage_mb: 0.0,
            alive: false,
        });
    }

    let mut cpu_usage = 0.0f64;

    // 读取两次 CPU 时间计算百分比
    unsafe {
        let mut create_time: FILETIME = std::mem::zeroed();
        let mut exit_time: FILETIME = std::mem::zeroed();
        let mut kernel_time: FILETIME = std::mem::zeroed();
        let mut user_time: FILETIME = std::mem::zeroed();

        if GetProcessTimes(h, &mut create_time, &mut exit_time, &mut kernel_time, &mut user_time) != FALSE {
            let t0 = filetime_to_u64(&kernel_time) + filetime_to_u64(&user_time);
            std::thread::sleep(std::time::Duration::from_millis(200));

            let mut kernel_time2: FILETIME = std::mem::zeroed();
            let mut user_time2: FILETIME = std::mem::zeroed();
            if GetProcessTimes(h, &mut create_time, &mut exit_time, &mut kernel_time2, &mut user_time2) != FALSE {
                let t1 = filetime_to_u64(&kernel_time2) + filetime_to_u64(&user_time2);
                let delta = (t1 as f64) - (t0 as f64);
                // 100ns 单位 → 秒
                let delta_sec = delta / 10_000_000.0;
                let cores = crate::resource::cpu_cores() as f64;
                cpu_usage = (delta_sec / 0.2 / cores) * 100.0;
            }
        }
    }

    // 内存
    let mut mem_usage_mb = 0.0f64;
    unsafe {
        let mut mem_counters: PROCESS_MEMORY_COUNTERS = std::mem::zeroed();
        if GetProcessMemoryInfo(
            h,
            &mut mem_counters as *mut _ as *mut _,
            std::mem::size_of::<PROCESS_MEMORY_COUNTERS>() as u32,
        ) != FALSE
        {
            mem_usage_mb = mem_counters.WorkingSetSize as f64 / 1024.0 / 1024.0;
        }
    }

    unsafe { windows_sys::Win32::Foundation::CloseHandle(h); }

    Ok(TaskMetrics {
        pid,
        cpu_usage: cpu_usage.clamp(0.0, 1000.0),
        mem_usage_mb,
        alive: true,
    })
}

/// FILETIME（两个 u32 半字）→ u64（100ns 单位）
fn filetime_to_u64(ft: &FILETIME) -> u64 {
    ((ft.dwHighDateTime as u64) << 32) | ft.dwLowDateTime as u64
}

// ─── 内部辅助函数 ───

fn cpu_usage_percent() -> Result<f64, String> {
    unsafe {
        let mut idle: FILETIME = std::mem::zeroed();
        let mut kernel: FILETIME = std::mem::zeroed();
        let mut user: FILETIME = std::mem::zeroed();

        if GetSystemTimes(&mut idle, &mut kernel, &mut user) == FALSE {
            return Err("GetSystemTimes failed".to_string());
        }

        let idle0 = filetime_to_u64(&idle);
        let total0 = filetime_to_u64(&kernel) + filetime_to_u64(&user) + idle0;

        std::thread::sleep(std::time::Duration::from_millis(200));

        let mut idle1: FILETIME = std::mem::zeroed();
        let mut kernel1: FILETIME = std::mem::zeroed();
        let mut user1: FILETIME = std::mem::zeroed();

        if GetSystemTimes(&mut idle1, &mut kernel1, &mut user1) == FALSE {
            return Err("GetSystemTimes (2nd) failed".to_string());
        }

        let idle_1 = filetime_to_u64(&idle1);
        let total1 = filetime_to_u64(&kernel1) + filetime_to_u64(&user1) + idle_1;
        let dt = total1.saturating_sub(total0);
        let di = idle_1.saturating_sub(idle0);

        if dt == 0 {
            return Ok(0.0);
        }

        let usage = (1.0 - di as f64 / dt as f64) * 100.0;
        Ok(usage.clamp(0.0, 100.0))
    }
}

fn memory_usage_percent() -> Result<f64, String> {
    unsafe {
        let mut mem: MEMORYSTATUSEX = std::mem::zeroed();
        mem.dwLength = std::mem::size_of::<MEMORYSTATUSEX>() as u32;

        if GlobalMemoryStatusEx(&mut mem) == FALSE {
            return Err("GlobalMemoryStatusEx failed".to_string());
        }

        let total = mem.ullTotalPhys;
        if total == 0 {
            return Ok(0.0);
        }
        let avail = mem.ullAvailPhys;
        let usage = (1.0 - avail as f64 / total as f64) * 100.0;
        Ok(usage.clamp(0.0, 100.0))
    }
}

/// 汇总所有本地固定磁盘容量：返回 (总容量, 总空闲)
///
/// 枚举盘符 → 仅保留固定磁盘（排除网络盘/光驱/移动盘/内存盘）→
/// 按卷 GUID 去重（同一卷可能既有盘符又挂在某个目录下）→ 累加容量。
fn disk_totals() -> (u64, u64) {
    let mut total = 0u64;
    let mut free = 0u64;

    unsafe {
        let len = GetLogicalDriveStringsW(0, std::ptr::null_mut());
        if len == 0 {
            return (0, 0);
        }

        let mut buf: Vec<u16> = vec![0u16; len as usize + 1];
        let copied = GetLogicalDriveStringsW(buf.len() as u32, buf.as_mut_ptr());
        if copied == 0 {
            return (0, 0);
        }

        let mut seen: HashSet<String> = HashSet::new();
        let end_all = (copied as usize).min(buf.len());
        let mut start = 0usize;

        // 多字符串以 '\0' 分隔，形如 "C:\\\0D:\\\0\0"
        while start < end_all {
            let end = match buf[start..end_all].iter().position(|&c| c == 0) {
                Some(p) => start + p,
                None => end_all,
            };
            let root = &buf[start..end];
            start = end + 1;
            if root.is_empty() {
                continue;
            }

            let mut root_wide: Vec<u16> = root.to_vec();
            root_wide.push(0);

            // 仅统计固定磁盘
            if GetDriveTypeW(root_wide.as_ptr()) != DRIVE_FIXED {
                continue;
            }

            // 按卷 GUID 去重（取不到卷名时不做去重）
            let mut vol = [0u16; 64];
            if GetVolumeNameForVolumeMountPointW(
                root_wide.as_ptr(),
                vol.as_mut_ptr(),
                vol.len() as u32,
            ) != 0
            {
                let vlen = vol.iter().position(|&c| c == 0).unwrap_or(vol.len());
                let guid = String::from_utf16_lossy(&vol[..vlen]);
                if !seen.insert(guid) {
                    continue;
                }
            }

            let mut avail: u64 = 0;
            let mut total_bytes: u64 = 0;
            let mut total_free: u64 = 0;
            if GetDiskFreeSpaceExW(
                root_wide.as_ptr(),
                &mut avail,
                &mut total_bytes,
                &mut total_free,
            ) == 0
            {
                // 单个卷失败不影响整体统计
                continue;
            }
            if total_bytes == 0 {
                continue;
            }
            total += total_bytes;
            free += total_free;
        }
    }

    (total, free)
}

/// 整体磁盘使用率：所有固定磁盘已用空间之和 / 容量之和
fn disk_usage_percent() -> Result<f64, String> {
    let (total, free) = disk_totals();
    if total == 0 {
        return Ok(0.0);
    }
    let usage = (1.0 - free as f64 / total as f64) * 100.0;
    Ok(usage.clamp(0.0, 100.0))
}

fn disk_total_gb() -> u64 {
    // 所有固定磁盘容量之和
    disk_totals().0 / 1024 / 1024 / 1024
}

fn hostname() -> String {
    let mut buf = [0u16; 256];
    let mut len: u32 = buf.len() as u32;

    unsafe {
        if GetComputerNameExW(
            ComputerNameDnsHostname,
            buf.as_mut_ptr(),
            &mut len,
        ) != FALSE
        {
            return String::from_utf16_lossy(&buf[..len as usize]);
        }
    }

    // Fallback: env var
    std::env::var("COMPUTERNAME").unwrap_or_else(|_| "unknown".to_string())
}

fn os_info() -> String {
    // 从注册表读取 Windows 版本信息
    let key_path: Vec<u16> = "SOFTWARE\\Microsoft\\Windows NT\\CurrentVersion"
        .encode_utf16()
        .chain(std::iter::once(0))
        .collect();

    let val_name: Vec<u16> = "ProductName"
        .encode_utf16()
        .chain(std::iter::once(0))
        .collect();

    unsafe {
        let mut key: windows_sys::Win32::Foundation::HANDLE = std::ptr::null_mut();
        if RegOpenKeyExW(
            HKEY_LOCAL_MACHINE,
            key_path.as_ptr(),
            0,
            KEY_READ,
            &mut key,
        ) == 0
        {
            let mut buf = [0u16; 256];
            let mut bufsz: u32 = (buf.len() * 2) as u32;
            let mut ty: u32 = 0;
            if RegQueryValueExW(
                key,
                val_name.as_ptr(),
                std::ptr::null_mut(),
                &mut ty,
                buf.as_mut_ptr() as *mut u8,
                &mut bufsz,
            ) == 0
            {
                RegCloseKey(key);
                let len = bufsz as usize / 2;
                if len > 0 && len < buf.len() {
                    return String::from_utf16_lossy(&buf[..len]);
                }
            }
            RegCloseKey(key);
        }
    }

    "Windows".to_string()
}

fn arch() -> String {
    unsafe {
        let mut info: windows_sys::Win32::System::SystemInformation::SYSTEM_INFO =
            std::mem::zeroed();
        GetNativeSystemInfo(&mut info);
        match info.Anonymous.Anonymous.wProcessorArchitecture {
            windows_sys::Win32::System::SystemInformation::PROCESSOR_ARCHITECTURE_AMD64 => "x86_64".to_string(),
            windows_sys::Win32::System::SystemInformation::PROCESSOR_ARCHITECTURE_ARM64 => "aarch64".to_string(),
            windows_sys::Win32::System::SystemInformation::PROCESSOR_ARCHITECTURE_INTEL => "x86".to_string(),
            _ => "unknown".to_string(),
        }
    }
}

fn primary_ip_mac() -> (String, String) {
    // 获取第一个非回环网络适配器的 IP 和 MAC
    let mut ip = "127.0.0.1".to_string();
    let mut mac = String::new();

    unsafe {
        let mut buf_len: u32 = 0;
        // 先获取所需缓冲区大小
        GetAdaptersAddresses(
            AF_UNSPEC as u32,
            GAA_FLAG_SKIP_ANYCAST
                | GAA_FLAG_SKIP_MULTICAST
                | GAA_FLAG_SKIP_DNS_SERVER
                | GAA_FLAG_INCLUDE_PREFIX,
            std::ptr::null(),
            std::ptr::null_mut(),
            &mut buf_len,
        );

        if buf_len == 0 {
            return (ip, mac);
        }

        let mut buf: Vec<u8> = vec![0u8; buf_len as usize];
        let ret = GetAdaptersAddresses(
            AF_UNSPEC as u32,
            GAA_FLAG_SKIP_ANYCAST
                | GAA_FLAG_SKIP_MULTICAST
                | GAA_FLAG_SKIP_DNS_SERVER
                | GAA_FLAG_INCLUDE_PREFIX,
            std::ptr::null(),
            buf.as_mut_ptr() as *mut _,
            &mut buf_len,
        );

        if ret != 0 {
            return (ip, mac);
        }

        let mut adapter = buf.as_ptr() as *const windows_sys::Win32::NetworkManagement::IpHelper::IP_ADAPTER_ADDRESSES_LH;

        while !adapter.is_null() {
            let a = &*adapter;

            // 跳过回环
            if a.IfType == 24 {
                // IF_TYPE_SOFTWARE_LOOPBACK
                adapter = a.Next;
                continue;
            }

            // 获取 MAC 地址
            if a.PhysicalAddressLength > 0 {
                let addr_bytes = std::slice::from_raw_parts(
                    a.PhysicalAddress.as_ptr(),
                    a.PhysicalAddressLength as usize,
                );
                mac = addr_bytes
                    .iter()
                    .map(|b| format!("{:02X}", b))
                    .collect::<Vec<_>>()
                    .join(":");
                if !mac.is_empty() {
                    // 同时获取第一个 unicast IP
                    let mut ua = a.FirstUnicastAddress;
                    while !ua.is_null() {
                        let sockaddr = (*ua).Address.lpSockaddr;
                        let sa_family = (*sockaddr).sa_family as i32;
                        if sa_family == 2 {
                            // AF_INET
                            let sin = sockaddr as *const windows_sys::Win32::Networking::WinSock::SOCKADDR_IN;
                            let addr = (*sin).sin_addr.S_un.S_addr;
                            let octets = [
                                (addr & 0xFF) as u8,
                                ((addr >> 8) & 0xFF) as u8,
                                ((addr >> 16) & 0xFF) as u8,
                                ((addr >> 24) & 0xFF) as u8,
                            ];
                            let ip_str = format!("{}.{}.{}.{}", octets[0], octets[1], octets[2], octets[3]);
                            if ip_str != "127.0.0.1" {
                                ip = ip_str;
                                break;
                            }
                        }
                        ua = (*ua).Next;
                    }
                    break;
                }
            }
            adapter = a.Next;
        }
    }

    (ip, mac)
}