package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	appConfig "dsms-server/internal/config"
	"dsms-server/internal/dao/cache"
	"dsms-server/internal/dao/mysql"
	"dsms-server/internal/model"
	"dsms-server/internal/pkg/crypto"
	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/idgen"
	appJWT "dsms-server/internal/pkg/jwt"
	appLog "dsms-server/internal/pkg/logger"
)

// AuthService 认证授权服务
type AuthService struct {
	userDAO    *mysql.UserDAO
	authDAO    *mysql.AuthDAO
	serverDAO  *mysql.ServerDAO
	configDAO  *mysql.ConfigDAO
	installDAO *mysql.InstallDAO // 批量安装任务（自动审批白名单反查 job 创建人）
	cache      *cache.RedisCache
	jwtMgr     *appJWT.Manager
	db         *gorm.DB
	security   appConfig.SecurityConfig
}

// NewAuthService 创建认证服务
func NewAuthService(
	userDAO *mysql.UserDAO,
	authDAO *mysql.AuthDAO,
	serverDAO *mysql.ServerDAO,
	configDAO *mysql.ConfigDAO,
	installDAO *mysql.InstallDAO,
	rc *cache.RedisCache,
	jwtMgr *appJWT.Manager,
	db *gorm.DB,
	security appConfig.SecurityConfig,
) *AuthService {
	return &AuthService{
		userDAO:    userDAO,
		authDAO:    authDAO,
		serverDAO:  serverDAO,
		configDAO:  configDAO,
		installDAO: installDAO,
		cache:      rc,
		jwtMgr:     jwtMgr,
		db:         db,
		security:   security.WithDefaults(),
	}
}

// ========== 请求/响应结构体 ==========

// RegisterServerRequest 客户端注册请求
type RegisterServerRequest struct {
	Hostname      string `json:"hostname" binding:"required,min=1,max=128"`
	OSInfo        string `json:"os_info"`
	Arch          string `json:"arch"`
	IP            string `json:"ip"`
	MAC           string `json:"mac" binding:"required"`
	CPUCores      int    `json:"cpu_cores"`
	MemTotalMB    int64  `json:"mem_total_mb"`
	DiskTotalGB   int    `json:"disk_total_gb"`
	ClientVersion string `json:"client_version"`
}

// RegisterServerResult 注册结果
type RegisterServerResult struct {
	RegisterID string `json:"register_id"`
	Status     string `json:"status"`              // pending / approved（已存在时直接返回）
	ServerID   string `json:"server_id,omitempty"` // status=approved 时返回
	Message    string `json:"message"`
}

// LoginRequest 管理员登录请求
type LoginRequest struct {
	Username string `json:"username" binding:"required,min=1,max=64"`
	Password string `json:"password" binding:"required,min=1,max=128"`
}

// LoginResult 登录结果
type LoginResult struct {
	AccessToken  string          `json:"access_token"`
	RefreshToken string          `json:"refresh_token"`
	ExpiresIn    int64           `json:"expires_in"` // access_token 有效期（秒）
	TokenType    string          `json:"token_type"`
	UserInfo     *model.UserInfo `json:"user_info"`
}

// ========== 客户端注册流程 ==========

