package mysql

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"dsms-server/internal/model"
)

// UserDAO 用户数据访问
type UserDAO struct {
	db *gorm.DB
}

func NewUserDAO(db *gorm.DB) *UserDAO {
	return &UserDAO{db: db}
}

// GetByUsername 根据用户名查询用户
func (d *UserDAO) GetByUsername(ctx context.Context, username string) (*model.User, error) {
	var u model.User
	if err := d.db.WithContext(ctx).Where("username = ?", username).First(&u).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &u, nil
}

// GetByID 根据 ID 查询用户
func (d *UserDAO) GetByID(ctx context.Context, id int64) (*model.User, error) {
	var u model.User
	if err := d.db.WithContext(ctx).First(&u, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &u, nil
}

// Create 创建用户
func (d *UserDAO) Create(ctx context.Context, u *model.User) error {
	return d.db.WithContext(ctx).Create(u).Error
}

// Update 更新用户
func (d *UserDAO) Update(ctx context.Context, u *model.User) error {
	return d.db.WithContext(ctx).Save(u).Error
}

// UpdateLastLogin 更新最后登录时间
func (d *UserDAO) UpdateLastLogin(ctx context.Context, id int64) error {
	return d.db.WithContext(ctx).Model(&model.User{}).
		Where("id = ?", id).
		Update("last_login_at", gorm.Expr("NOW()")).Error
}

// List 分页查询用户
func (d *UserDAO) List(ctx context.Context, page, size int, keyword string) ([]model.User, int64, error) {
	var users []model.User
	var total int64

	q := d.db.WithContext(ctx).Model(&model.User{})
	if keyword != "" {
		q = q.Where("username LIKE ?", "%"+keyword+"%")
	}
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := q.Scopes(Paginate(page, size)).Order("id DESC").Find(&users).Error; err != nil {
		return nil, 0, err
	}
	return users, total, nil
}

// SetUserRoles 设置用户角色（覆盖）
func (d *UserDAO) SetUserRoles(ctx context.Context, userID int64, roleIDs []int64) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", userID).Delete(&model.UserRole{}).Error; err != nil {
			return err
		}
		if len(roleIDs) == 0 {
			return nil
		}
		var urs []model.UserRole
		for _, rid := range roleIDs {
			urs = append(urs, model.UserRole{UserID: userID, RoleID: rid})
		}
		return tx.Create(&urs).Error
	})
}

// GetRoleIDsByUserID 查询用户的角色 ID 列表
func (d *UserDAO) GetRoleIDsByUserID(ctx context.Context, userID int64) ([]int64, error) {
	var ids []int64
	err := d.db.WithContext(ctx).Model(&model.UserRole{}).
		Where("user_id = ?", userID).Pluck("role_id", &ids).Error
	return ids, err
}

// GetPermissionsByUserID 查询用户的权限 key 列表（通过角色关联）
func (d *UserDAO) GetPermissionsByUserID(ctx context.Context, userID int64) ([]string, error) {
	var keys []string
	err := d.db.WithContext(ctx).
		Raw(`SELECT DISTINCT p.permission_key
		     FROM user_roles ur
		     JOIN role_permissions rp ON ur.role_id = rp.role_id
		     JOIN permissions p ON rp.permission_id = p.id
		     WHERE ur.user_id = ?`, userID).
		Scan(&keys).Error
	return keys, err
}

// GetRoleNamesByUserID 查询用户的角色名列表
func (d *UserDAO) GetRoleNamesByUserID(ctx context.Context, userID int64) ([]string, error) {
	var names []string
	err := d.db.WithContext(ctx).
		Raw(`SELECT r.role_name FROM user_roles ur
		     JOIN roles r ON ur.role_id = r.id
		     WHERE ur.user_id = ?`, userID).
		Scan(&names).Error
	return names, err
}

// GetGroupIDsByUserID 查询用户可访问的服务器组 ID（通过角色）
func (d *UserDAO) GetGroupIDsByUserID(ctx context.Context, userID int64) ([]int64, error) {
	var ids []int64
	err := d.db.WithContext(ctx).
		Raw(`SELECT DISTINCT rsg.group_id
		     FROM user_roles ur
		     JOIN role_server_groups rsg ON ur.role_id = rsg.role_id
		     WHERE ur.user_id = ?`, userID).
		Scan(&ids).Error
	return ids, err
}

