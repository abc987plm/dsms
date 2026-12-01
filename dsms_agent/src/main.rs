use std::env;
use std::fs;
use std::io::Write;
use std::path::Path;
use std::process::{Command, Stdio};
use std::sync::{Arc, atomic::{AtomicBool, Ordering}};
use std::thread;
use std::time::{Duration, Instant};

const VERSION: &str = "1.0.0";
const CYCLE_SECS: u64 = 30;
const BLOCK_SIZE: usize = 64 * 1024 * 1024; // 64 MB
const PAGE_SIZE: usize = 4 * 1024; // 4 KB
const TICK_MS: u64 = 100; // CPU control granularity
const DISK_CYCLE_SECS: u64 = 60; // 磁盘调整步长间隔
const DISK_STEP_BYTES: u64 = 1024 * 1024 * 1024; // 每步最大调整量 1 GB
const DISK_TEMP_FILE: &str = ".agent.temp"; // 磁盘占用文件名
const GB_F64: f64 = 1024.0 * 1024.0 * 1024.0;

// ---------------------------------------------------------------------------
// Platform-specific system info
// ---------------------------------------------------------------------------

// 系统信息获取结构体
struct SysInfo {
    #[cfg(target_os = "windows")]
    last_idle: u64,
    #[cfg(target_os = "windows")]
    last_kernel: u64,
    #[cfg(target_os = "windows")]
    last_user: u64,

    #[cfg(target_os = "linux")]
    last_cpu_times: Option<CpuTimes>,

    num_cpus: usize,
}
// Linux 系统信息获取结构体
#[cfg(target_os = "linux")]
struct CpuTimes {
    user: u64,
    nice: u64,
    system: u64,
    idle: u64,
    iowait: u64,
    irq: u64,
    softirq: u64,
}

#[cfg(target_os = "linux")]
impl CpuTimes {
    fn total(&self) -> u64 {
        self.user + self.nice + self.system + self.idle + self.iowait + self.irq + self.softirq
    }
    fn idle_total(&self) -> u64 {
        self.idle + self.iowait
    }
}

impl SysInfo {
    fn new() -> Self {
        let num_cpus = get_num_cpus();
        let mut info = SysInfo {
            #[cfg(target_os = "windows")]
            last_idle: 0,
            #[cfg(target_os = "windows")]
            last_kernel: 0,
            #[cfg(target_os = "windows")]
            last_user: 0,
            #[cfg(target_os = "linux")]
            last_cpu_times: None,
            num_cpus,
        };
        info.refresh();
        info
    }

    fn refresh(&mut self) {
        #[cfg(target_os = "windows")]
        {
            let (idle, kernel, user) = get_system_times_windows();
            self.last_idle = idle;
            self.last_kernel = kernel;
            self.last_user = user;
        }
        // 刷新 Linux 平台的 CPU 时间信息
        #[cfg(target_os = "linux")]
        {
            self.last_cpu_times = get_cpu_times_linux();
        }
    }

    fn total_memory_bytes(&self) -> u64 {
        #[cfg(target_os = "windows")]
        { get_total_memory_windows() }
        #[cfg(target_os = "linux")]
        { get_total_memory_linux() }
        #[cfg(not(any(target_os = "windows", target_os = "linux")))]
        { 0 }
    }

    fn used_memory_bytes(&self) -> u64 {
        #[cfg(target_os = "windows")]
        { get_used_memory_windows() }
        #[cfg(target_os = "linux")]
        { get_used_memory_linux() }
        #[cfg(not(any(target_os = "windows", target_os = "linux")))]
        { 0 }
    }

    /// Current overall CPU usage percentage (0-100).
    /// Must call refresh() twice with a delay to get a meaningful value.
    #[allow(dead_code)]
    fn cpu_usage_percent(&mut self) -> f64 {
        #[cfg(target_os = "windows")]
        {
            let (idle, kernel, user) = get_system_times_windows();
            let idle_delta = idle.saturating_sub(self.last_idle);
            let kernel_delta = kernel.saturating_sub(self.last_kernel);
            let user_delta = user.saturating_sub(self.last_user);
            // GetSystemTimes returns idle time, kernel time, user time.
            // Total time = idle + kernel + user
            let total = idle_delta + kernel_delta + user_delta;
            self.last_idle = idle;
            self.last_kernel = kernel;
            self.last_user = user;
            if total == 0 {
                0.0
            } else {
                (1.0 - idle_delta as f64 / total as f64) * 100.0
            }
        }
        #[cfg(target_os = "linux")]
        {
            let current = match get_cpu_times_linux() {
                Some(t) => t,
                None => return 0.0,
            };
            let prev = match &self.last_cpu_times {
                Some(t) => t,
                None => {
                    self.last_cpu_times = Some(current);
                    return 0.0;
                }
            };
            let total_delta = current.total().saturating_sub(prev.total());
            let idle_delta = current.idle_total().saturating_sub(prev.idle_total());
            self.last_cpu_times = Some(current);
            if total_delta == 0 {
                0.0
            } else {
                (1.0 - idle_delta as f64 / total_delta as f64) * 100.0
            }
        }
        #[cfg(not(any(target_os = "windows", target_os = "linux")))]
        { 0.0 }
    }

    fn num_cpus(&self) -> usize {
        self.num_cpus
    }
}

fn get_num_cpus() -> usize {
    std::thread::available_parallelism()
        .map(|n| n.get())
        .unwrap_or(1)
}

