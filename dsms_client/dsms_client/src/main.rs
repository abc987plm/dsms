//! dsms_client 守护进程入口
//! 职责：① 监控 Worker 存活并重启 ② IPC 服务器（资源控制/指标采集/进程管理）
//! 运行权限：root（Linux）/ SYSTEM（Windows）

mod config;
mod ipc;
mod logger;
mod metrics;
mod process;
mod protocol;
mod resource;
mod supervisor;

#[cfg(target_os = "windows")]
mod service_windows;

use std::sync::Arc;
use tracing::{error, info};

/// 全局 shutdown 通道：Windows Service 控制处理器（SCM Stop）借此通知守护进程优雅退出
#[cfg(target_os = "windows")]
static GLOBAL_SHUTDOWN: std::sync::OnceLock<tokio::sync::watch::Sender<bool>> = std::sync::OnceLock::new();

/// 请求守护进程优雅退出（由 service_windows 的 SCM 控制处理器调用）
#[cfg(target_os = "windows")]
pub fn request_global_shutdown() {
    if let Some(tx) = GLOBAL_SHUTDOWN.get() {
        let _ = tx.send(true);
    }
}

fn main() {
    let args: Vec<String> = std::env::args().collect();

    // --shutdown：通知运行中的守护进程优雅退出
    if args.iter().any(|a| a == "--shutdown") {
        shutdown_running();
        return;
    }
    if args.iter().any(|a| a == "-v" || a == "--version") {
        println!("dsms_client {}", env!("CARGO_PKG_VERSION"));
        return;
    }

    // Windows：处理 --install / --uninstall / Service 启动
    #[cfg(target_os = "windows")]
    {
        if args.iter().any(|a| a == "--install" || a == "--uninstall") {
            if let Err(e) = service_windows::run() {
                eprintln!("[dsms_client] {}", e);
                std::process::exit(1);
            }
            return;
        }

        // 作为 Windows Service 启动
        if let Err(e) = service_windows::run() {
            eprintln!("[dsms_client] service error: {}", e);
            std::process::exit(1);
        }
        return;
    }

    // Linux 路径：直接启动
    #[cfg(target_os = "linux")]
    {
        run_daemon();
    }
}

/// 守护进程核心逻辑（跨平台）
pub fn run_daemon() {
    let args: Vec<String> = std::env::args().collect();

    // --config <path>：指定配置文件
    let mut config_path = None;
    let mut i = 1;
    while i < args.len() {
        if args[i] == "--config" && i + 1 < args.len() {
            config_path = Some(args[i + 1].clone());
            i += 2;
        } else {
            i += 1;
        }
    }

    // 加载配置（缺失/非法 → 安全默认值 + 告警）
    let cfg_path = config_path
        .or_else(|| std::env::var("DSMS_CONFIG").ok().filter(|s| !s.is_empty()))
        .unwrap_or_else(|| config::default_config_path().to_string());
    let daemon_cfg = match config::load_daemon_config(&cfg_path) {
        Ok(c) => c,
        Err(e) => {
            eprintln!("[dsms_client] config load failed: {}", e);
            std::process::exit(1);
        }
    };

    // 初始化日志
    config::ensure_log_dir(&daemon_cfg.log);
    let _guard = logger::init(&daemon_cfg.log);

    info!(
        version = env!("CARGO_PKG_VERSION"),
        config = %cfg_path,
        worker = %daemon_cfg.worker_path,
        "dsms_client starting"
    );

    // 写守护进程 PID
    if let Err(e) = config::write_daemon_pid(&daemon_cfg.daemon_pid_file) {
        error!("write daemon pid failed: {}", e);
    }

    // tokio runtime
    let rt = tokio::runtime::Builder::new_multi_thread()
        .enable_all()
        .thread_name("dsms_client")
        .build()
        .expect("failed to build tokio runtime");

    if let Err(e) = rt.block_on(async_main(Arc::new(daemon_cfg), cfg_path)) {
        error!("fatal: {}", e);
        std::process::exit(1);
    }

    config::remove_daemon_pid(&config::default_daemon_pid_file());
}

async fn async_main(cfg: Arc<config::DaemonConfig>, config_path: String) -> Result<(), String> {
    // 关闭信号通道
    let (shutdown_tx, shutdown_rx) = tokio::sync::watch::channel(false);
    #[cfg(target_os = "windows")]
    let _ = GLOBAL_SHUTDOWN.set(shutdown_tx.clone());

    // 信号处理（平台差异）
    signal_handler(shutdown_tx.clone());

    // IPC handler
    let handler = ipc::AppHandler::new(cfg.clone());

    // 任务 1：IPC 服务器
    let ipc_path = cfg.socket_path.clone();
    let h = handler.clone();
    let rx1 = shutdown_rx.clone();
    let ipc_task = tokio::spawn(async move {
        let result = start_ipc_server(&ipc_path, h, rx1).await;
        if let Err(e) = result {
            error!("IPC server error: {}", e);
        }
    });

    // 任务 2：Supervisor 监控 Worker
    let mut sup = supervisor::Supervisor::new(cfg.clone(), config_path);
    let rx2 = shutdown_rx.clone();
    let sup_task = tokio::spawn(async move {
        sup.run(rx2).await;
    });

    // 等待关闭信号
    let mut rx = shutdown_rx.clone();
    while !*rx.borrow() {
        if rx.changed().await.is_err() {
            break;
        }
    }

    info!("graceful shutdown: stopping worker (handled by supervisor)");

    // 等待 IPC 与 supervisor 收尾（supervisor 需 kill+waitpid worker，留足 10s）
    let _ = tokio::time::timeout(std::time::Duration::from_secs(3), ipc_task).await;
    let _ = tokio::time::timeout(std::time::Duration::from_secs(10), sup_task).await;

    info!("dsms_client exited");
    Ok(())
}

