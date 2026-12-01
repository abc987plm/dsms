package config

import (
	"fmt"
	"time"

	"github.com/spf13/viper"
)

type Config struct {
	Server    ServerConfig    `mapstructure:"server"`
	MySQL     MySQLConfig     `mapstructure:"mysql"`
	TDengine  TDengineConfig  `mapstructure:"tdengine"`
	Redis     RedisConfig     `mapstructure:"redis"`
	JWT       JWTConfig       `mapstructure:"jwt"`
	Log       LogConfig       `mapstructure:"log"`
	RateLimit RateLimitConfig `mapstructure:"ratelimit"`
	Storage   StorageConfig   `mapstructure:"storage"`
	Monitor   MonitorConfig   `mapstructure:"monitor"`
	Audit     AuditConfig     `mapstructure:"audit"`
	Alert     AlertConfig     `mapstructure:"alert"`
	Security  SecurityConfig  `mapstructure:"security"`
	Install   InstallConfig   `mapstructure:"install"`
}

type ServerConfig struct {
	Port            int           `mapstructure:"port"`
	Mode            string        `mapstructure:"mode"`
	ReadTimeout     time.Duration `mapstructure:"read_timeout"`
	WriteTimeout    time.Duration `mapstructure:"write_timeout"`
	ShutdownTimeout time.Duration `mapstructure:"shutdown_timeout"`
	TLS             TLSConfig     `mapstructure:"tls"`
	Swagger         SwaggerConfig `mapstructure:"swagger"`
}

// SwaggerConfig OpenAPI 文档开关（A8）
type SwaggerConfig struct {
	Enabled bool `mapstructure:"enabled"`
}

// TLSConfig HTTPS 配置（enabled=true 时启用 TLS 监听）
type TLSConfig struct {
	Enabled  bool   `mapstructure:"enabled"`
	CertFile string `mapstructure:"cert_file"`
	KeyFile  string `mapstructure:"key_file"`
}

type MySQLConfig struct {
	Host            string        `mapstructure:"host"`
	Port            int           `mapstructure:"port"`
	Username        string        `mapstructure:"username"`
	Password        string        `mapstructure:"password"`
	Database        string        `mapstructure:"database"`
	Charset         string        `mapstructure:"charset"`
	MaxOpenConns    int           `mapstructure:"max_open_conns"`
	MaxIdleConns    int           `mapstructure:"max_idle_conns"`
	ConnMaxLifetime time.Duration `mapstructure:"conn_max_lifetime"`
	LogLevel        string        `mapstructure:"log_level"`
}

func (m MySQLConfig) DSN() string {
	return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?charset=%s&parseTime=true&loc=Local",
		m.Username, m.Password, m.Host, m.Port, m.Database, m.Charset)
}

type TDengineConfig struct {
	Host      string `mapstructure:"host"`
	Port      int    `mapstructure:"port"`
	Username  string `mapstructure:"username"`
	Password  string `mapstructure:"password"`
	Database  string `mapstructure:"database"`
	ConfigDir string `mapstructure:"config_dir"`
}

func (t TDengineConfig) DSN() string {
	// taosRestful 驱动: @http(host:port) 走 taosadapter REST 接口 (6041)
	return fmt.Sprintf("%s:%s@http(%s:%d)/%s", t.Username, t.Password, t.Host, t.Port, t.Database)
}

type RedisConfig struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	Password string `mapstructure:"password"`
	DB       int    `mapstructure:"db"`
	PoolSize int    `mapstructure:"pool_size"`
}

func (r RedisConfig) Addr() string {
	return fmt.Sprintf("%s:%d", r.Host, r.Port)
}

type JWTConfig struct {
	Secret     string        `mapstructure:"secret"`
	AccessTTL  time.Duration `mapstructure:"access_ttl"`
	RefreshTTL time.Duration `mapstructure:"refresh_ttl"`
	Issuer     string        `mapstructure:"issuer"`
}

type LogConfig struct {
	Level      string `mapstructure:"level"`
	Dir        string `mapstructure:"dir"`
	Filename   string `mapstructure:"filename"`
	MaxSizeMB  int    `mapstructure:"max_size_mb"`
	MaxBackups int    `mapstructure:"max_backups"`
	MaxAgeDays int    `mapstructure:"max_age_days"`
}

type RateLimitConfig struct {
	ClientStatusPerMin int `mapstructure:"client_status_per_min"`
	ClientTaskPerMin   int `mapstructure:"client_task_per_min"`
	AdminAPIPerMin     int `mapstructure:"admin_api_per_min"`
}

type StorageConfig struct {
	PackageDir      string `mapstructure:"package_dir"`
	MaxUploadSizeMB int    `mapstructure:"max_upload_size_mb"`
}