// ---- Windows FFI ----

#[cfg(target_os = "windows")]
#[repr(C)]
struct MemoryStatusEx {
    dw_length: u32,
    dw_memory_load: u32,
    ull_total_phys: u64,
    ull_avail_phys: u64,
    ull_total_page_file: u64,
    ull_avail_page_file: u64,
    ull_total_virtual: u64,
    ull_avail_virtual: u64,
    ull_avail_extended_virtual: u64,
}

#[cfg(target_os = "windows")]
#[link(name = "kernel32")]
extern "system" {
    fn GlobalMemoryStatusEx(lpbuffer: *mut MemoryStatusEx) -> i32;
    fn GetSystemTimes(
        lp_idle_time: *mut u64,
        lp_kernel_time: *mut u64,
        lp_user_time: *mut u64,
    ) -> i32;
}

#[cfg(target_os = "windows")]
fn get_total_memory_windows() -> u64 {
    let mut status = MemoryStatusEx {
        dw_length: std::mem::size_of::<MemoryStatusEx>() as u32,
        dw_memory_load: 0,
        ull_total_phys: 0,
        ull_avail_phys: 0,
        ull_total_page_file: 0,
        ull_avail_page_file: 0,
        ull_total_virtual: 0,
        ull_avail_virtual: 0,
        ull_avail_extended_virtual: 0,
    };
    unsafe {
        if GlobalMemoryStatusEx(&mut status) != 0 {
            status.ull_total_phys
        } else {
            0
        }
    }
}

#[cfg(target_os = "windows")]
fn get_used_memory_windows() -> u64 {
    let mut status = MemoryStatusEx {
        dw_length: std::mem::size_of::<MemoryStatusEx>() as u32,
        dw_memory_load: 0,
        ull_total_phys: 0,
        ull_avail_phys: 0,
        ull_total_page_file: 0,
        ull_avail_page_file: 0,
        ull_total_virtual: 0,
        ull_avail_virtual: 0,
        ull_avail_extended_virtual: 0,
    };
    unsafe {
        if GlobalMemoryStatusEx(&mut status) != 0 {
            status.ull_total_phys - status.ull_avail_phys
        } else {
            0
        }
    }
}

#[cfg(target_os = "windows")]
fn get_system_times_windows() -> (u64, u64, u64) {
    let mut idle = 0u64;
    let mut kernel = 0u64;
    let mut user = 0u64;
    unsafe {
        if GetSystemTimes(&mut idle, &mut kernel, &mut user) != 0 {
            // FILETIME is in 100-nanosecond intervals, stored as u64
            (idle, kernel, user)
        } else {
            (0, 0, 0)
        }
    }
}

// ---- Linux /proc ----
#[cfg(target_os = "linux")]
fn get_total_memory_linux() -> u64 {
    let content = match std::fs::read_to_string("/proc/meminfo") {
        Ok(c) => c,
        Err(_) => return 0,
    };
    for line in content.lines() {
        if line.starts_with("MemTotal:") {
            let parts: Vec<&str> = line.split_whitespace().collect();
            if parts.len() >= 2 {
                if let Ok(kb) = parts[1].parse::<u64>() {
                    return kb * 1024;
                }
            }
        }
    }
    0
}

#[cfg(target_os = "linux")]
fn get_used_memory_linux() -> u64 {
    let content = match std::fs::read_to_string("/proc/meminfo") {
        Ok(c) => c,
        Err(_) => return 0,
    };
    let mut total = 0u64;
    let mut available = 0u64;
    for line in content.lines() {
        if line.starts_with("MemTotal:") {
            let parts: Vec<&str> = line.split_whitespace().collect();
            if parts.len() >= 2 {
                total = parts[1].parse::<u64>().unwrap_or(0) * 1024;
            }
        } else if line.starts_with("MemAvailable:") {
            let parts: Vec<&str> = line.split_whitespace().collect();
            if parts.len() >= 2 {
                available = parts[1].parse::<u64>().unwrap_or(0) * 1024;
            }
        }
    }
    total.saturating_sub(available)
}

#[cfg(target_os = "linux")]
fn get_cpu_times_linux() -> Option<CpuTimes> {
    let content = std::fs::read_to_string("/proc/stat").ok()?;
    for line in content.lines() {
        if line.starts_with("cpu ") {
            let parts: Vec<&str> = line.split_whitespace().collect();
            if parts.len() >= 8 {
                return Some(CpuTimes {
                    user: parts[1].parse().unwrap_or(0),
                    nice: parts[2].parse().unwrap_or(0),
                    system: parts[3].parse().unwrap_or(0),
                    idle: parts[4].parse().unwrap_or(0),
                    iowait: parts[5].parse().unwrap_or(0),
                    irq: parts[6].parse().unwrap_or(0),
                    softirq: parts[7].parse().unwrap_or(0),
                });
            }
        }
    }
    None
}

// ---------------------------------------------------------------------------
// Configuration
// ---------------------------------------------------------------------------

// 配置结构体
struct Config {
    cpu_min: Option<f64>,
    cpu_max: Option<f64>,
    mem_target: Option<f64>,
    disk_min: Option<f64>,
    disk_max: Option<f64>,
}

