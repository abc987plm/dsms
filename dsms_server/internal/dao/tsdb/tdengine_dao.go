package tsdb

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// DAO TDengine 时序数据访问（超表写入与查询）
// 对应 deployments/sql/tdengine_schema.sql 中的超级表
type DAO struct {
	db *sql.DB
}

func NewDAO(db *sql.DB) *DAO {
	return &DAO{db: db}
}

// MetricPoint 服务器资源指标（st_server_metrics）
type MetricPoint struct {
	ServerID   string
	Hostname   string
	GroupID    int64
	CPUUsage   float64
	MemUsage   float64
	DiskUsage  float64
	NetRxBytes int64
	NetTxBytes int64
	Load1m     float64
	Load5m     float64
	Load15m    float64
	ProcessCnt int
	LoadStatus string
	Ts         time.Time
}

// HeartbeatPoint 服务器心跳（st_server_heartbeat）
type HeartbeatPoint struct {
	ServerID    string
	Hostname    string
	CliVersion  string
	UptimeSec   int64
	CPUCores    int
	MemTotalMB  int64
	DiskTotalGB int
	OSInfo      string
	Arch        string
	Ts          time.Time
}

// TaskExecPoint 任务执行状态（st_task_exec_status）
type TaskExecPoint struct {
	ServerID    string
	TaskID      string
	TaskName    string
	ProcessName string
	Status      string // running/paused/stopped/completed
	CPUUsage    float64
	MemUsage    float64
	PID         int
	Ts          time.Time
}

// childTable 生成规范化的子表名
// 子表名在数据库内全局唯一，需按超表加前缀区分；
// ServerID 形如 srv-xxxx（含连字符，非法表名字符），替换为下划线
func childTable(stable, serverID string) string {
	safe := strings.ReplaceAll(serverID, "-", "_")
	switch stable {
	case "st_server_metrics":
		return "m_" + safe
	case "st_server_heartbeat":
		return "h_" + safe
	case "st_task_exec_status":
		return "t_" + safe
	}
	return safe
}

// quote 转义并生成 TDengine 字符串字面量。
// 注意：taosRestful 驱动的 ExecContext 对 ? 占位符的字符串插值不会加引号
// （实测生成 TAGS (srv-xxx, node-01) 裸值，TDengine 报 syntax error），
// 因此这里必须手写 SQL 并自行转义单引号（” 翻倍）。
func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// WriteMetrics 写入服务器资源指标（自动建子表）
func (d *DAO) WriteMetrics(ctx context.Context, m *MetricPoint) error {
	table := childTable("st_server_metrics", m.ServerID)
	sqlStr := fmt.Sprintf(
		`INSERT INTO dsms_metrics.%s USING dsms_metrics.st_server_metrics TAGS (%s, %s, %d)
		 (ts, cpu_usage, mem_usage, disk_usage, net_rx_bytes, net_tx_bytes, load_1m, load_5m, load_15m, process_count, load_status)
		 VALUES ('%s', %.4f, %.4f, %.4f, %d, %d, %.4f, %.4f, %.4f, %d, %s)`,
		table,
		quote(m.ServerID), quote(m.Hostname), m.GroupID,
		m.Ts.Format("2006-01-02 15:04:05.000"),
		m.CPUUsage, m.MemUsage, m.DiskUsage,
		m.NetRxBytes, m.NetTxBytes,
		m.Load1m, m.Load5m, m.Load15m,
		m.ProcessCnt, quote(m.LoadStatus),
	)
	_, err := d.db.ExecContext(ctx, sqlStr)
	if err != nil {
		return fmt.Errorf("write metrics: %w", err)
	}
	return nil
}

