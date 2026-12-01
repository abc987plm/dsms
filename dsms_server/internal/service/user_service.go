package service

import (
	"context"

	"gorm.io/gorm"

	appConfig "dsms-server/internal/config"
	"dsms-server/internal/dao/mysql"
	"dsms-server/internal/model"
	"dsms-server/internal/pkg/crypto"
	appErr "dsms-server/internal/pkg/errors"
)

// UserService 用户/角色管理服务
type UserService struct {
	userDAO *mysql.UserDAO
	db      *gorm.DB
	policy  appConfig.PasswordPolicyConfig
}

func NewUserService(userDAO *mysql.UserDAO, db *gorm.DB, policy appConfig.PasswordPolicyConfig) *UserService {
	return &UserService{userDAO: userDAO, db: db, policy: policy.WithDefaults()}
}

// ========== 请求/响应结构体 ==========

// CreateUserRequest 创建用户
type CreateUserRequest struct {
	Username string  `json:"username" binding:"required,min=2,max=64"`
	Password string  `json:"password" binding:"required,min=6,max=64"`
	Email    *string `json:"email"`
	RoleIDs  []int64 `json:"role_ids"`
}

// UpdateUserRequest 更新用户
type UpdateUserRequest struct {
	Email   *string `json:"email"`
	Status  *int8   `json:"status"` // 1启用 0禁用
	RoleIDs []int64 `json:"role_ids"`
}

// CreateRoleRequest 创建角色
type CreateRoleRequest struct {
	RoleName      string  `json:"role_name" binding:"required,min=2,max=64"`
	Description   *string `json:"description"`
	PermissionIDs []int64 `json:"permission_ids"`
	GroupIDs      []int64 `json:"group_ids"`
}

// UpdateRoleRequest 更新角色
type UpdateRoleRequest struct {
	RoleName      *string `json:"role_name"`
	Description   *string `json:"description"`
	PermissionIDs []int64 `json:"permission_ids"`
	GroupIDs      []int64 `json:"group_ids"`
}

// RoleDetail 角色详情（含权限 ID 与组 ID）
type RoleDetail struct {
	model.Role
	PermissionIDs []int64 `json:"permission_ids"`
	GroupIDs      []int64 `json:"group_ids"`
}

// ========== 用户管理 ==========

// ListUsers 用户分页列表（含角色名）
func (s *UserService) ListUsers(ctx context.Context, page, size int, keyword string) ([]mysql.UserWithRoles, int64, error) {
	return s.userDAO.ListUsersWithRoles(ctx, page, size, keyword)
}

// CreateUser 创建用户 + 分配角色
func (s *UserService) CreateUser(ctx context.Context, req *CreateUserRequest, operatorID int64) (*model.User, error) {
	// 密码复杂度策略校验
	if err := crypto.ValidatePassword(req.Password, s.policy); err != nil {
		return nil, appErr.InvalidParams(err.Error())
	}

	// 用户名唯一预检
	existing, err := s.userDAO.GetByUsername(ctx, req.Username)
	if err != nil {
		return nil, appErr.DBError("查询用户失败", err)
	}
	if existing != nil {
		return nil, appErr.Conflict("用户名已存在")
	}

	hash, err := crypto.BcryptHash(req.Password)
	if err != nil {
		return nil, appErr.ServerError("密码加密失败")
	}

	u := &model.User{
		Username:      req.Username,
		PasswordHash:  hash,
		Email:         req.Email,
		Status:        1,
		MustChangePwd: 1, // 首次登录强制改密
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(u).Error; err != nil {
			return err
		}
		if len(req.RoleIDs) > 0 {
			return tx.Create(mapUserRoles(u.ID, req.RoleIDs)).Error
		}
		return nil
	})
	if err != nil {
		return nil, appErr.DBError("创建用户失败", err)
	}
	return u, nil
}

