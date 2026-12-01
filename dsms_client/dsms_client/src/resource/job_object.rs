//! Windows Job Object 资源控制实现
//!
//! 替代 Linux cgroup，使用 Windows Job Object API：
//! - 内存限制：JOBOBJECT_EXTENDED_LIMIT_INFORMATION（全版本通用）
//! - CPU 限制：SetPriorityClass(BELOW_NORMAL_PRIORITY_CLASS) + 轮询 Job 累计 CPU 时间
//!   （Server 2012/2016 不支持 CpuRateControl）
//!
//! 设计决策：
//! - 每个任务组创建一个 Job Object，全局单例管理所有 Job
//! - CPU 软限制：每 3s 轮询 JobObjectBasicAccountingInformation 计算 CPU 使用率
//! - 暂停/恢复：Windows 不支持进程级 SIGSTOP/SIGCONT，返回 NotSupported

use std::collections::HashMap;
use std::sync::{Mutex, OnceLock};
use std::time::Instant;
use tracing::info;

use windows_sys::Win32::Foundation::{CloseHandle, FALSE, GetLastError, HANDLE};
use windows_sys::Win32::System::JobObjects::{
    AssignProcessToJobObject, CreateJobObjectW, QueryInformationJobObject,
    SetInformationJobObject, TerminateJobObject,
    JOBOBJECT_BASIC_ACCOUNTING_INFORMATION, JOBOBJECT_EXTENDED_LIMIT_INFORMATION,
    JOB_OBJECT_LIMIT_PROCESS_MEMORY, JOB_OBJECT_LIMIT_JOB_MEMORY,
    JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
};
use windows_sys::Win32::System::Threading::{
    OpenProcess, SetPriorityClass, BELOW_NORMAL_PRIORITY_CLASS,
    PROCESS_SET_QUOTA, PROCESS_TERMINATE, PROCESS_QUERY_INFORMATION,
};

/// Job Object 句柄及其状态
struct JobState {
    handle: HANDLE,
    last_kernel_time: u64,
    last_user_time: u64,
    last_sample: Instant,
    cpu_max_pct: f64,
    cpu_max_cores: f64,
}

// SAFETY: HANDLE is thread-safe for our use cases
unsafe impl Send for JobState {}
unsafe impl Sync for JobState {}

/// 全局单例 JobObjectController
static INSTANCE: OnceLock<JobObjectController> = OnceLock::new();

pub struct JobObjectController {
    jobs: Mutex<HashMap<String, JobState>>,
    total_cores: u32,
    total_mem: u64,
}

fn controller() -> &'static JobObjectController {
    INSTANCE.get_or_init(|| JobObjectController {
        jobs: Mutex::new(HashMap::new()),
        total_cores: super::cpu_cores(),
        total_mem: super::mem_total_bytes(),
    })
}

