package service

import (
	"context"
	"time"

	"go.uber.org/zap"

	"dsms-server/internal/dao/cache"
	"dsms-server/internal/dao/mysql"
	"dsms-server/internal/dao/tsdb"
	"dsms-server/internal/model"
	appErr "dsms-server/internal/pkg/errors"
	appLog "dsms-server/internal/pkg/logger"
)

// cst 北京时间（UTC+8），用 FixedZone 避免依赖服务器 tzdata。
// TDengine REST 返回的时间可能是 UTC；前端对格式化字符串不做时区换算，
// 因此输出前必须统一转到北京时间
var cst = time.FixedZone("Asia/Shanghai", 8*3600)

// maxTrendMinutes 趋势回溯窗口上限（30 天）。超过则回退默认 60 分钟，避免超大窗口压垮 TSDB。
const maxTrendMinutes = 30 * 24 * 60

// MonitorService 监控大屏数据服务
type MonitorService struct {
	serverDAO *mysql.ServerDAO
	taskDAO   *mysql.TaskDAO
	alertDAO  *mysql.AlertDAO
	cache     *cache.RedisCache
	tsdb      *tsdb.DAO
}

func NewMonitorService(
	serverDAO *mysql.ServerDAO,
	taskDAO *mysql.TaskDAO,
	alertDAO *mysql.AlertDAO,
	rc *cache.RedisCache,
	td *tsdb.DAO,
) *MonitorService {
	return &MonitorService{
		serverDAO: serverDAO,
		taskDAO:   taskDAO,
		alertDAO:  alertDAO,
		cache:     rc,
		tsdb:      td,
	}
}

// ========== 响应结构体 ==========

// GroupServerStat 组服务器统计
type GroupServerStat struct {
	GroupID   int64  `json:"group_id"`
	GroupName string `json:"group_name"`
	Total     int64  `json:"total"`
	Online    int64  `json:"online"`
}

// MonitorOverview 监控总览
type MonitorOverview struct {
	TotalServers     int64             `json:"total_servers"`
	OnlineServers    int64             `json:"online_servers"`
	OfflineServers   int64             `json:"offline_servers"`
	DisabledServers  int64             `json:"disabled_servers"`
	TotalTasks       int64             `json:"total_tasks"`
	EnabledTasks     int64             `json:"enabled_tasks"`
	BoundTasks       int64             `json:"bound_tasks"`
	UnackedAlerts    int64             `json:"unacked_alerts"`
	AlertBySeverity  map[string]int64  `json:"alert_by_severity"`
	GroupStats       []GroupServerStat `json:"group_stats"`
	AvgCPU           float64           `json:"avg_cpu"`
	AvgMem           float64           `json:"avg_mem"`
	AvgDisk          float64           `json:"avg_disk"`
	ExecutingServers int64             `json:"executing_servers"`
	LoadDistribution map[string]int64  `json:"load_distribution"`
}

// TrendPoint 时序采样点（ECharts 折线数据源）
type TrendPoint struct {
	Ts       string  `json:"ts"`
	CPUAvg   float64 `json:"cpu_avg"`
	CPUMax   float64 `json:"cpu_max"`
	MemAvg   float64 `json:"mem_avg"`
	MemMax   float64 `json:"mem_max"`
	DiskAvg  float64 `json:"disk_avg"`
	DiskMax  float64 `json:"disk_max"`
	Load1m   float64 `json:"load_1m"`
	NetRxSum int64   `json:"net_rx_sum"`
	NetTxSum int64   `json:"net_tx_sum"`
}

// ServerTrend 单台服务器指标趋势
type ServerTrend struct {
	ServerID string       `json:"server_id"`
	Hostname string       `json:"hostname"`
	Interval string       `json:"interval"`
	Samples  []TrendPoint `json:"samples"`
}

// GroupTrend 服务器组聚合指标趋势（group_id=0 表示全部服务器）
type GroupTrend struct {
	GroupID     int64        `json:"group_id"`
	GroupName   string       `json:"group_name"`
	ServerCount int          `json:"server_count"`
	Interval    string       `json:"interval"`
	Samples     []TrendPoint `json:"samples"`
}

// AlertListQuery 告警查询参数
type AlertListQuery struct {
	Severity     string
	Acknowledged string
	ServerID     string
}

// ========== 总览 ==========