// WriteHeartbeat 写入服务器心跳（自动建子表）
func (d *DAO) WriteHeartbeat(ctx context.Context, h *HeartbeatPoint) error {
	table := childTable("st_server_heartbeat", h.ServerID)
	sqlStr := fmt.Sprintf(
		`INSERT INTO dsms_metrics.%s USING dsms_metrics.st_server_heartbeat TAGS (%s, %s)
		 (ts, cli_version, uptime_seconds, cpu_cores, mem_total_mb, disk_total_gb, os_info, arch)
		 VALUES ('%s', %s, %d, %d, %d, %d, %s, %s)`,
		table,
		quote(h.ServerID), quote(h.Hostname),
		h.Ts.Format("2006-01-02 15:04:05.000"),
		quote(h.CliVersion), h.UptimeSec, h.CPUCores, h.MemTotalMB, h.DiskTotalGB,
		quote(h.OSInfo), quote(h.Arch),
	)
	_, err := d.db.ExecContext(ctx, sqlStr)
	if err != nil {
		return fmt.Errorf("write heartbeat: %w", err)
	}
	return nil
}

// WriteTaskExec 写入任务执行状态（自动建子表）
func (d *DAO) WriteTaskExec(ctx context.Context, t *TaskExecPoint) error {
	table := childTable("st_task_exec_status", t.ServerID)
	sqlStr := fmt.Sprintf(
		`INSERT INTO dsms_metrics.%s USING dsms_metrics.st_task_exec_status TAGS (%s, %s)
		 (ts, task_id, process_name, status, cpu_usage, mem_usage, pid)
		 VALUES ('%s', %s, %s, %s, %.4f, %.4f, %d)`,
		table,
		quote(t.ServerID), quote(t.TaskName),
		t.Ts.Format("2006-01-02 15:04:05.000"),
		quote(t.TaskID), quote(t.ProcessName), quote(t.Status),
		t.CPUUsage, t.MemUsage, t.PID,
	)
	_, err := d.db.ExecContext(ctx, sqlStr)
	if err != nil {
		return fmt.Errorf("write task exec: %w", err)
	}
	return nil
}

// ========== ST04: 监控查询 ==========

// MetricSample 指标时序采样点（INTERVAL 聚合结果）
type MetricSample struct {
	Ts       time.Time `json:"ts"`
	CPUAvg   float64   `json:"cpu_avg"`
	CPUMax   float64   `json:"cpu_max"`
	MemAvg   float64   `json:"mem_avg"`
	MemMax   float64   `json:"mem_max"`
	DiskAvg  float64   `json:"disk_avg"`
	DiskMax  float64   `json:"disk_max"`
	Load1m   float64   `json:"load_1m"`
	NetRxSum int64     `json:"net_rx_sum"`
	NetTxSum int64     `json:"net_tx_sum"`
}

// NormalizeInterval 校验降采样粒度（白名单，防 SQL 注入；非法值回退 5m）
func NormalizeInterval(interval string) string {
	switch interval {
	case "1m", "5m", "10m", "15m", "30m", "1h", "3h", "6h", "12h", "1d":
		return interval
	default:
		return "5m"
	}
}

// QueryMetricsRange 查询服务器指标时序（按 INTERVAL 降采样聚合）
// interval 示例："1m" / "5m" / "1h"
func (d *DAO) QueryMetricsRange(ctx context.Context, serverID string, start, end time.Time, interval string) ([]MetricSample, error) {
	interval = NormalizeInterval(interval)
	sqlStr := fmt.Sprintf(
		`SELECT _wstart, AVG(cpu_usage), MAX(cpu_usage), AVG(mem_usage), MAX(mem_usage),
		        AVG(disk_usage), MAX(disk_usage), AVG(load_1m), SUM(net_rx_bytes), SUM(net_tx_bytes)
		 FROM dsms_metrics.st_server_metrics
		 WHERE server_id = %s AND ts >= %s AND ts <= %s
		 INTERVAL(%s)`,
		quote(serverID),
		quote(start.Format("2006-01-02 15:04:05.000")),
		quote(end.Format("2006-01-02 15:04:05.000")),
		interval,
	)

	rows, err := d.db.QueryContext(ctx, sqlStr)
	if err != nil {
		return nil, fmt.Errorf("query metrics range: %w", err)
	}
	defer rows.Close()

	var samples []MetricSample
	for rows.Next() {
		var s MetricSample
		var cpuAvg, cpuMax, memAvg, memMax, diskAvg, diskMax, load1m sql.NullFloat64
		var rx, tx sql.NullInt64
		if err := rows.Scan(&s.Ts, &cpuAvg, &cpuMax, &memAvg, &memMax,
			&diskAvg, &diskMax, &load1m, &rx, &tx); err != nil {
			return nil, fmt.Errorf("scan metrics row: %w", err)
		}
		s.CPUAvg = nullF64(cpuAvg)
		s.CPUMax = nullF64(cpuMax)
		s.MemAvg = nullF64(memAvg)
		s.MemMax = nullF64(memMax)
		s.DiskAvg = nullF64(diskAvg)
		s.DiskMax = nullF64(diskMax)
		s.Load1m = nullF64(load1m)
		s.NetRxSum = nullI64(rx)
		s.NetTxSum = nullI64(tx)
		samples = append(samples, s)
	}
	return samples, rows.Err()
}

