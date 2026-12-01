package middleware

import (
	"context"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"dsms-server/internal/dao/mysql"
	"dsms-server/internal/model"
	appLog "dsms-server/internal/pkg/logger"
)

// auditBodyLimit 请求体摘要最大捕获字节数
const auditBodyLimit = 4096

// bodyTeeReader 透明捕获流经的前 max 字节供审计记录摘要。
// 处理器仍从原始流读取完整数据——中间件绝不消费/截断请求体。
type bodyTeeReader struct {
	r    io.Reader
	head []byte
	max  int
}

func (t *bodyTeeReader) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if n > 0 && len(t.head) < t.max {
		take := n
		if remain := t.max - len(t.head); take > remain {
			take = remain
		}
		t.head = append(t.head, p[:take]...)
	}
	return n, err
}

// auditMeta 手动覆盖审计元数据
type auditMeta struct {
	action     string
	targetType string
	targetID   string
	targetName string
}

const auditMetaContextKey = "dsms_audit_meta"

// SetAuditMeta 在控制器内手动指定审计元数据（覆盖自动推断）。
// 例如绑定操作：SetAuditMeta(c, "BIND task", "task", taskID, taskName)
func SetAuditMeta(c *gin.Context, action, targetType, targetID, targetName string) {
	c.Set(auditMetaContextKey, &auditMeta{
		action:     action,
		targetType: targetType,
		targetID:   targetID,
		targetName: targetName,
	})
}

// Audit 审计中间件：自动记录写操作（POST/PUT/PATCH/DELETE）到 audit_logs。
// 必须挂在 JWTAuth 之后；异步落库，失败不影响主流程。
// 敏感字段（password 等）在落库前脱敏。
func Audit(auditDAO *mysql.AuditDAO) gin.HandlerFunc {
	return func(c *gin.Context) {
		method := c.Request.Method
		if method != "POST" && method != "PUT" && method != "PATCH" && method != "DELETE" {
			c.Next()
			return
		}

		// multipart 上传（二进制包等）不读取 body，避免破坏流
		ct := c.Request.Header.Get("Content-Type")
		isMultipart := strings.HasPrefix(ct, "multipart/form-data")

		var detail string
		var tee *bodyTeeReader
		if !isMultipart && c.Request.Body != nil {
			tee = &bodyTeeReader{r: c.Request.Body, max: auditBodyLimit}
			c.Request.Body = io.NopCloser(tee)
		}

		start := time.Now()
		c.Next()

		// c.Next() 后处理器已消费 body，此时摘录 tee 捕获的前缀（含脱敏）
		if tee != nil {
			detail = maskSensitive(string(tee.head))
			if len(detail) > 512 {
				detail = detail[:512] + "..."
			}
		}

		entry := buildAuditEntry(c, method, detail, time.Since(start))
		if entry == nil {
			return
		}
		// 异步落库，避免审计写入拖慢业务请求
		go func(log *model.AuditLog) {
			if err := auditDAO.Create(context.Background(), log); err != nil {
				if appLog.Logger != nil {
					appLog.Logger.Warn("write audit log failed",
						zap.String("action", log.Action), zap.Error(err))
				}
			}
		}(entry)
	}
}

// buildAuditEntry 组装审计记录（仅审计 /admin 管理端操作）
func buildAuditEntry(c *gin.Context, method, detail string, dur time.Duration) *model.AuditLog {
	path := c.Request.URL.Path
	if !strings.HasPrefix(path, "/api/v1/admin/") {
		return nil
	}

	log := &model.AuditLog{
		Action:    method + " " + simplifyPath(path),
		Detail:    &detail,
		SourceIP:  strPtr(clientIP(c)),
		UserAgent: strPtr(c.Request.UserAgent()),
		CreatedAt: time.Now(),
	}

	if rid, ok := c.Get("RequestID"); ok {
		if s, ok := rid.(string); ok && s != "" {
			log.RequestID = &s
		}
	}
	if uid := GetUserID(c); uid > 0 {
		id := int64(uid)
		log.UserID = &id
	}
	if uname := GetUsername(c); uname != "" {
		log.Username = &uname
	}

	// 手动覆盖（控制器可精确指定）
	if v, exists := c.Get(auditMetaContextKey); exists {
		if meta, ok := v.(*auditMeta); ok {
			if meta.action != "" {
				log.Action = meta.action
			}
			if meta.targetType != "" {
				log.TargetType = &meta.targetType
			}
			if meta.targetID != "" {
				log.TargetID = &meta.targetID
			}
			if meta.targetName != "" {
				log.TargetName = &meta.targetName
			}
		}
	}

	// 自动推断 target_type / target_id
	if log.TargetType == nil {
		if t := inferTargetType(path); t != "" {
			log.TargetType = &t
		}
	}
	if log.TargetID == nil {
		if id := inferTargetID(path); id != "" {
			log.TargetID = &id
		}
	}

	return log
}

// simplifyPath /api/v1/admin/servers/groups/create → servers/groups/create
func simplifyPath(path string) string {
	p := strings.TrimPrefix(path, "/api/v1/admin/")
	if p == "" {
		p = strings.TrimPrefix(path, "/api/v1/")
	}
	return p
}

func inferTargetType(path string) string {
	p := strings.TrimPrefix(path, "/api/v1/admin/")
	parts := strings.Split(p, "/")
	if len(parts) > 0 && parts[0] != "" {
		return parts[0]
	}
	return ""
}

// inferTargetID 从路径最后一段提取目标 ID（动作词不算）
func inferTargetID(path string) string {
	p := strings.TrimPrefix(path, "/api/v1/admin/")
	parts := strings.Split(p, "/")
	if len(parts) < 2 {
		return ""
	}
	id := parts[len(parts)-1]
	switch id {
	case "", "create", "list", "upload", "bind", "unbind",
		"approve", "reject", "revoke", "ack", "login", "logout":
		return ""
	}
	return id
}

var sensitiveRegexp = regexp.MustCompile(`"(password|password_hash|old_password|new_password|sudo_password|token)"\s*:\s*"[^"]*"`)

// sensitiveTailRegexp 处理被 4096 字节截断、丢失闭引号的密码值尾部
var sensitiveTailRegexp = regexp.MustCompile(`"(password|password_hash|old_password|new_password|sudo_password|token)"\s*:\s*"[^"]*$`)

// maskSensitive 对 JSON 请求体中的密码/令牌字段脱敏
func maskSensitive(s string) string {
	if s == "" {
		return ""
	}
	masked := sensitiveRegexp.ReplaceAllString(s, `"$1":"***"`)
	return sensitiveTailRegexp.ReplaceAllString(masked, `"$1":"***`)
}

func clientIP(c *gin.Context) string {
	if xff := c.GetHeader("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	if xrip := c.GetHeader("X-Real-IP"); xrip != "" {
		return xrip
	}
	return c.ClientIP()
}

func strPtr(s string) *string {
	return &s
}
