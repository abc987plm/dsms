//! 进程管理抽象层（Linux: nix / Windows: Win32）

#[cfg(target_os = "linux")]
pub mod linux;
#[cfg(target_os = "windows")]
pub mod windows;

#[cfg(target_os = "linux")]
pub use linux::{is_alive, kill, kill_process_group, pause, resume, spawn, waitpid, waitpid_with_timeout};
#[cfg(target_os = "windows")]
pub use windows::{is_alive, kill, kill_process_group, pause, resume, spawn, waitpid, waitpid_with_timeout};