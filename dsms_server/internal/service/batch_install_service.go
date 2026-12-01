package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"go.uber.org/zap"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"

	appConfig "dsms-server/internal/config"
	"dsms-server/internal/dao/cache"
	"dsms-server/internal/dao/mysql"
	"dsms-server/internal/model"
	"dsms-server/internal/pkg/crypto"
	appErr "dsms-server/internal/pkg/errors"
	appLog "dsms-server/internal/pkg/logger"
	"dsms-server/internal/pkg/remote"
)

// ========== 请求/响应结构体 ==========

// ImportPreviewRow 导入预览行。
// 出于安全考虑，密码明文「不回显到页面表格」——前端预览表只展示 has_password/has_sudo_password
// 布尔标志，绝不把明文渲染进 DOM。但 Password/SudoPassword 会随预览响应回传给前端持有，
// 供「创建任务」时按行回传后端用于按行加密落库。用户在本次上传会话内本就持有文件内容，
// 响应经 HTTPS 内网传输，不会扩大密码暴露面（明文仅存于前端内存，不落库、不写日志）。
type ImportPreviewRow struct {
	LineNo          int      `json:"line_no"`
	Hostname        string   `json:"hostname"`
	OSType          string   `json:"os_type"`
	IP              string   `json:"ip"`
	Port            int      `json:"port"`
	RemoteUser      string   `json:"remote_user"`
	HasPassword     bool     `json:"has_password"`
	HasSudoPassword bool     `json:"has_sudo_password"`
	Password        string   `json:"password"`
	SudoPassword    string   `json:"sudo_password"`
	Valid           bool     `json:"valid"`
	Errors          []string `json:"errors,omitempty"`
}

// ImportPreview 导入预览结果
type ImportPreview struct {
	Filename   string             `json:"filename"`
	Total      int                `json:"total"`
	ValidCount int                `json:"valid_count"`
	Rows       []ImportPreviewRow `json:"rows"`
}

// ImportRow 导入行（创建任务时由前端回传，含明文密码；仅请求体存在，不落日志）
type ImportRow struct {
	LineNo       int    `json:"line_no"`
	Hostname     string `json:"hostname"`
	OSType       string `json:"os_type"`
	IP           string `json:"ip"`
	Port         int    `json:"port"`
	RemoteUser   string `json:"remote_user"`
	Password     string `json:"password"`
	SudoPassword string `json:"sudo_password"`
}

// CreateBatchInstallRequest 创建批量安装任务请求
type CreateBatchInstallRequest struct {
	JobName     string      `json:"job_name" binding:"required,min=1,max=128"`
	AutoApprove int8        `json:"auto_approve"`
	Rows        []ImportRow `json:"rows" binding:"required,min=1,max=1000,dive"`
}

// TargetLog 安装日志
type TargetLog struct {
	TargetID int64  `json:"target_id"`
	JobID    int64  `json:"job_id"`
	Hostname string `json:"hostname"`
	Status   string `json:"status"`
	ErrorMsg string `json:"error_msg,omitempty"`
	Log      string `json:"log"`
}

// maxImportRows 单次导入最大行数
const maxImportRows = 1000

// maxErrorLogLen 失败原因/日志截断长度
const maxErrorLogLen = 4 * 1024

// BatchInstallService 批量安装客户端服务
type BatchInstallService struct {
	installDAO *mysql.InstallDAO
	cache      *cache.RedisCache
	cfg        appConfig.InstallConfig
	aesKey     []byte

	// jobID -> serverURL（创建/重试时固定，不落库）
	// jobID -> autoApprove（单台成功即时写白名单，不等全部终态）
	mu             sync.RWMutex
	serverURLs     map[int64]string
	jobAutoApprove map[int64]int8
}

// NewBatchInstallService 创建批量安装服务
// jwtSecret 用于加密密钥为空时派生 AES-256 密钥
func NewBatchInstallService(
	installDAO *mysql.InstallDAO,
	rc *cache.RedisCache,
	cfg appConfig.InstallConfig,
	jwtSecret string,
) *BatchInstallService {
	cfg = cfg.WithDefaults()
	material := cfg.EncryptKey
	if material == "" {
		material = jwtSecret
	}
	return &BatchInstallService{
		installDAO:     installDAO,
		cache:          rc,
		cfg:            cfg,
		aesKey:         crypto.DeriveAESKey(material),
		serverURLs:     make(map[int64]string),
		jobAutoApprove: make(map[int64]int8),
	}
}

// ========== 导入文件解析 ==========

