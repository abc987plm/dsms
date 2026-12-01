package service

import (
	"context"
	"time"

	"dsms-server/internal/dao/mysql"
	"dsms-server/internal/model"
)

// AuditService 审计日志服务
type AuditService struct {
	auditDAO *mysql.AuditDAO
}

func NewAuditService(auditDAO *mysql.AuditDAO) *AuditService {
	return &AuditService{auditDAO: auditDAO}
}

// AuditLogQuery 审计日志查询参数
type AuditLogQuery struct {
	Action     string
	TargetType string
	Username   string
	StartTime  *time.Time
	EndTime    *time.Time
}

// ListLogs 分页查询审计日志
func (s *AuditService) ListLogs(ctx context.Context, page, size int, q AuditLogQuery) ([]model.AuditLog, int64, error) {
	return s.auditDAO.List(ctx, page, size, mysql.AuditQuery{
		Action:     q.Action,
		TargetType: q.TargetType,
		Username:   q.Username,
		StartTime:  q.StartTime,
		EndTime:    q.EndTime,
	})
}

// CleanBefore 清理指定时间之前的审计日志
func (s *AuditService) CleanBefore(ctx context.Context, before time.Time) (int64, error) {
	return s.auditDAO.CleanBefore(ctx, before)
}
