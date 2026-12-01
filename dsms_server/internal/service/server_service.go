package service

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"dsms-server/internal/dao/cache"
	"dsms-server/internal/dao/mysql"
	"dsms-server/internal/model"
	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/idgen"
	appLog "dsms-server/internal/pkg/logger"
)

// ServerService 服务器设备管理服务
type ServerService struct {
	serverDAO *mysql.ServerDAO
	taskDAO   *mysql.TaskDAO
	cache     *cache.RedisCache
	db        *gorm.DB
}

func NewServerService(serverDAO *mysql.ServerDAO, taskDAO *mysql.TaskDAO, rc *cache.RedisCache, db *gorm.DB) *ServerService {
	return &ServerService{serverDAO: serverDAO, taskDAO: taskDAO, cache: rc, db: db}
}

// ========== 请求/响应结构体 ==========

// CreateServerRequest 手动添加服务器
type CreateServerRequest struct {
	Hostname    string `json:"hostname" binding:"required,min=1,max=128"`
	OSInfo      string `json:"os_info"`
	Arch        string `json:"arch"`
	IP          string `json:"ip"`
	MAC         string `json:"mac"`
	CPUCores    int    `json:"cpu_cores"`
	MemTotalMB  int64  `json:"mem_total_mb"`
	DiskTotalGB int    `json:"disk_total_gb"`
	Description string `json:"description"`
	GroupID     int64  `json:"group_id"`
}

// UpdateServerRequest 编辑服务器（指针字段区分未传与零值）
type UpdateServerRequest struct {
	Hostname    *string `json:"hostname"`
	OSInfo      *string `json:"os_info"`
	Arch        *string `json:"arch"`
	IP          *string `json:"ip"`
	MAC         *string `json:"mac"`
	CPUCores    *int    `json:"cpu_cores"`
	MemTotalMB  *int64  `json:"mem_total_mb"`
	DiskTotalGB *int    `json:"disk_total_gb"`
	Description *string `json:"description"`
	GroupID     *int64  `json:"group_id"`
	Status      *int8   `json:"status"` // 1启用 0禁用
}

// hwFieldChanged 判断硬件字段是否被篡改（请求值与服务器现有值不同即为篡改）
func hwFieldChanged(req *UpdateServerRequest, srv *model.Server) bool {
	return ptrStrChanged(req.OSInfo, srv.OSInfo) ||
		ptrStrChanged(req.Arch, srv.Arch) ||
		ptrStrChanged(req.IP, srv.IP) ||
		ptrIntChanged(req.CPUCores, srv.CPUCores) ||
		ptrInt64Changed(req.MemTotalMB, srv.MemTotalMB) ||
		ptrIntChanged(req.DiskTotalGB, srv.DiskTotalGB)
}

func ptrStrChanged(a, b *string) bool {
	if a == nil {
		return false
	}
	if b == nil {
		return *a != ""
	}
	return *a != *b
}

func ptrIntChanged(a, b *int) bool {
	if a == nil {
		return false
	}
	if b == nil {
		return *a != 0
	}
	return *a != *b
}

func ptrInt64Changed(a, b *int64) bool {
	if a == nil {
		return false
	}
	if b == nil {
		return *a != 0
	}
	return *a != *b
}

// ServerListItem 服务器列表项（含在线状态与绑定任务）
type ServerListItem struct {
	model.Server
	Online     bool    `json:"online"`
	LoadStatus string  `json:"load_status,omitempty"`
	CPUUsage   float64 `json:"cpu_usage,omitempty"`
	MemUsage   float64 `json:"mem_usage,omitempty"`
	DiskUsage  float64 `json:"disk_usage,omitempty"`
	TaskID     string  `json:"task_id,omitempty"`
	TaskName   string  `json:"task_name,omitempty"`
}

// ServerDetail 服务器详情
type ServerDetail struct {
	Server   model.Server             `json:"server"`
	Online   bool                     `json:"online"`
	Realtime *model.ServerStatusRedis `json:"realtime,omitempty"`
	Task     *TaskBrief               `json:"task,omitempty"`
}

// TaskBrief 绑定任务摘要
type TaskBrief struct {
	TaskID      string `json:"task_id"`
	TaskName    string `json:"task_name"`
	ProcessName string `json:"process_name"`
	Status      int8   `json:"status"`
}

// ========== 服务器管理 ==========

