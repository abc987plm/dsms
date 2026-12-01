-- ============================================================
-- task_packages seed 数据补全（对应待办 #9）
-- 背景: seed.sql 中三条内置 dsms_agent 记录 sha256='' 且 file_size=0，
--       客户端 F3.5 任务包下载对非空 sha256 严格校验，空值跳过（兼容 seed 初始状态）。
--       本脚本把真实值补上，启用严格校验。
--
-- 已知值（2026-08-19 在 ARM 编译机上实测）:
--   dsms_agent ARM64 (linux-arm64) sha256 =
--     c325b1f5b8143358c637082fff05ca672ff51e7a9a4983ea0703f6e5dad84eb8
--
-- ⚠️ file_size 与 amd64/windows 的 sha256 需在二进制实际就位后，
--    用辅助脚本 deployments/scripts/update-package-hash.sh 现算更新。
--
-- 执行方式（在服务端 127.0.0.1 或可连 MariaDB 的机器上）:
--   mysql -u <user> -p dsms < update_task_packages.sql
-- ============================================================
USE dsms;

-- ---------- ARM64: sha256 已知，file_size 待实测后填入 ----------
UPDATE task_packages
SET sha256 = 'c325b1f5b8143358c637082fff05ca672ff51e7a9a4983ea0703f6e5dad84eb8',
    file_size = 0  -- TODO: 用 update-package-hash.sh 实测后覆盖
WHERE package_name = 'dsms_agent'
  AND version = '1.0.0'
  AND source = 'builtin'
  AND os_arch = 'linux-arm64';

-- ---------- AMD64: 待二进制就位后填入 ----------
-- UPDATE task_packages
-- SET sha256 = '<sha256 of dsms_agent-1.0.0-linux-amd64>',
--     file_size = <bytes>
-- WHERE package_name = 'dsms_agent' AND version = '1.0.0'
--   AND source = 'builtin' AND os_arch = 'linux-amd64';

-- ---------- Windows: 待二进制就位后填入 ----------
-- UPDATE task_packages
-- SET sha256 = '<sha256 of dsms_agent-1.0.0-windows-amd64>',
--     file_size = <bytes>
-- WHERE package_name = 'dsms_agent' AND version = '1.0.0'
--   AND source = 'builtin' AND os_arch = 'windows-amd64';

-- ---------- 验证 ----------
SELECT id, package_name, version, os_arch, file_size, sha256, is_latest
FROM task_packages
WHERE package_name = 'dsms_agent';
