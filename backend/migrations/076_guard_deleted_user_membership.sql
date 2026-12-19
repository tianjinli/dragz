-- 删除用户是全局操作：只有账号没有任何租户挂靠（sys_tenant_member 无行，
-- 含已禁用成员）时才允许软删 sys_user。本迁移负责并发安全：删除事务对
-- sys_user 行加 FOR UPDATE，这里对所有挂靠写入加 FOR SHARE 读取同一行，
-- 两者互相串行化。
--
-- 若挂靠写入先拿到共享锁，删除事务会等它提交后再统计到挂靠并拒绝；
-- 若删除先拿到排他锁，挂靠写入会等待，提交后读到 deleted_at 已置位而失败。
-- 这样不会出现「检查时零挂靠 → 并发被邀请 → 账号被删」的孤儿成员行。
--
-- 规则落地前可能已有「账号已软删但仍挂靠」的脏数据；守卫装上之前先清掉，
-- 否则后续 bootstrap 对 sys_tenant_member 的写入会被守卫拦死。
BEGIN;

DELETE FROM sys_tenant_member m
USING sys_user u
WHERE m.user_id = u.id AND u.deleted_at IS NOT NULL;

CREATE OR REPLACE FUNCTION app_guard_deleted_user_membership()
RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
  is_deleted TIMESTAMPTZ;
BEGIN
  SELECT u.deleted_at INTO is_deleted
  FROM sys_user u
  WHERE u.id = NEW.user_id
  FOR SHARE;

  IF NOT FOUND THEN
    RAISE EXCEPTION 'user % does not exist', NEW.user_id USING ERRCODE = '23503';
  END IF;
  IF is_deleted IS NOT NULL THEN
    RAISE EXCEPTION 'user % is deleted', NEW.user_id USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_guard_deleted_user_membership ON sys_tenant_member;
CREATE TRIGGER trg_guard_deleted_user_membership
  BEFORE INSERT OR UPDATE ON sys_tenant_member
  FOR EACH ROW EXECUTE FUNCTION app_guard_deleted_user_membership();

COMMIT;
