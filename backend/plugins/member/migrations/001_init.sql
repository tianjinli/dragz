-- member plugin bootstrap schema (4 tables).
-- Plugin migrations do not auto-apply RLS: every tenant table declares
-- tenant_id, ENABLE/FORCE ROW LEVEL SECURITY, the tenant_isolation policy and
-- the tenant/updated_at triggers explicitly. app_rls_bypass,
-- app_current_tenant_id, app_fill_tenant_id and app_touch_updated_at are
-- installed by the core baseline migration.

-- Global member account (platform-level identity, no tenant_id, no RLS).
CREATE TABLE IF NOT EXISTS member_user (
  id BIGSERIAL PRIMARY KEY,
  nickname VARCHAR(64) NOT NULL DEFAULT '',
  avatar_file_id BIGINT NULL,
  mobile VARCHAR(32) NOT NULL DEFAULT '',
  email VARCHAR(255) NOT NULL DEFAULT '',
  gender SMALLINT NOT NULL DEFAULT 0,
  birthday DATE NULL,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  registered_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  last_login_at TIMESTAMPTZ NULL,
  remark VARCHAR(500) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), created_by BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), updated_by BIGINT NOT NULL DEFAULT 0,
  deleted_at TIMESTAMPTZ NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS uk_member_user_mobile
  ON member_user (mobile) WHERE mobile <> '' AND deleted_at IS NULL;
-- Case-insensitive unique email (empty emails exempt) and a registration-time
-- filter index for the platform member list.
CREATE UNIQUE INDEX IF NOT EXISTS uk_member_user_email
  ON member_user (lower(email)) WHERE email <> '' AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_member_user_registered
  ON member_user (registered_at) WHERE deleted_at IS NULL;
-- member_user is global (no RLS) but still needs updated_at touched on UPDATE.
CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON member_user
  FOR EACH ROW EXECUTE FUNCTION app_touch_updated_at();

-- Tenant-scoped level definitions.
CREATE TABLE IF NOT EXISTS member_level (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL,
  code VARCHAR(32) NOT NULL,
  name VARCHAR(64) NOT NULL,
  min_growth BIGINT NOT NULL DEFAULT 0 CHECK (min_growth >= 0),
  discount_rate NUMERIC(5,2) NOT NULL DEFAULT 100.00 CHECK (discount_rate > 0 AND discount_rate <= 100),
  points_rate NUMERIC(5,2) NOT NULL DEFAULT 1.00 CHECK (points_rate >= 0),
  benefits JSONB NOT NULL DEFAULT '[]'::jsonb,
  is_default BOOLEAN NOT NULL DEFAULT FALSE,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  remark VARCHAR(500) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), created_by BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), updated_by BIGINT NOT NULL DEFAULT 0,
  deleted_at TIMESTAMPTZ NULL,
  UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX IF NOT EXISTS uk_member_level_code
  ON member_level (tenant_id, code) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uk_member_level_growth
  ON member_level (tenant_id, min_growth) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uk_member_level_default
  ON member_level (tenant_id) WHERE is_default AND deleted_at IS NULL;

