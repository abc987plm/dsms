package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"dsms-server/internal/model"
)

// RedisCache Redis 缓存操作
type RedisCache struct {
	rdb *redis.Client
}

func NewRedisCache(rdb *redis.Client) *RedisCache {
	return &RedisCache{rdb: rdb}
}

// ========== 服务器在线状态 ==========

const (
	keyServerStatus   = "dsms:server:status:"       // + server_id
	keyServerOnline   = "dsms:server:online"        // SET of online server_ids
	keyServerTask     = "dsms:server:task:"         // + server_id -> task_id
	keyJWTBlacklist   = "dsms:jwt:blacklist:"       // + jti
	keyRateLimit      = "dsms:ratelimit:"           // + key
	keyServerIDValid  = "dsms:server:valid:"        // + server_id -> "1"
	keyLoginFail      = "dsms:login:fail:"          // + username -> fail count
	keyLock           = "dsms:lock:"                // + key -> "1" (distributed lock via SETNX)
	keyInstallApprove = "dsms:install:autoapprove:" // + ip -> job_id（安装成功自动审批白名单，TTL 24h）
)

// InstallAutoApproveTTL 自动审批白名单有效期
const InstallAutoApproveTTL = 24 * time.Hour

// ServerStatus TTL = 2 小时（让 Redis key 存活更长，在线判定由时间差逻辑负责）
const defaultStatusTTL = 2 * time.Hour

// SetServerStatus 设置服务器在线状态
func (c *RedisCache) SetServerStatus(ctx context.Context, status *model.ServerStatusRedis) error {
	data, err := json.Marshal(status)
	if err != nil {
		return err
	}
	key := keyServerStatus + status.ServerID
	pipe := c.rdb.TxPipeline()
	pipe.Set(ctx, key, data, defaultStatusTTL)
	pipe.SAdd(ctx, keyServerOnline, status.ServerID)
	_, err = pipe.Exec(ctx)
	return err
}

// GetServerStatus 获取服务器在线状态
func (c *RedisCache) GetServerStatus(ctx context.Context, serverID string) (*model.ServerStatusRedis, error) {
	data, err := c.rdb.Get(ctx, keyServerStatus+serverID).Bytes()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s model.ServerStatusRedis
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// GetOnlineServers 获取所有在线服务器 ID
func (c *RedisCache) GetOnlineServers(ctx context.Context) ([]string, error) {
	return c.rdb.SMembers(ctx, keyServerOnline).Result()
}

// IsServerOnline 检查服务器是否在线
func (c *RedisCache) IsServerOnline(ctx context.Context, serverID string) (bool, error) {
	n, err := c.rdb.SIsMember(ctx, keyServerOnline, serverID).Result()
	return n, err
}

// SetServerOffline 设置服务器离线
func (c *RedisCache) SetServerOffline(ctx context.Context, serverID string) error {
	pipe := c.rdb.TxPipeline()
	pipe.Del(ctx, keyServerStatus+serverID)
	pipe.SRem(ctx, keyServerOnline, serverID)
	pipe.Del(ctx, keyServerTask+serverID)
	_, err := pipe.Exec(ctx)
	return err
}

// GetOnlineCount 获取在线服务器数量
func (c *RedisCache) GetOnlineCount(ctx context.Context) (int64, error) {
	return c.rdb.SCard(ctx, keyServerOnline).Result()
}

// ========== 服务器任务绑定 ==========

// SetServerTask 设置服务器当前运行的任务
func (c *RedisCache) SetServerTask(ctx context.Context, serverID, taskID string) error {
	return c.rdb.Set(ctx, keyServerTask+serverID, taskID, 0).Err()
}

// GetServerTask 获取服务器当前运行的任务
func (c *RedisCache) GetServerTask(ctx context.Context, serverID string) (string, error) {
	val, err := c.rdb.Get(ctx, keyServerTask+serverID).Result()
	if err == redis.Nil {
		return "", nil
	}
	return val, err
}

// DelServerTask 清除服务器任务
func (c *RedisCache) DelServerTask(ctx context.Context, serverID string) error {
	return c.rdb.Del(ctx, keyServerTask+serverID).Err()
}

// ========== ServerID 校验 ==========

// SetServerIDValid 标记 ServerID 为已认证（长期有效）
func (c *RedisCache) SetServerIDValid(ctx context.Context, serverID string) error {
	return c.rdb.Set(ctx, keyServerIDValid+serverID, "1", 0).Err() // 不过期，重启后仍有效
}

// IsServerIDValid 检查 ServerID 是否已认证
func (c *RedisCache) IsServerIDValid(ctx context.Context, serverID string) (bool, error) {
	n, err := c.rdb.Exists(ctx, keyServerIDValid+serverID).Result()
	return n > 0, err
}

// RevokeServerID 吊销 ServerID 认证
func (c *RedisCache) RevokeServerID(ctx context.Context, serverID string) error {
	pipe := c.rdb.TxPipeline()
	pipe.Del(ctx, keyServerIDValid+serverID)
	pipe.SRem(ctx, keyServerOnline, serverID)
	pipe.Del(ctx, keyServerStatus+serverID)
	pipe.Del(ctx, keyServerTask+serverID)
	_, err := pipe.Exec(ctx)
	return err
}

// ========== JWT 黑名单 ==========

// BlacklistJWT 将 JWT 加入黑名单（TTL = token 剩余有效期）
func (c *RedisCache) BlacklistJWT(ctx context.Context, jti string, ttl time.Duration) error {
	return c.rdb.Set(ctx, keyJWTBlacklist+jti, "1", ttl).Err()
}

// IsJWTBlacklisted 检查 JWT 是否在黑名单中
func (c *RedisCache) IsJWTBlacklisted(ctx context.Context, jti string) (bool, error) {
	n, err := c.rdb.Exists(ctx, keyJWTBlacklist+jti).Result()
	return n > 0, err
}

// ========== 限流 ==========

// CheckRateLimit 检查限流（返回是否允许）
func (c *RedisCache) CheckRateLimit(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	fullKey := keyRateLimit + key
	count, err := c.rdb.Incr(ctx, fullKey).Result()
	if err != nil {
		return false, err
	}
	if count == 1 {
		c.rdb.Expire(ctx, fullKey, window)
	}
	return count <= int64(limit), nil
}

// ========== 登录防爆破 ==========

// IncrLoginFail 记录一次登录失败，返回累计失败次数
func (c *RedisCache) IncrLoginFail(ctx context.Context, username string, ttl time.Duration) (int64, error) {
	key := keyLoginFail + username
	n, err := c.rdb.Incr(ctx, key).Result()
	if err != nil {
		return 0, err
	}
	if n == 1 {
		c.rdb.Expire(ctx, key, ttl)
	}
	return n, nil
}

// GetLoginFail 获取当前登录失败次数
func (c *RedisCache) GetLoginFail(ctx context.Context, username string) (int64, error) {
	n, err := c.rdb.Get(ctx, keyLoginFail+username).Int64()
	if err == redis.Nil {
		return 0, nil
	}
	return n, err
}

// ResetLoginFail 登录成功后清除失败计数
func (c *RedisCache) ResetLoginFail(ctx context.Context, username string) error {
	return c.rdb.Del(ctx, keyLoginFail+username).Err()
}

// ========== 分布式锁 ==========

// TryLock 尝试获取分布式锁（基于 SETNX），返回是否获取成功
func (c *RedisCache) TryLock(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	ok, err := c.rdb.SetNX(ctx, keyLock+key, "1", ttl).Result()
	return ok, err
}

// Unlock 释放分布式锁
func (c *RedisCache) Unlock(ctx context.Context, key string) error {
	return c.rdb.Del(ctx, keyLock+key).Err()
}

// ========== 批量状态 ==========

// GetAllServerStatus 获取所有在线服务器的状态（用于大屏）
func (c *RedisCache) GetAllServerStatus(ctx context.Context) ([]*model.ServerStatusRedis, error) {
	serverIDs, err := c.GetOnlineServers(ctx)
	if err != nil {
		return nil, err
	}
	if len(serverIDs) == 0 {
		return []*model.ServerStatusRedis{}, nil
	}

	keys := make([]string, len(serverIDs))
	for i, id := range serverIDs {
		keys[i] = keyServerStatus + id
	}

	results, err := c.rdb.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}

	var statuses []*model.ServerStatusRedis
	for _, r := range results {
		if r == nil {
			continue
		}
		str, ok := r.(string)
		if !ok {
			continue
		}
		var s model.ServerStatusRedis
		if err := json.Unmarshal([]byte(str), &s); err == nil {
			statuses = append(statuses, &s)
		}
	}
	return statuses, nil
}

