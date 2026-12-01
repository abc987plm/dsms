-- ============================================================
-- DSMS 种子数据 v1.0
-- 初始用户、角色、权限、内置包记录
-- ============================================================
USE dsms;

-- ---------- 超级管理员用户 ----------
-- 密码: admin123（bcrypt），首次登录强制改密
INSERT INTO users (username, password_hash, email, status, must_change_pwd) VALUES
('admin', '$2a$10$XuW/EnFwjJtnSSwxOp3jYO04xfXs9CN8jLpaODg0CRqj03P0tNCDe', 'admin@dsms.local', 1, 1)
ON DUPLICATE KEY UPDATE username=username;

-- ---------- 内置角色 ----------
INSERT INTO roles (role_name, description, is_builtin) VALUES
('super_admin', '超级管理员（全部权限）', 1),
('admin', '管理员（非敏感操作）', 1),
('viewer', '只读用户', 1)
ON DUPLICATE KEY UPDATE role_name=role_name;

-- ---------- 权限点 ----------
INSERT INTO permissions (permission_key, module, action, description) VALUES
('server:view', 'server', 'view', '查看服务器'),
('server:create', 'server', 'create', '手动添加服务器'),
('server:edit', 'server', 'edit', '编辑服务器'),
('server:delete', 'server', 'delete', '删除服务器'),
('task:view', 'task', 'view', '查看任务'),
('task:create', 'task', 'create', '创建任务'),
('task:edit', 'task', 'edit', '编辑任务'),
('task:delete', 'task', 'delete', '删除任务'),
('task:bind', 'task', 'bind', '任务绑定/解绑'),
('auth:view', 'auth', 'view', '查看认证审批'),
('auth:approve', 'auth', 'approve', '审批/驳回/吊销'),
('package:view', 'package', 'view', '查看二进制包'),
('package:upload', 'package', 'upload', '上传二进制包'),
('package:delete', 'package', 'delete', '删除二进制包'),
('monitor:view', 'monitor', 'view', '查看监控数据'),
('user:view', 'user', 'view', '查看用户'),
('user:create', 'user', 'create', '创建用户'),
('user:edit', 'user', 'edit', '编辑用户'),
('user:delete', 'user', 'delete', '删除用户'),
('role:view', 'role', 'view', '查看角色'),
('role:manage', 'role', 'manage', '管理角色权限'),
('audit:view', 'audit', 'view', '查看审计日志'),
('config:view', 'config', 'view', '查看系统配置'),
('config:edit', 'config', 'edit', '修改系统配置')
ON DUPLICATE KEY UPDATE permission_key=permission_key;

-- ---------- 角色-权限关联 ----------
-- super_admin: 所有权限
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r, permissions p WHERE r.role_name = 'super_admin'
ON DUPLICATE KEY UPDATE role_id=role_id;

-- admin: 除 user:delete, config:edit, auth:approve 之外
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r, permissions p
WHERE r.role_name = 'admin'
  AND p.permission_key NOT IN ('user:delete', 'config:edit', 'auth:approve')
ON DUPLICATE KEY UPDATE role_id=role_id;

-- viewer: 仅查看权限
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r, permissions p
WHERE r.role_name = 'viewer'
  AND p.action = 'view'
ON DUPLICATE KEY UPDATE role_id=role_id;

-- ---------- 用户-角色关联 ----------
-- admin 用户 = super_admin 角色
INSERT INTO user_roles (user_id, role_id)
SELECT u.id, r.id FROM users u, roles r
WHERE u.username = 'admin' AND r.role_name = 'super_admin'
ON DUPLICATE KEY UPDATE user_id=user_id;

-- ---------- 内置二进制包 ----------
INSERT INTO task_packages (package_name, version, source, os_arch, file_path, file_size, sha256, is_latest, description) VALUES
('dsms_agent', '1.0.0', 'builtin', 'linux-arm64', '/opt/dsms/packages/builtin/dsms_agent-1.0.0-linux-arm64', 0, '', 1, '内置默认任务程序（ARM64）'),
('dsms_agent', '1.0.0', 'builtin', 'linux-amd64', '/opt/dsms/packages/builtin/dsms_agent-1.0.0-linux-amd64', 0, '', 1, '内置默认任务程序（AMD64）'),
('dsms_agent', '1.0.0', 'builtin', 'windows-amd64', '/opt/dsms/packages/builtin/dsms_agent-1.0.0-windows-amd64', 0, '', 1, '内置默认任务程序（Windows）')
ON DUPLICATE KEY UPDATE id=id;

-- ---------- 默认服务器组 ----------
INSERT INTO server_groups (group_name, description) VALUES
('default', '默认服务器组')
ON DUPLICATE KEY UPDATE group_name=group_name;

-- ---------- 系统配置 ----------
INSERT INTO sys_configs (config_key, config_value, description) VALUES
('monitor.sample_interval', '15', '监控采样间隔（秒）'),
('monitor.online_threshold', '30', '在线判定超时（分钟）'),
('task.max_per_server', '1', '单设备最大任务数'),
('task.default_timeout', '3600', '任务默认超时（秒）')
ON DUPLICATE KEY UPDATE config_key=config_key;
