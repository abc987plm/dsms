package jwt

import (
	"fmt"
	"time"

	jwtlib "github.com/golang-jwt/jwt/v5"
)

type Manager struct {
	secret     string
	accessTTL  time.Duration
	refreshTTL time.Duration
	issuer     string
}

// ScopeAll 数据范围哨兵：group_ids 含此值表示全量可见（内置角色）
const ScopeAll int64 = -1

type Claims struct {
	UserID      uint64   `json:"user_id"`
	Username    string   `json:"username"`
	Roles       []string `json:"roles"`
	Permissions []string `json:"perms"`
	GroupIDs    []int64  `json:"group_ids"` // 数据范围：[-1] 表示全量；空表示无任何组数据
	jwtlib.RegisteredClaims
}

func NewManager(secret string, accessTTL, refreshTTL time.Duration, issuer string) *Manager {
	return &Manager{
		secret:     secret,
		accessTTL:  accessTTL,
		refreshTTL: refreshTTL,
		issuer:     issuer,
	}
}

// DefaultAccessTTL 返回配置文件中的默认 access token 有效期
func (m *Manager) DefaultAccessTTL() time.Duration {
	return m.accessTTL
}

func (m *Manager) GenerateAccessToken(userID uint64, username string, roles []string, permissions []string, groupIDs []int64) (string, error) {
	return m.GenerateAccessTokenWithTTL(userID, username, roles, permissions, groupIDs, m.accessTTL)
}

// GenerateAccessTokenWithTTL 按显式有效期签发（登录超时时间可由系统配置动态控制）
func (m *Manager) GenerateAccessTokenWithTTL(userID uint64, username string, roles []string, permissions []string, groupIDs []int64, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = m.accessTTL
	}
	now := time.Now()
	claims := Claims{
		UserID:      userID,
		Username:    username,
		Roles:       roles,
		Permissions: permissions,
		GroupIDs:    groupIDs,
		RegisteredClaims: jwtlib.RegisteredClaims{
			Issuer:    m.issuer,
			Subject:   username,
			ID:        generateJTI(),
			IssuedAt:  jwtlib.NewNumericDate(now),
			ExpiresAt: jwtlib.NewNumericDate(now.Add(ttl)),
		},
	}
	token := jwtlib.NewWithClaims(jwtlib.SigningMethodHS256, claims)
	return token.SignedString([]byte(m.secret))
}

func (m *Manager) GenerateRefreshToken(userID uint64) (string, error) {
	now := time.Now()
	claims := jwtlib.RegisteredClaims{
		Issuer:    m.issuer,
		Subject:   fmt.Sprintf("refresh:%d", userID),
		ID:        generateJTI(),
		IssuedAt:  jwtlib.NewNumericDate(now),
		ExpiresAt: jwtlib.NewNumericDate(now.Add(m.refreshTTL)),
	}
	token := jwtlib.NewWithClaims(jwtlib.SigningMethodHS256, claims)
	return token.SignedString([]byte(m.secret))
}

// GetUserIDFromRefreshToken 从 refresh token 的 Subject 中提取 userID
func (m *Manager) GetUserIDFromRefreshToken(tokenStr string) (uint64, error) {
	claims, err := m.ParseRefreshToken(tokenStr)
	if err != nil {
		return 0, err
	}
	// Subject 格式: "refresh:<userID>"
	var uid uint64
	if _, err := fmt.Sscanf(claims.Subject, "refresh:%d", &uid); err != nil {
		return 0, fmt.Errorf("invalid refresh token subject: %s", claims.Subject)
	}
	return uid, nil
}

func (m *Manager) ParseAccessToken(tokenStr string) (*Claims, error) {
	token, err := jwtlib.ParseWithClaims(tokenStr, &Claims{}, func(t *jwtlib.Token) (interface{}, error) {
		return []byte(m.secret), nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, jwtlib.ErrSignatureInvalid
	}
	return claims, nil
}

func (m *Manager) ParseRefreshToken(tokenStr string) (*jwtlib.RegisteredClaims, error) {
	token, err := jwtlib.ParseWithClaims(tokenStr, &jwtlib.RegisteredClaims{}, func(t *jwtlib.Token) (interface{}, error) {
		return []byte(m.secret), nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(*jwtlib.RegisteredClaims)
	if !ok || !token.Valid {
		return nil, jwtlib.ErrSignatureInvalid
	}
	return claims, nil
}

func generateJTI() string {
	return "jti-" + randomHex(16)
}