// ListServers 分页查询服务器列表（含在线状态与绑定任务；scope 数据范围过滤）
func (s *ServerService) ListServers(ctx context.Context, page, size int, keyword, status, groupID string, scope []int64) ([]*ServerListItem, int64, error) {
	servers, total, err := s.serverDAO.List(ctx, page, size, keyword, status, groupID, scope)
	if err != nil {
		return nil, 0, appErr.Wrap(appErr.CodeDBError, "查询服务器列表失败", err)
	}

	// 批量获取在线状态
	statusMap := s.getOnlineStatusMap(ctx)

	// 批量获取绑定任务
	serverIDs := make([]string, 0, len(servers))
	for i := range servers {
		serverIDs = append(serverIDs, servers[i].ServerID)
	}
	bindingMap, err := s.taskDAO.BatchGetBindings(ctx, serverIDs)
	if err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("batch get bindings failed", zap.Error(err))
		}
		bindingMap = map[string]*model.TaskBinding{}
	}
	taskNameMap := s.getTaskNames(ctx, bindingMap)

	items := make([]*ServerListItem, 0, len(servers))
	for i := range servers {
		srv := servers[i]
		item := &ServerListItem{Server: srv}
		if st, ok := statusMap[srv.ServerID]; ok {
			item.Online = st.Status == "online"
			item.LoadStatus = st.LoadStatus
			item.CPUUsage = st.CPUUsage
			item.MemUsage = st.MemUsage
			item.DiskUsage = st.DiskUsage
		}
		if b, ok := bindingMap[srv.ServerID]; ok {
			item.TaskID = b.TaskID
			item.TaskName = taskNameMap[b.TaskID]
		}
		items = append(items, item)
	}
	return items, total, nil
}

// GetServerDetail 服务器详情（含实时状态与绑定任务；scope 数据范围校验）
func (s *ServerService) GetServerDetail(ctx context.Context, serverID string, scope []int64) (*ServerDetail, error) {
	ok, err := s.serverInScope(ctx, serverID, scope)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, appErr.NotFound("服务器不存在")
	}
	srv, err := s.serverDAO.GetByServerID(ctx, serverID)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询服务器失败", err)
	}
	if srv == nil {
		return nil, appErr.NotFound("服务器不存在")
	}

	detail := &ServerDetail{Server: *srv}

	// 实时状态（Redis）
	rt, err := s.cache.GetServerStatus(ctx, serverID)
	if err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("get server status from redis failed", zap.String("server_id", serverID), zap.Error(err))
		}
	} else if rt != nil {
		detail.Online = rt.Status == "online"
		detail.Realtime = rt
	}

	// 绑定任务
	task, binding, err := s.taskDAO.GetTaskByServerID(ctx, serverID)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询绑定任务失败", err)
	}
	if binding != nil {
		brief := &TaskBrief{TaskID: binding.TaskID}
		if task != nil {
			brief.TaskName = task.TaskName
			brief.ProcessName = task.ProcessName
			brief.Status = task.Status
		}
		detail.Task = brief
	}

	return detail, nil
}

// CreateServer 手动添加服务器（scope: 受限用户只能将服务器加入其数据范围内的组）
func (s *ServerService) CreateServer(ctx context.Context, req *CreateServerRequest, operatorID int64, scope []int64) (*model.Server, error) {
	// 0. 数据范围校验：受限用户不能创建未分组服务器或加入范围外分组
	if !scopeIsAll(scope) {
		if req.GroupID <= 0 {
			return nil, appErr.Forbidden("无权创建未分组服务器")
		}
		if !scopeContains(scope, req.GroupID) {
			return nil, appErr.Forbidden("无权操作该服务器组")
		}
	}

	// 1. 校验 MAC 唯一（若提供）
	if req.MAC != "" {
		var count int64
		if err := s.db.WithContext(ctx).Model(&model.Server{}).
			Where("mac = ? AND deleted_at IS NULL", req.MAC).Count(&count).Error; err != nil {
			return nil, appErr.Wrap(appErr.CodeDBError, "校验 MAC 失败", err)
		}
		if count > 0 {
			return nil, appErr.Conflict("该 MAC 地址已被其他服务器使用")
		}
	}

	// 2. 校验分组存在
	if req.GroupID > 0 {
		g, err := s.serverDAO.GetGroupByID(ctx, req.GroupID)
		if err != nil {
			return nil, appErr.Wrap(appErr.CodeDBError, "查询服务器组失败", err)
		}
		if g == nil {
			return nil, appErr.InvalidParams("服务器组不存在")
		}
	}

	// 3. 构造服务器记录
	now := time.Now()
	srv := model.Server{
		ServerID:     idgen.ServerID(),
		Hostname:     req.Hostname,
		Status:       1,
		RegisteredAt: &now,
		ApprovedAt:   &now,
		ApprovedBy:   &operatorID,
	}
	if req.OSInfo != "" {
		srv.OSInfo = &req.OSInfo
	}
	if req.Arch != "" {
		srv.Arch = &req.Arch
	}
	if req.IP != "" {
		srv.IP = &req.IP
	}
	if req.MAC != "" {
		srv.MAC = &req.MAC
	}
	if req.CPUCores > 0 {
		srv.CPUCores = &req.CPUCores
	}
	if req.MemTotalMB > 0 {
		srv.MemTotalMB = &req.MemTotalMB
	}
	if req.DiskTotalGB > 0 {
		srv.DiskTotalGB = &req.DiskTotalGB
	}
	if req.Description != "" {
		srv.Description = &req.Description
	}
	if req.GroupID > 0 {
		srv.GroupID = &req.GroupID
	}

	if err := s.serverDAO.Create(ctx, &srv); err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "创建服务器失败", err)
	}

	// 4. 手动添加的服务器 ServerID 直接有效
	_ = s.cache.SetServerIDValid(ctx, srv.ServerID)

	if appLog.Logger != nil {
		appLog.Logger.Info("server created manually",
			zap.String("server_id", srv.ServerID),
			zap.String("hostname", req.Hostname),
			zap.Int64("operator", operatorID),
		)
	}
	return &srv, nil
}