/// 启动 IPC 服务器（平台差异）
async fn start_ipc_server(
    path: &str,
    handler: Arc<ipc::AppHandler>,
    shutdown: tokio::sync::watch::Receiver<bool>,
) -> Result<(), String> {
    #[cfg(target_os = "linux")]
    {
        ipc::unix::serve(path, handler, shutdown).await
    }
    #[cfg(target_os = "windows")]
    {
        ipc::named_pipe::serve(path, handler, shutdown).await
    }
    #[cfg(not(any(target_os = "linux", target_os = "windows")))]
    {
        let _ = (path, handler, shutdown);
        Err("unsupported platform".to_string())
    }
}

/// 信号处理（平台差异）
fn signal_handler(shutdown_tx: tokio::sync::watch::Sender<bool>) {
    #[cfg(target_os = "linux")]
    {
        use tokio::signal::unix::{signal, SignalKind};
        let tx = shutdown_tx;
        tokio::spawn(async move {
            let mut term = signal(SignalKind::terminate()).expect("sigterm handler");
            let mut int = signal(SignalKind::interrupt()).expect("sigint handler");
            let mut quit = signal(SignalKind::quit()).expect("sigquit handler");
            tokio::select! {
                _ = term.recv() => {}
                _ = int.recv() => {}
                _ = quit.recv() => {}
            }
            info!("signal received, shutting down");
            let _ = tx.send(true);
        });
    }
    #[cfg(target_os = "windows")]
    {
        let tx = shutdown_tx;
        tokio::spawn(async move {
            // 使用 tokio Ctrl+C handler
            match tokio::signal::ctrl_c().await {
                Ok(()) => {
                    info!("Ctrl+C received, shutting down");
                    let _ = tx.send(true);
                }
                Err(e) => {
                    error!("ctrl_c handler error: {}", e);
                }
            }
        });
    }
    #[cfg(not(any(target_os = "linux", target_os = "windows")))]
    {
        let _ = shutdown_tx;
    }
}

/// --shutdown 实现：发送关闭信号给运行中的守护进程
#[cfg(target_os = "linux")]
fn shutdown_running() {
    let pid_path = std::env::var("DSMS_DAEMON_PID")
        .unwrap_or_else(|_| config::default_daemon_pid_file().to_string());
    match std::fs::read_to_string(&pid_path) {
        Ok(s) => {
            if let Ok(pid) = s.trim().parse::<u32>() {
                let nix_pid = nix::unistd::Pid::from_raw(pid as i32);
                match nix::sys::signal::kill(nix_pid, nix::sys::signal::Signal::SIGTERM) {
                    Ok(()) => println!("shutdown signal sent to pid {}", pid),
                    Err(e) => {
                        eprintln!("failed to signal pid {}: {}", pid, e);
                        std::process::exit(1);
                    }
                }
            } else {
                eprintln!("invalid pid file content: {}", s.trim());
                std::process::exit(1);
            }
        }
        Err(e) => {
            eprintln!("daemon pid file {} unreadable: {}", pid_path, e);
            std::process::exit(1);
        }
    }
}

/// --shutdown 实现（Windows：通过 Named Pipe 发送 shutdown 消息）
#[cfg(target_os = "windows")]
fn shutdown_running() {
    let pid_path = std::env::var("DSMS_DAEMON_PID")
        .unwrap_or_else(|_| config::default_daemon_pid_file().to_string());

    // 1. 通过 Named Pipe 发送 shutdown 消息给 Worker
    let rt = tokio::runtime::Runtime::new().expect("tokio runtime for shutdown");
    if let Err(e) = rt.block_on(ipc::named_pipe::send_shutdown("")) {
        eprintln!("[dsms_client] send shutdown via pipe: {}", e);
    }

    // 2. 读取守护进程 PID 并 TerminateProcess
    match std::fs::read_to_string(&pid_path) {
        Ok(s) => {
            if let Ok(pid) = s.trim().parse::<u32>() {
                use windows_sys::Win32::Foundation::FALSE;
                use windows_sys::Win32::System::Threading::{
                    OpenProcess, TerminateProcess, PROCESS_TERMINATE, PROCESS_QUERY_INFORMATION,
                };
                unsafe {
                    let h = OpenProcess(PROCESS_TERMINATE | PROCESS_QUERY_INFORMATION, FALSE, pid);
                    if h.is_null() {
                        eprintln!("daemon pid {} not running", pid);
                        std::process::exit(1);
                    }
                    TerminateProcess(h, 0);
                    windows_sys::Win32::Foundation::CloseHandle(h);
                }
                println!("shutdown sent to pid {}", pid);
            } else {
                eprintln!("invalid pid file content: {}", s.trim());
                std::process::exit(1);
            }
        }
        Err(e) => {
            eprintln!("daemon pid file {} unreadable: {}", pid_path, e);
            std::process::exit(1);
        }
    }
}