// ParseImportFile 解析 CSV/XLSX 导入文件（按扩展名或内容嗅探 xlsx magic）
// 返回预览：含 has_password 标志（供表格展示），以及按行的 Password/SudoPassword 明文
// （供创建任务时回传后端按行加密落库；明文不写日志、不落库，仅前端会话内持有）
func (s *BatchInstallService) ParseImportFile(filename string, data []byte) (*ImportPreview, error) {
	if len(data) == 0 {
		return nil, appErr.InvalidParams("导入文件为空")
	}

	var records [][]string
	switch {
	case isXLSX(data):
		// 内容嗅探到 xlsx（zip magic PK\x03\x04）
		var err error
		records, err = parseXLSXRows(data)
		if err != nil {
			return nil, appErr.InvalidParams("解析 XLSX 文件失败: " + err.Error())
		}
	default:
		// 其余一律按 CSV 解析（含扩展名为 .xlsx 但内容为 CSV 的情况）
		// parseCSVWithFallback 内部已含 GBK 转码与必要时的原始字节回退
		records = parseCSVWithFallback(data)
		if records == nil {
			return nil, appErr.InvalidParams("解析 CSV 文件失败")
		}
	}

	if len(records) < 2 {
		return nil, appErr.InvalidParams("导入文件为空或缺少数据行")
	}

	// 表头映射（中文/英文两套，大小写不敏感）
	colMap, err := buildColumnMap(records[0])
	if err != nil {
		return nil, appErr.InvalidParams(err.Error())
	}

	preview := &ImportPreview{
		Filename: filename,
		Total:    0,
		Rows:     make([]ImportPreviewRow, 0, len(records)-1),
	}

	for i, record := range records[1:] {
		lineNo := i + 2 // 表头为第 1 行，数据从第 2 行起
		// 跳过整行为空
		if isBlankRow(record) {
			continue
		}
		if len(preview.Rows) >= maxImportRows {
			row := newInvalidRow(lineNo, record, colMap)
			row.Errors = append(row.Errors, fmt.Sprintf("超过单次导入上限 %d 行", maxImportRows))
			preview.Rows = append(preview.Rows, row)
			continue
		}

		row := s.validateRow(lineNo, record, colMap)
		preview.Rows = append(preview.Rows, row)
		if row.Valid {
			preview.ValidCount++
		}
	}
	preview.Total = len(preview.Rows)

	if preview.Total == 0 {
		return nil, appErr.InvalidParams("导入文件没有有效数据行")
	}
	return preview, nil
}

// validateRow 校验单行并构造预览行。
// 密码明文随预览响应按行回传给前端（供创建任务时按行回传、逐行加密落库），
// 但前端表格仅展示 has_* 标志，绝不把明文渲染到 DOM。
func (s *BatchInstallService) validateRow(lineNo int, record []string, colMap map[string]int) ImportPreviewRow {
	get := func(col string) string {
		idx, ok := colMap[col]
		if !ok || idx >= len(record) {
			return ""
		}
		return strings.TrimSpace(record[idx])
	}

	row := ImportPreviewRow{
		LineNo:       lineNo,
		Hostname:     get("hostname"),
		OSType:       strings.ToLower(get("os_type")),
		IP:           get("ip"),
		RemoteUser:   get("username"),
		Password:     get("password"),
		SudoPassword: get("sudo_password"),
		Errors:       []string{},
	}
	row.HasPassword = get("password") != ""
	row.HasSudoPassword = get("sudo_password") != ""

	// 校验 hostname
	if row.Hostname == "" {
		row.Errors = append(row.Errors, "主机名为空")
	}
	if len(row.Hostname) > 128 {
		row.Errors = append(row.Errors, "主机名超过 128 字符")
	}

	// 校验 os_type
	switch row.OSType {
	case model.OSTypeLinux, model.OSTypeWindows:
	default:
		row.Errors = append(row.Errors, fmt.Sprintf("操作系统类型无效: %q（仅支持 linux/windows）", get("os_type")))
	}

	// 校验 IP
	if row.IP == "" {
		row.Errors = append(row.Errors, "IP 地址为空")
	} else if net.ParseIP(row.IP) == nil {
		row.Errors = append(row.Errors, fmt.Sprintf("IP 地址格式无效: %s", row.IP))
	}

	// 校验端口（空则按 os_type 取默认）
	portStr := get("port")
	if portStr == "" {
		switch row.OSType {
		case model.OSTypeWindows:
			row.Port = s.cfg.WinRMPortDefault
		default:
			row.Port = s.cfg.SSHPortDefault
		}
	} else {
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			row.Errors = append(row.Errors, fmt.Sprintf("远程端口无效: %s（须为 1-65535）", portStr))
		} else {
			row.Port = port
		}
	}

	// 校验用户/密码
	if row.RemoteUser == "" {
		row.Errors = append(row.Errors, "远程用户为空")
	}
	if len(row.RemoteUser) > 64 {
		row.Errors = append(row.Errors, "远程用户名超过 64 字符")
	}
	if !row.HasPassword {
		row.Errors = append(row.Errors, "用户密码为空")
	}

	row.Valid = len(row.Errors) == 0
	return row
}