impl Config {
    fn from_env() -> Self {
        let cpu = env::var("DSMS_CPU").ok().and_then(|v| parse_percent_range(&v));
        let mem = env::var("DSMS_MEM").ok().and_then(|v| v.parse::<f64>().ok());
        let disk_raw = env::var("DSMS_DISK").ok();
        let disk = disk_raw.as_deref().and_then(parse_percent_range);
        if disk_raw.is_some() && disk.is_none() {
            println!("[DISK] warning: invalid DSMS_DISK value {:?} (expected e.g. 50,60), disk filling disabled",
                     disk_raw.unwrap_or_default());
        }
        Config {
            cpu_min: cpu.map(|(min, _)| min),
            cpu_max: cpu.map(|(_, max)| max),
            mem_target: mem,
            disk_min: disk.map(|(min, _)| min),
            disk_max: disk.map(|(_, max)| max),
        }
    }

    fn has_work(&self) -> bool {
        self.cpu_min.is_some() || self.mem_target.is_some() || self.disk_min.is_some()
    }

    fn disk_range(&self) -> Option<(f64, f64)> {
        match (self.disk_min, self.disk_max) {
            (Some(min), Some(max)) => Some((min, max)),
            _ => None,
        }
    }
}

fn parse_percent_range(s: &str) -> Option<(f64, f64)> {
    let parts: Vec<&str> = s.split(',').collect();
    if parts.len() != 2 {
        return None;
    }
    let min = parts[0].trim().parse::<f64>().ok()?;
    let max = parts[1].trim().parse::<f64>().ok()?;
    if min < 0.0 || max > 100.0 || min > max {
        return None;
    }
    Some((min, max))
}

// ---------------------------------------------------------------------------
// Simple PRNG (Xorshift64)
// ---------------------------------------------------------------------------

struct Xorshift64 {
    state: u64,
}

impl Xorshift64 {
    fn new() -> Self {
        // Seed from current time
        let dur = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .unwrap_or_default();
        let seed = dur.as_nanos() as u64 ^ 0xdeadbeef12345678;
        Xorshift64 { state: if seed == 0 { 1 } else { seed } }
    }

    fn next_u64(&mut self) -> u64 {
        let mut x = self.state;
        x ^= x << 13;
        x ^= x >> 7;
        x ^= x << 17;
        self.state = x;
        x
    }

    fn gen_range(&mut self, min: f64, max: f64) -> f64 {
        let r = (self.next_u64() as f64) / (u64::MAX as f64);
        min + r * (max - min)
    }
}

// ---------------------------------------------------------------------------
// CPU burner
// ---------------------------------------------------------------------------

struct CpuBurner {
    running: Arc<AtomicBool>,
    target_usage: Arc<std::sync::Mutex<f64>>,
    #[allow(dead_code)]
    handles: Vec<thread::JoinHandle<()>>,
}

impl CpuBurner {
    fn new(num_cores: usize) -> Self {
        let running = Arc::new(AtomicBool::new(false));
        let target_usage = Arc::new(std::sync::Mutex::new(0.0f64));
        let mut handles = Vec::with_capacity(num_cores);

        for _ in 0..num_cores {
            let r = Arc::clone(&running);
            let t = Arc::clone(&target_usage);
            let h = thread::spawn(move || cpu_worker(r, t));
            handles.push(h);
        }

        CpuBurner { running, target_usage, handles }
    }

    fn set_target(&self, percent: f64) {
        if let Ok(mut t) = self.target_usage.lock() {
            *t = percent.clamp(0.0, 100.0);
        }
    }

    // 启动 CPU 热烧器
    fn start(&self) {
        self.running.store(true, Ordering::SeqCst);
    }

    // 停止 CPU 热烧器
    fn stop(&self) {
        self.running.store(false, Ordering::SeqCst);
    }
}

// CPU 热烧器工作线程
fn cpu_worker(running: Arc<AtomicBool>, target: Arc<std::sync::Mutex<f64>>) {
    let tick = Duration::from_millis(TICK_MS);
    loop {
        if !running.load(Ordering::SeqCst) {
            thread::sleep(Duration::from_millis(50));
            continue;
        }
        let pct = {
            target.lock().map(|t| *t).unwrap_or(0.0)
        };
        // Each worker runs on one core. Total usage% = duty_cycle * 100.
        // See derivation in comments above.
        // 计算 CPU 占用时间
        // 计算空闲时间
        let duty = (pct / 100.0).clamp(0.0, 1.0);
        let busy_ns = (tick.as_nanos() as f64 * duty) as u64;
        let sleep_ns = tick.as_nanos() as u64 - busy_ns;

        // 占用 CPU 时间
        let start = Instant::now();
        let busy = Duration::from_nanos(busy_ns);
        while start.elapsed() < busy {
            std::hint::black_box(0u64);
        }

        // 空闲时间
        if sleep_ns > 0 {
            thread::sleep(Duration::from_nanos(sleep_ns));
        }
    }
}

// ---------------------------------------------------------------------------
// Memory allocator
// ---------------------------------------------------------------------------

// 内存分配器结构体
struct MemAllocator {
    blocks: Vec<Vec<u8>>,
    target_bytes: u64,
}

// 内存分配器实现
impl MemAllocator {
    fn new() -> Self {
        MemAllocator {
            blocks: Vec::new(),
            target_bytes: 0,
        }
    }

    // 获取当前已分配的内存大小
    fn allocated_bytes(&self) -> usize {
        self.blocks.len() * BLOCK_SIZE
    }