// UpdateUser 更新用户（资料/状态/角色）
func (s *UserService) UpdateUser(ctx context.Context, id int64, req *UpdateUserRequest, operatorID int64) (*model.User, error) {
	u, err := s.userDAO.GetByID(ctx, id)
	if err != nil {
		return nil, appErr.DBError("查询用户失败", err)
	}
	if u == nil {
		return nil, appErr.NotFound("用户不存在")
	}

	// 不能禁用/删除自己
	if req.Status != nil && *req.Status == 0 && id == operatorID {
		return nil, appErr.Conflict("不能禁用当前登录账号")
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		updates := map[string]interface{}{}
		if req.Email != nil {
			updates["email"] = *req.Email
		}
		if req.Status != nil {
			updates["status"] = *req.Status
		}
		if len(updates) > 0 {
			if err := tx.Model(&model.User{}).Where("id = ?", id).Updates(updates).Error; err != nil {
				return err
			}
		}
		if req.RoleIDs != nil {
			if err := tx.Where("user_id = ?", id).Delete(&model.UserRole{}).Error; err != nil {
				return err
			}
			if len(req.RoleIDs) > 0 {
				return tx.Create(mapUserRoles(id, req.RoleIDs)).Error
			}
		}
		return nil
	})
	if err != nil {
		return nil, appErr.DBError("更新用户失败", err)
	}

	return s.userDAO.GetByID(ctx, id)
}

// ResetPassword 重置用户密码
func (s *UserService) ResetPassword(ctx context.Context, id int64, newPassword string) error {
	if err := crypto.ValidatePassword(newPassword, s.policy); err != nil {
		return appErr.InvalidParams(err.Error())
	}
	u, err := s.userDAO.GetByID(ctx, id)
	if err != nil {
		return appErr.DBError("查询用户失败", err)
	}
	if u == nil {
		return appErr.NotFound("用户不存在")
	}
	hash, err := crypto.BcryptHash(newPassword)
	if err != nil {
		return appErr.ServerError("密码加密失败")
	}
	if err := s.userDAO.UpdatePassword(ctx, id, hash); err != nil {
		return appErr.DBError("重置密码失败", err)
	}
	return nil
}

// DeleteUser 删除用户（物理删除）
func (s *UserService) DeleteUser(ctx context.Context, id, operatorID int64) error {
	if id == operatorID {
		return appErr.Conflict("不能删除当前登录账号")
	}
	u, err := s.userDAO.GetByID(ctx, id)
	if err != nil {
		return appErr.DBError("查询用户失败", err)
	}
	if u == nil {
		return appErr.NotFound("用户不存在")
	}
	if u.Username == "admin" {
		return appErr.Conflict("内置管理员账号不可删除")
	}
	if err := s.userDAO.DeleteUser(ctx, id); err != nil {
		return appErr.DBError("删除用户失败", err)
	}
	return nil
}

// ========== 角色管理 ==========

// ListRoles 角色列表
func (s *UserService) ListRoles(ctx context.Context) ([]model.Role, error) {
	return s.userDAO.ListRoles(ctx)
}

// ListPermissions 权限点列表
func (s *UserService) ListPermissions(ctx context.Context) ([]model.Permission, error) {
	return s.userDAO.ListPermissions(ctx)
}

// GetRoleDetail 角色详情 + 权限 + 组范围
func (s *UserService) GetRoleDetail(ctx context.Context, id int64) (*RoleDetail, error) {
	r, err := s.userDAO.GetRoleByID(ctx, id)
	if err != nil {
		return nil, appErr.DBError("查询角色失败", err)
	}
	if r == nil {
		return nil, appErr.NotFound("角色不存在")
	}
	permIDs, err := s.userDAO.GetPermissionIDsByRoleID(ctx, id)
	if err != nil {
		return nil, appErr.DBError("查询角色权限失败", err)
	}
	groupIDs, err := s.userDAO.GetGroupIDsByRoleID(ctx, id)
	if err != nil {
		return nil, appErr.DBError("查询角色组范围失败", err)
	}
	if permIDs == nil {
		permIDs = []int64{}
	}
	if groupIDs == nil {
		groupIDs = []int64{}
	}
	return &RoleDetail{Role: *r, PermissionIDs: permIDs, GroupIDs: groupIDs}, nil
}

// CreateRole 创建角色（含权限与组范围）
func (s *UserService) CreateRole(ctx context.Context, req *CreateRoleRequest) (*model.Role, error) {
	existing, err := s.userDAO.GetRoleByName(ctx, req.RoleName)
	if err != nil {
		return nil, appErr.DBError("查询角色失败", err)
	}
	if existing != nil {
		return nil, appErr.Conflict("角色名已存在")
	}

	r := &model.Role{RoleName: req.RoleName, Description: req.Description, IsBuiltin: 0}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(r).Error; err != nil {
			return err
		}
		if len(req.PermissionIDs) > 0 {
			if err := tx.Create(mapRolePermissions(r.ID, req.PermissionIDs)).Error; err != nil {
				return err
			}
		}
		if len(req.GroupIDs) > 0 {
			return tx.Create(mapRoleServerGroups(r.ID, req.GroupIDs)).Error
		}
		return nil
	})
	if err != nil {
		return nil, appErr.DBError("创建角色失败", err)
	}
	return r, nil
}

