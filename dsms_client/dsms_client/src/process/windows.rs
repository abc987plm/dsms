//! Windows 进程管理：CreateProcess / TerminateProcess / OpenProcess
//!
//! 与 Linux 版本对应：
//! - spawn: CreateProcess(CREATE_SUSPENDED) → ResumeThread
//! - kill: graceful=true → TerminateProcess after timeout
//! - pause/resume: 返回 NotSupported 错误
//! - is_alive: OpenProcess + GetExitCodeProcess
//!
//! 注意：Windows 不支持 fork+exec，不支持 SIGSTOP/SIGCONT

use std::time::Duration;
use windows_sys::Win32::Foundation::{
    CloseHandle, FALSE, GetLastError, WAIT_OBJECT_0, STILL_ACTIVE,
};
use windows_sys::Win32::System::Threading::{
    CreateProcessW, GetExitCodeProcess, OpenProcess, ResumeThread, TerminateProcess,
    WaitForSingleObject, CREATE_SUSPENDED, PROCESS_QUERY_INFORMATION,
    PROCESS_QUERY_LIMITED_INFORMATION, PROCESS_TERMINATE,
    PROCESS_INFORMATION, STARTUPINFOW,
};

/// 启动进程，返回 PID
pub fn spawn(
    path: &str,
    args: &[String],
    env: &[(String, String)],
) -> Result<u32, String> {
    // 构建命令行：path + args
    let mut cmdline = String::new();
    // 如果 path 包含空格，加引号
    if path.contains(' ') {
        cmdline.push('"');
        cmdline.push_str(path);
        cmdline.push('"');
    } else {
        cmdline.push_str(path);
    }
    for arg in args {
        cmdline.push(' ');
        if arg.contains(' ') {
            cmdline.push('"');
            cmdline.push_str(arg);
            cmdline.push('"');
        } else {
            cmdline.push_str(arg);
        }
    }

    // 构建环境变量块
    let env_block = if !env.is_empty() {
        let mut block = String::new();
        for (k, v) in env {
            block.push_str(&format!("{}={}\0", k, v));
        }
        block.push('\0');
        let wide: Vec<u16> = block.encode_utf16().collect();
        Some(wide)
    } else {
        None
    };

    let path_wide: Vec<u16> = path
        .encode_utf16()
        .chain(std::iter::once(0))
        .collect();
    let mut cmdline_wide: Vec<u16> = cmdline
        .encode_utf16()
        .chain(std::iter::once(0))
        .collect();

    let mut si: STARTUPINFOW = unsafe { std::mem::zeroed() };
    si.cb = std::mem::size_of::<STARTUPINFOW>() as u32;

    let mut pi: PROCESS_INFORMATION = unsafe { std::mem::zeroed() };

    let ret = unsafe {
        CreateProcessW(
            path_wide.as_ptr(),
            cmdline_wide.as_mut_ptr(),
            std::ptr::null_mut(),
            std::ptr::null_mut(),
            FALSE,
            CREATE_SUSPENDED,
            env_block
                .as_ref()
                .map(|b| b.as_ptr())
                .unwrap_or(std::ptr::null()) as *mut _,
            std::ptr::null(), // 当前目录（继承父进程）
            &mut si,
            &mut pi,
        )
    };

    if ret == FALSE {
        let err = unsafe { GetLastError() };
        return Err(format!("CreateProcess '{}' failed: error {}", path, err));
    }

    let pid = pi.dwProcessId;

    // 恢复被挂起的主线程
    unsafe {
        ResumeThread(pi.hThread);
        CloseHandle(pi.hThread);
        CloseHandle(pi.hProcess);
    }

    Ok(pid)
}

/// 终止进程
///
/// 工作方式：
/// - graceful=true: 直接 TerminateProcess（Windows 无 SIGTERM 等价物），但等待 timeout_sec
///   让进程有机会自行清理（实际上 Windows 进程需要通过其他 IPC 机制通知）
/// - graceful=false: 直接 TerminateProcess
///
/// 因为 Windows 没有 SIGTERM 等价物，graceful 模式尝试先等待进程自行退出，
/// 超时后 TerminateProcess。
pub fn kill(pid: u32, graceful: bool, timeout_sec: u64) -> Result<bool, String> {
    let h = unsafe {
        OpenProcess(
            PROCESS_TERMINATE | PROCESS_QUERY_INFORMATION | PROCESS_QUERY_LIMITED_INFORMATION,
            FALSE,
            pid,
        )
    };

    if h.is_null() {
        // 进程可能已不存在
        return Ok(!is_alive(pid));
    }

    let result = if !graceful {
        let ret = unsafe { TerminateProcess(h, 1) };
        unsafe { CloseHandle(h); }
        if ret == FALSE {
            let err = unsafe { GetLastError() };
            return Err(format!("TerminateProcess({}) failed: error {}", pid, err));
        }
        Ok(true)
    } else {
        // 优雅模式：等待 timeout_sec，然后 TerminateProcess
        let wait_ms = (timeout_sec.max(1) * 1000) as u32;
        let ret = unsafe { WaitForSingleObject(h, wait_ms) };

        if ret == WAIT_OBJECT_0 {
            // 进程自行退出
            unsafe { CloseHandle(h); }
            Ok(true)
        } else {
            // 超时，强制终止
            let ret = unsafe { TerminateProcess(h, 1) };
            unsafe { CloseHandle(h); }
            if ret == FALSE {
                let err = unsafe { GetLastError() };
                return Err(format!("TerminateProcess({}) after timeout: error {}", pid, err));
            }
            Ok(true)
        }
    };

    result
}