    // 调整内存分配目标
    fn adjust_to(&mut self, target_bytes: u64) -> i64 {
        let target_blocks = if target_bytes == 0 {
            0
        } else {
            (target_bytes as usize + BLOCK_SIZE - 1) / BLOCK_SIZE
        };
        let current_blocks = self.blocks.len();
        self.target_bytes = target_bytes;

        // 如果目标内存大小大于当前已分配的内存大小
        if target_blocks > current_blocks {
            let to_add = target_blocks - current_blocks;
            for _ in 0..to_add {
                let mut block = vec![0u8; BLOCK_SIZE];
                let mut offset = 0;
                while offset < BLOCK_SIZE {
                    block[offset] = 1;
                    offset += PAGE_SIZE;
                }
                self.blocks.push(block);
            }
            (to_add * BLOCK_SIZE) as i64
        } else if target_blocks < current_blocks {
            let to_remove = current_blocks - target_blocks;
            for _ in 0..to_remove {
                self.blocks.pop();
            }
            -((to_remove * BLOCK_SIZE) as i64)
        } else {
            0
        }
    }

    // 清空内存分配器
    fn clear(&mut self) {
        self.blocks.clear();
        self.target_bytes = 0;
    }
}

// ---------------------------------------------------------------------------
// Disk filler (V1.1.0)
// ---------------------------------------------------------------------------

// 磁盘分区信息
struct Partition {
    mount: String,
    total: u64,
    free: u64,
}

impl Partition {
    fn used(&self) -> u64 {
        self.total.saturating_sub(self.free)
    }
}

// 磁盘占用文件本步调整动作（纯计算，便于测试）
#[derive(Debug, PartialEq)]
enum DiskAction {
    None,
    Grow(u64),   // 占用文件增长到该大小（字节）
    Shrink(u64), // 占用文件缩小到该大小（字节）
    RemoveFile,  // 删除占用文件
}

// 根据分区总量、已用量（含占用文件）、当前占用文件大小和目标区间，计算本步动作。
// 增长锚定区间中点（如 50~60% 锚定 55%），每步调整量不超过 DISK_STEP_BYTES，
// 保证小分区也不会一步越过区间上限。
fn plan_disk_action(total: u64, used: u64, file_size: u64, lo: f64, hi: f64) -> DiskAction {
    if total == 0 {
        return DiskAction::None;
    }
    let usage = used as f64 / total as f64 * 100.0;
    // 使用率在区间内（含原本就超过下限的情况）：无需任何操作
    if usage >= lo && usage <= hi {
        return DiskAction::None;
    }
    let anchor = (lo + hi) / 2.0;
    let anchor_bytes = (total as f64 * anchor / 100.0) as u64;
    // 假设删除我们的占用文件后的基础用量
    let base_used = used.saturating_sub(file_size);
    let desired = anchor_bytes.saturating_sub(base_used);

    if usage < lo {
        // 需要填充
        let delta = desired.saturating_sub(file_size);
        if delta == 0 {
            return DiskAction::None;
        }
        DiskAction::Grow(file_size + delta.min(DISK_STEP_BYTES))
    } else {
        // 使用率超过上限：只能下调自己的占用文件；若无占用文件则无能为力
        if file_size == 0 {
            return DiskAction::None;
        }
        let delta = file_size.saturating_sub(desired);
        if delta == 0 {
            return DiskAction::None;
        }
        let new_size = file_size - delta.min(DISK_STEP_BYTES);
        if new_size == 0 {
            DiskAction::RemoveFile
        } else {
            DiskAction::Shrink(new_size)
        }
    }
}

// ---- Linux 分区扫描 ----

// 仅处理真实磁盘文件系统（排除 tmpfs/overlay/proc/sysfs 等伪文件系统）
#[cfg(target_os = "linux")]
const REAL_FS_TYPES: &[&str] = &[
    "ext2", "ext3", "ext4", "xfs", "btrfs", "zfs", "f2fs", "jfs", "reiserfs",
    "ntfs", "ntfs3", "exfat", "vfat", "fuseblk",
];

// 排除 /boot、/efi 等系统目录挂载点
#[cfg(target_os = "linux")]
fn is_system_mount(mount: &str) -> bool {
    mount == "/boot" || mount.starts_with("/boot/")
        || mount == "/efi" || mount.starts_with("/efi/")
}

// /proc/mounts 中的挂载点使用八进制转义（如 \040 表示空格）
#[cfg(target_os = "linux")]
fn unescape_mount(s: &str) -> String {
    let bytes = s.as_bytes();
    let mut out = Vec::with_capacity(bytes.len());
    let mut i = 0;
    while i < bytes.len() {
        if bytes[i] == b'\\'
            && i + 4 <= bytes.len()
            && bytes[i + 1].is_ascii_digit()
            && bytes[i + 2].is_ascii_digit()
            && bytes[i + 3].is_ascii_digit()
        {
            if let Ok(v) = u8::from_str_radix(&s[i + 1..i + 4], 8) {
                out.push(v);
                i += 4;
                continue;
            }
        }
        out.push(bytes[i]);
        i += 1;
    }
    String::from_utf8_lossy(&out).into_owned()
}

#[cfg(target_os = "linux")]
#[repr(C)]
struct StatVfs {
    f_bsize: usize,
    f_frsize: usize,
    f_blocks: u64,
    f_bfree: u64,
    f_bavail: u64,
    f_files: u64,
    f_ffree: u64,
    f_favail: u64,
    f_fsid: usize,
    f_flag: usize,
    f_namemax: usize,
    __spare: [u32; 6],
}

