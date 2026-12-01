// Package client HTTP 客户端（TLS、请求头注入、超时）
package client

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"dsms_worker/internal/config"
	appErr "dsms_worker/pkg/errors"

	"go.uber.org/zap"
)

const (
	requestTimeout = 10 * time.Second
	userAgentFmt   = "dsms-client/%s"
)

// HttpClient DSMS 服务端 HTTP 客户端
type HttpClient struct {
	baseURL  string
	cfg      *config.Config
	client   *http.Client
	logger   *zap.Logger
}

func NewHttpClient(cfg *config.Config, logger *zap.Logger) (*HttpClient, error) {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}

	// 自定义 CA
	if cfg.Server.CACert != "" {
		pem, err := os.ReadFile(cfg.Server.CACert)
		if err != nil {
			return nil, fmt.Errorf("read ca_cert: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("invalid ca_cert pem")
		}
		tlsCfg.RootCAs = pool
	}
	// 内网自签跳过校验（可配置）
	if cfg.Server.Insecure {
		tlsCfg.InsecureSkipVerify = true // #nosec G402 -- 内网部署可配置
	}

	hc := &http.Client{
		Timeout: requestTimeout,
		Transport: &http.Transport{
			TLSClientConfig:   tlsCfg,
			MaxIdleConns:      10,
			IdleConnTimeout:   60 * time.Second,
			DisableKeepAlives: false,
		},
	}

	return &HttpClient{
		baseURL: strings.TrimRight(cfg.Server.Host, "/") + cfg.Server.APIBase,
		cfg:     cfg,
		client:  hc,
		logger:  logger,
	}, nil
}

// Get 发起 GET，自动注入 X-Server-ID
func (h *HttpClient) Get(path string, query map[string]string) (*http.Response, error) {
	url := h.baseURL + path
	if len(query) > 0 {
		sep := "?"
		for k, v := range query {
			url += sep + k + "=" + urlEncode(v)
			sep = "&"
		}
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	h.inject(req)
	return h.do(req)
}

// Post JSON POST，自动注入 X-Server-ID
func (h *HttpClient) Post(path string, body interface{}) (*http.Response, error) {
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequest(http.MethodPost, h.baseURL+path, &buf)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	h.inject(req)
	return h.do(req)
}

func (h *HttpClient) inject(req *http.Request) {
	req.Header.Set("User-Agent", fmt.Sprintf(userAgentFmt, h.cfg.Snapshot().Client.ClientVersion))
	if sid := h.cfg.ServerID(); sid != "" {
		req.Header.Set("X-Server-ID", sid)
	}
}

func (h *HttpClient) do(req *http.Request) (*http.Response, error) {
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	// 统一错误映射：401/403 吊销
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		resp.Body.Close()
		return nil, appErr.New(appErr.HTTPErrUnauthorized, fmt.Sprintf("auth failed (%d): %s", resp.StatusCode, truncate(string(body), 200)))
	}
	return resp, nil
}

// DecodeJSON 解析响应 JSON 到 v
func DecodeJSON(resp *http.Response, v interface{}) error {
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// Envelope 服务端统一响应包装 {code, message, data}
type Envelope struct {
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// DecodeEnvelope 解析服务端统一包装并反序列化 data 到 v（v 为 nil 时仅校验 code）
func DecodeEnvelope(resp *http.Response, v interface{}) error {
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	var env Envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return err
	}
	if env.Code != "SUCCESS" {
		return appErr.New(appErr.HTTPErrForbidden, fmt.Sprintf("api %s: %s", env.Code, env.Message))
	}
	if v == nil || len(env.Data) == 0 {
		return nil
	}
	return json.Unmarshal(env.Data, v)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func urlEncode(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "&", "%26"), "=", "%3D")
}