// Overview 监控总览统计（scope: 数据范围过滤，F6.3/F6.4）
func (s *MonitorService) Overview(ctx context.Context, scope []int64) (*MonitorOverview, error) {
	o := &MonitorOverview{AlertBySeverity: map[string]int64{}}

	if total, err := s.serverDAO.CountAll(ctx, scope); err == nil {
		o.TotalServers = total
	}
	if disabled, err := s.serverDAO.CountByStatus(ctx, 0, scope); err == nil {
		o.DisabledServers = disabled
	}
	if online, err := s.cache.GetOnlineCount(ctx); err == nil {
		// 受限用户：在线数按 scope 重新统计（Redis 全量在线集合中过滤组）
		if !scopeIsAll(scope) && !scopeIsEmpty(scope) {
			online = s.countOnlineInScope(ctx, scope)
		} else if scopeIsEmpty(scope) {
			online = 0
		}
		o.OnlineServers = online
	}
	if o.TotalServers > o.OnlineServers {
		o.OfflineServers = o.TotalServers - o.OnlineServers
	}

	if total, err := s.taskDAO.CountAll(ctx, scope); err == nil {
		o.TotalTasks = total
	}
	if enabled, err := s.taskDAO.CountByStatus(ctx, 1, scope); err == nil {
		o.EnabledTasks = enabled
	}
	if bound, err := s.taskDAO.CountBound(ctx, scope); err == nil {
		o.BoundTasks = bound
	}

	if unacked, err := s.alertDAO.CountUnacknowledged(ctx, scope); err == nil {
		o.UnackedAlerts = unacked
	}
	if bySev, err := s.alertDAO.CountBySeverity(ctx, scope); err == nil {
		o.AlertBySeverity = bySev
	}

	// 组统计
	o.GroupStats = s.groupStats(ctx, scope)

	// F5.1-R: 计算资源平均使用率、执行任务设备数、负载分布
	if statuses, err := s.cache.GetAllServerStatus(ctx); err == nil {
		var cpuSum, memSum, diskSum float64
		var onlineCount int64
		loadDist := map[string]int64{"normal": 0, "overloaded": 0, "paused": 0}
		for _, st := range statuses {
			if !scopeIsAll(scope) && !scopeContains(scope, st.GroupID) {
				continue
			}
			// F1.2-R: 30min 时间差在线判定
			if time.Now().Unix()-st.LastBeatTS > 30*60 {
				continue
			}
			onlineCount++
			cpuSum += st.CPUUsage
			memSum += st.MemUsage
			diskSum += st.DiskUsage
			if st.TaskID != "" {
				o.ExecutingServers++
			}
			loadDist[st.LoadStatus]++
		}
		if onlineCount > 0 {
			o.AvgCPU = round2(cpuSum / float64(onlineCount))
			o.AvgMem = round2(memSum / float64(onlineCount))
			o.AvgDisk = round2(diskSum / float64(onlineCount))
		}
		o.LoadDistribution = loadDist
	}

	return o, nil
}

// countOnlineInScope 统计 scope 内在线服务器数（按 Redis 状态中的 group_id 聚合）
func (s *MonitorService) countOnlineInScope(ctx context.Context, scope []int64) int64 {
	var n int64
	if statuses, err := s.cache.GetAllServerStatus(ctx); err == nil {
		for _, st := range statuses {
			if scopeContains(scope, st.GroupID) {
				n++
			}
		}
	}
	return n
}

// groupStats 按服务器组统计（含在线数；scope 数据范围过滤）
func (s *MonitorService) groupStats(ctx context.Context, scope []int64) []GroupServerStat {
	groups, err := s.serverDAO.ListGroups(ctx, scope)
	if err != nil {
		return []GroupServerStat{}
	}
	counts, err := s.serverDAO.CountGrouped(ctx, scope)
	if err != nil {
		counts = []mysql.GroupServerCount{}
	}
	// 在线数按组统计：Redis 状态中已携带 group_id，直接聚合，无需回查 MariaDB
	onlineByGroup := map[int64]int64{}
	if statuses, err := s.cache.GetAllServerStatus(ctx); err == nil {
		for _, st := range statuses {
			if !scopeIsAll(scope) && !scopeContains(scope, st.GroupID) {
				continue
			}
			onlineByGroup[st.GroupID]++
		}
	}

	countMap := map[int64]int64{}
	for _, c := range counts {
		countMap[c.GroupID] = c.Cnt
	}

	stats := make([]GroupServerStat, 0, len(groups))
	for _, g := range groups {
		if !scopeIsAll(scope) && !scopeContains(scope, g.ID) {
			continue
		}
		stats = append(stats, GroupServerStat{
			GroupID:   g.ID,
			GroupName: g.GroupName,
			Total:     countMap[g.ID],
			Online:    onlineByGroup[g.ID],
		})
	}
	// 无组的服务器（受限用户不可见：不属于任何绑定组）
	if ungrouped := countMap[0]; ungrouped > 0 && scopeIsAll(scope) {
		stats = append(stats, GroupServerStat{GroupID: 0, GroupName: "未分组", Total: ungrouped, Online: onlineByGroup[0]})
	}
	return stats
}