/// 挂起进程（Windows 不支持 SIGSTOP，返回错误）
pub fn pause(_pid: u32) -> Result<(), String> {
    Err("pause not supported on Windows".to_string())
}

/// 恢复进程（Windows 不支持 SIGCONT，返回错误）
pub fn resume(_pid: u32) -> Result<(), String> {
    Err("resume not supported on Windows".to_string())
}

/// 检测进程是否存活
pub fn is_alive(pid: u32) -> bool {
    if pid == 0 {
        return false;
    }

    let h = unsafe {
        OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, FALSE, pid)
    };

    if h.is_null() {
        return false;
    }

    let mut exit_code: u32 = 0;
    let ret = unsafe { GetExitCodeProcess(h, &mut exit_code) };
    unsafe { CloseHandle(h); }

    ret != FALSE && exit_code == STILL_ACTIVE as u32
}

/// 回收子进程（Windows 上用 WaitForSingleObject 非阻塞检查）
pub fn waitpid(pid: u32) {
    let h = unsafe {
        OpenProcess(PROCESS_QUERY_INFORMATION | PROCESS_QUERY_LIMITED_INFORMATION, FALSE, pid)
    };

    if h.is_null() {
        return;
    }

    // 等待进程退出（非阻塞，只是确保回收）
    unsafe {
        WaitForSingleObject(h, 0); // 非阻塞检查
        CloseHandle(h);
    }
}

/// 判断进程是否已退出并返回状态（阻塞短超时），返回 None 表示超时
pub fn waitpid_with_timeout(pid: u32, timeout: Duration) -> Option<u32> {
    let h = unsafe {
        OpenProcess(
            PROCESS_QUERY_INFORMATION | PROCESS_QUERY_LIMITED_INFORMATION,
            FALSE,
            pid,
        )
    };

    if h.is_null() {
        return Some(0); // 进程不存在，视为已退出
    }

    let wait_ms = timeout.as_millis().min(u32::MAX as u128) as u32;
    let ret = unsafe { WaitForSingleObject(h, wait_ms) };

    if ret == WAIT_OBJECT_0 {
        let mut exit_code: u32 = 0;
        unsafe {
            GetExitCodeProcess(h, &mut exit_code);
            CloseHandle(h);
        }
        Some(exit_code)
    } else {
        unsafe { CloseHandle(h); }
        None // 超时
    }
}

/// 终止进程及其全部子孙进程（Windows 版 killpg：任务二进制可能 fork 子进程，
/// 只杀主 PID 会留孤儿，与 Linux kill_process_group 语义对齐）
pub fn kill_process_group(pid: u32, graceful: bool, timeout_sec: u64) -> Result<bool, String> {
    let descendants = collect_descendants(pid);

    // 根进程（graceful 模式先等其自行退出，超时后 TerminateProcess）
    let root_result = kill(pid, graceful, timeout_sec)?;

    // 无论根进程结果如何，清理全部后代，避免孤儿继续运行
    for child in descendants {
        let _ = terminate_one(child);
    }

    Ok(root_result)
}

/// 枚举 root 的全部后代 PID（ToolHelp32 快照，父→子 BFS）
fn collect_descendants(root: u32) -> Vec<u32> {
    use std::collections::{HashMap, VecDeque};
    use windows_sys::Win32::Foundation::{CloseHandle, INVALID_HANDLE_VALUE};
    use windows_sys::Win32::System::Diagnostics::ToolHelp::{
        CreateToolhelp32Snapshot, Process32FirstW, Process32NextW,
        PROCESSENTRY32W, TH32CS_SNAPPROCESS,
    };

    unsafe {
        let snapshot = CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0);
        if snapshot.is_null() || snapshot == INVALID_HANDLE_VALUE {
            return Vec::new();
        }

        let mut children_of: HashMap<u32, Vec<u32>> = HashMap::new();
        let mut entry: PROCESSENTRY32W = std::mem::zeroed();
        entry.dwSize = std::mem::size_of::<PROCESSENTRY32W>() as u32;

        let mut ok = Process32FirstW(snapshot, &mut entry);
        while ok != 0 {
            children_of
                .entry(entry.th32ParentProcessID)
                .or_default()
                .push(entry.th32ProcessID);
            ok = Process32NextW(snapshot, &mut entry);
        }
        CloseHandle(snapshot);

        let mut result = Vec::new();
        let mut queue: VecDeque<u32> = VecDeque::new();
        if let Some(direct) = children_of.get(&root) {
            for c in direct {
                queue.push_back(*c);
            }
        }
        while let Some(p) = queue.pop_front() {
            result.push(p);
            if let Some(kids) = children_of.get(&p) {
                for c in kids {
                    queue.push_back(*c);
                }
            }
        }
        result
    }
}

/// TerminateProcess 单个进程；进程已不存在视为成功
fn terminate_one(pid: u32) -> Result<(), String> {
    let h = unsafe { OpenProcess(PROCESS_TERMINATE | PROCESS_QUERY_LIMITED_INFORMATION, FALSE, pid) };
    if h.is_null() {
        return Ok(());
    }
    let ret = unsafe { TerminateProcess(h, 1) };
    let err = if ret == FALSE { Some(unsafe { GetLastError() }) } else { None };
    unsafe { CloseHandle(h); }
    if let Some(e) = err {
        return Err(format!("TerminateProcess({}) failed: error {}", pid, e));
    }
    Ok(())
}