impl JobObjectController {
    /// 创建资源控制组
    pub fn create_group(
        &self,
        group_name: &str,
        cpu_max_pct: f64,
        mem_max_pct: f64,
    ) -> Result<String, String> {
        let safe: String = group_name
            .chars()
            .filter(|c| c.is_ascii_alphanumeric() || *c == '-' || *c == '_')
            .collect();
        if safe.is_empty() {
            return Err("invalid group name".to_string());
        }

        let job_name = format!("dsms-{}", &safe);
        let job_name_wide: Vec<u16> = job_name
            .encode_utf16()
            .chain(std::iter::once(0))
            .collect();

        let handle = unsafe {
            CreateJobObjectW(std::ptr::null(), job_name_wide.as_ptr())
        };

        if handle.is_null() {
            let err = unsafe { GetLastError() };
            return Err(format!("CreateJobObject '{}' failed: error {}", safe, err));
        }

        // 设置内存限制
        let mem_limit_bytes = super::mem_limit_bytes(mem_max_pct, self.total_mem);

        let mut extended_info: JOBOBJECT_EXTENDED_LIMIT_INFORMATION = unsafe {
            std::mem::zeroed()
        };
        extended_info.BasicLimitInformation.LimitFlags =
            JOB_OBJECT_LIMIT_PROCESS_MEMORY
                | JOB_OBJECT_LIMIT_JOB_MEMORY
                | JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
        extended_info.JobMemoryLimit = mem_limit_bytes as usize;
        extended_info.ProcessMemoryLimit = mem_limit_bytes as usize;

        let ret = unsafe {
            SetInformationJobObject(
                handle,
                windows_sys::Win32::System::JobObjects::JobObjectExtendedLimitInformation,
                &extended_info as *const _ as *const _,
                std::mem::size_of::<JOBOBJECT_EXTENDED_LIMIT_INFORMATION>() as u32,
            )
        };

        if ret == FALSE {
            let err = unsafe { GetLastError() };
            unsafe { CloseHandle(handle); }
            return Err(format!(
                "SetInformationJobObject(ExtendedLimit) '{}' failed: error {}",
                safe, err
            ));
        }

        let cpu_max_cores = cpu_max_pct.clamp(1.0, 100.0 * self.total_cores as f64) / 100.0;

        let mut jobs = self.jobs.lock().unwrap();
        jobs.insert(
            safe.clone(),
            JobState {
                handle,
                last_kernel_time: 0,
                last_user_time: 0,
                last_sample: Instant::now(),
                cpu_max_pct,
                cpu_max_cores,
            },
        );

        info!(
            group = %safe,
            mem_limit_mb = mem_limit_bytes / 1024 / 1024,
            cpu_max_pct,
            "Job Object created"
        );

        Ok(safe)
    }

    /// 将进程纳入 Job Object
    pub fn add_pid(&self, group_path: &str, pid: u32) -> Result<(), String> {
        let jobs = self.jobs.lock().unwrap();
        let js = jobs
            .get(group_path)
            .ok_or_else(|| format!("group '{}' not found", group_path))?;

        let h_process = unsafe {
            OpenProcess(
                PROCESS_SET_QUOTA | PROCESS_TERMINATE | PROCESS_QUERY_INFORMATION,
                FALSE,
                pid,
            )
        };

        if h_process.is_null() {
            let err = unsafe { GetLastError() };
            return Err(format!("OpenProcess({}) failed: error {}", pid, err));
        }

        let ret = unsafe { AssignProcessToJobObject(js.handle, h_process) };
        if ret == FALSE {
            let err = unsafe { GetLastError() };
            unsafe { CloseHandle(h_process); }
            return Err(format!(
                "AssignProcessToJobObject({}) failed: error {}",
                pid, err
            ));
        }

        // 降低进程优先级（CPU 软限制第一层）
        unsafe {
            SetPriorityClass(h_process, BELOW_NORMAL_PRIORITY_CLASS);
        }
        unsafe { CloseHandle(h_process); }

        info!(pid, group = %group_path, "process assigned to Job Object");
        Ok(())
    }

    /// 销毁 Job Object
    pub fn destroy_group(&self, group_path: &str) -> Result<(), String> {
        let mut jobs = self.jobs.lock().unwrap();
        match jobs.remove(group_path) {
            Some(js) => {
                // TerminateJobObject 确保组内进程全部终止
                unsafe {
                    TerminateJobObject(js.handle, 1);
                    CloseHandle(js.handle);
                }
                info!(group = %group_path, "Job Object destroyed");
                Ok(())
            }
            None => Err(format!("group '{}' not found", group_path)),
        }
    }