#[cfg(target_os = "linux")]
#[link(name = "c")]
extern "C" {
    fn statvfs(path: *const std::os::raw::c_char, buf: *mut StatVfs) -> i32;
}

#[cfg(target_os = "linux")]
fn statvfs_partition(mount: &str) -> Option<Partition> {
    use std::ffi::CString;
    let c_path = CString::new(mount).ok()?;
    let mut st: StatVfs = unsafe { std::mem::zeroed() };
    if unsafe { statvfs(c_path.as_ptr(), &mut st) } != 0 {
        return None;
    }
    let frsize = if st.f_frsize > 0 { st.f_frsize as u64 } else { st.f_bsize as u64 };
    let total = st.f_blocks.saturating_mul(frsize);
    let free = st.f_bfree.saturating_mul(frsize);
    if total == 0 {
        return None;
    }
    Some(Partition { mount: mount.to_string(), total, free })
}

#[cfg(target_os = "linux")]
fn scan_partitions() -> Vec<Partition> {
    let content = match fs::read_to_string("/proc/mounts") {
        Ok(c) => c,
        Err(_) => return Vec::new(),
    };
    let mut seen_devices: Vec<String> = Vec::new();
    let mut result = Vec::new();
    for line in content.lines() {
        let mut fields = line.split_whitespace();
        let (dev, mnt, fstype, opts) =
            match (fields.next(), fields.next(), fields.next(), fields.next()) {
                (Some(d), Some(m), Some(t), Some(o)) => (d, m, t, o),
                _ => continue,
            };
        if !REAL_FS_TYPES.contains(&fstype) {
            continue;
        }
        let mount = unescape_mount(mnt);
        if is_system_mount(&mount) {
            continue;
        }
        // 排除只读挂载
        if opts.split(',').any(|o| o == "ro") {
            continue;
        }
        // 同一设备的重复挂载（bind mount / btrfs 子卷）只处理第一个
        if seen_devices.iter().any(|d| d == dev) {
            continue;
        }
        seen_devices.push(dev.to_string());
        if let Some(p) = statvfs_partition(&mount) {
            result.push(p);
        }
    }
    result
}

// ---- Windows 分区扫描 ----

#[cfg(target_os = "windows")]
#[link(name = "kernel32")]
extern "system" {
    fn GetLogicalDrives() -> u32;
    fn GetDriveTypeW(lp_root_path_name: *const u16) -> u32;
    fn GetDiskFreeSpaceExW(
        lp_directory_name: *const u16,
        lp_free_bytes_available_to_caller: *mut u64,
        lp_total_number_of_bytes: *mut u64,
        lp_total_number_of_free_bytes: *mut u64,
    ) -> i32;
}

#[cfg(target_os = "windows")]
fn scan_partitions() -> Vec<Partition> {
    const DRIVE_FIXED: u32 = 3;
    let mut result = Vec::new();
    let mask = unsafe { GetLogicalDrives() };
    if mask == 0 {
        return result;
    }
    for i in 0..26u32 {
        if mask & (1 << i) == 0 {
            continue;
        }
        let letter = b'A' + i as u8;
        // 根路径必须以反斜杠结尾，如 "D:\"
        let root: Vec<u16> = vec![letter as u16, ':' as u16, '\\' as u16, 0];
        // 仅处理固定磁盘（可移动盘/网络盘/光驱排除；EFI 分区无盘符天然被排除）
        if unsafe { GetDriveTypeW(root.as_ptr()) } != DRIVE_FIXED {
            continue;
        }
        let mut avail = 0u64;
        let mut total = 0u64;
        let mut free = 0u64;
        let ok = unsafe {
            GetDiskFreeSpaceExW(root.as_ptr(), &mut avail, &mut total, &mut free)
        };
        if ok == 0 || total == 0 {
            continue;
        }
        let mount = String::from_utf16(&root[..3]).unwrap_or_default();
        result.push(Partition { mount, total, free });
    }
    result
}

// ---- 磁盘占用文件操作 ----

fn temp_file_path(mount: &str) -> std::path::PathBuf {
    Path::new(mount).join(DISK_TEMP_FILE)
}

fn current_file_size(path: &Path) -> u64 {
    fs::metadata(path).map(|m| m.len()).unwrap_or(0)
}

// 直接追加写入零数据（Windows 增量扩容路径，也是 fallocate/fsutil 不可用时的兜底）
fn append_zeros(path: &Path, target: u64) -> std::io::Result<()> {
    let mut f = fs::OpenOptions::new().create(true).append(true).open(path)?;
    let cur = f.metadata()?.len();
    if cur >= target {
        return Ok(());
    }
    let buf = vec![0u8; 1024 * 1024];
    let mut remaining = target - cur;
    while remaining > 0 {
        let n = remaining.min(buf.len() as u64) as usize;
        f.write_all(&buf[..n])?;
        remaining -= n as u64;
    }
    Ok(())
}

