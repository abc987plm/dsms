//! Windows Service 集成（dsms_client 守护进程注册为 Windows Service）
//!
//! 服务名称：DSMS
//! 显示名称：DSMS Client Daemon
//! 启动类型：自动启动
//! 恢复策略：失败后重启（首次 5s、第二次 10s、后续 30s）

use std::ffi::OsString;
use tracing::{error, info};

use windows_service::service::{
    ServiceControl, ServiceControlAccept, ServiceExitCode, ServiceState, ServiceStatus,
    ServiceType,
};
use windows_service::service_control_handler::{self, ServiceControlHandlerResult};
use windows_service::{define_windows_service, service_dispatcher};

define_windows_service!(ffi_service_main, my_service_main);

fn my_service_main(_arguments: Vec<OsString>) {
    if let Err(e) = run_service() {
        error!("DSMS service error: {}", e);
    }
}

/// Windows Service 入口
///
/// 处理命令行参数：
/// - `--install`：注册服务
/// - `--uninstall`：卸载服务
/// - 无参数：作为 Service 启动
pub fn run() -> Result<(), String> {
    let args: Vec<String> = std::env::args().collect();

    // 检查特殊命令
    if args.iter().any(|a| a == "--install") {
        return install_service();
    }
    if args.iter().any(|a| a == "--uninstall") {
        return uninstall_service();
    }

    // 作为 Windows Service 运行（由 SCM 拉起，阻塞至服务退出）
    service_dispatcher::start("DSMS", ffi_service_main)
        .map_err(|e| format!("start service dispatcher: {}", e))?;
    Ok(())
}

/// 注册 Windows Service
fn install_service() -> Result<(), String> {
    use windows_service::service::{
        ServiceAccess, ServiceErrorControl, ServiceInfo, ServiceStartType, ServiceType,
    };
    use windows_service::service_manager::{ServiceManager, ServiceManagerAccess};

    let exe_path = std::env::current_exe()
        .map_err(|e| format!("get exe path: {}", e))?;

    // 捕获 --config <path>，作为服务启动参数持久化（install.ps1 契约）
    let args: Vec<String> = std::env::args().collect();
    let mut launch_arguments: Vec<OsString> = Vec::new();
    if let Some(pos) = args.iter().position(|a| a == "--config") {
        if let Some(cfg) = args.get(pos + 1) {
            launch_arguments.push("--config".into());
            launch_arguments.push(cfg.into());
        }
    }

    let manager = ServiceManager::local_computer(
        None::<&str>,
        ServiceManagerAccess::CREATE_SERVICE,
    )
    .map_err(|e| format!("open service manager: {}", e))?;

    let service_info = ServiceInfo {
        name: OsString::from("DSMS"),
        display_name: OsString::from("DSMS Client Daemon"),
        service_type: ServiceType::OWN_PROCESS,
        start_type: ServiceStartType::AutoStart,
        error_control: ServiceErrorControl::Normal,
        executable_path: exe_path,
        launch_arguments,
        dependencies: vec![],
        account_name: None,
        account_password: None,
    };

    let _service = manager
        .create_service(&service_info, ServiceAccess::empty())
        .map_err(|e| format!("create service: {}", e))?;

    // 设置恢复策略（通过 sc.exe 更可靠）
    // sc.exe failure DSMS reset=86400 actions=restart/5000/restart/10000/restart/30000
    let sc_output = std::process::Command::new("sc.exe")
        .args([
            "failure", "DSMS",
            "reset=", "86400",
            "actions=", "restart/5000/restart/10000/restart/30000",
        ])
        .output()
        .map_err(|e| format!("sc.exe failure: {}", e))?;

    if !sc_output.status.success() {
        let stderr = String::from_utf8_lossy(&sc_output.stderr);
        eprintln!("[dsms_client] warning: sc.exe failure config failed: {}", stderr);
    }

    // 设置依赖
    let _ = std::process::Command::new("sc.exe")
        .args(["config", "DSMS", "depend=", "Tcpip"])
        .output();

    println!("DSMS service installed successfully");
    info!("DSMS service installed");
    Ok(())
}

/// 卸载 Windows Service
fn uninstall_service() -> Result<(), String> {
    use windows_service::service::ServiceAccess;
    use windows_service::service_manager::{ServiceManager, ServiceManagerAccess};

    let manager = ServiceManager::local_computer(
        None::<&str>,
        ServiceManagerAccess::CONNECT,
    )
    .map_err(|e| format!("open service manager: {}", e))?;

    let service = manager
        .open_service("DSMS", ServiceAccess::DELETE | ServiceAccess::STOP | ServiceAccess::QUERY_STATUS)
        .map_err(|e| format!("open DSMS service: {}", e))?;

    // 尝试停止服务
    if let Ok(status) = service.query_status() {
        use windows_service::service::ServiceState;
        if status.current_state != ServiceState::Stopped {
            if let Err(e) = service.stop() {
                eprintln!("[dsms_client] warning: stop service failed: {}", e);
            }
            // 等待停止
            std::thread::sleep(std::time::Duration::from_secs(3));
        }
    }

    service
        .delete()
        .map_err(|e| format!("delete service: {}", e))?;

    println!("DSMS service uninstalled successfully");
    info!("DSMS service uninstalled");
    Ok(())
}

/// 作为 Windows Service 运行
fn run_service() -> Result<(), String> {
    // SCM Stop 信号通道
    let (stop_tx, stop_rx) = std::sync::mpsc::channel::<()>();

    let event_handler = move |control_event| -> ServiceControlHandlerResult {
        match control_event {
            ServiceControl::Interrogate => ServiceControlHandlerResult::NoError,
            ServiceControl::Stop | ServiceControl::Shutdown => {
                info!("service stop/shutdown requested");
                let _ = stop_tx.send(());
                ServiceControlHandlerResult::NoError
            }
            _ => ServiceControlHandlerResult::NotImplemented,
        }
    };

    let status_handle = service_control_handler::register("DSMS", event_handler)
        .map_err(|e| format!("register service handler: {}", e))?;

    set_service_status(&status_handle, ServiceState::Running, true)?;
    info!("DSMS service started");

    // 守护进程业务逻辑在独立线程运行（内部自建 tokio runtime）
    let daemon = std::thread::Builder::new()
        .name("dsms_client-daemon".to_string())
        .spawn(crate::run_daemon)
        .map_err(|e| format!("spawn daemon thread: {}", e))?;

    // 等待 SCM Stop（阻塞）
    let _ = stop_rx.recv();

    // 通知守护进程优雅退出（supervisor 会 kill+waitpid worker）
    crate::request_global_shutdown();

    // 等守护进程收尾（supervisor 最多 ~10s），SCM 默认容忍 30s
    let _ = daemon.join();

    set_service_status(&status_handle, ServiceState::Stopped, false)?;
    info!("DSMS service stopped");
    Ok(())
}

fn set_service_status(
    handle: &windows_service::service_control_handler::ServiceStatusHandle,
    state: ServiceState,
    running: bool,
) -> Result<(), String> {
    handle
        .set_service_status(ServiceStatus {
            service_type: ServiceType::OWN_PROCESS,
            current_state: state,
            controls_accepted: if running {
                ServiceControlAccept::STOP | ServiceControlAccept::SHUTDOWN
            } else {
                ServiceControlAccept::empty()
            },
            exit_code: ServiceExitCode::Win32(0),
            checkpoint: 0,
            wait_hint: std::time::Duration::default(),
            process_id: None,
        })
        .map_err(|e| format!("set service status {:?}: {}", state, e))
}