// serverInScope 校验服务器是否在用户数据范围内
func (s *MonitorService) serverInScope(ctx context.Context, serverID string, scope []int64) (bool, error) {
	return serverInScopeByDAO(ctx, s.serverDAO, serverID, scope)
}

// ========== 服务器趋势 ==========

// ServerTrend 查询单台服务器指标趋势
// minutes: 回溯窗口（默认 60），interval: 降采样粒度（默认 5m）
func (s *MonitorService) ServerTrend(ctx context.Context, serverID string, minutes int, interval string, scope []int64) (*ServerTrend, error) {
	ok, err := s.serverInScope(ctx, serverID, scope)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, appErr.NotFound("服务器不存在")
	}
	srv, err := s.serverDAO.GetByServerID(ctx, serverID)
	if err != nil {
		return nil, appErr.DBError("查询服务器失败", err)
	}
	if srv == nil {
		return nil, appErr.NotFound("服务器不存在")
	}

	if minutes <= 0 || minutes > maxTrendMinutes {
		minutes = 60
	}
	if interval == "" {
		interval = "5m"
	}

	end := time.Now()
	start := end.Add(-time.Duration(minutes) * time.Minute)

	samples, err := s.tsdb.QueryMetricsRange(ctx, serverID, start, end, interval)
	if err != nil {
		// TDengine 查询失败不影响主流程，返回空序列
		if appLog.Logger != nil {
			appLog.Logger.Warn("query tdengine metrics range failed",
				zap.String("server_id", serverID), zap.Error(err))
		}
		samples = []tsdb.MetricSample{}
	}

	points := make([]TrendPoint, 0, len(samples))
	for _, sm := range samples {
		points = append(points, TrendPoint{
			Ts:       sm.Ts.In(cst).Format("2006-01-02 15:04:05"),
			CPUAvg:   round2(sm.CPUAvg),
			CPUMax:   round2(sm.CPUMax),
			MemAvg:   round2(sm.MemAvg),
			MemMax:   round2(sm.MemMax),
			DiskAvg:  round2(sm.DiskAvg),
			DiskMax:  round2(sm.DiskMax),
			Load1m:   round2(sm.Load1m),
			NetRxSum: sm.NetRxSum,
			NetTxSum: sm.NetTxSum,
		})
	}

	return &ServerTrend{
		ServerID: serverID,
		Hostname: srv.Hostname,
		Interval: interval,
		Samples:  points,
	}, nil
}

// GroupTrend 查询服务器组聚合指标趋势（groupID=0 → 数据范围内全部服务器）
// minutes: 回溯窗口（默认 60），interval: 降采样粒度（默认 5m）
func (s *MonitorService) GroupTrend(ctx context.Context, groupID int64, minutes int, interval string, scope []int64) (*GroupTrend, error) {
	groupName := "全部服务器"
	var groupIDs []int64

	if groupID > 0 {
		if !scopeIsAll(scope) && !scopeContains(scope, groupID) {
			return nil, appErr.NotFound("服务器组不存在")
		}
		g, err := s.serverDAO.GetGroupByID(ctx, groupID)
		if err != nil {
			return nil, appErr.DBError("查询服务器组失败", err)
		}
		if g == nil {
			return nil, appErr.NotFound("服务器组不存在")
		}
		groupName = g.GroupName
		groupIDs = []int64{groupID}
	} else if scopeIsEmpty(scope) {
		// 受限用户且无任何数据范围 → 空结果
		return &GroupTrend{
			GroupID: groupID, GroupName: groupName, ServerCount: 0,
			Interval: tsdb.NormalizeInterval(interval), Samples: []TrendPoint{},
		}, nil
	} else if !scopeIsAll(scope) {
		groupIDs = scope
	}

	if minutes <= 0 || minutes > maxTrendMinutes {
		minutes = 60
	}
	interval = tsdb.NormalizeInterval(interval)

	ids, err := s.serverDAO.ListServerIDs(ctx, groupIDs)
	if err != nil {
		return nil, appErr.DBError("查询服务器失败", err)
	}
	if len(ids) == 0 {
		return &GroupTrend{
			GroupID: groupID, GroupName: groupName, ServerCount: 0,
			Interval: interval, Samples: []TrendPoint{},
		}, nil
	}

	end := time.Now()
	start := end.Add(-time.Duration(minutes) * time.Minute)

	samples, err := s.tsdb.QueryGroupMetricsRange(ctx, ids, start, end, interval)
	if err != nil {
		// TDengine 查询失败不影响主流程，返回空序列
		if appLog.Logger != nil {
			appLog.Logger.Warn("query tdengine group metrics range failed",
				zap.Int64("group_id", groupID), zap.Error(err))
		}
		samples = []tsdb.MetricSample{}
	}

	points := make([]TrendPoint, 0, len(samples))
	for _, sm := range samples {
		points = append(points, TrendPoint{
			Ts:       sm.Ts.In(cst).Format("2006-01-02 15:04:05"),
			CPUAvg:   round2(sm.CPUAvg),
			CPUMax:   round2(sm.CPUMax),
			MemAvg:   round2(sm.MemAvg),
			MemMax:   round2(sm.MemMax),
			DiskAvg:  round2(sm.DiskAvg),
			DiskMax:  round2(sm.DiskMax),
			Load1m:   round2(sm.Load1m),
			NetRxSum: sm.NetRxSum,
			NetTxSum: sm.NetTxSum,
		})
	}

	return &GroupTrend{
		GroupID:     groupID,
		GroupName:   groupName,
		ServerCount: len(ids),
		Interval:    interval,
		Samples:     points,
	}, nil
}

