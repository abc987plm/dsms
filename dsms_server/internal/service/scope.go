package service

import (
	"context"

	"dsms-server/internal/dao/mysql"
	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/scope"
)

// scopeIsAll 数据范围是否全量（内置角色）
func scopeIsAll(ids []int64) bool { return scope.IsAll(ids) }

// scopeIsEmpty 数据范围是否为空（受限且未绑定任何组 → 无数据可见）
func scopeIsEmpty(ids []int64) bool { return scope.IsEmpty(ids) }

// scopeContains scope 是否包含指定组 ID
func scopeContains(ids []int64, id int64) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

// serverInScopeByDAO 判断服务器是否在用户数据范围内（F6.3/F6.4）
// 供 ServerService / MonitorService / TaskService 复用
func serverInScopeByDAO(ctx context.Context, dao *mysql.ServerDAO, serverID string, scopeIDs []int64) (bool, error) {
	if scopeIsAll(scopeIDs) {
		return true, nil
	}
	srv, err := dao.GetByServerID(ctx, serverID)
	if err != nil {
		return false, appErr.Wrap(appErr.CodeDBError, "查询服务器失败", err)
	}
	if srv == nil {
		return false, nil
	}
	if scopeIsEmpty(scopeIDs) {
		return false, nil
	}
	if srv.GroupID == nil {
		return false, nil
	}
	return scopeContains(scopeIDs, *srv.GroupID), nil
}