// RegisterServer 客户端提交注册申请
func (s *AuthService) RegisterServer(ctx context.Context, req *RegisterServerRequest) (*RegisterServerResult, error) {
	// 1. 检查是否有同 MAC 的 pending 请求
	if req.MAC != "" {
		existing, err := s.authDAO.GetByMAC(ctx, req.MAC)
		if err != nil {
			return nil, appErr.Wrap(appErr.CodeDBError, "查询已有注册请求失败", err)
		}
		if existing != nil {
			// 已有 pending 请求，返回已有 register_id
			return &RegisterServerResult{
				RegisterID: existing.RegisterID,
				Status:     "pending",
				Message:    "该设备已有待审批的注册请求",
			}, nil
		}
	}

	// 2. 检查该 MAC 是否已注册为服务器（直接返回 server_id）
	//    注意：仅对 status=1（有效）的已注册设备直接返回 server_id；
	//    已吊销/禁用（status=0）的设备不返回旧 server_id，继续走新建注册流程，
	//    避免客户端拿到被吊销的凭据陷入"吊销→重注册→拿到旧ID→再吊销"死循环（F2.5）
	if req.MAC != "" {
		var count int64
		if err := s.db.WithContext(ctx).Model(&model.Server{}).
			Where("mac = ? AND deleted_at IS NULL AND status = 1", req.MAC).Count(&count).Error; err != nil {
			return nil, appErr.Wrap(appErr.CodeDBError, "查询已注册设备失败", err)
		}
		if count > 0 {
			var srv model.Server
			if err := s.db.WithContext(ctx).Where("mac = ? AND deleted_at IS NULL AND status = 1", req.MAC).First(&srv).Error; err == nil {
				// 设备已注册且有效，直接返回
				return &RegisterServerResult{
					RegisterID: srv.ServerID,
					Status:     "approved",
					ServerID:   srv.ServerID,
					Message:    "该设备已注册",
				}, nil
			}
		}
	}

	// 3. 创建新的注册请求
	var osInfo, arch, ip, clientVer *string
	if req.OSInfo != "" {
		osInfo = &req.OSInfo
	}
	if req.Arch != "" {
		arch = &req.Arch
	}
	if req.IP != "" {
		ip = &req.IP
	}
	if req.ClientVersion != "" {
		clientVer = &req.ClientVersion
	}

	var cpuCores *int
	if req.CPUCores > 0 {
		cpuCores = &req.CPUCores
	}
	var memTotal *int64
	if req.MemTotalMB > 0 {
		memTotal = &req.MemTotalMB
	}
	var diskTotal *int
	if req.DiskTotalGB > 0 {
		diskTotal = &req.DiskTotalGB
	}

	mac := req.MAC
	authReq := &model.AuthRequest{
		RegisterID:    idgen.RegisterID(),
		Hostname:      req.Hostname,
		OSInfo:        osInfo,
		Arch:          arch,
		IP:            ip,
		MAC:           &mac,
		CPUCores:      cpuCores,
		MemTotalMB:    memTotal,
		DiskTotalGB:   diskTotal,
		ClientVersion: clientVer,
		Status:        "pending",
	}

	if err := s.authDAO.Create(ctx, authReq); err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "创建注册请求失败", err)
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("server registration submitted",
			zap.String("register_id", authReq.RegisterID),
			zap.String("hostname", req.Hostname),
			zap.String("mac", req.MAC),
		)
	}

	// 4. 批量安装自动审批：命中白名单（安装成功后写入的 IP）则直接批准
	if req.IP != "" {
		if result, approved := s.tryAutoApprove(ctx, authReq, req.IP); approved {
			return result, nil
		}
	}

	return &RegisterServerResult{
		RegisterID: authReq.RegisterID,
		Status:     "pending",
		Message:    "注册请求已提交，等待管理员审批",
	}, nil
}

// tryAutoApprove 批量安装自动审批：查询 Redis 白名单 install:autoapprove:<ip>，
// 命中则调用 ApproveServer 直接批准（审批人用任务创建人，可审计），并删除该 key（一次性）。
// 任何失败均降级为正常 pending 流程，不影响注册主链路。
func (s *AuthService) tryAutoApprove(ctx context.Context, authReq *model.AuthRequest, ip string) (*RegisterServerResult, bool) {
	jobID, hit, err := s.cache.GetInstallAutoApproveJobID(ctx, ip)
	if err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("check install autoapprove whitelist failed",
				zap.String("ip", ip), zap.Error(err))
		}
		return nil, false
	}
	if !hit {
		return nil, false
	}

	// 白名单一次性使用：先删除，防止并发注册重复消费
	if err := s.cache.DelInstallAutoApprove(ctx, ip); err != nil && appLog.Logger != nil {
		appLog.Logger.Warn("del install autoapprove key failed", zap.String("ip", ip), zap.Error(err))
	}

	// 审批人取任务创建人（可审计），任务不存在时用 0 表示系统
	approvedBy := int64(0)
	if s.installDAO != nil {
		if job, jerr := s.installDAO.GetJob(ctx, jobID); jerr == nil && job != nil {
			approvedBy = job.CreatedBy
		}
	}

	srv, aerr := s.ApproveServer(ctx, authReq.ID, approvedBy)
	if aerr != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("install autoapprove failed, fallback to pending",
				zap.String("register_id", authReq.RegisterID),
				zap.String("ip", ip),
				zap.Int64("job_id", jobID),
				zap.Error(aerr),
			)
		}
		return nil, false
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("server auto-approved by install whitelist",
			zap.String("register_id", authReq.RegisterID),
			zap.String("ip", ip),
			zap.Int64("job_id", jobID),
			zap.Int64("approved_by", approvedBy),
			zap.String("server_id", srv.ServerID),
		)
	}

	return &RegisterServerResult{
		RegisterID: authReq.RegisterID,
		Status:     "approved",
		ServerID:   srv.ServerID,
		Message:    "批量安装自动审批通过",
	}, true
}