// QueryGroupMetricsRange 查询多台服务器的聚合指标时序（服务器组趋势）
// 聚合口径：cpu/mem/disk/load 取组内平均，net 取组内求和；serverIDs 为空返回空结果
func (d *DAO) QueryGroupMetricsRange(ctx context.Context, serverIDs []string, start, end time.Time, interval string) ([]MetricSample, error) {
	if len(serverIDs) == 0 {
		return []MetricSample{}, nil
	}
	interval = NormalizeInterval(interval)
	sqlStr := fmt.Sprintf(
		`SELECT _wstart, AVG(cpu_usage), MAX(cpu_usage), AVG(mem_usage), MAX(mem_usage),
		        AVG(disk_usage), MAX(disk_usage), AVG(load_1m), SUM(net_rx_bytes), SUM(net_tx_bytes)
		 FROM dsms_metrics.st_server_metrics
		 WHERE 1=1 %s %s
		 INTERVAL(%s)`,
		serverInClause("server_id", serverIDs),
		tsRangeClause(start, end),
		interval,
	)

	rows, err := d.db.QueryContext(ctx, sqlStr)
	if err != nil {
		return nil, fmt.Errorf("query group metrics range: %w", err)
	}
	defer rows.Close()

	var samples []MetricSample
	for rows.Next() {
		var s MetricSample
		var cpuAvg, cpuMax, memAvg, memMax, diskAvg, diskMax, load1m sql.NullFloat64
		var rx, tx sql.NullInt64
		if err := rows.Scan(&s.Ts, &cpuAvg, &cpuMax, &memAvg, &memMax,
			&diskAvg, &diskMax, &load1m, &rx, &tx); err != nil {
			return nil, fmt.Errorf("scan group metrics row: %w", err)
		}
		s.CPUAvg = nullF64(cpuAvg)
		s.CPUMax = nullF64(cpuMax)
		s.MemAvg = nullF64(memAvg)
		s.MemMax = nullF64(memMax)
		s.DiskAvg = nullF64(diskAvg)
		s.DiskMax = nullF64(diskMax)
		s.Load1m = nullF64(load1m)
		s.NetRxSum = nullI64(rx)
		s.NetTxSum = nullI64(tx)
		samples = append(samples, s)
	}
	return samples, rows.Err()
}

// LatestMetric 服务器最新一条指标（子表查询）
type LatestMetric struct {
	Ts         time.Time `json:"ts"`
	CPUUsage   float64   `json:"cpu_usage"`
	MemUsage   float64   `json:"mem_usage"`
	DiskUsage  float64   `json:"disk_usage"`
	Load1m     float64   `json:"load_1m"`
	LoadStatus string    `json:"load_status"`
}

