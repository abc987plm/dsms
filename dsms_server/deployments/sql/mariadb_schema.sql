-- ============================================================
-- DSMS MariaDB Schema v1.0
-- ============================================================
CREATE DATABASE IF NOT EXISTS dsms DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
USE dsms;

-- ---------- 服务器组 ----------
CREATE TABLE IF NOT EXISTS server_groups (
  id          BIGINT       NOT NULL AUTO_INCREMENT,
  group_name  VARCHAR(64)  NOT NULL,
  description VARCHAR(255) DEFAULT NULL,
  created_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_group_name (group_name)
) ENGINE=InnoDB COMMENT='服务器组';

-- ---------- 服务器设备 ----------
CREATE TABLE IF NOT EXISTS servers (
  id                BIGINT       NOT NULL AUTO_INCREMENT,
  server_id         VARCHAR(40)  NOT NULL              COMMENT '纳管标识 srv-<32hex>',
  hostname          VARCHAR(128) NOT NULL,
  os_info           VARCHAR(128) DEFAULT NULL,
  arch              VARCHAR(16)  DEFAULT NULL          COMMENT 'arm64/amd64',
  ip                VARCHAR(45)  DEFAULT NULL,
  mac               VARCHAR(32)  DEFAULT NULL,
  cpu_cores         INT          DEFAULT NULL,
  mem_total_mb      BIGINT       DEFAULT NULL,
  disk_total_gb     INT          DEFAULT NULL,
  description       TEXT,
  status            TINYINT      NOT NULL DEFAULT 1    COMMENT '1启用 0禁用',
  group_id          BIGINT       DEFAULT NULL,
  last_heartbeat_at DATETIME     DEFAULT NULL,
  client_version    VARCHAR(32)  DEFAULT NULL,
  registered_at     DATETIME     DEFAULT NULL,
  approved_at       DATETIME     DEFAULT NULL,
  approved_by       BIGINT       DEFAULT NULL,
  created_at        DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at        DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  deleted_at        DATETIME     DEFAULT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_server_id (server_id),
  KEY idx_mac (mac),
  KEY idx_group (group_id),
  KEY idx_status (status),
  KEY idx_deleted (deleted_at)
) ENGINE=InnoDB COMMENT='服务器设备';

-- ---------- 任务二进制包 ----------
CREATE TABLE IF NOT EXISTS task_packages (
  id           BIGINT       NOT NULL AUTO_INCREMENT,
  package_name VARCHAR(64)  NOT NULL,
  version      VARCHAR(32)  NOT NULL,
  source       VARCHAR(16)  NOT NULL DEFAULT 'external' COMMENT 'builtin/external',
  os_arch      VARCHAR(16)  NOT NULL                  COMMENT 'linux-arm64/linux-amd64/windows-amd64',
  file_path    VARCHAR(256) NOT NULL,
  file_size    BIGINT       NOT NULL DEFAULT 0,
  sha256       VARCHAR(64)  NOT NULL,
  description  TEXT,
  is_latest    TINYINT      NOT NULL DEFAULT 0,
  uploaded_by  BIGINT       DEFAULT NULL,
  uploaded_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  created_at   DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at   DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  deleted_at   DATETIME     DEFAULT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_pkg_version_arch (package_name, version, os_arch),
  KEY idx_pkg_name (package_name),
  KEY idx_deleted (deleted_at)
) ENGINE=InnoDB COMMENT='任务二进制包';