// 将占用文件增长到 target 字节
fn grow_file(path: &Path, target: u64) -> std::io::Result<()> {
    #[cfg(target_os = "linux")]
    {
        // fallocate 为元数据级分配，速度快，且支持对已有文件扩展
        let status = Command::new("fallocate")
            .arg("-l")
            .arg(target.to_string())
            .arg(path)
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .status();
        if let Ok(s) = status {
            if s.success() {
                return Ok(());
            }
        }
        // fallocate 不可用（文件系统不支持/命令缺失）时退化为直接写零
    }
    #[cfg(target_os = "windows")]
    {
        if !path.exists() {
            // 首次创建用 fsutil
            let status = Command::new("fsutil")
                .args(["file", "createnew"])
                .arg(path)
                .arg(target.to_string())
                .stdout(Stdio::null())
                .stderr(Stdio::null())
                .status();
            if let Ok(s) = status {
                if s.success() {
                    return Ok(());
                }
            }
            // fsutil 失败时退化为直接写零
        }
    }
    append_zeros(path, target)
}

// 将占用文件缩小到 target 字节（截断并释放空间）
fn shrink_file(path: &Path, target: u64) -> std::io::Result<()> {
    let f = fs::OpenOptions::new().write(true).open(path)?;
    f.set_len(target)
}

// 对单个分区执行本步调整
fn adjust_partition(part: &Partition, lo: f64, hi: f64) {
    let total = part.total;
    let used = part.used();
    let usage = used as f64 / total as f64 * 100.0;
    let file_path = temp_file_path(&part.mount);
    let file_size = current_file_size(&file_path);

    match plan_disk_action(total, used, file_size, lo, hi) {
        DiskAction::None => {
            if file_size > 0 {
                println!("[DISK] {:<8} usage: {:>5.1}% (band {:.0}~{:.0}%) — holding {} at {:.2} GB",
                         part.mount, usage, lo, hi, DISK_TEMP_FILE, file_size as f64 / GB_F64);
            } else {
                println!("[DISK] {:<8} usage: {:>5.1}% (band {:.0}~{:.0}%) — no action",
                         part.mount, usage, lo, hi);
            }
        }
        DiskAction::Grow(new_size) => {
            match grow_file(&file_path, new_size) {
                Ok(()) => println!("[DISK] {:<8} usage: {:>5.1}% — grow {} to {:.2} GB (step {:+.2} GB)",
                                   part.mount, usage, DISK_TEMP_FILE, new_size as f64 / GB_F64,
                                   (new_size - file_size) as f64 / GB_F64),
                Err(e) => println!("[DISK] {:<8} grow failed: {}", part.mount, e),
            }
        }
        DiskAction::Shrink(new_size) => {
            match shrink_file(&file_path, new_size) {
                Ok(()) => println!("[DISK] {:<8} usage: {:>5.1}% — shrink {} to {:.2} GB (step {:+.2} GB)",
                                   part.mount, usage, DISK_TEMP_FILE, new_size as f64 / GB_F64,
                                   (new_size as i64 - file_size as i64) as f64 / GB_F64),
                Err(e) => println!("[DISK] {:<8} shrink failed: {}", part.mount, e),
            }
        }
        DiskAction::RemoveFile => {
            match fs::remove_file(&file_path) {
                Ok(()) => println!("[DISK] {:<8} usage: {:>5.1}% — remove {} (no longer needed)",
                                   part.mount, usage, DISK_TEMP_FILE),
                Err(e) => println!("[DISK] {:<8} remove failed: {}", part.mount, e),
            }
        }
    }
}

// 磁盘占用工作线程：每 60s 扫描一次分区并按步长调整（与主循环 30s 相互独立）
fn disk_worker(lo: f64, hi: f64, running: Arc<AtomicBool>) {
    println!("[DISK] target band: {:.0}%~{:.0}%, step: <= {:.0} GB / {}s, filler file: {}",
             lo, hi, DISK_STEP_BYTES as f64 / GB_F64, DISK_CYCLE_SECS, DISK_TEMP_FILE);
    let cycle = Duration::from_secs(DISK_CYCLE_SECS);
    while running.load(Ordering::SeqCst) {
        let cycle_start = Instant::now();

        let parts = scan_partitions();
        if parts.is_empty() {
            println!("[DISK] no eligible partitions found");
        }
        for part in &parts {
            adjust_partition(part, lo, hi);
        }

        while cycle_start.elapsed() < cycle && running.load(Ordering::SeqCst) {
            thread::sleep(Duration::from_millis(500));
        }
    }
    // 按设计：退出时保留占用文件，下次启动扫描时自动接管
    println!("[DISK] stopped — filler files kept in place");
}

// ---------------------------------------------------------------------------
// Signal handling (Ctrl-C)
// ---------------------------------------------------------------------------

