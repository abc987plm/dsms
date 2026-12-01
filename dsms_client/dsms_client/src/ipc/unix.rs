//! Unix Domain Socket IPC 服务器（Linux）
//! #[cfg(target_os = "linux")]

use super::AppHandler;
use crate::protocol::{IpcRequest, IpcResponse};
use std::sync::Arc;
use tokio::io::{AsyncBufReadExt, AsyncWriteExt, BufReader};
use tokio::net::UnixListener;
use tracing::{error, info, warn};

/// 启动 Unix Socket 服务器，直到信号触发关闭
pub async fn serve(socket_path: &str, handler: Arc<AppHandler>, mut shutdown: tokio::sync::watch::Receiver<bool>) -> Result<(), String> {
    // 清理残留 socket
    let _ = std::fs::remove_file(socket_path);
    if let Some(dir) = std::path::Path::new(socket_path).parent() {
        let _ = std::fs::create_dir_all(dir);
    }

    let listener = UnixListener::bind(socket_path)
        .map_err(|e| format!("bind {}: {}", socket_path, e))?;
    // 权限收紧 0600，属主 root
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let _ = std::fs::set_permissions(socket_path, std::fs::Permissions::from_mode(0o600));
    }

    info!(path = socket_path, "IPC server listening");

    loop {
        tokio::select! {
            _ = shutdown.changed() => {
                if *shutdown.borrow() {
                    info!("IPC server shutting down");
                    break;
                }
            }
            accept = listener.accept() => {
                match accept {
                    Ok((stream, _addr)) => {
                        let handler = handler.clone();
                        tokio::spawn(async move {
                            handle_conn(stream, handler).await;
                        });
                    }
                    Err(e) => {
                        warn!("accept error: {}", e);
                    }
                }
            }
        }
    }

    let _ = std::fs::remove_file(socket_path);
    Ok(())
}

async fn handle_conn(mut stream: tokio::net::UnixStream, handler: Arc<AppHandler>) {
    let (read_half, mut write_half) = stream.split();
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

fn dispatch(line: &str, handler: &Arc<AppHandler>) -> IpcResponse {
    match serde_json::from_str::<IpcRequest>(line) {
        Ok(req) => handler.handle(&req),
        Err(e) => {
            error!("bad IPC request: {}", e);
            IpcResponse::err(0, crate::protocol::IPC_ERR_METHOD, format!("malformed request: {}", e))
        }
    }
}
