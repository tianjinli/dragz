-- 部门归属是租户内的关系，权威来源是 sys_tenant_member.department_id。
-- sys_user 是全局账号表，再存一份全局 department_id 在多租户下没有意义，
-- 且会与成员表产生两份不一致的部门数据。删除该全局列（其索引随列一起删除），
-- 并在成员表上补一个部门索引支撑按部门筛选。
ALTER TABLE sys_user DROP COLUMN IF EXISTS department_id;

CREATE INDEX IF NOT EXISTS idx_tenant_member_department ON sys_tenant_member (department_id);