// 设置 Ctrl-C 处理函数
fn set_ctrlc_handler(running: Arc<AtomicBool>) {
    #[cfg(target_os = "windows")]
    {
        unsafe extern "system" fn ctrl_handler(_ctrl_type: u32) -> i32 {
            // We can't easily access the running Arc from here without a global.
            // Let's use a static AtomicBool.
            // 当 Ctrl-C 被触发时，将 CTRLC_RUNNING 设置为 false
            CTRLC_RUNNING.store(false, Ordering::SeqCst);
            1 // TRUE - handled
        }
        // 设置 Ctrl-C 处理函数
        #[link(name = "kernel32")]
        extern "system" {
            fn SetConsoleCtrlHandler(
                handler: Option<unsafe extern "system" fn(u32) -> i32>,
                add: i32,
            ) -> i32;
        }

        // 在 Windows 上设置 Ctrl-C 处理
        unsafe {
            // Set the global
            CTRLC_RUNNING.store(true, Ordering::SeqCst);
            // We need to link the running Arc to CTRLC_RUNNING...
            // This is getting complicated. Let me use a simpler approach:
            // spawn a thread that polls CTRLC_RUNNING and sets the passed-in running.
            let r = Arc::clone(&running);
            thread::spawn(move || {
                loop {
                    if !CTRLC_RUNNING.load(Ordering::SeqCst) {
                        r.store(false, Ordering::SeqCst);
                        break;
                    }
                    thread::sleep(Duration::from_millis(200));
                }
            });
            SetConsoleCtrlHandler(Some(ctrl_handler), 1);
        }
    }

    // 在 Linux 上设置 Ctrl-C 处理
    #[cfg(target_os = "linux")]
    {
        // Use signal hook via libc
        extern "C" fn sigint_handler(_sig: i32) {
            unsafe {
                SIGINT_RUNNING.store(false, Ordering::SeqCst);
            }
        }
        // 设置 Ctrl-C 处理函数
        #[link(name = "c")]
        extern "C" {
            fn signal(sig: i32, handler: extern "C" fn(i32)) -> usize;
        }
        // 在 Linux 上设置 Ctrl-C 处理
        unsafe {
            SIGINT_RUNNING.store(true, Ordering::SeqCst);
            let r = Arc::clone(&running);
            thread::spawn(move || {
                loop {
                    if !SIGINT_RUNNING.load(Ordering::SeqCst) {
                        r.store(false, Ordering::SeqCst);
                        break;
                    }
                    thread::sleep(Duration::from_millis(200));
                }
            });
            signal(2 /* SIGINT */, sigint_handler);
            signal(15 /* SIGTERM */, sigint_handler);
        }
    }
}

// Ctrl-C 处理函数
#[cfg(target_os = "windows")]
static CTRLC_RUNNING: AtomicBool = AtomicBool::new(true);

// 为 Linux 系统的 SIGINT_RUNNING 静态变量添加注释说明
// Ctrl-C 处理函数
#[cfg(target_os = "linux")]
static SIGINT_RUNNING: AtomicBool = AtomicBool::new(true);

// ---------------------------------------------------------------------------
// Main
// ---------------------------------------------------------------------------