// GetRegisterStatus 客户端查询注册状态
func (s *AuthService) GetRegisterStatus(ctx context.Context, registerID string) (*RegisterServerResult, error) {
	authReq, err := s.authDAO.GetByRegisterID(ctx, registerID)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询注册请求失败", err)
	}
	if authReq == nil {
		return nil, appErr.NotFound("注册请求不存在")
	}

	// 补偿性自动审批：客户端装完立即注册时，安装白名单可能尚未写入（时序窗口），
	// 注册落入 pending 后客户端只轮询本接口、不再重新注册。
	// 因此 pending 请求每次轮询时重查白名单，命中则立即批准
	if authReq.Status == "pending" && authReq.IP != nil && *authReq.IP != "" {
		if result, approved := s.tryAutoApprove(ctx, authReq, *authReq.IP); approved {
			return result, nil
		}
	}

	result := &RegisterServerResult{
		RegisterID: authReq.RegisterID,
		Status:     authReq.Status,
		Message:    statusMessage(authReq.Status),
	}
	if authReq.ServerID != nil {
		result.ServerID = *authReq.ServerID
	}
	return result, nil
}

func statusMessage(status string) string {
	switch status {
	case "pending":
		return "等待管理员审批"
	case "approved":
		return "已审批通过"
	case "rejected":
		return "注册已被拒绝"
	default:
		return status
	}
}

// ========== 管理员审批流程 ==========

// ApproveServer 管理员审批通过
func (s *AuthService) ApproveServer(ctx context.Context, authReqID int64, adminUserID int64) (*model.Server, error) {
	// 1. 查询审批请求
	authReq, err := s.authDAO.GetByID(ctx, authReqID)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询审批请求失败", err)
	}
	if authReq == nil {
		return nil, appErr.NotFound("审批请求不存在")
	}

	// F2.3-R: 获取分布式锁，防止并发审批
	lockKey := fmt.Sprintf("approve:%d", authReqID)
	locked, lockErr := s.cache.TryLock(ctx, lockKey, 30*time.Second)
	if lockErr != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("try lock failed, fallback to db optimistic", zap.Error(lockErr))
		}
	} else if !locked {
		return nil, appErr.Conflict("审批请求正在处理中，请稍后重试")
	}
	defer func() {
		if locked {
			if err := s.cache.Unlock(ctx, lockKey); err != nil && appLog.Logger != nil {
				appLog.Logger.Warn("unlock failed", zap.String("key", lockKey), zap.Error(err))
			}
		}
	}()

	if authReq.Status != "pending" {
		return nil, appErr.Conflict(fmt.Sprintf("审批请求状态为 %s，无法审批", authReq.Status))
	}

	// 2. 生成 ServerID
	serverID := idgen.ServerID()

	// 3. 事务：创建服务器记录 + 更新审批状态
	var srv model.Server
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 创建服务器
		now := time.Now()
		srv = model.Server{
			ServerID:      serverID,
			Hostname:      authReq.Hostname,
			OSInfo:        authReq.OSInfo,
			Arch:          authReq.Arch,
			IP:            authReq.IP,
			MAC:           authReq.MAC,
			CPUCores:      authReq.CPUCores,
			MemTotalMB:    authReq.MemTotalMB,
			DiskTotalGB:   authReq.DiskTotalGB,
			ClientVersion: authReq.ClientVersion,
			Status:        1, // 启用
			RegisteredAt:  &now,
			ApprovedAt:    &now,
			ApprovedBy:    &adminUserID,
		}
		if err := tx.Create(&srv).Error; err != nil {
			return fmt.Errorf("创建服务器记录失败: %w", err)
		}

		// 更新审批请求状态
		if err := tx.Model(&model.AuthRequest{}).
			Where("id = ? AND status = ?", authReqID, "pending").
			Updates(map[string]interface{}{
				"status":      "approved",
				"server_id":   serverID,
				"approved_by": adminUserID,
				"approved_at": now,
			}).Error; err != nil {
			return fmt.Errorf("更新审批状态失败: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "审批事务失败", err)
	}

	// 4. 缓存 ServerID 为已认证
	if err := s.cache.SetServerIDValid(ctx, serverID); err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("failed to cache server_id valid",
				zap.String("server_id", serverID), zap.Error(err))
		}
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("server approved",
			zap.Int64("auth_req_id", authReqID),
			zap.String("server_id", serverID),
			zap.String("hostname", authReq.Hostname),
			zap.Int64("approved_by", adminUserID),
		)
	}

	return &srv, nil
}

