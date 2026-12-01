-- Migration: add bind_status to task_bindings
-- BUG-001: 任务绑定完成后标记，防止客户端重复拉取已完成的任务

ALTER TABLE task_bindings 
ADD COLUMN bind_status TINYINT NOT NULL DEFAULT 0 
COMMENT '绑定状态: 0=pending 1=completed';

CREATE INDEX idx_bind_status ON task_bindings(bind_status);