// newInvalidRow 超行数上限时构造的无效行
func newInvalidRow(lineNo int, record []string, colMap map[string]int) ImportPreviewRow {
	get := func(col string) string {
		idx, ok := colMap[col]
		if !ok || idx >= len(record) {
			return ""
		}
		return strings.TrimSpace(record[idx])
	}
	return ImportPreviewRow{
		LineNo:     lineNo,
		Hostname:   get("hostname"),
		OSType:     strings.ToLower(get("os_type")),
		IP:         get("ip"),
		RemoteUser: get("username"),
		Valid:      false,
		Errors:     []string{},
	}
}

// ========== 任务创建与执行 ==========

// CreateJob 创建批量安装任务并异步启动执行
func (s *BatchInstallService) CreateJob(ctx context.Context, req *CreateBatchInstallRequest, adminUserID int64, serverURL string) (int64, error) {
	if serverURL == "" {
		return 0, appErr.InvalidParams("无法确定服务端地址（serverURL）")
	}
	if len(req.Rows) == 0 {
		return 0, appErr.InvalidParams("导入数据为空")
	}
	if len(req.Rows) > maxImportRows {
		return 0, appErr.InvalidParams(fmt.Sprintf("单次导入上限 %d 行", maxImportRows))
	}

	// 逐行校验 + 密码加密落库（密码不进任何日志）
	targets := make([]*model.BatchInstallTarget, 0, len(req.Rows))
	for i, r := range req.Rows {
		osType := strings.ToLower(strings.TrimSpace(r.OSType))
		if osType != model.OSTypeLinux && osType != model.OSTypeWindows {
			return 0, appErr.InvalidParams(fmt.Sprintf("第 %d 行：操作系统类型无效（仅支持 linux/windows）", i+1))
		}
		if strings.TrimSpace(r.Hostname) == "" {
			return 0, appErr.InvalidParams(fmt.Sprintf("第 %d 行：主机名为空", i+1))
		}
		if net.ParseIP(strings.TrimSpace(r.IP)) == nil {
			return 0, appErr.InvalidParams(fmt.Sprintf("第 %d 行：IP 地址格式无效", i+1))
		}
		if strings.TrimSpace(r.RemoteUser) == "" || strings.TrimSpace(r.Password) == "" {
			return 0, appErr.InvalidParams(fmt.Sprintf("第 %d 行：远程用户或用户密码为空", i+1))
		}
		port := r.Port
		if port <= 0 {
			if osType == model.OSTypeWindows {
				port = s.cfg.WinRMPortDefault
			} else {
				port = s.cfg.SSHPortDefault
			}
		}
		if port < 1 || port > 65535 {
			return 0, appErr.InvalidParams(fmt.Sprintf("第 %d 行：远程端口无效", i+1))
		}

		passwordEnc, err := crypto.AESEncrypt(s.aesKey, r.Password)
		if err != nil {
			return 0, appErr.ServerError("密码加密失败")
		}
		sudoEnc := ""
		if r.SudoPassword != "" {
			sudoEnc, err = crypto.AESEncrypt(s.aesKey, r.SudoPassword)
			if err != nil {
				return 0, appErr.ServerError("sudo 密码加密失败")
			}
		}

		targets = append(targets, &model.BatchInstallTarget{
			Hostname:        strings.TrimSpace(r.Hostname),
			OSType:          osType,
			IP:              strings.TrimSpace(r.IP),
			Port:            port,
			RemoteUser:      strings.TrimSpace(r.RemoteUser),
			PasswordEnc:     passwordEnc,
			SudoPasswordEnc: sudoEnc,
			Status:          model.InstallTargetStatusPending,
		})
	}

	job := &model.BatchInstallJob{
		JobName:     req.JobName,
		Total:       len(targets),
		Status:      model.InstallJobStatusRunning,
		AutoApprove: req.AutoApprove,
		CreatedBy:   adminUserID,
	}
	if err := s.installDAO.CreateJob(ctx, job, targets); err != nil {
		return 0, appErr.Wrap(appErr.CodeDBError, "创建批量安装任务失败", err)
	}

	// serverURL 仅存内存（不落库）
	s.mu.Lock()
	s.serverURLs[job.ID] = serverURL
	s.jobAutoApprove[job.ID] = job.AutoApprove
	s.mu.Unlock()

	if appLog.Logger != nil {
		appLog.Logger.Info("batch install job created",
			zap.Int64("job_id", job.ID),
			zap.String("job_name", job.JobName),
			zap.Int("total", job.Total),
			zap.Int8("auto_approve", job.AutoApprove),
			zap.Int64("created_by", adminUserID),
		)
	}

	// 异步启动 worker pool
	go s.runJob(job.ID, targets)

	return job.ID, nil
}

