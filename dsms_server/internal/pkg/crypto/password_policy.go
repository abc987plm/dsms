package crypto

import (
	"fmt"
	"strings"
	"unicode"

	"dsms-server/internal/config"
)

// ValidatePassword 按策略校验密码复杂度，返回第一个不满足的错误
// 若策略全部未启用（MinLength<=0 且无任何字符要求），视为不强制校验
func ValidatePassword(password string, p config.PasswordPolicyConfig) error {
	p = p.WithDefaults()

	if len(password) < p.MinLength {
		return fmt.Errorf("密码长度不能少于 %d 位", p.MinLength)
	}
	if len(password) > 64 {
		return fmt.Errorf("密码长度不能超过 64 位")
	}

	var hasUpper, hasLower, hasDigit, hasSpecial bool
	for _, r := range password {
		switch {
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsDigit(r):
			hasDigit = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			hasSpecial = true
		}
	}

	if p.RequireUpper && !hasUpper {
		return fmt.Errorf("密码必须包含大写字母")
	}
	if p.RequireLower && !hasLower {
		return fmt.Errorf("密码必须包含小写字母")
	}
	if p.RequireDigit && !hasDigit {
		return fmt.Errorf("密码必须包含数字")
	}
	if p.RequireSpecial && !hasSpecial {
		return fmt.Errorf("密码必须包含特殊字符")
	}
	return nil
}

// PolicyHint 生成策略提示文案（用于接口错误信息）
func PolicyHint(p config.PasswordPolicyConfig) string {
	p = p.WithDefaults()
	var reqs []string
	reqs = append(reqs, fmt.Sprintf("至少 %d 位", p.MinLength))
	if p.RequireUpper {
		reqs = append(reqs, "大写字母")
	}
	if p.RequireLower {
		reqs = append(reqs, "小写字母")
	}
	if p.RequireDigit {
		reqs = append(reqs, "数字")
	}
	if p.RequireSpecial {
		reqs = append(reqs, "特殊字符")
	}
	return "密码需" + strings.Join(reqs, "、")
}
