// Package logger 基于 zap + lumberjack 的日志模块，含敏感信息脱敏（F8.4）
package logger

import (
	"os"
	"strings"
	"sync"

	"dsms_worker/internal/config"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
)

var (
	mu      sync.RWMutex
	secrets = make([]string, 0, 4)
	global  *zap.Logger
)

// RegisterSecrets 注册需要脱敏的敏感值（ServerID/RegisterID 等）
func RegisterSecrets(vals ...string) {
	mu.Lock()
	defer mu.Unlock()
	for _, v := range vals {
		if v != "" && len(v) >= 6 {
			secrets = append(secrets, v)
		}
	}
}

// Redact 将文本中的敏感值替换为 ***（供模块自打日志时使用）
func Redact(s string) string {
	mu.RLock()
	defer mu.RUnlock()
	for _, sec := range secrets {
		if sec != "" {
			s = strings.ReplaceAll(s, sec, "***")
		}
	}
	return s
}

// Init 初始化全局 logger。
// 输出到文件（轮转）+ stderr；对敏感字段脱敏。返回清理函数。
func Init(cfg *config.LogConfig) (*zap.Logger, func(), error) {
	if cfg == nil {
		cfg = &config.LogConfig{Level: "info"}
	}

	level := parseLevel(cfg.Level)

	// 文件轮转 writer
	lj := &lumberjack.Logger{
		Filename:   cfg.Dir + "/dsms_worker.log",
		MaxSize:    cfg.MaxSizeMB, // MB
		MaxBackups: cfg.MaxFiles,
		MaxAge:     cfg.RetentionDays,
		Compress:   true,
	}
	fileWS := zapcore.AddSync(lj)
	consoleWS := zapcore.AddSync(os.Stderr)

	encCfg := zapcore.EncoderConfig{
		TimeKey:        "ts",
		LevelKey:       "level",
		NameKey:        "logger",
		CallerKey:      "caller",
		FunctionKey:    zapcore.OmitKey,
		MessageKey:     "msg",
		StacktraceKey:  "stack",
		LineEnding:     zapcore.DefaultLineEnding,
		EncodeLevel:    zapcore.CapitalLevelEncoder,
		EncodeTime:     zapcore.ISO8601TimeEncoder,
		EncodeDuration: zapcore.MillisDurationEncoder,
		EncodeCaller:   zapcore.ShortCallerEncoder,
	}

	fileCore := zapcore.NewCore(
		zapcore.NewJSONEncoder(encCfg),
		fileWS,
		zap.LevelEnablerFunc(func(l zapcore.Level) bool { return l >= level }),
	)
	consoleCore := zapcore.NewCore(
		zapcore.NewConsoleEncoder(encCfg),
		consoleWS,
		zap.LevelEnablerFunc(func(l zapcore.Level) bool { return l >= zapcore.InfoLevel }),
	)

	// 脱敏 core 包装
	redact := &redactCore{zapcore.NewTee(fileCore, consoleCore)}

	global = zap.New(redact, zap.AddCaller(), zap.AddCallerSkip(1))

	return global, func() { _ = lj.Close() }, nil
}

// L 返回全局 logger；未初始化时返回无输出 logger
func L() *zap.Logger {
	if global != nil {
		return global
	}
	return zap.NewNop()
}

// S 返回全局 SugaredLogger
func S() *zap.SugaredLogger {
	return L().Sugar()
}

func parseLevel(s string) zapcore.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return zapcore.DebugLevel
	case "warn", "warning":
		return zapcore.WarnLevel
	case "error":
		return zapcore.ErrorLevel
	case "fatal":
		return zapcore.FatalLevel
	default:
		return zapcore.InfoLevel
	}
}

// redactCore 包装 zapcore.Core，在写出前对 message 与字符串字段脱敏
type redactCore struct {
	zapcore.Core
}

func (c *redactCore) Write(ent zapcore.Entry, fields []zapcore.Field) error {
	ent.Message = Redact(ent.Message)
	for i := range fields {
		f := &fields[i]
		if f.Type == zapcore.StringType {
			f.String = Redact(f.String)
		}
	}
	return c.Core.Write(ent, fields)
}

func (c *redactCore) Check(ent zapcore.Entry, ce *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if c.Core.Enabled(ent.Level) {
		return ce.AddCore(ent, c)
	}
	return ce
}

func (c *redactCore) With(fields []zapcore.Field) zapcore.Core {
	return &redactCore{c.Core.With(fields)}
}