// HasBuiltinRole 用户是否拥有内置角色（super_admin/admin/viewer，数据范围=全量）
func (d *UserDAO) HasBuiltinRole(ctx context.Context, userID int64) (bool, error) {
	var n int64
	err := d.db.WithContext(ctx).
		Raw(`SELECT COUNT(*) FROM user_roles ur
		     JOIN roles r ON ur.role_id = r.id
		     WHERE ur.user_id = ? AND r.is_builtin = 1`, userID).
		Scan(&n).Error
	return n > 0, err
}

// GetUserInfo 获取完整的用户信息（含角色、权限、组）
func (d *UserDAO) GetUserInfo(ctx context.Context, userID int64) (*model.UserInfo, error) {
	u, err := d.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, nil
	}

	roles, _ := d.GetRoleNamesByUserID(ctx, userID)
	perms, _ := d.GetPermissionsByUserID(ctx, userID)
	groups, _ := d.GetGroupIDsByUserID(ctx, userID)

	if roles == nil {
		roles = []string{}
	}
	if perms == nil {
		perms = []string{}
	}
	if groups == nil {
		groups = []int64{}
	}

	return &model.UserInfo{
		User:        *u,
		Roles:       roles,
		Permissions: perms,
		GroupIDs:    groups,
	}, nil
}

// 以下为角色管理

// ListRoles 查询所有角色
func (d *UserDAO) ListRoles(ctx context.Context) ([]model.Role, error) {
	var roles []model.Role
	err := d.db.WithContext(ctx).Order("id ASC").Find(&roles).Error
	return roles, err
}

// CreateRole 创建角色
func (d *UserDAO) CreateRole(ctx context.Context, r *model.Role) error {
	return d.db.WithContext(ctx).Create(r).Error
}

// SetRolePermissions 设置角色权限（覆盖）
func (d *UserDAO) SetRolePermissions(ctx context.Context, roleID int64, permIDs []int64) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("role_id = ?", roleID).Delete(&model.RolePermission{}).Error; err != nil {
			return err
		}
		if len(permIDs) == 0 {
			return nil
		}
		var rps []model.RolePermission
		for _, pid := range permIDs {
			rps = append(rps, model.RolePermission{RoleID: roleID, PermissionID: pid})
		}
		return tx.Create(&rps).Error
	})
}

// ListPermissions 查询所有权限
func (d *UserDAO) ListPermissions(ctx context.Context) ([]model.Permission, error) {
	var perms []model.Permission
	err := d.db.WithContext(ctx).Order("module, action").Find(&perms).Error
	return perms, err
}

// GetPermissionIDsByRoleID 查询角色的权限 ID
func (d *UserDAO) GetPermissionIDsByRoleID(ctx context.Context, roleID int64) ([]int64, error) {
	var ids []int64
	err := d.db.WithContext(ctx).Model(&model.RolePermission{}).
		Where("role_id = ?", roleID).Pluck("permission_id", &ids).Error
	return ids, err
}

// SetRoleServerGroups 设置角色可访问的服务器组（覆盖）
func (d *UserDAO) SetRoleServerGroups(ctx context.Context, roleID int64, groupIDs []int64) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("role_id = ?", roleID).Delete(&model.RoleServerGroup{}).Error; err != nil {
			return err
		}
		if len(groupIDs) == 0 {
			return nil
		}
		var rsgs []model.RoleServerGroup
		for _, gid := range groupIDs {
			rsgs = append(rsgs, model.RoleServerGroup{RoleID: roleID, GroupID: gid})
		}
		return tx.Create(&rsgs).Error
	})
}

// ========== ST04: 用户管理扩展 ==========

// UpdateStatus 更新用户启用状态（1启用 0禁用）
func (d *UserDAO) UpdateStatus(ctx context.Context, id int64, status int8) error {
	return d.db.WithContext(ctx).Model(&model.User{}).
		Where("id = ?", id).
		Update("status", status).Error
}