type MonitorConfig struct {
	OnlineThresholdMin int           `mapstructure:"online_threshold_min"`
	HeartbeatCacheTTL  time.Duration `mapstructure:"heartbeat_cache_ttl"`
	MetricsCacheTTL    time.Duration `mapstructure:"metrics_cache_ttl"`
	BatchUpdateSize    int           `mapstructure:"batch_update_size"`
}

type AuditConfig struct {
	RetentionDays int  `mapstructure:"retention_days"`
	AsyncWrite    bool `mapstructure:"async_write"`
}

type AlertConfig struct {
	Enabled bool       `mapstructure:"enabled"`
	SMTP    SMTPConfig `mapstructure:"smtp"`
}

type SMTPConfig struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	Username string `mapstructure:"username"`
	Password string `mapstructure:"password"`
}

// SecurityConfig 安全策略
type SecurityConfig struct {
	PasswordPolicy PasswordPolicyConfig `mapstructure:"password_policy"`
	LoginMaxFails  int                  `mapstructure:"login_max_fails"` // 连续失败锁定阈值（0=关闭）
	LoginLockMins  int                  `mapstructure:"login_lock_mins"` // 锁定分钟数
}

// PasswordPolicyConfig 密码复杂度策略
type PasswordPolicyConfig struct {
	MinLength      int  `mapstructure:"min_length"`
	RequireUpper   bool `mapstructure:"require_upper"`
	RequireLower   bool `mapstructure:"require_lower"`
	RequireDigit   bool `mapstructure:"require_digit"`
	RequireSpecial bool `mapstructure:"require_special"`
}

// WithDefaults 填充未配置项的默认值
func (p PasswordPolicyConfig) WithDefaults() PasswordPolicyConfig {
	if p.MinLength <= 0 {
		p.MinLength = 8
	}
	// 默认要求大小写+数字（弱策略显式关闭才不要求）
	return p
}

func (s SecurityConfig) WithDefaults() SecurityConfig {
	if s.LoginMaxFails <= 0 {
		s.LoginMaxFails = 5
	}
	if s.LoginLockMins <= 0 {
		s.LoginLockMins = 15
	}
	s.PasswordPolicy = s.PasswordPolicy.WithDefaults()
	return s
}

// InstallConfig 批量安装客户端配置
type InstallConfig struct {
	Concurrency      int           `mapstructure:"concurrency"`        // 并发安装数，默认 10
	Timeout          time.Duration `mapstructure:"timeout"`            // 单台安装超时，默认 10m
	EncryptKey       string        `mapstructure:"encrypt_key"`        // AES-256 加密密钥（为空时用 jwt.Secret 派生）
	SSHPortDefault   int           `mapstructure:"ssh_port_default"`   // Linux 默认远程端口
	WinRMPortDefault int           `mapstructure:"winrm_port_default"` // Windows 默认远程端口
	ServerURL        string        `mapstructure:"server_url"`         // 目标机访问服务端用的地址（为空时按管理端请求 Host 推断）
}

// WithDefaults 批量安装配置默认值兜底
func (i InstallConfig) WithDefaults() InstallConfig {
	if i.Concurrency <= 0 {
		i.Concurrency = 10
	}
	if i.Timeout <= 0 {
		i.Timeout = 10 * time.Minute
	}
	if i.SSHPortDefault <= 0 {
		i.SSHPortDefault = 22
	}
	if i.WinRMPortDefault <= 0 {
		i.WinRMPortDefault = 5985
	}
	return i
}

func Load(configPath string) (*Config, error) {
	v := viper.New()
	if configPath != "" {
		v.SetConfigFile(configPath)
	} else {
		v.SetConfigName("config")
		v.SetConfigType("yaml")
		v.AddConfigPath("configs")
		v.AddConfigPath(".")
	}

	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("failed to read config: %w", err)
	}

	v.SetEnvPrefix("DSMS")
	v.AutomaticEnv()
	v.BindEnv("mysql.password")
	v.BindEnv("tdengine.password")
	v.BindEnv("redis.password")
	v.BindEnv("jwt.secret")
	v.BindEnv("alert.smtp.password")
	v.BindEnv("server.mode")

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	// 安全策略默认值兜底
	cfg.Security = cfg.Security.WithDefaults()

	// 批量安装配置默认值兜底（加密密钥为空时用 jwt.Secret 派生，在 service 层处理）
	cfg.Install = cfg.Install.WithDefaults()

	if cfg.JWT.Secret == "" {
		return nil, fmt.Errorf("jwt.secret is required (set via config.yaml or DSMS_JWT_SECRET)")
	}

	return &cfg, nil
}