// ========== 实时状态 ==========

// ServerRealtime 服务器实时状态（来自 Redis 在线缓存）
type ServerRealtime struct {
	ServerID   string  `json:"server_id"`
	Hostname   string  `json:"hostname"`
	Status     string  `json:"status"`
	GroupID    int64   `json:"group_id"`
	CPUUsage   float64 `json:"cpu_usage"`
	MemUsage   float64 `json:"mem_usage"`
	DiskUsage  float64 `json:"disk_usage"`
	LoadStatus string  `json:"load_status"`
	LastBeatTS int64   `json:"last_beat_ts"`
	TaskID     string  `json:"task_id,omitempty"`
}

// RealtimeList 所有在线服务器实时状态（大屏地图/列表；scope 数据范围过滤）
func (s *MonitorService) RealtimeList(ctx context.Context, scope []int64) ([]ServerRealtime, error) {
	statuses, err := s.cache.GetAllServerStatus(ctx)
	if err != nil {
		return nil, appErr.DBError("查询在线状态失败", err)
	}
	list := make([]ServerRealtime, 0, len(statuses))
	for _, st := range statuses {
		if !scopeIsAll(scope) && !scopeContains(scope, st.GroupID) {
			continue
		}
		list = append(list, ServerRealtime{
			ServerID:   st.ServerID,
			Hostname:   st.Hostname,
			Status:     st.Status,
			GroupID:    st.GroupID,
			CPUUsage:   round2(st.CPUUsage),
			MemUsage:   round2(st.MemUsage),
			DiskUsage:  round2(st.DiskUsage),
			LoadStatus: st.LoadStatus,
			LastBeatTS: st.LastBeatTS,
			TaskID:     st.TaskID,
		})
	}
	return list, nil
}

// ========== 负载事件 ==========

// LoadEvents 查询负载事件（scope 数据范围过滤）
func (s *MonitorService) LoadEvents(ctx context.Context, serverID string, minutes int, limit int, scope []int64) ([]tsdb.LoadEvent, error) {
	if minutes <= 0 || minutes > maxTrendMinutes {
		minutes = 60
	}
	end := time.Now()
	start := end.Add(-time.Duration(minutes) * time.Minute)

	// 数据范围解析：受限用户只能查其组内服务器的负载事件
	serverIDs := []string{}
	if serverID != "" {
		ok, err := s.serverInScope(ctx, serverID, scope)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, appErr.NotFound("服务器不存在")
		}
		serverIDs = []string{serverID}
	} else if !scopeIsAll(scope) && !scopeIsEmpty(scope) {
		ids, err := s.serverDAO.ListServerIDsByGroups(ctx, scope)
		if err != nil {
			return nil, appErr.DBError("查询服务器失败", err)
		}
		serverIDs = ids
	} else if scopeIsEmpty(scope) {
		// 受限且无组 → 空结果
		return []tsdb.LoadEvent{}, nil
	}

	events, err := s.tsdb.QueryLoadEvents(ctx, serverIDs, start, end, limit)
	if err != nil {
		return nil, appErr.DBError("查询负载事件失败", err)
	}
	if events == nil {
		events = []tsdb.LoadEvent{}
	}
	return events, nil
}