    /// 更新资源限制
    pub fn update_limits(
        &self,
        group_path: &str,
        cpu_max_pct: f64,
        mem_max_pct: f64,
    ) -> Result<(), String> {
        let mut jobs = self.jobs.lock().unwrap();
        let js = jobs
            .get_mut(group_path)
            .ok_or_else(|| format!("group '{}' not found", group_path))?;

        let mem_limit_bytes = super::mem_limit_bytes(mem_max_pct, self.total_mem);

        let mut extended_info: JOBOBJECT_EXTENDED_LIMIT_INFORMATION = unsafe {
            std::mem::zeroed()
        };
        extended_info.BasicLimitInformation.LimitFlags =
            JOB_OBJECT_LIMIT_PROCESS_MEMORY
                | JOB_OBJECT_LIMIT_JOB_MEMORY
                | JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
        extended_info.JobMemoryLimit = mem_limit_bytes as usize;
        extended_info.ProcessMemoryLimit = mem_limit_bytes as usize;

        let ret = unsafe {
            SetInformationJobObject(
                js.handle,
                windows_sys::Win32::System::JobObjects::JobObjectExtendedLimitInformation,
                &extended_info as *const _ as *const _,
                std::mem::size_of::<JOBOBJECT_EXTENDED_LIMIT_INFORMATION>() as u32,
            )
        };

        if ret == FALSE {
            let err = unsafe { GetLastError() };
            return Err(format!(
                "SetInformationJobObject(update) '{}' failed: error {}",
                group_path, err
            ));
        }

        js.cpu_max_pct = cpu_max_pct;
        js.cpu_max_cores = cpu_max_pct.clamp(1.0, 100.0 * self.total_cores as f64) / 100.0;

        info!(
            group = %group_path,
            mem_limit_mb = mem_limit_bytes / 1024 / 1024,
            cpu_max_pct,
            "Job Object limits updated"
        );

        Ok(())
    }

    /// 计算 Job Object 内进程的 CPU 使用率（百分比，相对于整机总容量）
    pub fn group_cpu_usage_percent(&self, group_path: &str) -> Result<f64, String> {
        let mut jobs = self.jobs.lock().unwrap();
        let js = jobs
            .get_mut(group_path)
            .ok_or_else(|| format!("group '{}' not found", group_path))?;

        let mut accounting: JOBOBJECT_BASIC_ACCOUNTING_INFORMATION = unsafe {
            std::mem::zeroed()
        };

        let ret = unsafe {
            QueryInformationJobObject(
                js.handle,
                windows_sys::Win32::System::JobObjects::JobObjectBasicAccountingInformation,
                &mut accounting as *mut _ as *mut _,
                std::mem::size_of::<JOBOBJECT_BASIC_ACCOUNTING_INFORMATION>() as u32,
                std::ptr::null_mut(),
            )
        };

        if ret == FALSE {
            let err = unsafe { GetLastError() };
            return Err(format!("QueryInformationJobObject failed: error {}", err));
        }

        let now = Instant::now();
        // TotalKernelTime/TotalUserTime 是 LARGE_INTEGER(i64)，统一转 u64 累计
        let kernel = accounting.TotalKernelTime as u64;
        let user = accounting.TotalUserTime as u64;

        // 首次采样：记录基线
        if js.last_kernel_time == 0 && js.last_user_time == 0 {
            js.last_kernel_time = kernel;
            js.last_user_time = user;
            js.last_sample = now;
            return Ok(0.0);
        }

        let delta_kernel = kernel.saturating_sub(js.last_kernel_time) as f64;
        let delta_user = user.saturating_sub(js.last_user_time) as f64;
        let delta_total = delta_kernel + delta_user;

        // 100ns 单位 → 秒
        let delta_cpu_sec = delta_total / 10_000_000.0;
        let delta_wall = now.duration_since(js.last_sample).as_secs_f64().max(0.001);

        js.last_kernel_time = kernel;
        js.last_user_time = user;
        js.last_sample = now;

        let cores = self.total_cores as f64;
        let pct = (delta_cpu_sec / delta_wall / cores) * 100.0;
        Ok(pct.min(1000.0))
    }

}

// ─── 模块级公开函数（供 resource/mod.rs 调用）───

pub fn create_group(group_name: &str, cpu_max_pct: f64, mem_max_pct: f64) -> Result<String, String> {
    controller().create_group(group_name, cpu_max_pct, mem_max_pct)
}

pub fn add_pid(group_path: &str, pid: u32) -> Result<(), String> {
    controller().add_pid(group_path, pid)
}

pub fn destroy_group(group_path: &str) -> Result<(), String> {
    controller().destroy_group(group_path)
}

pub fn update_limits(group_path: &str, cpu_max_pct: f64, mem_max_pct: f64) -> Result<(), String> {
    controller().update_limits(group_path, cpu_max_pct, mem_max_pct)
}

pub fn group_cpu_usage_percent(group_path: &str) -> Result<f64, String> {
    controller().group_cpu_usage_percent(group_path)
}