// UpdateServer 编辑服务器（scope 数据范围校验）
func (s *ServerService) UpdateServer(ctx context.Context, serverID string, req *UpdateServerRequest, operatorID int64, scope []int64) (*model.Server, error) {
	ok, err := s.serverInScope(ctx, serverID, scope)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, appErr.NotFound("服务器不存在")
	}

	srv, err := s.serverDAO.GetByServerID(ctx, serverID)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询服务器失败", err)
	}
	if srv == nil {
		return nil, appErr.NotFound("服务器不存在")
	}

	// F1.4-R: 硬件信息由客户端注册上报，管理员不可修改（仅当值被篡改时才拒绝；携带原值放行）
	if hwFieldChanged(req, srv) {
		return nil, appErr.Forbidden("硬件信息（OS/架构/IP/CPU/内存/磁盘）不可通过编辑接口修改，请通过客户端注册上报")
	}

	// 更新可编辑字段
	if req.Hostname != nil {
		if *req.Hostname == "" {
			return nil, appErr.InvalidParams("服务器名称不能为空")
		}
		srv.Hostname = *req.Hostname
	}
	// 硬件字段（OSInfo/Arch/IP/CPUCores/MemTotalMB/DiskTotalGB）受 F1.4-R 保护，不在此处更新
	if req.MAC != nil {
		srv.MAC = strPtrOrNil(*req.MAC)
	}
	if req.Description != nil {
		srv.Description = strPtrOrNil(*req.Description)
	}
	if req.GroupID != nil {
		if *req.GroupID > 0 {
			g, err := s.serverDAO.GetGroupByID(ctx, *req.GroupID)
			if err != nil {
				return nil, appErr.Wrap(appErr.CodeDBError, "查询服务器组失败", err)
			}
			if g == nil {
				return nil, appErr.InvalidParams("服务器组不存在")
			}
			srv.GroupID = req.GroupID
		} else {
			srv.GroupID = nil
		}
	}

	// 状态变更（禁用仅作调度闸门，绝不吊销 ServerID 身份）
	oldStatus := srv.Status
	if req.Status != nil {
		if *req.Status != 0 && *req.Status != 1 {
			return nil, appErr.InvalidParams("状态值无效（0/1）")
		}
		srv.Status = *req.Status
	}

	if err := s.serverDAO.Update(ctx, srv); err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "更新服务器失败", err)
	}

	// 禁用 → 仅解绑任务：客户端下次轮询拉不到任务即 kill 进程（配合 BUG-002 修复可真正杀掉进程树）。
	// 关键：保留 ServerID 身份，避免"禁用→吊销→重新注册审批"的荒谬链路；
	// 需要彻底失效身份的场景（安全吊销/设备退役）应走显式吊销或删除服务器。
	if oldStatus == 1 && srv.Status == 0 {
		_ = s.taskDAO.UnbindAllByServerID(ctx, serverID)
		if appLog.Logger != nil {
			appLog.Logger.Info("server disabled, tasks unbound (server_id preserved)",
				zap.String("server_id", serverID), zap.Int64("operator", operatorID))
		}
	}
	// 重新启用 → 确保 ServerID 有效（禁用期间本就未吊销，此处为幂等兜底）
	if oldStatus == 0 && srv.Status == 1 {
		_ = s.cache.SetServerIDValid(ctx, serverID)
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("server updated",
			zap.String("server_id", serverID), zap.Int64("operator", operatorID))
	}
	return srv, nil
}