// ========== 告警 ==========

// ListAlerts 告警分页查询（scope 数据范围过滤）
func (s *MonitorService) ListAlerts(ctx context.Context, page, size int, q AlertListQuery, scope []int64) ([]model.Alert, int64, error) {
	return s.alertDAO.List(ctx, page, size, mysql.AlertQuery{
		Severity:     q.Severity,
		Acknowledged: q.Acknowledged,
		ServerID:     q.ServerID,
		Scope:        scope,
	})
}

// AckAlert 确认告警（校验告警服务器在数据范围内）
func (s *MonitorService) AckAlert(ctx context.Context, id, operatorID int64, scope []int64) error {
	a, err := s.alertDAO.GetByID(ctx, id)
	if err != nil {
		return appErr.DBError("查询告警失败", err)
	}
	if a == nil {
		return appErr.NotFound("告警不存在")
	}
	// 数据范围校验
	if !scopeIsAll(scope) {
		if a.ServerID == nil {
			return appErr.NotFound("告警不存在")
		}
		ok, err := s.serverInScope(ctx, *a.ServerID, scope)
		if err != nil {
			return err
		}
		if !ok {
			return appErr.NotFound("告警不存在")
		}
	}
	if a.Acknowledged == 1 {
		return appErr.Conflict("告警已确认")
	}
	if err := s.alertDAO.Ack(ctx, id, operatorID); err != nil {
		return appErr.DBError("确认告警失败", err)
	}
	return nil
}

// round2 保留两位小数
func round2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100
}

// ========== F3.6-R: 任务执行记录 ==========

// TaskExecutionRecord 任务执行记录
type TaskExecutionRecord struct {
	ServerID    string  `json:"server_id"`
	Hostname    string  `json:"hostname"`
	TaskID      string  `json:"task_id"`
	TaskName    string  `json:"task_name"`
	ProcessName string  `json:"process_name"`
	Status      string  `json:"status"`
	ElapsedSec  int64   `json:"elapsed_sec"`
	CPUUsage    float64 `json:"cpu_usage"`
	MemUsage    float64 `json:"mem_usage"`
	PID         int     `json:"pid"`
	Ts          string  `json:"ts"`
}

// TaskExecutionQuery 任务执行查询参数
type TaskExecutionQuery struct {
	ServerID string
	TaskID   string
	Status   string
	Minutes  int
	Page     int
	Size     int
}

// TaskExecutions 查询任务执行记录（F3.6-R：从 TDengine st_task_exec_status 查询）
func (s *MonitorService) TaskExecutions(ctx context.Context, q TaskExecutionQuery, scope []int64) ([]TaskExecutionRecord, int64, error) {
	if s.tsdb == nil {
		return []TaskExecutionRecord{}, 0, nil
	}
	if q.Minutes <= 0 || q.Minutes > 7*24*60 {
		q.Minutes = 60
	}
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.Size <= 0 || q.Size > 200 {
		q.Size = 20
	}

	end := time.Now()
	start := end.Add(-time.Duration(q.Minutes) * time.Minute)

	points, total, err := s.tsdb.QueryTaskExecs(ctx, q.ServerID, q.TaskID, q.Status, start, end, q.Page, q.Size)
	if err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("query tdengine task execs failed", zap.Error(err))
		}
		return []TaskExecutionRecord{}, 0, nil
	}

	records := make([]TaskExecutionRecord, 0, len(points))
	for _, p := range points {
		// scope 过滤 + hostname 查询
		var hostname string
		if !scopeIsAll(scope) {
			srv, err := s.serverDAO.GetByServerID(ctx, p.ServerID)
			if err != nil || srv == nil || srv.GroupID == nil || !scopeContains(scope, *srv.GroupID) {
				continue
			}
			hostname = srv.Hostname
		} else {
			srv, err := s.serverDAO.GetByServerID(ctx, p.ServerID)
			if err == nil && srv != nil {
				hostname = srv.Hostname
			}
		}
		records = append(records, TaskExecutionRecord{
			ServerID:    p.ServerID,
			Hostname:    hostname,
			TaskID:      p.TaskID,
			TaskName:    p.TaskName,
			ProcessName: p.ProcessName,
			Status:      p.Status,
			ElapsedSec:  int64(time.Since(p.Ts).Seconds()),
			CPUUsage:    round2(p.CPUUsage),
			MemUsage:    round2(p.MemUsage),
			PID:         p.PID,
			Ts:          p.Ts.In(cst).Format("2006-01-02 15:04:05"),
		})
	}
	return records, total, nil
}