// RejectServer 管理员拒绝注册
func (s *AuthService) RejectServer(ctx context.Context, authReqID int64, reason string, adminUserID int64) error {
	authReq, err := s.authDAO.GetByID(ctx, authReqID)
	if err != nil {
		return appErr.Wrap(appErr.CodeDBError, "查询审批请求失败", err)
	}
	if authReq == nil {
		return appErr.NotFound("审批请求不存在")
	}

	// F2.3-R: 获取分布式锁，防止并发审批
	lockKey := fmt.Sprintf("approve:%d", authReqID)
	locked, lockErr := s.cache.TryLock(ctx, lockKey, 30*time.Second)
	if lockErr != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("try lock failed, fallback to db optimistic", zap.Error(lockErr))
		}
	} else if !locked {
		return appErr.Conflict("审批请求正在处理中，请稍后重试")
	}
	defer func() {
		if locked {
			if err := s.cache.Unlock(ctx, lockKey); err != nil && appLog.Logger != nil {
				appLog.Logger.Warn("unlock failed", zap.String("key", lockKey), zap.Error(err))
			}
		}
	}()

	if authReq.Status != "pending" {
		return appErr.Conflict(fmt.Sprintf("审批请求状态为 %s，无法拒绝", authReq.Status))
	}

	if err := s.authDAO.Reject(ctx, authReqID, reason, adminUserID); err != nil {
		return appErr.Wrap(appErr.CodeDBError, "拒绝审批失败", err)
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("server registration rejected",
			zap.Int64("auth_req_id", authReqID),
			zap.String("reason", reason),
			zap.Int64("rejected_by", adminUserID),
		)
	}
	return nil
}

// ========== 批量审批 ==========

// BatchOperationFailure 单条失败明细
type BatchOperationFailure struct {
	ID    int64  `json:"id"`
	Error string `json:"error"`
}

// BatchOperationResult 批量操作结果汇总
type BatchOperationResult struct {
	Total     int                    `json:"total"`
	Succeeded int                    `json:"succeeded"`
	Failed    int                    `json:"failed"`
	Errors    []BatchOperationFailure `json:"errors,omitempty"`
}

const maxBatchApproveIDs = 500

// ApproveBatch 批量审批通过：逐条复用 ApproveServer（含分布式锁与事务），单条失败不影响其余
func (s *AuthService) ApproveBatch(ctx context.Context, ids []int64, adminUserID int64) (*BatchOperationResult, error) {
	if len(ids) == 0 {
		return nil, appErr.InvalidParams("ids 不能为空")
	}
	if len(ids) > maxBatchApproveIDs {
		return nil, appErr.InvalidParams(fmt.Sprintf("单次批量上限 %d 条", maxBatchApproveIDs))
	}

	result := &BatchOperationResult{Total: len(ids)}
	for _, id := range ids {
		if _, err := s.ApproveServer(ctx, id, adminUserID); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, BatchOperationFailure{ID: id, Error: err.Error()})
			continue
		}
		result.Succeeded++
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("batch approve finished",
			zap.Int("total", result.Total),
			zap.Int("succeeded", result.Succeeded),
			zap.Int("failed", result.Failed),
			zap.Int64("operator", adminUserID),
		)
	}
	return result, nil
}