fn main() {
    // 解析命令行参数
    let args: Vec<String> = env::args().collect();
    if args.iter().any(|a| a == "-version" || a == "--version" || a == "-v") {
        println!("dsms_agent version {}", VERSION);
        return;
    }

    // 从环境变量中读取配置
    let config = Config::from_env();

    println!("dsms_agent v{}", VERSION);
    println!("----------------------------------------");

    // 如果没有设置任何工作，则退出程序
    if !config.has_work() {
        println!("No DSMS_CPU, DSMS_MEM or DSMS_DISK set. Idle (no resource usage).");
        println!("Set DSMS_CPU=min,max, DSMS_MEM=percent and/or DSMS_DISK=min,max to enable.");
        let running = Arc::new(AtomicBool::new(true));
        set_ctrlc_handler(Arc::clone(&running));

        // 等待 Ctrl-C 被触发
        while running.load(Ordering::SeqCst) {
            thread::sleep(Duration::from_secs(1));
        }
        println!("\nShutting down.");
        return;
    }

    // 打印配置信息
    if let (Some(min), Some(max)) = (config.cpu_min, config.cpu_max) {
        println!("CPU target: {:.1}% ~ {:.1}% (random fluctuation, {}s cycle)", min, max, CYCLE_SECS);
    } else {
        println!("CPU: disabled");
    }
    if let Some(mem) = config.mem_target {
        println!("Memory target: {:.1}% (system-wide)", mem);
    } else {
        println!("Memory: disabled");
    }
    if let Some((dmin, dmax)) = config.disk_range() {
        println!("Disk target: {:.0}% ~ {:.0}% (fill {}, step <= {:.0} GB / {}s)",
                 dmin, dmax, DISK_TEMP_FILE, DISK_STEP_BYTES as f64 / GB_F64, DISK_CYCLE_SECS);
    } else {
        println!("Disk: disabled");
    }
    println!("----------------------------------------");

    // 初始化运行状态和Ctrl-C处理
    let running = Arc::new(AtomicBool::new(true));
    set_ctrlc_handler(Arc::clone(&running));

    // 启动磁盘占用线程（独立 60s 步长节奏，与主循环 30s 互不干扰）
    let disk_handle = config.disk_range().map(|(dmin, dmax)| {
        let r = Arc::clone(&running);
        thread::spawn(move || disk_worker(dmin, dmax, r))
    });

    // 初始化系统信息
    let mut sys_info = SysInfo::new();
    let num_cores = sys_info.num_cpus();
    let total_mem = sys_info.total_memory_bytes();
    println!("Detected {} CPU cores, {:.1} GB total memory",
             num_cores,
             total_mem as f64 / (1024.0 * 1024.0 * 1024.0));

    // 刷新系统信息以获取基础值
    sys_info.refresh();
    thread::sleep(Duration::from_millis(500));
    sys_info.refresh();

    // 初始化 CPU 资源占用器
    let cpu_burner = if config.cpu_min.is_some() {
        let burner = CpuBurner::new(num_cores);
        burner.start();
        Some(burner)
    } else {
        None
    };

    // 初始化内存分配器
    // 初始化内存分配器和随机数生成器
    let mut mem_alloc = MemAllocator::new();
    let mut rng = Xorshift64::new();
    let cycle_dur = Duration::from_secs(CYCLE_SECS);

    // 开始循环
    while running.load(Ordering::SeqCst) {
        let cycle_start = Instant::now();

        sys_info.refresh();

        // CPU 调整目标
        if let (Some(burner), Some(cpu_min), Some(cpu_max)) =
            (&cpu_burner, config.cpu_min, config.cpu_max)
        {
            let target = rng.gen_range(cpu_min, cpu_max);
            burner.set_target(target);
            println!("[CPU] target: {:.1}% (range: {:.1}%~{:.1}%)", target, cpu_min, cpu_max);
        }

        // Memory 调整目标
        if let Some(mem_pct) = config.mem_target {
            let total_mem = sys_info.total_memory_bytes();
            let used_mem = sys_info.used_memory_bytes();
            let target_bytes = (total_mem as f64 * mem_pct / 100.0) as u64;

            let our_alloc = mem_alloc.allocated_bytes() as u64;
            let used_without_us = used_mem.saturating_sub(our_alloc);
            let our_target = target_bytes.saturating_sub(used_without_us);

            let delta = mem_alloc.adjust_to(our_target);
            println!(
                "[MEM] system used: {:.1}% ({:.1} MB / {:.1} MB), our allocation: {:.1} MB, target: {:.1} MB (delta: {:+.1} MB)",
                used_mem as f64 / total_mem as f64 * 100.0,
                used_mem as f64 / (1024.0 * 1024.0),
                total_mem as f64 / (1024.0 * 1024.0),
                mem_alloc.allocated_bytes() as f64 / (1024.0 * 1024.0),
                our_target as f64 / (1024.0 * 1024.0),
                delta as f64 / (1024.0 * 1024.0)
            );
        }

        // 等待下一个循环开始
        while cycle_start.elapsed() < cycle_dur && running.load(Ordering::SeqCst) {
            thread::sleep(Duration::from_millis(500));
        }
    }

    println!("\nShutting down...");

    // 停止 CPU 资源占用器
    if let Some(burner) = cpu_burner {
        burner.stop();
    }
    mem_alloc.clear();

    // 等待磁盘线程退出（占用文件按设计保留）
    if let Some(h) = disk_handle {
        let _ = h.join();
    }

    println!("Resources released. Disk filler files kept. Goodbye.");
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

#[cfg(test)]
mod tests {
    use super::*;

    const GB: u64 = 1024 * 1024 * 1024;

    #[test]
    fn grow_from_low_usage_capped_at_step() {
        // 100GB 分区使用 40%：距锚点 55% 差 15GB，单步封顶 1GB
        assert_eq!(
            plan_disk_action(100 * GB, 40 * GB, 0, 50.0, 60.0),
            DiskAction::Grow(GB)
        );
    }

    #[test]
    fn grow_step_truncated_on_small_partition() {
        // 5GB 分区使用 40%：距锚点 55% 只差 0.75GB，本步直接补齐，避免越界
        let expected = 805306368; // 0.55 * 5GiB - 2GiB
        assert_eq!(
            plan_disk_action(5 * GB, 2 * GB, 0, 50.0, 60.0),
            DiskAction::Grow(expected)
        );
    }

    #[test]
    fn in_band_no_action() {
        // 区间内（含原本就超过 50% 的情况）无需任何操作
        assert_eq!(plan_disk_action(100 * GB, 55 * GB, 0, 50.0, 60.0), DiskAction::None);
        assert_eq!(plan_disk_action(100 * GB, 55 * GB, 5 * GB, 50.0, 60.0), DiskAction::None);
        assert_eq!(plan_disk_action(100 * GB, 50 * GB, 0, 50.0, 60.0), DiskAction::None);
        assert_eq!(plan_disk_action(100 * GB, 60 * GB, 10 * GB, 50.0, 60.0), DiskAction::None);
    }

    #[test]
    fn shrink_when_above_band() {
        // 使用率 70% 超上限，占用文件 15GB：单步只缩 1GB
        assert_eq!(
            plan_disk_action(100 * GB, 70 * GB, 15 * GB, 50.0, 60.0),
            DiskAction::Shrink(14 * GB)
        );
    }

    #[test]
    fn above_band_without_own_file_no_action() {
        // 使用率原本就超上限且无占用文件：无能为力，不操作
        assert_eq!(plan_disk_action(100 * GB, 70 * GB, 0, 50.0, 60.0), DiskAction::None);
    }

    #[test]
    fn shrink_to_zero_removes_file() {
        // 使用率 61%，占用文件只剩 0.5GB：一步缩完直接删除
        assert_eq!(
            plan_disk_action(100 * GB, 61 * GB, GB / 2, 50.0, 60.0),
            DiskAction::RemoveFile
        );
    }

    #[test]
    fn adopt_existing_file_and_continue_growing() {
        // 使用率 45%（其中占用文件 10GB）：接管已有文件继续按步增长
        assert_eq!(
            plan_disk_action(100 * GB, 45 * GB, 10 * GB, 50.0, 60.0),
            DiskAction::Grow(11 * GB)
        );
    }

    #[test]
    fn parse_disk_env() {
        assert_eq!(parse_percent_range("50,60"), Some((50.0, 60.0)));
        assert_eq!(parse_percent_range("50,60 "), Some((50.0, 60.0)));
        assert_eq!(parse_percent_range("60,50"), None);
        assert_eq!(parse_percent_range("50"), None);
        assert_eq!(parse_percent_range("50,101"), None);
    }
}