-- Tenant-scoped membership / balance (1:1 with member_user inside a tenant).
-- points/growth are BIGINT: signed balances can exceed INT4's ~2.1e9 cap.
-- source_channel is the materialized list filter (see member_source_channel).
CREATE TABLE IF NOT EXISTS member_tenant_member (
  tenant_id BIGINT NOT NULL,
  member_user_id BIGINT NOT NULL,
  level_id BIGINT NOT NULL,
  growth BIGINT NOT NULL DEFAULT 0 CHECK (growth >= 0),
  points BIGINT NOT NULL DEFAULT 0 CHECK (points >= 0),
  source VARCHAR(16) NOT NULL DEFAULT 'manual'
    CHECK (source IN ('manual', 'import', 'register', 'order')),
  source_channel VARCHAR(32) NOT NULL DEFAULT '',
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  joined_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  last_active_at TIMESTAMPTZ NULL,
  remark VARCHAR(500) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), created_by BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), updated_by BIGINT NOT NULL DEFAULT 0,
  deleted_at TIMESTAMPTZ NULL,
  PRIMARY KEY (tenant_id, member_user_id),
  FOREIGN KEY (member_user_id) REFERENCES member_user (id),
  FOREIGN KEY (tenant_id, level_id) REFERENCES member_level (tenant_id, id)
);
-- Tenant member list / count filter deleted_at IS NULL and order by
-- joined_at DESC, member_user_id DESC. Partial indexes drop tombstones and let
-- the count stay index-only; idx_member_tenant_user stays unpartial because it
-- also backs the member_user foreign-key check.
CREATE INDEX IF NOT EXISTS idx_member_tenant_level
  ON member_tenant_member (tenant_id, level_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_member_tenant_user  ON member_tenant_member (member_user_id);
CREATE INDEX IF NOT EXISTS idx_member_tenant_joined
  ON member_tenant_member (tenant_id, joined_at DESC, member_user_id DESC)
  WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_member_tenant_channel
  ON member_tenant_member (tenant_id, source_channel, joined_at DESC, member_user_id DESC)
  WHERE deleted_at IS NULL;

-- Append-only points / growth ledger. Deltas/after balances are BIGINT
-- because negative adjustments are signed and balances exceed INT4.
CREATE TABLE IF NOT EXISTS member_ledger (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL,
  member_user_id BIGINT NOT NULL,
  biz_type VARCHAR(24) NOT NULL
    CHECK (biz_type IN ('register_gift', 'order_earn', 'order_redeem', 'order_refund', 'admin_adjust', 'expire')),
  biz_no VARCHAR(64) NOT NULL DEFAULT '',
  points_delta BIGINT NOT NULL DEFAULT 0,
  growth_delta BIGINT NOT NULL DEFAULT 0,
  points_after BIGINT NOT NULL,
  growth_after BIGINT NOT NULL,
  level_id_after BIGINT NULL,
  remark VARCHAR(255) NOT NULL DEFAULT '',
  operator_id BIGINT NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  FOREIGN KEY (tenant_id, member_user_id) REFERENCES member_tenant_member (tenant_id, member_user_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS uk_member_ledger_biz
  ON member_ledger (tenant_id, biz_type, biz_no) WHERE biz_no <> '';
CREATE INDEX IF NOT EXISTS idx_member_ledger_member
  ON member_ledger (tenant_id, member_user_id, id DESC);

-- RLS + triggers on every tenant table.
ALTER TABLE member_level ENABLE ROW LEVEL SECURITY;
ALTER TABLE member_level FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON member_level
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id());
CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON member_level
  FOR EACH ROW EXECUTE FUNCTION app_fill_tenant_id();
CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON member_level
  FOR EACH ROW EXECUTE FUNCTION app_touch_updated_at();

ALTER TABLE member_tenant_member ENABLE ROW LEVEL SECURITY;
ALTER TABLE member_tenant_member FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON member_tenant_member
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id());
CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON member_tenant_member
  FOR EACH ROW EXECUTE FUNCTION app_fill_tenant_id();
CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON member_tenant_member
  FOR EACH ROW EXECUTE FUNCTION app_touch_updated_at();

ALTER TABLE member_ledger ENABLE ROW LEVEL SECURITY;
ALTER TABLE member_ledger FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON member_ledger
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id());
CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON member_ledger
  FOR EACH ROW EXECUTE FUNCTION app_fill_tenant_id();

CREATE OR REPLACE FUNCTION member_ledger_append_only() RETURNS trigger AS $$
BEGIN
  RAISE EXCEPTION 'member_ledger is append-only';
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_member_ledger_append_only BEFORE UPDATE OR DELETE ON member_ledger
  FOR EACH ROW EXECUTE FUNCTION member_ledger_append_only();

-- Materialized source channel. Channel precedence:
-- wechat/wecom -> wechat, alipay, douyin, else the smallest live provider type;
-- without a live member binding: mobile -> email -> the link's own source.
CREATE OR REPLACE FUNCTION member_source_channel(p_member_user_id BIGINT, p_source TEXT)
RETURNS VARCHAR(32) AS $$
DECLARE
  v_provider TEXT;
  v_mobile TEXT;
  v_email TEXT;
BEGIN
  SELECT CASE
      WHEN bool_or(p.provider_type IN ('wechat', 'wecom')) THEN 'wechat'
      WHEN bool_or(p.provider_type = 'alipay') THEN 'alipay'
      WHEN bool_or(p.provider_type = 'douyin') THEN 'douyin'
      ELSE MIN(p.provider_type)
    END
    INTO v_provider
  FROM sys_social_user i
  JOIN sys_social_provider p ON p.id = i.provider_id
  WHERE i.user_id = p_member_user_id
    AND i.user_type = 'member'
    AND p.user_type = 'member'
    AND p.deleted_at IS NULL;
  IF v_provider IS NOT NULL THEN
    RETURN left(v_provider, 32);
  END IF;
  SELECT mobile, email INTO v_mobile, v_email
  FROM member_user WHERE id = p_member_user_id;
  IF COALESCE(v_mobile, '') <> '' THEN
    RETURN 'mobile';
  END IF;
  IF COALESCE(v_email, '') <> '' THEN
    RETURN 'email';
  END IF;
  RETURN left(COALESCE(p_source, ''), 32);
END;
$$ LANGUAGE plpgsql STABLE;

-- SECURITY DEFINER + app.rls_bypass: member_user and sys_social_* are global
-- (no RLS) while member_tenant_member is FORCE RLS, so a trigger fired by a
-- tenant-scoped session (or by the platform console) must be able to refresh
-- every tenant link of that member. set_config(..., true) is transaction-local,
-- so the previous bypass value is saved and restored around the UPDATE.
CREATE OR REPLACE FUNCTION member_refresh_source_channel(p_member_user_id BIGINT)
RETURNS void AS $$
DECLARE
  v_prev TEXT;