-- ---------- 任务 ----------
CREATE TABLE IF NOT EXISTS tasks (
  id           BIGINT       NOT NULL AUTO_INCREMENT,
  task_id      VARCHAR(32)  NOT NULL              COMMENT 't-<id>',
  task_name    VARCHAR(128) NOT NULL,
  package_id   BIGINT       DEFAULT NULL,
  process_name VARCHAR(64)  NOT NULL,
  cpu_min      INT          NOT NULL,
  cpu_max      INT          NOT NULL,
  mem_min      INT          NOT NULL,
  mem_max      INT          NOT NULL,
  duration     INT          NOT NULL               COMMENT '秒',
  status       TINYINT      NOT NULL DEFAULT 1     COMMENT '1启用 0禁用',
  args         TEXT                                COMMENT 'JSON 数组，如 ["-mem","45"]',
  env          TEXT                                COMMENT 'JSON 对象，如 {"KEY":"VALUE"}',
  description  TEXT,
  created_by   BIGINT       DEFAULT NULL,
  created_at   DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at   DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  deleted_at   DATETIME     DEFAULT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_task_id (task_id),
  UNIQUE KEY uk_task_name (task_name),
  KEY idx_package (package_id),
  KEY idx_deleted (deleted_at)
) ENGINE=InnoDB COMMENT='任务';

-- ---------- 任务-服务器绑定 ----------
CREATE TABLE IF NOT EXISTS task_bindings (
  id        BIGINT      NOT NULL AUTO_INCREMENT,
  task_id   VARCHAR(32) NOT NULL,
  server_id VARCHAR(40) NOT NULL,
  bound_at  DATETIME    NOT NULL DEFAULT CURRENT_TIMESTAMP,
  bound_by  BIGINT      DEFAULT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_task_server (task_id, server_id),
  UNIQUE KEY uk_server_task (server_id)            COMMENT '单设备单任务约束',
  KEY idx_task (task_id)
) ENGINE=InnoDB COMMENT='任务-服务器绑定';

-- ---------- 认证审批 ----------
CREATE TABLE IF NOT EXISTS auth_requests (
  id             BIGINT       NOT NULL AUTO_INCREMENT,
  register_id    VARCHAR(40)  NOT NULL,
  hostname       VARCHAR(128) NOT NULL,
  os_info        VARCHAR(128) DEFAULT NULL,
  arch           VARCHAR(16)  DEFAULT NULL,
  ip             VARCHAR(45)  DEFAULT NULL,
  mac            VARCHAR(32)  DEFAULT NULL,
  cpu_cores      INT          DEFAULT NULL,
  mem_total_mb   BIGINT       DEFAULT NULL,
  disk_total_gb  INT          DEFAULT NULL,
  client_version VARCHAR(32)  DEFAULT NULL,
  status         VARCHAR(16)  NOT NULL DEFAULT 'pending' COMMENT 'pending/approved/rejected/expired',
  server_id      VARCHAR(40)  DEFAULT NULL,
  reject_reason  TEXT,
  approved_by    BIGINT       DEFAULT NULL,
  approved_at    DATETIME     DEFAULT NULL,
  created_at     DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_register_id (register_id),
  KEY idx_mac_status (mac, status),
  KEY idx_status (status),
  KEY idx_created (created_at)
) ENGINE=InnoDB COMMENT='认证审批';

-- ---------- RBAC：用户 ----------
CREATE TABLE IF NOT EXISTS users (
  id              BIGINT       NOT NULL AUTO_INCREMENT,
  username        VARCHAR(64)  NOT NULL,
  password_hash   VARCHAR(128) NOT NULL,
  email           VARCHAR(128) DEFAULT NULL,
  status          TINYINT      NOT NULL DEFAULT 1   COMMENT '1启用 0禁用',
  must_change_pwd TINYINT      NOT NULL DEFAULT 0   COMMENT '首次登录强制改密',
  last_login_at   DATETIME     DEFAULT NULL,
  created_at      DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at      DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  deleted_at      DATETIME     DEFAULT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_username (username),
  KEY idx_deleted (deleted_at)
) ENGINE=InnoDB COMMENT='系统用户';

-- ---------- RBAC：角色 ----------
CREATE TABLE IF NOT EXISTS roles (
  id          BIGINT      NOT NULL AUTO_INCREMENT,
  role_name   VARCHAR(64) NOT NULL,
  description VARCHAR(255) DEFAULT NULL,
  is_builtin  TINYINT     NOT NULL DEFAULT 0    COMMENT '内置角色不可删',
  created_at  DATETIME    NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at  DATETIME    NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_role_name (role_name)
) ENGINE=InnoDB COMMENT='角色';