// DeleteServer 删除服务器（解绑任务 + 清理 Redis + 软删除；scope 数据范围校验）
func (s *ServerService) DeleteServer(ctx context.Context, serverID string, operatorID int64, scope []int64) error {
	ok, err := s.serverInScope(ctx, serverID, scope)
	if err != nil {
		return err
	}
	if !ok {
		return appErr.NotFound("服务器不存在")
	}
	srv, err := s.serverDAO.GetByServerID(ctx, serverID)
	if err != nil {
		return appErr.Wrap(appErr.CodeDBError, "查询服务器失败", err)
	}
	if srv == nil {
		return appErr.NotFound("服务器不存在")
	}

	// 1. 解绑任务
	if err := s.taskDAO.UnbindAllByServerID(ctx, serverID); err != nil {
		return appErr.Wrap(appErr.CodeDBError, "解绑任务失败", err)
	}

	// 2. 软删除服务器
	if err := s.serverDAO.Delete(ctx, srv.ID); err != nil {
		return appErr.Wrap(appErr.CodeDBError, "删除服务器失败", err)
	}

	// 3. 清理 Redis（在线状态 + 任务 + 认证）
	_ = s.cache.RevokeServerID(ctx, serverID)

	if appLog.Logger != nil {
		appLog.Logger.Info("server deleted",
			zap.String("server_id", serverID),
			zap.String("hostname", srv.Hostname),
			zap.Int64("operator", operatorID),
		)
	}
	return nil
}

// ========== 服务器组管理 ==========

// ListGroups 查询服务器组（scope: 受限用户仅返回其数据范围内的组）
func (s *ServerService) ListGroups(ctx context.Context, scope []int64) ([]model.ServerGroup, error) {
	groups, err := s.serverDAO.ListGroups(ctx, scope)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询服务器组失败", err)
	}
	return groups, nil
}

// CreateGroup 创建服务器组
func (s *ServerService) CreateGroup(ctx context.Context, name, description string) (*model.ServerGroup, error) {
	if name == "" {
		return nil, appErr.InvalidParams("组名称不能为空")
	}
	// 预检组名唯一
	var count int64
	if err := s.db.WithContext(ctx).Model(&model.ServerGroup{}).
		Where("group_name = ?", name).Count(&count).Error; err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "校验组名失败", err)
	}
	if count > 0 {
		return nil, appErr.Conflict("服务器组名称已存在")
	}
	g := &model.ServerGroup{GroupName: name}
	if description != "" {
		g.Description = &description
	}
	if err := s.serverDAO.CreateGroup(ctx, g); err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "创建服务器组失败", err)
	}
	return g, nil
}

// UpdateGroup 更新服务器组
func (s *ServerService) UpdateGroup(ctx context.Context, id int64, name, description string) (*model.ServerGroup, error) {
	g, err := s.serverDAO.GetGroupByID(ctx, id)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询服务器组失败", err)
	}
	if g == nil {
		return nil, appErr.NotFound("服务器组不存在")
	}
	if name != "" && name != g.GroupName {
		// 预检重名（排除自身）
		var count int64
		if err := s.db.WithContext(ctx).Model(&model.ServerGroup{}).
			Where("group_name = ? AND id != ?", name, id).Count(&count).Error; err != nil {
			return nil, appErr.Wrap(appErr.CodeDBError, "校验组名失败", err)
		}
		if count > 0 {
			return nil, appErr.Conflict("服务器组名称已存在")
		}
		g.GroupName = name
	}
	if description != "" {
		g.Description = &description
	}
	if err := s.serverDAO.UpdateGroup(ctx, g); err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "更新服务器组失败", err)
	}
	return g, nil
}

// DeleteGroup 删除服务器组（组内有服务器时禁止删除）
func (s *ServerService) DeleteGroup(ctx context.Context, id int64) error {
	g, err := s.serverDAO.GetGroupByID(ctx, id)
	if err != nil {
		return appErr.Wrap(appErr.CodeDBError, "查询服务器组失败", err)
	}
	if g == nil {
		return appErr.NotFound("服务器组不存在")
	}

	count, err := s.serverDAO.CountByGroup(ctx, id)
	if err != nil {
		return appErr.Wrap(appErr.CodeDBError, "统计服务器数量失败", err)
	}
	if count > 0 {
		return appErr.Conflict(fmt.Sprintf("服务器组内还有 %d 台服务器，无法删除", count))
	}

	if err := s.serverDAO.DeleteGroup(ctx, id); err != nil {
		return appErr.Wrap(appErr.CodeDBError, "删除服务器组失败", err)
	}
	return nil
}

