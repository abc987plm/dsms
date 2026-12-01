//! 系统指标采集（Linux: /proc；Windows: Win32 API）

#[cfg(target_os = "linux")]
pub mod linux;
#[cfg(target_os = "windows")]
pub mod windows;

#[cfg(target_os = "linux")]
pub use linux::{collect_host_info, collect_process, collect_system};
#[cfg(target_os = "windows")]
pub use windows::{collect_host_info, collect_process, collect_system};

pub use crate::protocol::{HostInfo, SystemMetrics, TaskMetrics};