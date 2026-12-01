//! IPC 服务器：Unix Domain Socket（Linux）/ Named Pipe（Windows）
//! 协议：JSON 行分隔（架构 1.4 节），单连接串行请求-响应

#[cfg(target_os = "linux")]
pub mod unix;
#[cfg(target_os = "windows")]
pub mod named_pipe;

use crate::config::DaemonConfig;
use crate::metrics;
use crate::process;
use crate::protocol::*;
use crate::resource;
use serde_json::json;
use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::{Arc, Mutex};
use tracing::{info, warn};

/// 已启动任务上下文（守护进程侧跟踪）
#[derive(Debug, Clone)]
pub struct TaskCtx {
    pub pid: u32,
    pub group_path: String,
    pub process_name: String,
}

/// IPC 处理器：实现全部 9 个方法
pub struct AppHandler {
    pub cfg: Arc<DaemonConfig>,
    pub tasks: Arc<Mutex<HashMap<u32, TaskCtx>>>,
}

impl AppHandler {
    pub fn new(cfg: Arc<DaemonConfig>) -> Arc<Self> {
        Arc::new(Self {
            cfg,
            tasks: Arc::new(Mutex::new(HashMap::new())),
        })
    }

    pub fn handle(&self, req: &IpcRequest) -> IpcResponse {
        match req.method.as_str() {
            "ping" => IpcResponse::ok(
                req.id,
                json!({"pong": true, "version": env!("CARGO_PKG_VERSION")}),
            ),
            "collect_host_info" => match metrics::collect_host_info() {
                Ok(info) => IpcResponse::ok(req.id, serde_json::to_value(&info).unwrap_or_default()),
                Err(e) => IpcResponse::err(req.id, IPC_ERR_METRICS, format!("collect_host_info: {}", e)),
            },
            "get_system_metrics" => match metrics::collect_system() {
                Ok(m) => IpcResponse::ok(req.id, serde_json::to_value(&m).unwrap_or_default()),
                Err(e) => IpcResponse::err(req.id, IPC_ERR_METRICS, format!("get_system_metrics: {}", e)),
            },
            "spawn_task" => self.handle_spawn(req),
            "kill_task" => self.handle_kill(req),
            "pause_task" => self.handle_pause(req, true),
            "resume_task" => self.handle_pause(req, false),
            "update_limits" => self.handle_update_limits(req),
            "get_task_metrics" => self.handle_task_metrics(req),
            "shutdown" => IpcResponse::ok(req.id, json!({"ack": true})),
            other => IpcResponse::err(req.id, IPC_ERR_METHOD, format!("unknown method: {}", other)),
        }
    }

    /// 解析 process_name → 可执行路径
    fn resolve_exec_path(&self, process_name: &str) -> Result<String, String> {
        if process_name.contains('/') || process_name.contains('\\') {
            // 绝对/相对路径
            return Ok(process_name.to_string());
        }
        // 默认任务进程目录
        let p = PathBuf::from(&self.cfg.task_process_dir).join(process_name);
        // Windows 上尝试 .exe 后缀
        #[cfg(target_os = "windows")]
        let p = if p.extension().is_none() {
            p.with_extension("exe")
        } else {
            p
        };
        if p.exists() {
            Ok(p.to_string_lossy().to_string())
        } else {
            Err(format!("task process not found: {}", p.display()))
        }
    }

    fn handle_spawn(&self, req: &IpcRequest) -> IpcResponse {
        let params: SpawnTaskParams = match serde_json::from_value(req.params.clone()) {
            Ok(p) => p,
            Err(e) => {
                return IpcResponse::err(req.id, IPC_ERR_PROCESS, format!("bad spawn_task params: {}", e))
            }
        };

        let exec_path = match self.resolve_exec_path(&params.process_name) {
            Ok(p) => p,
            Err(e) => return IpcResponse::err(req.id, IPC_ERR_PROCESS, e),
        };

        // 组名：task-<task_id 或 uuid>
        let group_name = if params.task_id.is_empty() {
            format!("task-{}", uuid::Uuid::new_v4().simple())
        } else {
            format!("task-{}", params.task_id)
        };

        // 1. 创建资源组
        let group_path = match resource::create_group(&group_name, params.cpu_max, params.mem_max) {
            Ok(g) => g,
            Err(e) => return IpcResponse::err(req.id, IPC_ERR_RESOURCE, format!("create_group: {}", e)),
        };

        // 2. 启动进程
        let env: Vec<(String, String)> = params.env.iter().map(|p| (p.k.clone(), p.v.clone())).collect();
        let pid = match process::spawn(&exec_path, &params.args, &env) {
            Ok(pid) => pid,
            Err(e) => {
                let _ = resource::destroy_group(&group_path);
                return IpcResponse::err(req.id, IPC_ERR_PROCESS, format!("spawn: {}", e));
            }
        };

        // 3. 纳入资源组（尽量缩短未受限窗口）
        if let Err(e) = resource::add_pid(&group_path, pid) {
            warn!(pid, group = %group_path, "add_pid failed, killing task: {}", e);
            let _ = process::kill(pid, false, 0);
            let _ = resource::destroy_group(&group_path);
            return IpcResponse::err(req.id, IPC_ERR_RESOURCE, format!("add_pid: {}", e));
        }

        // 4. 记录上下文
        {
            let mut tasks = self.tasks.lock().unwrap();
            tasks.insert(pid, TaskCtx {
                pid,
                group_path: group_path.clone(),
                process_name: params.process_name.clone(),
            });
        }

        info!(pid, group = %group_path, process = %params.process_name, "task spawned");
        IpcResponse::ok(
            req.id,
            json!({"pid": pid, "group_path": group_path}),
        )
    }