// runJob 并发执行任务内全部目标（goroutine + semaphore 控并发），全部终态后收尾
func (s *BatchInstallService) runJob(jobID int64, targets []*model.BatchInstallTarget) {
	sem := make(chan struct{}, s.cfg.Concurrency)
	var wg sync.WaitGroup
	for _, t := range targets {
		wg.Add(1)
		sem <- struct{}{}
		go func(t *model.BatchInstallTarget) {
			defer wg.Done()
			defer func() { <-sem }()
			defer func() {
				if r := recover(); r != nil {
					if appLog.Logger != nil {
						appLog.Logger.Error("install worker panic",
							zap.Int64("job_id", jobID),
							zap.Int64("target_id", t.ID),
							zap.Any("panic", r),
						)
					}
					s.finishTarget(jobID, t, false, "", fmt.Sprintf("内部错误: %v", r))
				}
			}()
			s.executeTarget(jobID, t)
		}(t)
	}
	wg.Wait()
	s.finalizeJob(jobID)
}

// executeTarget 执行单台目标安装（置 running → 构造命令 → 远程执行 → 更新状态）
func (s *BatchInstallService) executeTarget(jobID int64, t *model.BatchInstallTarget) {
	ctx := context.Background()

	// 置 running（仅 pending 可执行，防重复入队）
	if err := s.installDAO.MarkTargetRunning(ctx, t.ID); err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("skip target (not pending)",
				zap.Int64("job_id", jobID), zap.Int64("target_id", t.ID), zap.Error(err))
		}
		return
	}

	serverURL := s.getServerURL(jobID)

	// 解密密码（仅在内存中短暂存在）
	password, err := crypto.AESDecrypt(s.aesKey, t.PasswordEnc)
	if err != nil {
		s.finishTarget(jobID, t, false, "", "密码解密失败")
		return
	}
	// sudo 密码：未填（SudoPasswordEnc 为空串）时跳过解密直接留空。
	// root 用户无需 sudo；非 root 用户由 buildLinuxInstallCommand 回退使用用户密码
	sudoPassword := ""
	if t.SudoPasswordEnc != "" {
		sudoPassword, err = crypto.AESDecrypt(s.aesKey, t.SudoPasswordEnc)
		if err != nil {
			s.finishTarget(jobID, t, false, "", "sudo 密码解密失败")
			return
		}
	}

	var output string
	switch t.OSType {
	case model.OSTypeLinux:
		cmd := buildLinuxInstallCommand(serverURL, t.RemoteUser, password, sudoPassword)
		output, err = remote.RunSSHCommand(t.IP, t.Port, t.RemoteUser, password, cmd, s.cfg.Timeout)
	case model.OSTypeWindows:
		script := buildWindowsInstallScript(serverURL)
		output, err = remote.RunWinRMCommand(t.IP, t.Port, t.RemoteUser, password, script, s.cfg.Timeout)
	default:
		s.finishTarget(jobID, t, false, "", "不支持的操作系统类型: "+t.OSType)
		return
	}

	s.finishTarget(jobID, t, err == nil, output, errMsg(err))
}

// finishTarget 更新目标终态 + 任务计数
func (s *BatchInstallService) finishTarget(jobID int64, t *model.BatchInstallTarget, success bool, output, errMsgStr string) {
	ctx := context.Background()
	now := time.Now()

	status := model.InstallTargetStatusSuccess
	if !success {
		status = model.InstallTargetStatusFailed
	}

	updates := map[string]interface{}{
		"status":      status,
		"finished_at": now,
		"updated_at":  now,
		"error_msg":   truncate(errMsgStr, maxErrorLogLen),
		"install_log": truncate(output, maxErrorLogLen),
	}
	// 成功后清理错误信息
	if success {
		updates["error_msg"] = ""
	}
	if err := s.installDAO.UpdateTargetColumns(ctx, t.ID, updates); err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("update target status failed",
				zap.Int64("job_id", jobID), zap.Int64("target_id", t.ID), zap.Error(err))
		}
	}

	if appLog.Logger != nil {
		if success {
			appLog.Logger.Info("install target success",
				zap.Int64("job_id", jobID), zap.Int64("target_id", t.ID),
				zap.String("ip", t.IP), zap.String("os_type", t.OSType))
		} else {
			appLog.Logger.Warn("install target failed",
				zap.Int64("job_id", jobID), zap.Int64("target_id", t.ID),
				zap.String("ip", t.IP), zap.String("os_type", t.OSType),
				zap.String("error", truncate(errMsgStr, 256)))
		}
	}

	// 自动审批白名单：单台成功即时写入。
	// 不能等 finalizeJob（全部目标终态后）——客户端装完立即注册，等全部完成再写
	// 白名单会导致先装完的机器注册时白名单尚不存在而挂起 pending。
	// SetKeepTTL 幂等：与 finalizeJob 兜底写入、重试成功重写均兼容
	if success && s.getJobAutoApprove(jobID) == 1 && t.IP != "" {
		if err := s.cache.SetInstallAutoApprove(ctx, t.IP, jobID); err != nil && appLog.Logger != nil {
			appLog.Logger.Warn("set install autoapprove failed (target success)",
				zap.Int64("job_id", jobID), zap.Int64("target_id", t.ID),
				zap.String("ip", t.IP), zap.Error(err))
		}
	}
}

// getJobAutoApprove 读取任务的自动审批标志（map 未命中视为 0）
func (s *BatchInstallService) getJobAutoApprove(jobID int64) int8 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.jobAutoApprove[jobID]
}