BEGIN
  IF p_member_user_id IS NULL OR p_member_user_id <= 0 THEN
    RETURN;
  END IF;
  v_prev := COALESCE(current_setting('app.rls_bypass', true), '');
  PERFORM set_config('app.rls_bypass', 'on', true);
  BEGIN
    UPDATE member_tenant_member
       SET source_channel = member_source_channel(member_user_id, source)
     WHERE member_user_id = p_member_user_id
       AND source_channel IS DISTINCT FROM member_source_channel(member_user_id, source);
  EXCEPTION WHEN OTHERS THEN
    PERFORM set_config('app.rls_bypass', v_prev, true);
    RAISE;
  END;
  PERFORM set_config('app.rls_bypass', v_prev, true);
END;
$$ LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp;

CREATE OR REPLACE FUNCTION member_refresh_provider_channel(p_provider_id BIGINT)
RETURNS void AS $$
DECLARE
  v_prev TEXT;
BEGIN
  IF p_provider_id IS NULL OR p_provider_id <= 0 THEN
    RETURN;
  END IF;
  v_prev := COALESCE(current_setting('app.rls_bypass', true), '');
  PERFORM set_config('app.rls_bypass', 'on', true);
  BEGIN
    UPDATE member_tenant_member
       SET source_channel = member_source_channel(member_user_id, source)
     WHERE member_user_id IN (
             SELECT DISTINCT i.user_id FROM sys_social_user i
             WHERE i.provider_id = p_provider_id AND i.user_type = 'member'
           )
       AND source_channel IS DISTINCT FROM member_source_channel(member_user_id, source);
  EXCEPTION WHEN OTHERS THEN
    PERFORM set_config('app.rls_bypass', v_prev, true);
    RAISE;
  END;
  PERFORM set_config('app.rls_bypass', v_prev, true);
END;
$$ LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp;

CREATE OR REPLACE FUNCTION member_tenant_member_set_channel() RETURNS trigger AS $$
BEGIN
  NEW.source_channel := member_source_channel(NEW.member_user_id, NEW.source);
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION member_user_refresh_channel() RETURNS trigger AS $$
BEGIN
  PERFORM member_refresh_source_channel(NEW.id);
  RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION member_social_user_refresh_channel() RETURNS trigger AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF NEW.user_type = 'member' THEN
      PERFORM member_refresh_source_channel(NEW.user_id);
    END IF;
  ELSIF TG_OP = 'DELETE' THEN
    IF OLD.user_type = 'member' THEN
      PERFORM member_refresh_source_channel(OLD.user_id);
    END IF;
  ELSE
    IF OLD.user_type = 'member' THEN
      PERFORM member_refresh_source_channel(OLD.user_id);
    END IF;
    IF NEW.user_type = 'member'
       AND (NEW.user_id IS DISTINCT FROM OLD.user_id OR OLD.user_type <> 'member') THEN
      PERFORM member_refresh_source_channel(NEW.user_id);
    END IF;
  END IF;
  RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION member_social_provider_refresh_channel() RETURNS trigger AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN
    IF OLD.user_type = 'member' THEN
      PERFORM member_refresh_provider_channel(OLD.id);
    END IF;
  ELSE
    IF OLD.user_type = 'member' OR NEW.user_type = 'member' THEN
      PERFORM member_refresh_provider_channel(OLD.id);
    END IF;
  END IF;
  RETURN NULL;
END;
$$ LANGUAGE plpgsql;

-- Backfill existing links before the triggers take over.
UPDATE member_tenant_member
   SET source_channel = member_source_channel(member_user_id, source)
 WHERE source_channel IS DISTINCT FROM member_source_channel(member_user_id, source);

CREATE TRIGGER trg_member_tenant_source_channel
  BEFORE INSERT OR UPDATE OF source ON member_tenant_member
  FOR EACH ROW EXECUTE FUNCTION member_tenant_member_set_channel();

CREATE TRIGGER trg_member_user_refresh_channel
  AFTER UPDATE OF mobile, email ON member_user
  FOR EACH ROW
  WHEN (OLD.mobile IS DISTINCT FROM NEW.mobile OR OLD.email IS DISTINCT FROM NEW.email)
  EXECUTE FUNCTION member_user_refresh_channel();

-- Only identity columns matter for the channel; login bookkeeping updates
-- (last_login_at, profile_json, ...) must not fire a refresh.
CREATE TRIGGER trg_social_user_member_channel
  AFTER INSERT OR UPDATE OF provider_id, user_id, user_type OR DELETE ON sys_social_user
  FOR EACH ROW EXECUTE FUNCTION member_social_user_refresh_channel();

CREATE TRIGGER trg_social_provider_member_channel
  AFTER UPDATE OF provider_type, deleted_at, user_type OR DELETE ON sys_social_provider
  FOR EACH ROW EXECUTE FUNCTION member_social_provider_refresh_channel();

-- Refresh functions run as the schema owner with RLS bypass; do not expose
-- them to arbitrary roles.
REVOKE ALL ON FUNCTION member_refresh_source_channel(BIGINT) FROM PUBLIC;
REVOKE ALL ON FUNCTION member_refresh_provider_channel(BIGINT) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION member_refresh_source_channel(BIGINT) TO dragz_app, dragz_platform;
GRANT EXECUTE ON FUNCTION member_refresh_provider_channel(BIGINT) TO dragz_app, dragz_platform;