// UpdatePassword 更新密码哈希（管理员重置 → 强制下次改密）
func (d *UserDAO) UpdatePassword(ctx context.Context, id int64, hash string) error {
	return d.db.WithContext(ctx).Model(&model.User{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{"password_hash": hash, "must_change_pwd": 1}).Error
}

// ChangePassword 用户主动修改密码（校验通过后清除强制改密标记）
func (d *UserDAO) ChangePassword(ctx context.Context, id int64, hash string) error {
	return d.db.WithContext(ctx).Model(&model.User{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{"password_hash": hash, "must_change_pwd": 0}).Error
}

// DeleteUser 物理删除用户并清理角色关联
// 注意：与任务一致不能软删除——软删除行仍占用 uk_username 唯一索引，
// 导致同名用户无法重建（MySQL 1062）
func (d *UserDAO) DeleteUser(ctx context.Context, id int64) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", id).Delete(&model.UserRole{}).Error; err != nil {
			return err
		}
		return tx.Unscoped().Delete(&model.User{}, id).Error
	})
}

// ========== ST04: 角色管理扩展 ==========

// GetRoleByID 根据 ID 查询角色
func (d *UserDAO) GetRoleByID(ctx context.Context, id int64) (*model.Role, error) {
	var r model.Role
	if err := d.db.WithContext(ctx).First(&r, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &r, nil
}

// GetRoleByName 根据角色名查询角色
func (d *UserDAO) GetRoleByName(ctx context.Context, roleName string) (*model.Role, error) {
	var r model.Role
	if err := d.db.WithContext(ctx).Where("role_name = ?", roleName).First(&r).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &r, nil
}

// UpdateRole 更新角色
func (d *UserDAO) UpdateRole(ctx context.Context, r *model.Role) error {
	return d.db.WithContext(ctx).Save(r).Error
}

// DeleteRole 物理删除角色（含关联）
func (d *UserDAO) DeleteRole(ctx context.Context, id int64) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("role_id = ?", id).Delete(&model.RolePermission{}).Error; err != nil {
			return err
		}
		if err := tx.Where("role_id = ?", id).Delete(&model.UserRole{}).Error; err != nil {
			return err
		}
		if err := tx.Where("role_id = ?", id).Delete(&model.RoleServerGroup{}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.Role{}, id).Error
	})
}

// CountUsersByRoleID 统计使用该角色的用户数（删除角色前校验）
func (d *UserDAO) CountUsersByRoleID(ctx context.Context, roleID int64) (int64, error) {
	var count int64
	err := d.db.WithContext(ctx).Model(&model.UserRole{}).
		Where("role_id = ?", roleID).Count(&count).Error
	return count, err
}

// GetGroupIDsByRoleID 查询角色可访问的服务器组 ID
func (d *UserDAO) GetGroupIDsByRoleID(ctx context.Context, roleID int64) ([]int64, error) {
	var ids []int64
	err := d.db.WithContext(ctx).Model(&model.RoleServerGroup{}).
		Where("role_id = ?", roleID).Pluck("group_id", &ids).Error
	return ids, err
}

// ListUsersWithRoles 分页查询用户并附带角色名列表
func (d *UserDAO) ListUsersWithRoles(ctx context.Context, page, size int, keyword string) ([]UserWithRoles, int64, error) {
	var users []model.User
	var total int64

	q := d.db.WithContext(ctx).Model(&model.User{})
	if keyword != "" {
		q = q.Where("username LIKE ? OR email LIKE ?", "%"+keyword+"%", "%"+keyword+"%")
	}
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := q.Scopes(Paginate(page, size)).Order("id DESC").Find(&users).Error; err != nil {
		return nil, 0, err
	}

	// 批量加载角色名
	userIDs := make([]int64, 0, len(users))
	for _, u := range users {
		userIDs = append(userIDs, u.ID)
	}
	roleMap := make(map[int64][]string, len(users))
	if len(userIDs) > 0 {
		type row struct {
			UserID   int64
			RoleName string
		}
		var rows []row
		d.db.WithContext(ctx).Raw(
			`SELECT ur.user_id, r.role_name FROM user_roles ur
			 JOIN roles r ON ur.role_id = r.id
			 WHERE ur.user_id IN ? ORDER BY r.id ASC`, userIDs).
			Scan(&rows)
		for _, r := range rows {
			roleMap[r.UserID] = append(roleMap[r.UserID], r.RoleName)
		}
	}

	result := make([]UserWithRoles, 0, len(users))
	for _, u := range users {
		roles := roleMap[u.ID]
		if roles == nil {
			roles = []string{}
		}
		result = append(result, UserWithRoles{User: u, Roles: roles})
	}
	return result, total, nil
}

// UserWithRoles 用户 + 角色名列表
type UserWithRoles struct {
	model.User
	Roles []string `json:"roles"`
}
