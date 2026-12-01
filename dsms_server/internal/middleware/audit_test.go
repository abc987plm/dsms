package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestAuditMiddlewarePreservesLargeBody 复现批量安装 315 行请求体超过 4096 字节被
// 审计中间件截断的 bug（原实现 LimitReader 只还原前 4096 字节导致 unexpected EOF）
func TestAuditMiddlewarePreservesLargeBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Audit(nil)) // 非 /admin 路径不触发审计落库
	r.POST("/test", func(c *gin.Context) {
		var req struct {
			Rows []string `json:"rows"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"count": len(req.Rows)})
	})

	var payload bytes.Buffer
	payload.WriteString(`{"rows":[`)
	for i := 0; i < 200; i++ {
		if i > 0 {
			payload.WriteString(",")
		}
		payload.WriteString(`"row-` + strings.Repeat("x", 40) + `"`)
	}
	payload.WriteString(`]}`)
	if payload.Len() <= auditBodyLimit {
		t.Fatalf("test payload too small: %d bytes, need > %d", payload.Len(), auditBodyLimit)
	}

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/test", &payload)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var resp struct {
		Count int `json:"count"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.Count != 200 {
		t.Fatalf("handler received truncated body: got %d rows, want 200", resp.Count)
	}
}

func TestBodyTeeReader(t *testing.T) {
	src := bytes.Repeat([]byte("abcdef"), 1000) // 6000 字节
	tee := &bodyTeeReader{r: bytes.NewReader(src), max: auditBodyLimit}

	out, err := io.ReadAll(tee)
	if err != nil {
		t.Fatalf("read all: %v", err)
	}
	if !bytes.Equal(out, src) {
		t.Fatal("tee altered the underlying stream")
	}
	if len(tee.head) != auditBodyLimit {
		t.Fatalf("head len = %d, want %d", len(tee.head), auditBodyLimit)
	}
	if !bytes.Equal(tee.head, src[:auditBodyLimit]) {
		t.Fatal("head prefix mismatch")
	}
}

func TestMaskSensitive(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "closed value",
			in:   `{"password":"secret","user":"admin"}`,
			want: `{"password":"***","user":"admin"}`,
		},
		{
			name: "sudo password",
			in:   `{"sudo_password":"s3cret"}`,
			want: `{"sudo_password":"***"}`,
		},
		{
			name: "truncated tail without closing quote",
			in:   `{"password":"abc123`,
			want: `{"password":"***`,
		},
		{
			name: "non-sensitive fields untouched",
			in:   `{"hostname":"srv-1","ip":"10.2.228.1"}`,
			want: `{"hostname":"srv-1","ip":"10.2.228.1"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := maskSensitive(tc.in); got != tc.want {
				t.Fatalf("maskSensitive(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
