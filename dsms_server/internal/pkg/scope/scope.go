// Package scope 数据范围工具（F6.3/F6.4 多租户数据隔离）
//
// scope 语义：
//   - 含 All(-1)          → 全量可见（内置角色）
//   - 空 []               → 无任何组数据（最小权限）
//   - 其他 [gid...]       → 仅限这些服务器组
package scope

// All 全量哨兵：group_ids 含此值表示数据范围不受限
const All int64 = -1

// IsAll 判断 scope 是否为全量
func IsAll(ids []int64) bool {
	for _, id := range ids {
		if id == All {
			return true
		}
	}
	return false
}

// IsEmpty 判断 scope 是否为空（受限且未绑定任何组）
func IsEmpty(ids []int64) bool {
	return !IsAll(ids) && len(ids) == 0
}