// RejectBatch 批量驳回注册：逐条复用 RejectServer，单条失败不影响其余
func (s *AuthService) RejectBatch(ctx context.Context, ids []int64, reason string, adminUserID int64) (*BatchOperationResult, error) {
	if len(ids) == 0 {
		return nil, appErr.InvalidParams("ids 不能为空")
	}
	if len(ids) > maxBatchApproveIDs {
		return nil, appErr.InvalidParams(fmt.Sprintf("单次批量上限 %d 条", maxBatchApproveIDs))
	}

	result := &BatchOperationResult{Total: len(ids)}
	for _, id := range ids {
		if err := s.RejectServer(ctx, id, reason, adminUserID); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, BatchOperationFailure{ID: id, Error: err.Error()})
			continue
		}
		result.Succeeded++
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("batch reject finished",
			zap.Int("total", result.Total),
			zap.Int("succeeded", result.Succeeded),
			zap.Int("failed", result.Failed),
			zap.Int64("operator", adminUserID),
		)
	}
	return result, nil
}

// ListPendingApprovals 查询待审批列表
func (s *AuthService) ListPendingApprovals(ctx context.Context, page, size int) ([]model.AuthRequest, int64, error) {
	return s.authDAO.ListPending(ctx, page, size)
}

// ListAllApprovals 查询所有审批（可按状态过滤）
func (s *AuthService) ListAllApprovals(ctx context.Context, page, size int, status string) ([]model.AuthRequest, int64, error) {
	return s.authDAO.ListAll(ctx, page, size, status)
}

// RevokeServer 吊销服务器认证（ServerID 失效）
func (s *AuthService) RevokeServer(ctx context.Context, serverID string, adminUserID int64) error {
	// 1. 查询服务器
	srv, err := s.serverDAO.GetByServerID(ctx, serverID)
	if err != nil {
		return appErr.Wrap(appErr.CodeDBError, "查询服务器失败", err)
	}
	if srv == nil {
		return appErr.NotFound("服务器不存在")
	}

	// 2. 更新状态为禁用
	srv.Status = 0
	if err := s.serverDAO.Update(ctx, srv); err != nil {
		return appErr.Wrap(appErr.CodeDBError, "更新服务器状态失败", err)
	}

	// 3. Redis: 吊销 ServerID + 清除在线状态
	if err := s.cache.RevokeServerID(ctx, serverID); err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("failed to revoke server_id in redis",
				zap.String("server_id", serverID), zap.Error(err))
		}
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("server revoked",
			zap.String("server_id", serverID),
			zap.Int64("admin_user_id", adminUserID),
		)
	}
	return nil
}

// ========== 管理员登录/登出 ==========