// ========== 辅助函数 ==========

// serverInScope 校验服务器是否在用户数据范围内（F6.3/F6.4）
func (s *ServerService) serverInScope(ctx context.Context, serverID string, scope []int64) (bool, error) {
	return serverInScopeByDAO(ctx, s.serverDAO, serverID, scope)
}

// getOnlineStatusMap 获取所有在线服务器状态（map[server_id]*status）
// F1.2-R: 30 分钟心跳差视为离线
func (s *ServerService) getOnlineStatusMap(ctx context.Context) map[string]*model.ServerStatusRedis {
	statuses, err := s.cache.GetAllServerStatus(ctx)
	if err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("get all server status failed", zap.Error(err))
		}
		return map[string]*model.ServerStatusRedis{}
	}
	const onlineWindow = 30 * 60 // 30 分钟
	now := time.Now().Unix()
	m := make(map[string]*model.ServerStatusRedis, len(statuses))
	for _, st := range statuses {
		if now-st.LastBeatTS > onlineWindow {
			continue // 超过 30 分钟，视为离线，不加入 map
		}
		m[st.ServerID] = st
	}
	return m
}

// getTaskNames 批量查询任务名称（map[task_id]task_name）
func (s *ServerService) getTaskNames(ctx context.Context, bindings map[string]*model.TaskBinding) map[string]string {
	result := map[string]string{}
	seen := map[string]bool{}
	taskIDs := []string{}
	for _, b := range bindings {
		if !seen[b.TaskID] {
			seen[b.TaskID] = true
			taskIDs = append(taskIDs, b.TaskID)
		}
	}
	for _, tid := range taskIDs {
		t, err := s.taskDAO.GetByTaskID(ctx, tid)
		if err == nil && t != nil {
			result[tid] = t.TaskName
		}
	}
	return result
}

func strPtrOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// ========== 批量分组 ==========

// BatchSetGroupResult 批量设置分组结果（按 server_id 汇总失败明细）
type BatchSetGroupResult struct {
	Total     int                      `json:"total"`
	Succeeded int                      `json:"succeeded"`
	Failed    int                      `json:"failed"`
	Errors    []BatchSetGroupFailure   `json:"errors,omitempty"`
}

// BatchSetGroupFailure 单台失败明细
type BatchSetGroupFailure struct {
	ServerID string `json:"server_id"`
	Error    string `json:"error"`
}

const maxBatchGroupServers = 500

// BatchSetGroup 批量移动服务器到指定分组：group_id=0 表示移出分组。
// 逐台复用 UpdateServer（仅传 GroupID），继承分组存在性校验、scope 数据范围校验与审计日志
func (s *ServerService) BatchSetGroup(ctx context.Context, serverIDs []string, groupID int64, operatorID int64, scope []int64) (*BatchSetGroupResult, error) {
	if len(serverIDs) == 0 {
		return nil, appErr.InvalidParams("server_ids 不能为空")
	}
	if len(serverIDs) > maxBatchGroupServers {
		return nil, appErr.InvalidParams(fmt.Sprintf("单次批量上限 %d 台", maxBatchGroupServers))
	}
	if groupID < 0 {
		return nil, appErr.InvalidParams("group_id 无效")
	}
	// 分组存在性提前校验（逐台 UpdateServer 也会查，提前失败可避免半途而废）
	if groupID > 0 {
		g, err := s.serverDAO.GetGroupByID(ctx, groupID)
		if err != nil {
			return nil, appErr.Wrap(appErr.CodeDBError, "查询服务器组失败", err)
		}
		if g == nil {
			return nil, appErr.InvalidParams("服务器组不存在")
		}
	}

	result := &BatchSetGroupResult{Total: len(serverIDs)}
	for _, sid := range serverIDs {
		req := &UpdateServerRequest{GroupID: &groupID}
		if _, err := s.UpdateServer(ctx, sid, req, operatorID, scope); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, BatchSetGroupFailure{ServerID: sid, Error: err.Error()})
			continue
		}
		result.Succeeded++
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("batch set group finished",
			zap.Int("total", result.Total),
			zap.Int("succeeded", result.Succeeded),
			zap.Int("failed", result.Failed),
			zap.Int64("group_id", groupID),
			zap.Int64("operator", operatorID),
		)
	}
	return result, nil
}