// QueryLatestMetric 查询服务器最新指标（按时间倒序取最新一条）
func (d *DAO) QueryLatestMetric(ctx context.Context, serverID string) (*LatestMetric, error) {
	table := childTable("st_server_metrics", serverID)
	sqlStr := fmt.Sprintf(
		`SELECT ts, cpu_usage, mem_usage, disk_usage, load_1m, load_status
		 FROM dsms_metrics.%s ORDER BY ts DESC LIMIT 1`, table,
	)

	rows, err := d.db.QueryContext(ctx, sqlStr)
	if err != nil {
		return nil, fmt.Errorf("query latest metric: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, nil // 无数据
	}
	var m LatestMetric
	var load1m sql.NullFloat64
	var loadStatus sql.NullString
	if err := rows.Scan(&m.Ts, &m.CPUUsage, &m.MemUsage, &m.DiskUsage, &load1m, &loadStatus); err != nil {
		return nil, fmt.Errorf("scan latest metric: %w", err)
	}
	m.Load1m = nullF64(load1m)
	m.LoadStatus = nullStr(loadStatus)
	return &m, rows.Err()
}

// LoadEvent 负载事件
type LoadEvent struct {
	Ts          time.Time `json:"ts"`
	EventType   string    `json:"event_type"`
	Metric      string    `json:"metric"`
	MetricValue float64   `json:"metric_value"`
	Threshold   float64   `json:"threshold"`
	Message     string    `json:"message"`
}

// QueryLoadEvents 查询负载事件（st_load_events）
// serverIDs: 空表示全部；非空按 server_id IN 过滤（F6.3/F6.4 数据范围）
func (d *DAO) QueryLoadEvents(ctx context.Context, serverIDs []string, start, end time.Time, limit int) ([]LoadEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	sqlStr := fmt.Sprintf(
		`SELECT ts, event_type, metric, metric_value, threshold, message
		 FROM dsms_metrics.st_load_events
		 WHERE 1=1 %s %s %s
		 ORDER BY ts DESC LIMIT %d`,
		tsRangeClause(start, end),
		serverInClause("server_id", serverIDs),
		"",
		limit,
	)

	rows, err := d.db.QueryContext(ctx, sqlStr)
	if err != nil {
		return nil, fmt.Errorf("query load events: %w", err)
	}
	defer rows.Close()

	var events []LoadEvent
	for rows.Next() {
		var e LoadEvent
		var v, th sql.NullFloat64
		var msg sql.NullString
		if err := rows.Scan(&e.Ts, &e.EventType, &e.Metric, &v, &th, &msg); err != nil {
			return nil, fmt.Errorf("scan load event: %w", err)
		}
		e.MetricValue = nullF64(v)
		e.Threshold = nullF64(th)
		e.Message = nullStr(msg)
		events = append(events, e)
	}
	return events, rows.Err()
}

// QueryLatestHeartbeat 查询服务器最新心跳
func (d *DAO) QueryLatestHeartbeat(ctx context.Context, serverID string) (*HeartbeatPoint, error) {
	table := childTable("st_server_heartbeat", serverID)
	sqlStr := fmt.Sprintf(
		`SELECT ts, cli_version, uptime_seconds, cpu_cores, mem_total_mb, disk_total_gb, os_info, arch
		 FROM dsms_metrics.%s ORDER BY ts DESC LIMIT 1`, table,
	)

	rows, err := d.db.QueryContext(ctx, sqlStr)
	if err != nil {
		return nil, fmt.Errorf("query latest heartbeat: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, nil
	}
	var h HeartbeatPoint
	var cliVer, osInfo, arch sql.NullString
	if err := rows.Scan(&h.Ts, &cliVer, &h.UptimeSec, &h.CPUCores, &h.MemTotalMB, &h.DiskTotalGB, &osInfo, &arch); err != nil {
		return nil, fmt.Errorf("scan latest heartbeat: %w", err)
	}
	h.CliVersion = nullStr(cliVer)
	h.OSInfo = nullStr(osInfo)
	h.Arch = nullStr(arch)
	return &h, rows.Err()
}

// tsRangeClause 生成时间范围条件
func tsRangeClause(start, end time.Time) string {
	var sb strings.Builder
	if !start.IsZero() {
		sb.WriteString(" AND ts >= ")
		sb.WriteString(quote(start.Format("2006-01-02 15:04:05.000")))
	}
	if !end.IsZero() {
		sb.WriteString(" AND ts <= ")
		sb.WriteString(quote(end.Format("2006-01-02 15:04:05.000")))
	}
	return sb.String()
}

// serverClause 生成 tag 等值条件
func serverClause(tag, value string) string {
	if value == "" {
		return ""
	}
	return " AND " + tag + " = " + quote(value)
}

// serverInClause 生成 server_id IN ('a','b') 条件（ids 为空 → 不限制）
func serverInClause(tag string, ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, quote(id))
	}
	return " AND " + tag + " IN (" + strings.Join(parts, ",") + ")"
}

