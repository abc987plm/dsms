//! dsms_client 日志初始化（tracing + 文件轮转）

use crate::config::LogConfig;
use tracing_appender::non_blocking::WorkerGuard;
use tracing_subscriber::EnvFilter;

/// 初始化日志。返回非阻塞写线程 guard（必须持有，否则日志丢失）。
pub fn init(cfg: &LogConfig) -> Option<WorkerGuard> {
    let level = crate::config::parse_level(&cfg.level);

    // 文件轮转输出（tracing-appender 0.2.x 兼容构造方式）
    let file_appender = tracing_appender::rolling::RollingFileAppender::new(
        tracing_appender::rolling::Rotation::DAILY,
        &cfg.dir,
        "dsms_client.log",
    );

    let (non_blocking, guard) = tracing_appender::non_blocking(file_appender);

    let filter = EnvFilter::try_from_default_env()
        .unwrap_or_else(|_| EnvFilter::new(level.to_string()));

    tracing_subscriber::fmt()
        .with_env_filter(filter)
        .with_ansi(false)
        .with_writer(non_blocking)
        .with_target(false)
        .try_init()
        .ok();

    Some(guard)
}