// Login 管理员登录（含防爆破：连续失败锁定）
func (s *AuthService) Login(ctx context.Context, req *LoginRequest) (*LoginResult, error) {
	// 0. 防爆破：检查是否已锁定
	lockTTL := time.Duration(s.security.LoginLockMins) * time.Minute
	if s.security.LoginMaxFails > 0 {
		fails, err := s.cache.GetLoginFail(ctx, req.Username)
		if err != nil {
			if appLog.Logger != nil {
				appLog.Logger.Warn("failed to check login fail count", zap.String("username", req.Username), zap.Error(err))
			}
		} else if fails >= int64(s.security.LoginMaxFails) {
			return nil, appErr.Forbidden(fmt.Sprintf("账号已锁定，请 %d 分钟后再试", s.security.LoginLockMins))
		}
	}

	// 1. 查找用户
	user, err := s.userDAO.GetByUsername(ctx, req.Username)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询用户失败", err)
	}
	if user == nil {
		s.recordLoginFail(ctx, req.Username, lockTTL)
		return nil, appErr.Unauthorized("用户名或密码错误")
	}

	// 2. 检查用户状态
	if user.Status != 1 {
		return nil, appErr.Forbidden("用户已被禁用")
	}

	// 3. 验证密码
	if !crypto.BcryptVerify(req.Password, user.PasswordHash) {
		s.recordLoginFail(ctx, req.Username, lockTTL)
		return nil, appErr.Unauthorized("用户名或密码错误")
	}

	// 4. 登录成功：清除失败计数
	if s.security.LoginMaxFails > 0 {
		if err := s.cache.ResetLoginFail(ctx, req.Username); err != nil && appLog.Logger != nil {
			appLog.Logger.Warn("failed to reset login fail count", zap.Error(err))
		}
	}

	// 5. 获取用户信息（含角色、权限）
	userInfo, err := s.userDAO.GetUserInfo(ctx, user.ID)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "获取用户信息失败", err)
	}
	if userInfo == nil {
		return nil, appErr.NotFound("用户信息不存在")
	}

	// 6. 生成 JWT（数据范围：内置角色全量，自定义角色按组）
	//    access token 有效期取系统配置 auth.session_timeout_minutes（登录超时时间）
	scope := s.resolveDataScope(ctx, user.ID, userInfo.GroupIDs)
	sessionTTL := s.sessionTimeout(ctx)
	accessToken, err := s.jwtMgr.GenerateAccessTokenWithTTL(uint64(user.ID), user.Username, userInfo.Roles, userInfo.Permissions, scope, sessionTTL)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeServerError, "生成访问令牌失败", err)
	}

	refreshToken, err := s.jwtMgr.GenerateRefreshToken(uint64(user.ID))
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeServerError, "生成刷新令牌失败", err)
	}

	// 7. 更新最后登录时间
	if err := s.userDAO.UpdateLastLogin(ctx, user.ID); err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("failed to update last_login_at", zap.Error(err))
		}
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("user logged in",
			zap.Int64("user_id", user.ID),
			zap.String("username", user.Username),
		)
	}

	return &LoginResult{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    int64(sessionTTL.Seconds()), // 与签发 TTL 一致（auth.session_timeout_minutes）
		TokenType:    "Bearer",
		UserInfo:     userInfo,
	}, nil
}

// sessionTimeout 读取登录超时时间（auth.session_timeout_minutes，分钟）
// 未配置/非法时回退到 config.yaml 的 access_ttl
func (s *AuthService) sessionTimeout(ctx context.Context) time.Duration {
	c, err := s.configDAO.GetByKey(ctx, "auth.session_timeout_minutes")
	if err == nil && c != nil && c.ConfigValue != nil {
		if mins, perr := strconv.Atoi(strings.TrimSpace(*c.ConfigValue)); perr == nil && mins > 0 {
			return time.Duration(mins) * time.Minute
		}
	}
	// fallback：JWT 默认 access_ttl（由 container 注入的 Manager 持有）
	return s.jwtMgr.DefaultAccessTTL()
}

// resolveDataScope 计算用户数据范围（F6.3/F6.4 多租户数据隔离）
//   - 拥有内置角色（super_admin/admin/viewer，is_builtin=1）→ 全量 [-1]
//   - 仅自定义角色 → 绑定服务器组并集；未绑任何组 → 空（最小权限）
func (s *AuthService) resolveDataScope(ctx context.Context, userID int64, groupIDs []int64) []int64 {
	hasBuiltin, err := s.userDAO.HasBuiltinRole(ctx, userID)
	if err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("failed to check builtin role, fallback to group scope",
				zap.Int64("user_id", userID), zap.Error(err))
		}
		return groupIDs
	}
	if hasBuiltin {
		return []int64{appJWT.ScopeAll}
	}
	if len(groupIDs) == 0 {
		return []int64{}
	}
	return groupIDs
}

// recordLoginFail 记录一次登录失败（已达阈值时提示锁定）
func (s *AuthService) recordLoginFail(ctx context.Context, username string, ttl time.Duration) {
	if s.security.LoginMaxFails <= 0 {
		return
	}
	n, err := s.cache.IncrLoginFail(ctx, username, ttl)
	if err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("failed to record login fail", zap.String("username", username), zap.Error(err))
		}
		return
	}
	if appLog.Logger != nil && n >= int64(s.security.LoginMaxFails) {
		appLog.Logger.Warn("login account locked",
			zap.String("username", username),
			zap.Int64("fails", n),
			zap.Int("lock_mins", s.security.LoginLockMins),
		)
	}
}