func nullF64(v sql.NullFloat64) float64 {
	if v.Valid {
		return v.Float64
	}
	return 0
}

func nullI64(v sql.NullInt64) int64 {
	if v.Valid {
		return v.Int64
	}
	return 0
}

func nullStr(v sql.NullString) string {
	if v.Valid {
		return v.String
	}
	return ""
}

// ========== F3.6-R: 任务执行记录查询 ==========

// TaskExecRecord 任务执行记录（从 st_task_exec_status 查询）
type TaskExecRecord struct {
	ServerID    string
	TaskID      string
	TaskName    string
	ProcessName string
	Status      string
	CPUUsage    float64
	MemUsage    float64
	PID         int
	Ts          time.Time
}

// QueryTaskExecs 查询任务执行记录（分页，按时间倒序）
func (d *DAO) QueryTaskExecs(ctx context.Context, serverID, taskID, status string, start, end time.Time, page, size int) ([]TaskExecRecord, int64, error) {
	// 构建 WHERE 条件
	var conditions []string
	conditions = append(conditions, tsRangeClause(start, end))
	if serverID != "" {
		conditions = append(conditions, serverClause("server_id", serverID))
	}
	if taskID != "" {
		conditions = append(conditions, " AND task_id = "+quote(taskID))
	}
	if status != "" {
		conditions = append(conditions, " AND status = "+quote(status))
	}

	whereClause := strings.Join(conditions, "")

	// 先查总数
	countSQL := fmt.Sprintf(
		`SELECT COUNT(*) FROM dsms_metrics.st_task_exec_status WHERE 1=1 %s`,
		whereClause,
	)
	var total int64
	if err := d.db.QueryRowContext(ctx, countSQL).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("query task execs count: %w", err)
	}

	// 分页查询
	offset := (page - 1) * size
	sqlStr := fmt.Sprintf(
		`SELECT server_id, task_id, task_name, process_name, status, cpu_usage, mem_usage, pid, ts
		 FROM dsms_metrics.st_task_exec_status
		 WHERE 1=1 %s
		 ORDER BY ts DESC LIMIT %d OFFSET %d`,
		whereClause, size, offset,
	)

	rows, err := d.db.QueryContext(ctx, sqlStr)
	if err != nil {
		return nil, 0, fmt.Errorf("query task execs: %w", err)
	}
	defer rows.Close()

	var records []TaskExecRecord
	for rows.Next() {
		var r TaskExecRecord
		var tName, pName, st sql.NullString
		var cpu, mem sql.NullFloat64
		var pid sql.NullInt64
		if err := rows.Scan(&r.ServerID, &r.TaskID, &tName, &pName, &st, &cpu, &mem, &pid, &r.Ts); err != nil {
			return nil, 0, fmt.Errorf("scan task exec: %w", err)
		}
		r.TaskName = nullStr(tName)
		r.ProcessName = nullStr(pName)
		r.Status = nullStr(st)
		r.CPUUsage = nullF64(cpu)
		r.MemUsage = nullF64(mem)
		r.PID = int(nullI64(pid))
		records = append(records, r)
	}
	return records, total, rows.Err()
}