// UpdateRole 更新角色（名称/描述/权限/组范围）
func (s *UserService) UpdateRole(ctx context.Context, id int64, req *UpdateRoleRequest) (*model.Role, error) {
	r, err := s.userDAO.GetRoleByID(ctx, id)
	if err != nil {
		return nil, appErr.DBError("查询角色失败", err)
	}
	if r == nil {
		return nil, appErr.NotFound("角色不存在")
	}

	// 内置角色仅允许调整权限/组，不允许改名/改描述
	if req.RoleName != nil {
		if r.IsBuiltin == 1 {
			return nil, appErr.Conflict("内置角色不允许修改名称")
		}
		dup, err := s.userDAO.GetRoleByName(ctx, *req.RoleName)
		if err != nil {
			return nil, appErr.DBError("查询角色失败", err)
		}
		if dup != nil && dup.ID != id {
			return nil, appErr.Conflict("角色名已存在")
		}
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		updates := map[string]interface{}{}
		if req.RoleName != nil {
			updates["role_name"] = *req.RoleName
		}
		if req.Description != nil {
			updates["description"] = *req.Description
		}
		if len(updates) > 0 {
			if err := tx.Model(&model.Role{}).Where("id = ?", id).Updates(updates).Error; err != nil {
				return err
			}
		}
		if req.PermissionIDs != nil {
			if err := tx.Where("role_id = ?", id).Delete(&model.RolePermission{}).Error; err != nil {
				return err
			}
			if len(req.PermissionIDs) > 0 {
				if err := tx.Create(mapRolePermissions(id, req.PermissionIDs)).Error; err != nil {
					return err
				}
			}
		}
		if req.GroupIDs != nil {
			if err := tx.Where("role_id = ?", id).Delete(&model.RoleServerGroup{}).Error; err != nil {
				return err
			}
			if len(req.GroupIDs) > 0 {
				return tx.Create(mapRoleServerGroups(id, req.GroupIDs)).Error
			}
		}
		return nil
	})
	if err != nil {
		return nil, appErr.DBError("更新角色失败", err)
	}
	return s.userDAO.GetRoleByID(ctx, id)
}

// DeleteRole 删除角色
func (s *UserService) DeleteRole(ctx context.Context, id int64) error {
	r, err := s.userDAO.GetRoleByID(ctx, id)
	if err != nil {
		return appErr.DBError("查询角色失败", err)
	}
	if r == nil {
		return appErr.NotFound("角色不存在")
	}
	if r.IsBuiltin == 1 {
		return appErr.Conflict("内置角色不可删除")
	}
	cnt, err := s.userDAO.CountUsersByRoleID(ctx, id)
	if err != nil {
		return appErr.DBError("查询角色引用失败", err)
	}
	if cnt > 0 {
		return appErr.Conflict("该角色已分配给用户，无法删除")
	}
	if err := s.userDAO.DeleteRole(ctx, id); err != nil {
		return appErr.DBError("删除角色失败", err)
	}
	return nil
}

// ========== 辅助 ==========

func mapUserRoles(userID int64, roleIDs []int64) []model.UserRole {
	urs := make([]model.UserRole, 0, len(roleIDs))
	for _, rid := range roleIDs {
		urs = append(urs, model.UserRole{UserID: userID, RoleID: rid})
	}
	return urs
}

func mapRolePermissions(roleID int64, permIDs []int64) []model.RolePermission {
	rps := make([]model.RolePermission, 0, len(permIDs))
	for _, pid := range permIDs {
		rps = append(rps, model.RolePermission{RoleID: roleID, PermissionID: pid})
	}
	return rps
}

func mapRoleServerGroups(roleID int64, groupIDs []int64) []model.RoleServerGroup {
	rsgs := make([]model.RoleServerGroup, 0, len(groupIDs))
	for _, gid := range groupIDs {
		rsgs = append(rsgs, model.RoleServerGroup{RoleID: roleID, GroupID: gid})
	}
	return rsgs
}