-- ---------- RBAC：权限 ----------
CREATE TABLE IF NOT EXISTS permissions (
  id             BIGINT      NOT NULL AUTO_INCREMENT,
  permission_key VARCHAR(64) NOT NULL            COMMENT '如 server:view',
  module         VARCHAR(32) NOT NULL            COMMENT 'server/task/auth/...',
  action         VARCHAR(32) NOT NULL            COMMENT 'view/create/edit/delete/approve/upload',
  description    VARCHAR(255) DEFAULT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_perm_key (permission_key),
  KEY idx_module (module)
) ENGINE=InnoDB COMMENT='权限点';

-- ---------- RBAC：角色-权限 ----------
CREATE TABLE IF NOT EXISTS role_permissions (
  role_id       BIGINT NOT NULL,
  permission_id BIGINT NOT NULL,
  PRIMARY KEY (role_id, permission_id),
  KEY idx_perm (permission_id)
) ENGINE=InnoDB COMMENT='角色-权限关联';

-- ---------- RBAC：用户-角色 ----------
CREATE TABLE IF NOT EXISTS user_roles (
  user_id BIGINT NOT NULL,
  role_id BIGINT NOT NULL,
  PRIMARY KEY (user_id, role_id),
  KEY idx_role (role_id)
) ENGINE=InnoDB COMMENT='用户-角色关联';

-- ---------- RBAC：角色-服务器组（数据范围） ----------
CREATE TABLE IF NOT EXISTS role_server_groups (
  role_id  BIGINT NOT NULL,
  group_id BIGINT NOT NULL,
  PRIMARY KEY (role_id, group_id),
  KEY idx_group (group_id)
) ENGINE=InnoDB COMMENT='角色-服务器组 数据范围';

-- ---------- 审计日志 ----------
CREATE TABLE IF NOT EXISTS audit_logs (
  id          BIGINT       NOT NULL AUTO_INCREMENT,
  user_id     BIGINT       DEFAULT NULL,
  username    VARCHAR(64)  DEFAULT NULL,
  action      VARCHAR(32)  NOT NULL,
  target_type VARCHAR(32)  DEFAULT NULL,
  target_id   VARCHAR(40)  DEFAULT NULL,
  target_name VARCHAR(128) DEFAULT NULL,
  detail      TEXT,
  source_ip   VARCHAR(45)  DEFAULT NULL,
  user_agent  VARCHAR(256) DEFAULT NULL,
  request_id  VARCHAR(64)  DEFAULT NULL,
  created_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_user (user_id),
  KEY idx_action (action),
  KEY idx_target (target_type, target_id),
  KEY idx_created (created_at)
) ENGINE=InnoDB COMMENT='审计日志';

-- ---------- 系统配置 ----------
CREATE TABLE IF NOT EXISTS sys_configs (
  id          BIGINT       NOT NULL AUTO_INCREMENT,
  config_key  VARCHAR(64)  NOT NULL,
  config_value TEXT,
  description VARCHAR(255) DEFAULT NULL,
  updated_by  BIGINT       DEFAULT NULL,
  created_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_config_key (config_key)
) ENGINE=InnoDB COMMENT='系统配置';

-- ---------- 告警 ----------
CREATE TABLE IF NOT EXISTS alerts (
  id          BIGINT       NOT NULL AUTO_INCREMENT,
  alert_type  VARCHAR(32)  NOT NULL,
  server_id   VARCHAR(40)  DEFAULT NULL,
  metric      VARCHAR(32)  DEFAULT NULL,
  value       VARCHAR(64)  DEFAULT NULL,
  threshold   VARCHAR(64)  DEFAULT NULL,
  severity    VARCHAR(16)  NOT NULL DEFAULT 'warning',
  message     TEXT,
  acknowledged TINYINT     NOT NULL DEFAULT 0,
  acked_by    BIGINT       DEFAULT NULL,
  acked_at    DATETIME     DEFAULT NULL,
  created_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_server (server_id),
  KEY idx_type (alert_type),
  KEY idx_severity_acked (severity, acknowledged, created_at)
) ENGINE=InnoDB COMMENT='告警记录';