    fn handle_kill(&self, req: &IpcRequest) -> IpcResponse {
        let params: KillTaskParams = match serde_json::from_value(req.params.clone()) {
            Ok(p) => p,
            Err(e) => return IpcResponse::err(req.id, IPC_ERR_PROCESS, format!("bad kill_task params: {}", e)),
        };

        let timeout = if params.timeout_sec == 0 { 10 } else { params.timeout_sec };
        // 必须击杀整个进程组：任务二进制常 fork 子进程，若只 kill 主 PID，
        // 子进程会变孤儿继续运行，随后 destroy_group 把它们迁回无限制父组 → 脱离 cgroup、CPU 跑满。
        // spawn() 用 process_group(0) 创建了独立进程组（pgid == 子进程 PID），
        // 因此对 -pgid 发信号只影响任务自身，不会波及守护进程。
        match process::kill_process_group(params.pid, params.graceful, timeout) {
            Ok(_) => {
                process::waitpid(params.pid);
                let group_path = if !params.group_path.is_empty() {
                    Some(params.group_path.clone())
                } else {
                    self.tasks.lock().unwrap().get(&params.pid).map(|t| t.group_path.clone())
                };

                if params.destroy_group {
                    if let Some(g) = &group_path {
                        let _ = resource::destroy_group(g);
                    }
                }
                self.tasks.lock().unwrap().remove(&params.pid);
                info!(pid = params.pid, "task killed");
                IpcResponse::ok(req.id, json!({"killed": true}))
            }
            Err(e) => IpcResponse::err(req.id, IPC_ERR_PROCESS, format!("kill: {}", e)),
        }
    }

    fn handle_pause(&self, req: &IpcRequest, do_pause: bool) -> IpcResponse {
        let params: PidParams = match serde_json::from_value(req.params.clone()) {
            Ok(p) => p,
            Err(e) => return IpcResponse::err(req.id, IPC_ERR_PROCESS, format!("bad params: {}", e)),
        };
        let result = if do_pause {
            process::pause(params.pid)
        } else {
            process::resume(params.pid)
        };
        match result {
            Ok(()) => IpcResponse::ok(req.id, json!({"value": true})),
            Err(e) => {
                let code = if e.contains("not supported") {
                    -106 // IPC_ERR_NOT_SUPPORTED
                } else {
                    IPC_ERR_PROCESS
                };
                IpcResponse::err(req.id, code, format!("{}: {}", if do_pause { "pause" } else { "resume" }, e))
            }
        }
    }

    fn handle_update_limits(&self, req: &IpcRequest) -> IpcResponse {
        let params: UpdateLimitsParams = match serde_json::from_value(req.params.clone()) {
            Ok(p) => p,
            Err(e) => return IpcResponse::err(req.id, IPC_ERR_RESOURCE, format!("bad update_limits params: {}", e)),
        };
        let group_path = if !params.group_path.is_empty() {
            params.group_path.clone()
        } else {
            match self.tasks.lock().unwrap().get(&params.pid) {
                Some(t) => t.group_path.clone(),
                None => return IpcResponse::err(req.id, IPC_ERR_RESOURCE, "task not tracked"),
            }
        };
        match resource::update_limits(&group_path, params.cpu_max, params.mem_max) {
            Ok(()) => IpcResponse::ok(req.id, json!({"updated": true})),
            Err(e) => IpcResponse::err(req.id, IPC_ERR_RESOURCE, format!("update_limits: {}", e)),
        }
    }

    fn handle_task_metrics(&self, req: &IpcRequest) -> IpcResponse {
        let params: PidParams = match serde_json::from_value(req.params.clone()) {
            Ok(p) => p,
            Err(e) => return IpcResponse::err(req.id, IPC_ERR_METRICS, format!("bad params: {}", e)),
        };
        if !process::is_alive(params.pid) {
            return IpcResponse::ok(
                req.id,
                json!({"pid": params.pid, "cpu_usage": 0.0, "mem_usage_mb": 0.0, "alive": false}),
            );
        }
        match metrics::collect_process(params.pid) {
            Ok(m) => IpcResponse::ok(req.id, serde_json::to_value(&m).unwrap_or_default()),
            Err(e) => IpcResponse::err(req.id, IPC_ERR_METRICS, format!("get_task_metrics: {}", e)),
        }
    }
}