// ========== 安装自动审批白名单 ==========

// setKeepTTLScript 原子写入脚本：key 已存在 → 仅更新值并保留剩余 TTL（KEEPTTL）；key 不存在 → 按默认 TTL 写入。
// 用 Lua 保证原子性：若拆成 SetNX + Set(KeepTTL) 两条命令，key 恰好在两命令之间过期时，
// Set(KeepTTL) 会写入一个无过期时间的永久 key，违背默认 TTL 语义。
var setKeepTTLScript = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 1 then
	redis.call('SET', KEYS[1], ARGV[1], 'KEEPTTL')
	return 0
end
redis.call('SET', KEYS[1], ARGV[1], 'EX', ARGV[2])
return 1
`)

// SetKeepTTL 写入字符串值：key 已存在 → 保留剩余 TTL 只更新值；key 不存在 → 按默认 TTL 写入
func (c *RedisCache) SetKeepTTL(ctx context.Context, key, value string, defaultTTL time.Duration) error {
	return setKeepTTLScript.Run(ctx, c.rdb, []string{key}, value, int(defaultTTL.Seconds())).Err()
}

// SetInstallAutoApprove 将 IP 加入安装自动审批白名单（值为 job_id，TTL 24h）
// 设计意图：重试成功的目标也应入白名单，但已有 key 重写时保留剩余 TTL，不因 TTL 重置而过度延长白名单有效期
func (c *RedisCache) SetInstallAutoApprove(ctx context.Context, ip string, jobID int64) error {
	return c.SetKeepTTL(ctx, keyInstallApprove+ip, fmt.Sprintf("%d", jobID), InstallAutoApproveTTL)
}

// GetInstallAutoApproveJobID 查询 IP 是否命中自动审批白名单，命中返回 job_id
func (c *RedisCache) GetInstallAutoApproveJobID(ctx context.Context, ip string) (int64, bool, error) {
	val, err := c.rdb.Get(ctx, keyInstallApprove+ip).Result()
	if err == redis.Nil {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	jobID, perr := strconv.ParseInt(strings.TrimSpace(val), 10, 64)
	if perr != nil {
		return 0, false, nil
	}
	return jobID, true, nil
}

// DelInstallAutoApprove 删除自动审批白名单（审批完成后调用，一次性使用）
func (c *RedisCache) DelInstallAutoApprove(ctx context.Context, ip string) error {
	return c.rdb.Del(ctx, keyInstallApprove+ip).Err()
}

// KeyName 返回完整 key 名（调试用）
func KeyName(prefix, id string) string {
	return fmt.Sprintf("dsms:%s:%s", prefix, id)
}