// finalizeJob 任务全部目标终态后收尾：终态判定 + 清密码 + 自动审批白名单
func (s *BatchInstallService) finalizeJob(jobID int64) {
	ctx := context.Background()

	job, err := s.installDAO.GetJob(ctx, jobID)
	if err != nil || job == nil {
		if appLog.Logger != nil {
			appLog.Logger.Error("finalize job: job not found", zap.Int64("job_id", jobID), zap.Error(err))
		}
		return
	}

	// 从目标表实时统计（比内存计数更可靠）
	success, failed, active, err := s.installDAO.StatsTargets(ctx, jobID)
	if err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Error("finalize job: stats failed", zap.Int64("job_id", jobID), zap.Error(err))
		}
		return
	}
	if active > 0 {
		// 仍有目标未到终态（如重试中），不做收尾
		return
	}

	// 终态判定
	status := model.InstallJobStatusFailed
	if int(success) == job.Total && job.Total > 0 {
		status = model.InstallJobStatusCompleted
	} else if success > 0 {
		status = model.InstallJobStatusPartial
	}

	job.Success = int(success)
	job.Failed = int(failed)
	job.Status = status
	now := time.Now()
	job.FinishedAt = &now
	if err := s.installDAO.UpdateJob(ctx, job); err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Error("finalize job: update job failed", zap.Int64("job_id", jobID), zap.Error(err))
		}
		return
	}

	// 安全要求：全终态后清除全部密码字段
	if err := s.installDAO.ClearJobPasswords(ctx, jobID); err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Error("finalize job: clear passwords failed", zap.Int64("job_id", jobID), zap.Error(err))
		}
	}

	// 自动审批白名单兜底：成功目标 IP 重写一遍 Redis 白名单（TTL 24h）。
	// 主路径在 finishTarget 单台成功时已即时写入（客户端装完立即注册，等不了全部终态）；
	// 此处兜底覆盖 finishTarget 写入失败的目标。SetKeepTTL：已有 key 重写时保留剩余 TTL，
	// 避免 finalizeJob 再次执行时对全部成功 IP 重置 TTL、导致白名单被过度延长
	if job.AutoApprove == 1 {
		ips, err := s.installDAO.ListSuccessIPsByJob(ctx, jobID)
		if err != nil {
			if appLog.Logger != nil {
				appLog.Logger.Error("finalize job: list success ips failed", zap.Int64("job_id", jobID), zap.Error(err))
			}
		}
		for _, ip := range ips {
			if err := s.cache.SetInstallAutoApprove(ctx, ip, jobID); err != nil {
				if appLog.Logger != nil {
					appLog.Logger.Warn("set install autoapprove failed",
						zap.Int64("job_id", jobID), zap.String("ip", ip), zap.Error(err))
				}
			}
		}
	}

	s.mu.Lock()
	delete(s.serverURLs, jobID)
	delete(s.jobAutoApprove, jobID)
	s.mu.Unlock()

	if appLog.Logger != nil {
		appLog.Logger.Info("batch install job finished",
			zap.Int64("job_id", jobID),
			zap.String("status", status),
			zap.Int64("success", success),
			zap.Int64("failed", failed),
		)
	}
}

// getServerURL 取任务固定的 serverURL（重试时可由 controller 重新提供）
func (s *BatchInstallService) getServerURL(jobID int64) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if u, ok := s.serverURLs[jobID]; ok {
		return u
	}
	return ""
}

// ========== 查询 ==========

// ListJobs 分页查询任务列表
func (s *BatchInstallService) ListJobs(ctx context.Context, page, size int, status string) ([]model.BatchInstallJob, int64, error) {
	return s.installDAO.ListJobs(ctx, page, size, status)
}

// GetJob 查询任务详情
func (s *BatchInstallService) GetJob(ctx context.Context, id int64) (*model.BatchInstallJob, error) {
	job, err := s.installDAO.GetJob(ctx, id)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询安装任务失败", err)
	}
	if job == nil {
		return nil, appErr.NotFound("安装任务不存在")
	}
	return job, nil
}

// GetTargets 分页查询任务目标明细
func (s *BatchInstallService) GetTargets(ctx context.Context, jobID int64, page, size int, status string) ([]model.BatchInstallTarget, int64, error) {
	if _, err := s.GetJob(ctx, jobID); err != nil {
		return nil, 0, err
	}
	return s.installDAO.ListTargets(ctx, jobID, page, size, status)
}

// GetTargetLog 查询单个目标安装日志
func (s *BatchInstallService) GetTargetLog(ctx context.Context, jobID, targetID int64) (*TargetLog, error) {
	t, err := s.installDAO.GetTargetInJob(ctx, jobID, targetID)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询安装目标失败", err)
	}
	if t == nil {
		return nil, appErr.NotFound("安装目标不存在")
	}
	return &TargetLog{
		TargetID: t.ID,
		JobID:    t.JobID,
		Hostname: t.Hostname,
		Status:   t.Status,
		ErrorMsg: t.ErrorMsg,
		Log:      t.InstallLog,
	}, nil
}

