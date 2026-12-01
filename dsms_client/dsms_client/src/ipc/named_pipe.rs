//! Windows Named Pipe IPC 服务器
//!
//! 传输层：\\.\pipe\dsms（Named Pipe）  
//! 协议：JSON 行分隔（与 Unix Socket 版完全一致）
//!
//! 注意：当前设计为单 Worker 单连接，无需多实例。
//! 使用 tokio::net::windows::named_pipe 的异步 API。

use super::AppHandler;
use crate::protocol::{IpcRequest, IpcResponse};
use std::sync::Arc;
use tokio::io::{AsyncBufReadExt, AsyncWriteExt, BufReader};
use tokio::net::windows::named_pipe::{ServerOptions, NamedPipeServer};
use tracing::{error, info, warn};

/// 默认 Pipe 名称
const PIPE_NAME: &str = r"\\.\pipe\dsms";

/// 启动 Named Pipe 服务器，直到 shutdown 信号触发关闭
pub async fn serve(
    pipe_name: &str,
    handler: Arc<AppHandler>,
    mut shutdown: tokio::sync::watch::Receiver<bool>,
) -> Result<(), String> {
    let name = if pipe_name.is_empty() { PIPE_NAME } else { pipe_name };

    info!(pipe = %name, "IPC Named Pipe server starting");

    // Windows Named Pipe 需要循环 accept 新连接
    // 当前为单 Worker 模式，但为兼容性仍循环接受连接
    loop {
        // 创建 pipe 实例（connect() 成功后实例即成为已连接端）
        let server = ServerOptions::new()
            .create(name)
            .map_err(|e| format!("create named pipe {}: {}", name, e))?;

        let connected = tokio::select! {
            _ = shutdown.changed() => None,
            result = server.connect() => Some(result),
        };

        let result = match connected {
            None => {
                info!("IPC Named Pipe server shutting down");
                break;
            }
            Some(r) => r,
        };

        match result {
            Ok(()) => {
                let handler = handler.clone();
                tokio::spawn(async move {
                    handle_conn(server, handler).await;
                });
            }
            Err(e) => {
                warn!("named pipe connect error: {}", e);
                // 短暂等待后重试，避免快速循环
                tokio::time::sleep(std::time::Duration::from_millis(100)).await;
            }
        }
    }

    info!("IPC Named Pipe server stopped");
    Ok(())
}

/// 处理单个 Named Pipe 连接
async fn handle_conn(pipe: NamedPipeServer, handler: Arc<AppHandler>) {
    // NamedPipeServer 实现了 AsyncRead + AsyncWrite
    let (read_half, mut write_half) = tokio::io::split(pipe);
    let mut reader = BufReader::new(read_half);
    let mut line = String::new();

    loop {
        line.clear();
        match reader.read_line(&mut line).await {
            Ok(0) => break, // 连接关闭
            Ok(_) => {
                let trimmed = line.trim();
                if trimmed.is_empty() {
                    continue;
                }
                let resp = dispatch(trimmed, &handler);
                let bytes = crate::protocol::encode_response(&resp);
                if let Err(e) = write_half.write_all(&bytes).await {
                    warn!("write response failed: {}", e);
                    break;
                }
                if let Err(e) = write_half.flush().await {
                    warn!("flush failed: {}", e);
                    break;
                }
            }
            Err(e) => {
                warn!("read error: {}", e);
                break;
            }
        }
    }
}

/// 分发 IPC 请求（与 Unix 版完全一致）
fn dispatch(line: &str, handler: &Arc<AppHandler>) -> IpcResponse {
    match serde_json::from_str::<IpcRequest>(line) {
        Ok(req) => handler.handle(&req),
        Err(e) => {
            error!("bad IPC request: {}", e);
            IpcResponse::err(0, crate::protocol::IPC_ERR_METHOD, format!("malformed request: {}", e))
        }
    }
}

/// 通过 Named Pipe 发送 shutdown 消息给 Worker
pub async fn send_shutdown(pipe_name: &str) -> Result<(), String> {
    use tokio::net::windows::named_pipe::ClientOptions;

    let name = if pipe_name.is_empty() { PIPE_NAME } else { pipe_name };

    let mut client = ClientOptions::new()
        .open(name)
        .map_err(|e| format!("connect to named pipe for shutdown: {}", e))?;

    let shutdown_msg = serde_json::json!({
        "method": "shutdown",
        "params": {},
        "id": 0
    });
    let mut data = serde_json::to_string(&shutdown_msg)
        .map_err(|e| format!("marshal shutdown: {}", e))?;
    data.push('\n');

    client.write_all(data.as_bytes()).await
        .map_err(|e| format!("write shutdown: {}", e))?;
    client.flush().await
        .map_err(|e| format!("flush shutdown: {}", e))?;

    // 丢弃 Worker 的响应（Worker 收到 shutdown 后直接退出）
    tokio::time::sleep(std::time::Duration::from_millis(500)).await;

    Ok(())
}