// ChangePassword 用户修改自己的密码（校验旧密码 + 新密码策略）
// 成功后清除 must_change_pwd 标记
func (s *AuthService) ChangePassword(ctx context.Context, userID int64, oldPassword, newPassword string) error {
	if newPassword == oldPassword {
		return appErr.Conflict("新密码不能与旧密码相同")
	}
	if err := crypto.ValidatePassword(newPassword, s.security.PasswordPolicy); err != nil {
		return appErr.InvalidParams(err.Error())
	}

	user, err := s.userDAO.GetByID(ctx, userID)
	if err != nil {
		return appErr.Wrap(appErr.CodeDBError, "查询用户失败", err)
	}
	if user == nil {
		return appErr.NotFound("用户不存在")
	}
	if !crypto.BcryptVerify(oldPassword, user.PasswordHash) {
		return appErr.Unauthorized("旧密码错误")
	}

	hash, err := crypto.BcryptHash(newPassword)
	if err != nil {
		return appErr.ServerError("密码加密失败")
	}
	if err := s.userDAO.ChangePassword(ctx, userID, hash); err != nil {
		return appErr.Wrap(appErr.CodeDBError, "修改密码失败", err)
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("user changed password", zap.Int64("user_id", userID))
	}
	return nil
}

// RefreshToken 刷新访问令牌
func (s *AuthService) RefreshToken(ctx context.Context, refreshTokenStr string) (string, error) {
	// 1. 从 refresh token 中提取 userID
	userID, err := s.jwtMgr.GetUserIDFromRefreshToken(refreshTokenStr)
	if err != nil {
		return "", appErr.Unauthorized("刷新令牌无效或已过期")
	}

	// 2. 查找用户
	user, err := s.userDAO.GetByID(ctx, int64(userID))
	if err != nil {
		return "", appErr.Wrap(appErr.CodeDBError, "查询用户失败", err)
	}
	if user == nil || user.Status != 1 {
		return "", appErr.Unauthorized("用户不存在或已被禁用")
	}

	// 3. 获取角色、权限和组信息
	roles, _ := s.userDAO.GetRoleNamesByUserID(ctx, int64(userID))
	perms, _ := s.userDAO.GetPermissionsByUserID(ctx, int64(userID))
	groups, _ := s.userDAO.GetGroupIDsByUserID(ctx, int64(userID))
	scope := s.resolveDataScope(ctx, int64(userID), groups)

	// 4. 生成新的 access token
	accessToken, err := s.jwtMgr.GenerateAccessToken(userID, user.Username, roles, perms, scope)
	if err != nil {
		return "", appErr.Wrap(appErr.CodeServerError, "生成访问令牌失败", err)
	}

	return accessToken, nil
}

// Logout 登出（将 JWT 加入黑名单）
func (s *AuthService) Logout(ctx context.Context, accessToken string) error {
	// 1. 解析 token 获取 jti 和过期时间
	claims, err := s.jwtMgr.ParseAccessToken(accessToken)
	if err != nil {
		// token 已无效，无需加入黑名单
		return nil
	}

	// 2. 计算剩余有效期
	var ttl time.Duration
	if claims.ExpiresAt != nil {
		ttl = time.Until(claims.ExpiresAt.Time)
		if ttl <= 0 {
			return nil // 已过期
		}
	} else {
		ttl = 2 * time.Hour // fallback
	}

	// 3. 加入黑名单
	if err := s.cache.BlacklistJWT(ctx, claims.ID, ttl); err != nil {
		return appErr.Wrap(appErr.CodeServerError, "加入黑名单失败", err)
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("user logged out",
			zap.String("jti", claims.ID),
			zap.String("username", claims.Username),
		)
	}
	return nil
}

// ========== ServerID 校验 ==========

// ValidateServerID 校验 ServerID 是否有效
func (s *AuthService) ValidateServerID(ctx context.Context, serverID string) (bool, error) {
	// 先查 Redis 缓存
	valid, err := s.cache.IsServerIDValid(ctx, serverID)
	if err != nil {
		return false, err
	}
	if valid {
		return true, nil
	}

	// 缓存未命中，查数据库
	srv, err := s.serverDAO.GetByServerID(ctx, serverID)
	if err != nil {
		return false, err
	}
	if srv == nil || srv.Status != 1 {
		return false, nil
	}

	// 回填缓存
	_ = s.cache.SetServerIDValid(ctx, serverID)
	return true, nil
}

// ========== 辅助函数 ==========