// ========== 重试 / 删除 ==========

// RetryTarget 重试失败目标（仅 failed 可重试；密码已被清除则提示需重新导入）
func (s *BatchInstallService) RetryTarget(ctx context.Context, jobID, targetID int64, serverURL string) error {
	job, err := s.GetJob(ctx, jobID)
	if err != nil {
		return err
	}

	t, err := s.installDAO.GetTargetInJob(ctx, jobID, targetID)
	if err != nil {
		return appErr.Wrap(appErr.CodeDBError, "查询安装目标失败", err)
	}
	if t == nil {
		return appErr.NotFound("安装目标不存在")
	}
	if t.Status != model.InstallTargetStatusFailed {
		return appErr.Conflict("仅安装失败的目标可以重试")
	}
	if t.PasswordEnc == "" {
		return appErr.Conflict("该任务密码已自动清除，无法重试，请重新导入创建新的安装任务")
	}

	// serverURL：优先用重试请求时推断的地址，其次用任务内存中的地址
	if serverURL == "" {
		serverURL = s.getServerURL(jobID)
	}
	if serverURL == "" {
		return appErr.InvalidParams("无法确定服务端地址（serverURL）")
	}

	// 置 pending 并重新入队（异步单台执行）
	t.Status = model.InstallTargetStatusPending
	t.ErrorMsg = ""
	if err := s.installDAO.UpdateTarget(ctx, t); err != nil {
		return appErr.Wrap(appErr.CodeDBError, "重置目标状态失败", err)
	}

	s.mu.Lock()
	s.serverURLs[jobID] = serverURL
	s.jobAutoApprove[jobID] = job.AutoApprove
	s.mu.Unlock()

	if appLog.Logger != nil {
		appLog.Logger.Info("install target retry",
			zap.Int64("job_id", jobID), zap.Int64("target_id", targetID),
			zap.String("ip", t.IP), zap.Int64("job_created_by", job.CreatedBy))
	}

	go func() {
		defer func() {
			if r := recover(); r != nil {
				if appLog.Logger != nil {
					appLog.Logger.Error("retry worker panic",
						zap.Int64("job_id", jobID), zap.Int64("target_id", targetID), zap.Any("panic", r))
				}
				s.finishTarget(jobID, t, false, "", fmt.Sprintf("内部错误: %v", r))
				s.finalizeJob(jobID)
			}
		}()
		s.executeTarget(jobID, t)
		s.finalizeJob(jobID)
	}()

	return nil
}

// DeleteJob 删除任务（仅终态可删，物理删除 job + targets）
func (s *BatchInstallService) DeleteJob(ctx context.Context, jobID int64) error {
	job, err := s.GetJob(ctx, jobID)
	if err != nil {
		return err
	}
	switch job.Status {
	case model.InstallJobStatusCompleted, model.InstallJobStatusPartial, model.InstallJobStatusFailed:
		// 终态，可删
	default:
		return appErr.Conflict("仅已完成（completed/partial/failed）的任务可以删除")
	}

	if err := s.installDAO.DeleteJob(ctx, jobID); err != nil {
		return appErr.Wrap(appErr.CodeDBError, "删除安装任务失败", err)
	}

	s.mu.Lock()
	delete(s.serverURLs, jobID)
	s.mu.Unlock()

	if appLog.Logger != nil {
		appLog.Logger.Info("batch install job deleted", zap.Int64("job_id", jobID))
	}
	return nil
}

// ========== 安装命令构造 ==========

// buildLinuxInstallCommand 构造 Linux 安装命令
//   - root 用户直接执行；非 root 用 sudo -S 喂 sudo 密码（sudo 密码为空则用用户密码）
//   - 必须带 set -o pipefail：curl 下载失败时若直接 `curl | bash`，
//     bash 收到空输入会以 0 退出，导致下载失败被误判为安装成功
//
// 注意：返回的命令含密码，仅传给远程执行引擎，绝不写日志
func buildLinuxInstallCommand(serverURL, remoteUser, password, sudoPassword string) string {
	inner := fmt.Sprintf("set -o pipefail; curl -k -fsSL %s/service/download/install.sh | bash", serverURL)
	if remoteUser == "root" {
		return fmt.Sprintf("bash -c %q", inner)
	}
	if sudoPassword == "" {
		sudoPassword = password
	}
	return fmt.Sprintf("echo '%s' | sudo -S -p '' bash -c %q",
		escapeSingleQuotes(sudoPassword), inner)
}

// escapeSingleQuotes shell 单引号转义：' → '\”
func escapeSingleQuotes(s string) string {
	return strings.ReplaceAll(s, "'", `'\''`)
}

