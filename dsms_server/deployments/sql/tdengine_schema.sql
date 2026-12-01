-- ============================================================
-- DSMS TDengine 3.x Schema v1.1
-- 使用 Stream（流计算）替代 2.x 的 Continuous Query
-- 注意：TDengine 3.x 保留字包括 version, value, host 等
-- ============================================================

-- 1. 创建数据库
CREATE DATABASE IF NOT EXISTS dsms_metrics KEEP 365 DURATION 30 VGROUPS 2;
USE dsms_metrics;

-- ============================================================
-- 2. 原始数据超级表
-- ============================================================

-- 2.1 服务器资源指标（原始数据，15s 采样）
CREATE STABLE IF NOT EXISTS st_server_metrics (
  ts          TIMESTAMP,
  cpu_usage   FLOAT,
  mem_usage   FLOAT,
  disk_usage  FLOAT,
  net_rx_bytes BIGINT,
  net_tx_bytes BIGINT,
  load_1m     FLOAT,
  load_5m     FLOAT,
  load_15m    FLOAT,
  process_count INT,
  load_status VARCHAR(16)
) TAGS (
  server_id   VARCHAR(40),
  hostname    VARCHAR(128),
  group_id    BIGINT
);

-- 2.2 服务器心跳（cli_version 替代 client_version，version 为保留字）
CREATE STABLE IF NOT EXISTS st_server_heartbeat (
  ts              TIMESTAMP,
  cli_version     VARCHAR(32),
  uptime_seconds  BIGINT,
  cpu_cores       INT,
  mem_total_mb    BIGINT,
  disk_total_gb  INT,
  os_info         VARCHAR(128),
  arch            VARCHAR(16)
) TAGS (
  server_id   VARCHAR(40),
  hostname    VARCHAR(128)
);

-- 2.3 任务执行状态
CREATE STABLE IF NOT EXISTS st_task_exec_status (
  ts          TIMESTAMP,
  task_id     VARCHAR(32),
  process_name VARCHAR(64),
  status      VARCHAR(16),
  cpu_usage   FLOAT,
  mem_usage   FLOAT,
  pid         INT
) TAGS (
  server_id   VARCHAR(40),
  task_name   VARCHAR(128)
);

-- 2.4 负载事件（metric_value 替代 value，value 为保留字）
CREATE STABLE IF NOT EXISTS st_load_events (
  ts          TIMESTAMP,
  event_type  VARCHAR(32),
  metric      VARCHAR(32),
  metric_value FLOAT,
  threshold   FLOAT,
  message     VARCHAR(1024)
) TAGS (
  server_id   VARCHAR(40),
  hostname    VARCHAR(128)
);

-- ============================================================
-- 3. Stream（流计算）— 降采样
-- TDengine 3.x CREATE STREAM 语法：
--   - TAGS 子句定义目标表标签（stream 自动创建目标超级表）
--   - SELECT 不包含 TAG 列（由 PARTITION BY 自动映射）
--   - 不要预创建目标表（stream 会自动创建）
-- ============================================================

-- 3.1 原始 15s → 1分钟降采样 Stream
CREATE STREAM IF NOT EXISTS stream_metrics_1m
INTO st_metrics_1m
TAGS (server_id VARCHAR(40))
AS
  SELECT _wstart AS ts,
         AVG(cpu_usage)   AS cpu_avg,
         MAX(cpu_usage)   AS cpu_max,
         AVG(mem_usage)   AS mem_avg,
         MAX(mem_usage)   AS mem_max,
         AVG(disk_usage)  AS disk_avg,
         MAX(disk_usage)  AS disk_max,
         SUM(net_rx_bytes) AS net_rx_sum,
         SUM(net_tx_bytes) AS net_tx_sum,
         AVG(load_1m)     AS load_1m_avg,
         COUNT(*)         AS sample_count
  FROM st_server_metrics
  PARTITION BY server_id
  INTERVAL(1m);

-- 3.2 1分钟 → 1小时降采样 Stream
CREATE STREAM IF NOT EXISTS stream_metrics_1h
INTO st_metrics_1h
TAGS (server_id VARCHAR(40))
AS
  SELECT _wstart AS ts,
         AVG(cpu_avg)   AS cpu_avg,
         MAX(cpu_max)   AS cpu_max,
         AVG(mem_avg)   AS mem_avg,
         MAX(mem_max)   AS mem_max,
         AVG(disk_avg)  AS disk_avg,
         MAX(disk_max)  AS disk_max,
         SUM(net_rx_sum) AS net_rx_sum,
         SUM(net_tx_sum) AS net_tx_sum,
         AVG(load_1m_avg) AS load_1m_avg,
         SUM(sample_count) AS sample_count
  FROM st_metrics_1m
  PARTITION BY server_id
  INTERVAL(1h);

-- 3.3 1小时 → 1天降采样 Stream
CREATE STREAM IF NOT EXISTS stream_metrics_1d
INTO st_metrics_1d
TAGS (server_id VARCHAR(40))
AS
  SELECT _wstart AS ts,
         AVG(cpu_avg)   AS cpu_avg,
         MAX(cpu_max)   AS cpu_max,
         AVG(mem_avg)   AS mem_avg,
         MAX(mem_max)   AS mem_max,
         AVG(disk_avg)  AS disk_avg,
         MAX(disk_max)  AS disk_max,
         SUM(net_rx_sum) AS net_rx_sum,
         SUM(net_tx_sum) AS net_tx_sum,
         AVG(load_1m_avg) AS load_1m_avg,
         SUM(sample_count) AS sample_count
  FROM st_metrics_1h
  PARTITION BY server_id
  INTERVAL(1d);

-- ============================================================
-- 4. 查看 Stream 状态
-- SHOW STREAMS;
-- ============================================================