// buildWindowsInstallScript 构造 Windows 安装 PowerShell 脚本（兼容 Server 2012，避免 Expand-Archive 依赖 PS5）
func buildWindowsInstallScript(serverURL string) string {
	return fmt.Sprintf(`$ErrorActionPreference='Stop'
$dir='C:\ProgramData\dsms'
New-Item -ItemType Directory -Force -Path "$dir\bin","$dir\config","$dir\logs","$dir\run","$dir\tasks" | Out-Null
[Net.ServicePointManager]::ServerCertificateValidationCallback = { $true }
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$zip = Join-Path $env:TEMP 'dsms-client-win.zip'
$extractDir = Join-Path $env:TEMP 'dsms-win-extract'
if (Test-Path $zip) { Remove-Item -Force $zip }
if (Test-Path $extractDir) { Remove-Item -Recurse -Force $extractDir }
New-Item -ItemType Directory -Force -Path $extractDir | Out-Null
$client = New-Object System.Net.WebClient
$client.DownloadFile('%s/service/download/packages/dsms-client-windows-x86_64.zip', $zip)
if (-not (Test-Path $zip)) { Write-Error 'download failed'; exit 1 }
$shell = New-Object -ComObject Shell.Application
$src = $shell.NameSpace($zip)
$dst = $shell.NameSpace($extractDir)
foreach ($item in $src.Items()) { $dst.CopyHere($item, 0x14) }
Start-Sleep -Seconds 2
if (-not (Test-Path "$dir\bin")) { New-Item -ItemType Directory -Force -Path "$dir\bin" | Out-Null }
Copy-Item -Path (Join-Path $extractDir '*') -Destination $dir -Recurse -Force
Remove-Item -Recurse -Force $extractDir -ErrorAction SilentlyContinue
Remove-Item -Force $zip -ErrorAction SilentlyContinue
$exe = "$dir\bin\dsms_client.exe"
if (-not (Test-Path $exe)) { Write-Error 'dsms_client.exe not found in package'; exit 1 }
& $exe --install --config "$dir\config\config"
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
Write-Output 'DSMS client installed'
`, serverURL)
}

// ========== 工具函数 ==========

// errMsg 提取错误信息
func errMsg(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// truncate 截断字符串到指定长度
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "...(truncated)"
}

// isXLSX 按内容嗅探 xlsx（zip magic PK\x03\x04）
func isXLSX(data []byte) bool {
	return len(data) > 4 && bytes.Equal(data[:4], []byte{0x50, 0x4B, 0x03, 0x04})
}

// utf8BOM UTF-8 字节顺序标记，Excel/记事本保存 UTF-8 CSV 时常带
const utf8BOM = "\xef\xbb\xbf"

// utf8BOMBytes 与 utf8BOM 同源的字节形式，供 bytes.* 使用（避免每处重复转换）
var utf8BOMBytes = []byte(utf8BOM)

// decodeCSVBytes 将导入文件的原始字节统一解码为 UTF-8。
//
// 背景：中文 Windows 的 Excel 保存 CSV 时默认使用 GBK（ANSI/CP936）编码，
// 会把 UTF-8 模板的中文表头转成 GBK 字节序列（如「主机名」→ \xd6\xf7\xbb\xfa\xc3\xfb）。
// 这类字节不是合法 UTF-8，normalizeHeader 处理后无法匹配任何别名，
// 表现为「5 个必需列全部缺失」，而非个别列缺失。
//
// 判定顺序：UTF-8 BOM → 合法 UTF-8 → 按 GB18030 解码（GBK 超集且为国标）。
func decodeCSVBytes(data []byte) []byte {
	// 1) 带 UTF-8 BOM：剥离。注意 BOM 仅作提示，仍须校验剩余字节是否真为 UTF-8——
	//    少数工具会保留 BOM 但内容按 ANSI/GBK 保存
	if bytes.HasPrefix(data, utf8BOMBytes) {
		stripped := bytes.TrimPrefix(data, utf8BOMBytes)
		if utf8.Valid(stripped) {
			return stripped
		}
		data = stripped
		// BOM 与内容编码不一致，继续走下面的 GB18030 分支
	} else if utf8.Valid(data) {
		// 2) 无 BOM 但为合法 UTF-8：直接使用
		// 注意：纯 ASCII 内容在 GBK 与 UTF-8 下字节完全相同，此分支已覆盖
		return data
	}
	// 3) 非合法 UTF-8：判定为 GBK 系，转码为 UTF-8
	decoded, _, err := transform.Bytes(simplifiedchinese.GB18030.NewDecoder(), data)
	if err != nil {
		// 转码失败不中断解析，回退原始字节，交由后续表头校验给出常规错误提示
		if appLog.Logger != nil {
			appLog.Logger.Warn("batch install: csv gbk decode failed, fallback to raw bytes",
				zap.Error(err))
		}
		return data
	}
	return decoded
}

// parseCSVRowsRaw 按原始字节解析 CSV（仅剥离 BOM，不做编码转换）
func parseCSVRowsRaw(data []byte) [][]string {
	data = bytes.TrimPrefix(data, utf8BOMBytes)
	r := csv.NewReader(bytes.NewReader(data))
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	records, err := r.ReadAll()
	if err != nil {
		return nil
	}
	return records
}

// parseCSVRows 解析 CSV（支持 UTF-8 BOM、GBK/GB18030 自动转码、逗号分隔）
func parseCSVRows(data []byte) [][]string {
	// 编码归一化为 UTF-8（含去 BOM）
	return parseCSVRowsRaw(decodeCSVBytes(data))
}

// parseCSVWithFallback 解析 CSV，并在转码导致表头损坏时回退原始字节。
//
// 背景：主体为合法 UTF-8、仅混入少量非法字节的文件（例如用户从 GBK 来源
// 粘贴了一条中文备注），会被 decodeCSVBytes 判定为非 UTF-8 而整文件转码，
// 结果中文表头被二次编码成乱码，整单失败。
// 此类文件回退原始字节解析即可恢复能力：表头识别不受影响，
// 仅非法字节所在的单元格出现乱码（与转码前既有行为一致）。
//
// 仅当「原文件确实非合法 UTF-8」且「转码后表头仍识别失败」时才回退，
// 因此纯 GBK 文件（本次修复的主场景）不受影响，仍一次命中。
func parseCSVWithFallback(data []byte) [][]string {
	records := parseCSVRows(data)
	if len(records) == 0 {
		return records
	}

	raw := data
	if bytes.HasPrefix(raw, utf8BOMBytes) {
		raw = bytes.TrimPrefix(raw, utf8BOMBytes)
	}
	// 原文件本身是合法 UTF-8 时未发生转码，无需回退
	if utf8.Valid(raw) {
		return records
	}

	if _, err := buildColumnMap(records[0]); err == nil {
		return records
	}

	// 转码后表头仍无法识别 → 尝试原始字节
	if rawRecords := parseCSVRowsRaw(data); len(rawRecords) > 0 {
		if _, err := buildColumnMap(rawRecords[0]); err == nil {
			if appLog.Logger != nil {
				appLog.Logger.Info("batch install: csv 转码后表头不可识别，已回退原始字节解析")
			}
			return rawRecords
		}
	}
	return records
}

// parseXLSXRows 解析 XLSX（第一个工作表）
func parseXLSXRows(data []byte) ([][]string, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer f.Close()

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, errors.New("xlsx 无工作表")
	}
	return f.GetRows(sheets[0])
}

// buildColumnMap 构造表头 → 列下标映射（中文/英文两套，大小写不敏感）
func buildColumnMap(header []string) (map[string]int, error) {
	if len(header) == 0 {
		return nil, errors.New("导入文件缺少表头")
	}

	// 规范名 → 可接受的表头（均小写比较）
	aliases := map[string][]string{
		"hostname":      {"主机名", "hostname"},
		"os_type":       {"操作系统", "操作系统类型", "os_type", "os", "系统类型"},
		"ip":            {"ip地址", "ip"},
		"port":          {"远程端口", "端口", "port"},
		"username":      {"远程用户", "用户名", "username", "user"},
		"password":      {"用户密码", "密码", "password", "pwd"},
		"sudo_password": {"sudo密码", "sudo_password", "sudopassword", "sudo"},
	}

	colMap := make(map[string]int)
	seen := make(map[string]bool)
	for idx, col := range header {
		name := normalizeHeader(col)
		if name == "" {
			continue
		}
		for canonical, list := range aliases {
			for _, alias := range list {
				if name == alias && !seen[canonical] {
					colMap[canonical] = idx
					seen[canonical] = true
				}
			}
		}
	}

	// 必需列校验
	required := []string{"hostname", "os_type", "ip", "username", "password"}
	var missing []string
	for _, col := range required {
		if !seen[col] {
			missing = append(missing, col)
		}
	}
	if len(missing) > 0 {
		// 全部必需列都缺失时，几乎不可能是用户真的漏了所有列，
		// 而是编码/格式问题导致表头整体无法识别（如 Excel 保存的 GBK 编码文件）。
		// 此时给可操作的排查指引，而不是抛出一堆英文字段名。
		if len(missing) == len(required) {
			return nil, errors.New("无法识别导入文件的表头，请确认：1) 使用本页「下载模板」按钮获取模板填写；" +
				"2) 若用 Excel 编辑，请另存为「CSV UTF-8（逗号分隔）」格式（Excel 默认保存的 ANSI/GBK 编码会导致中文表头无法识别）；" +
				"3) 表头必须位于第一行")
		}
		return nil, fmt.Errorf("导入文件缺少必需列: %s", strings.Join(missing, ", "))
	}
	return colMap, nil
}

// normalizeHeader 表头规范化：去空白、全角空格、统一小写
func normalizeHeader(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "\u3000", "")
	s = strings.ReplaceAll(s, "\t", "")
	return strings.ToLower(s)
}

// isBlankRow 判断整行是否为空
func isBlankRow(record []string) bool {
	for _, cell := range record {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}
