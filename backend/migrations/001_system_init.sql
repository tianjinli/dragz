-- Consolidated core schema baseline.
--
-- This single file replaces the former 001..013 migration chain (002 seed
-- mobile-change SMS template, 003 oauth audit log, 004 oauth hardening, 005
-- social config cleanup, 006 oauth audit location, 007 auth provider remark,
-- 008 rename social bind log, 009 rename social tables, 010 operation-log
-- module check, 011 plugin table guards, 012 plugin audit catalog, 013 plugin
-- tenant settings) and the later 002_social_provider_one_enabled incremental
-- migration (at most one enabled social config per (user_type, provider_type)):
-- it creates the final schema, seed rows,
-- functions, triggers, indexes, constraints and RLS policies directly. Apply it
-- to an empty database; admin-api records it in schema_migration and refuses to
-- start if its checksum changes, so any future schema change must be a new
-- NNN_snake_name.sql file.
--
-- BEGIN/COMMIT and the RLS bypass setting are required: the file also runs
-- when applied by the non-superuser dragz_migrate role, and every seed row
-- must be inserted regardless of tenant policies.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

SET LOCAL statement_timeout = 0;
SET LOCAL lock_timeout = 0;
SET LOCAL idle_in_transaction_session_timeout = 0;
SET LOCAL client_encoding = 'UTF8';
SET LOCAL standard_conforming_strings = on;
SET LOCAL check_function_bodies = false;
SET LOCAL xmloption = content;
SET LOCAL client_min_messages = warning;

-- Name: app_check_department_parent_tenant(); Type: FUNCTION; Schema: public; Owner: -

CREATE FUNCTION public.app_check_department_parent_tenant() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
  current_tenant BIGINT;
BEGIN
  IF NEW.parent_id IS NULL OR NEW.parent_id = 0 THEN
    RETURN NEW;
  END IF;
  -- Trigger names sort alphabetically: trg_department_parent_tenant runs
  -- before trg_fill_tenant_id, so NEW.tenant_id is still NULL on a normal
  -- INSERT. Resolve the tenant from the session before comparing parents,
  -- otherwise every child insert is rejected as "outside tenant <NULL>".
  current_tenant := NEW.tenant_id;
  IF current_tenant IS NULL OR current_tenant = 0 THEN
    current_tenant := app_current_tenant_id();
  END IF;
  IF current_tenant IS NULL OR current_tenant = 0 THEN
    -- Let app_fill_tenant_id (or the NOT NULL column) report a missing tenant.
    RETURN NEW;
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM sys_department parent
    WHERE parent.id = NEW.parent_id AND parent.tenant_id = current_tenant
  ) THEN
    RAISE EXCEPTION 'department % references parent % outside tenant %',
      NEW.id, NEW.parent_id, current_tenant
      USING ERRCODE = '23503';
  END IF;
  RETURN NEW;
END;
$$;

-- Name: app_current_tenant_id(); Type: FUNCTION; Schema: public; Owner: -

CREATE FUNCTION public.app_current_tenant_id() RETURNS bigint
    LANGUAGE sql STABLE
    AS $$
  SELECT CASE
    WHEN current_setting('app.tenant_id', true) IS NULL THEN NULL
    WHEN btrim(current_setting('app.tenant_id', true)) = '' THEN NULL
    ELSE btrim(current_setting('app.tenant_id', true))::BIGINT
  END
$$;

-- Name: app_fill_tenant_id(); Type: FUNCTION; Schema: public; Owner: -

CREATE FUNCTION public.app_fill_tenant_id() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
  current_tenant BIGINT;
BEGIN
  IF NEW.tenant_id IS NULL OR NEW.tenant_id = 0 THEN
    current_tenant := app_current_tenant_id();
    IF current_tenant IS NULL OR current_tenant = 0 THEN
      RAISE EXCEPTION 'app.tenant_id is not set; refusing to guess a tenant for %', TG_TABLE_NAME
        USING ERRCODE = '23502';
    END IF;
    NEW.tenant_id := current_tenant;
  END IF;
  RETURN NEW;
END;
$$;

-- Name: app_guard_deleted_user_membership(); Type: FUNCTION; Schema: public; Owner: -

CREATE FUNCTION public.app_guard_deleted_user_membership() RETURNS trigger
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

-- Name: app_rls_bypass(); Type: FUNCTION; Schema: public; Owner: -

CREATE FUNCTION public.app_rls_bypass() RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
  SELECT lower(COALESCE(current_setting('app.rls_bypass', true), '')) IN ('on', 'true', '1')
$$;

-- Name: app_touch_updated_at(); Type: FUNCTION; Schema: public; Owner: -

CREATE FUNCTION public.app_touch_updated_at() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
  IF NEW.updated_at IS NOT DISTINCT FROM OLD.updated_at THEN
    NEW.updated_at := NOW();
  END IF;
  RETURN NEW;
END;
$$;

-- Name: dragz_audit_action_valid(text); Type: FUNCTION; Schema: public; Owner: -

CREATE FUNCTION public.dragz_audit_action_valid(p_action text) RETURNS boolean
    LANGUAGE sql STABLE
    SET search_path TO 'public', 'pg_temp'
    AS $$
  SELECT EXISTS (
    SELECT 1 FROM public.sys_audit_catalog
    WHERE kind = 'action' AND code = p_action
  );
$$;

-- Name: dragz_audit_module_valid(text); Type: FUNCTION; Schema: public; Owner: -

CREATE FUNCTION public.dragz_audit_module_valid(p_module text) RETURNS boolean
    LANGUAGE sql STABLE
    SET search_path TO 'public', 'pg_temp'
    AS $$
  SELECT EXISTS (
    SELECT 1 FROM public.sys_audit_catalog
    WHERE kind = 'module' AND code = p_module
  );
$$;

-- Name: dragz_count_unread_notices(bigint); Type: FUNCTION; Schema: public; Owner: -

CREATE FUNCTION public.dragz_count_unread_notices(p_user_id bigint) RETURNS bigint
    LANGUAGE plpgsql STABLE
    SET search_path TO 'public', 'pg_temp'
    AS $_$
DECLARE
  v_count bigint := 0;
BEGIN
  IF to_regclass('public.sys_notice') IS NULL
     OR to_regclass('public.sys_notice_read') IS NULL THEN
    RETURN 0;
  END IF;
  EXECUTE $q$
    SELECT COUNT(*) FROM sys_notice n
    WHERE n.deleted_at IS NULL AND n.status = 'published'
      AND (n.publish_at IS NULL OR n.publish_at <= NOW())
      AND NOT EXISTS (
        SELECT 1 FROM sys_notice_read nr
        WHERE nr.notice_id = n.id AND nr.user_id = $1)
  $q$ INTO v_count USING p_user_id;
  RETURN v_count;
END;
$_$;

-- Name: dragz_count_unread_notifications(bigint); Type: FUNCTION; Schema: public; Owner: -

CREATE FUNCTION public.dragz_count_unread_notifications(p_user_id bigint) RETURNS bigint
    LANGUAGE plpgsql STABLE
    SET search_path TO 'public', 'pg_temp'
    AS $_$
DECLARE
  v_count bigint := 0;
BEGIN
  IF to_regclass('public.sys_notification') IS NULL THEN
    RETURN 0;
  END IF;
  EXECUTE $q$
    SELECT COUNT(*) FROM sys_notification nt
    WHERE nt.user_id = $1 AND nt.read_at IS NULL
  $q$ INTO v_count USING p_user_id;
  RETURN v_count;
END;
$_$;

-- Name: dragz_delete_tenant_inbox(bigint, bigint); Type: FUNCTION; Schema: public; Owner: -

CREATE FUNCTION public.dragz_delete_tenant_inbox(p_tenant_id bigint, p_user_id bigint) RETURNS void
    LANGUAGE plpgsql
    SET search_path TO 'public', 'pg_temp'
    AS $_$
BEGIN
  IF to_regclass('public.sys_notification') IS NOT NULL THEN
    EXECUTE $q$
      DELETE FROM sys_notification WHERE tenant_id = $1 AND user_id = $2
    $q$ USING p_tenant_id, p_user_id;
  END IF;
  IF to_regclass('public.sys_notice_read') IS NOT NULL THEN
    EXECUTE $q$
      DELETE FROM sys_notice_read WHERE tenant_id = $1 AND user_id = $2
    $q$ USING p_tenant_id, p_user_id;
  END IF;
END;
$_$;

-- Name: dragz_notify_invite_user(bigint, bigint, text, text, text); Type: FUNCTION; Schema: public; Owner: -

CREATE FUNCTION public.dragz_notify_invite_user(p_tenant_id bigint, p_user_id bigint, p_title text, p_content text, p_biz_id text) RETURNS void
    LANGUAGE plpgsql
    SET search_path TO 'public', 'pg_temp'
    AS $$
BEGIN
  IF to_regclass('public.sys_notification') IS NULL THEN
    RETURN;
  END IF;
  IF EXISTS (
    SELECT 1 FROM sys_notification
    WHERE user_id = p_user_id AND biz_type = 'tenant_invite' AND biz_id = p_biz_id
  ) THEN
    RETURN;
  END IF;
  INSERT INTO sys_notification (tenant_id, user_id, channel, title, content, biz_type, biz_id)
  VALUES (p_tenant_id, p_user_id, 'invite', p_title, p_content, 'tenant_invite', p_biz_id);
END;
$$;

-- Name: ensure_default_storage_config(); Type: FUNCTION; Schema: public; Owner: -

CREATE FUNCTION public.ensure_default_storage_config() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM public.sys_storage_config
    WHERE is_default = TRUE AND enabled = TRUE AND deleted_at IS NULL
  ) THEN
    RAISE EXCEPTION 'at least one enabled default storage configuration is required';
  END IF;
  RETURN NULL;
END;
$$;

-- Name: menu_parent_is_descendant(bigint, bigint); Type: FUNCTION; Schema: public; Owner: -

CREATE FUNCTION public.sys_social_user_check_provider_type() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM public.sys_social_provider p
                 WHERE p.id = NEW.provider_id AND p.user_type = NEW.user_type) THEN
    RAISE EXCEPTION 'social_user user_type % does not match provider %', NEW.user_type, NEW.provider_id;
  END IF;
  RETURN NEW;
END;
$$;

CREATE FUNCTION public.menu_parent_is_descendant(p_menu_id bigint, p_parent_id bigint) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
  WITH RECURSIVE descendants AS (
    SELECT id FROM sys_menu WHERE parent_id = p_menu_id AND deleted_at IS NULL
    UNION ALL
    SELECT m.id FROM sys_menu m INNER JOIN descendants d ON m.parent_id = d.id
    WHERE m.deleted_at IS NULL
  )
  SELECT EXISTS(SELECT 1 FROM descendants WHERE id = p_parent_id);
$$;

SET default_tablespace = '';

SET default_table_access_method = heap;

-- Name: sys_audit_catalog; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_audit_catalog (
    kind text NOT NULL,
    code text NOT NULL,
    label_zh text DEFAULT ''::text NOT NULL,
    label_en text DEFAULT ''::text NOT NULL,
    owner_plugin text DEFAULT ''::text NOT NULL,
    CONSTRAINT sys_audit_catalog_kind_check CHECK ((kind = ANY (ARRAY['module'::text, 'action'::text])))
);

-- Name: sys_config; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_config (
    id bigint NOT NULL,
    config_group character varying(64) NOT NULL,
    config_key character varying(128) NOT NULL,
    name character varying(128) NOT NULL,
    value_type character varying(32) DEFAULT 'string'::character varying NOT NULL,
    config_value text NOT NULL,
    default_value text,
    is_secret boolean DEFAULT false NOT NULL,
    is_readonly boolean DEFAULT false NOT NULL,
    effect_mode character varying(32) DEFAULT 'immediate'::character varying NOT NULL,
    remark character varying(500) DEFAULT ''::character varying NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL,
    tenant_overridable boolean DEFAULT false NOT NULL,
    owner_plugin character varying(32) DEFAULT ''::character varying NOT NULL,
    plugin_meta jsonb DEFAULT '{}'::jsonb NOT NULL
);

-- Name: sys_config_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_config_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_config_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_config_id_seq OWNED BY public.sys_config.id;

-- Name: sys_config_log; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_config_log (
    id bigint NOT NULL,
    config_type character varying(32) NOT NULL,
    config_key character varying(128) NOT NULL,
    operator_id bigint NOT NULL,
    before_json jsonb,
    after_json jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    tenant_id bigint DEFAULT 0 NOT NULL
);

ALTER TABLE ONLY public.sys_config_log FORCE ROW LEVEL SECURITY;

-- Name: sys_config_log_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_config_log_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_config_log_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_config_log_id_seq OWNED BY public.sys_config_log.id;

-- Name: sys_department; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_department (
    id bigint NOT NULL,
    parent_id bigint DEFAULT 0 NOT NULL,
    ancestors character varying(1000) DEFAULT ''::character varying NOT NULL,
    code character varying(64) NOT NULL,
    name character varying(128) NOT NULL,
    leader_user_id bigint,
    sort integer DEFAULT 0 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    tenant_id bigint NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL,
    remark character varying(500) DEFAULT ''::character varying NOT NULL
);

ALTER TABLE ONLY public.sys_department FORCE ROW LEVEL SECURITY;

-- Name: sys_department_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_department_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_department_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_department_id_seq OWNED BY public.sys_department.id;

-- Name: sys_dict_item; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_dict_item (
    id bigint NOT NULL,
    dict_type_id bigint NOT NULL,
    label character varying(128) NOT NULL,
    value character varying(255) NOT NULL,
    color character varying(32) DEFAULT ''::character varying NOT NULL,
    css_class character varying(128) DEFAULT ''::character varying NOT NULL,
    sort integer DEFAULT 0 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    is_default boolean DEFAULT false NOT NULL,
    remark character varying(500) DEFAULT ''::character varying NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL
);

-- Name: sys_dict_item_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_dict_item_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_dict_item_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_dict_item_id_seq OWNED BY public.sys_dict_item.id;

-- Name: sys_dict_type; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_dict_type (
    id bigint NOT NULL,
    code character varying(128) NOT NULL,
    name character varying(128) NOT NULL,
    display_type character varying(32) DEFAULT 'segmented'::character varying NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    is_system boolean DEFAULT false NOT NULL,
    remark character varying(500) DEFAULT ''::character varying NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL
);

-- Name: sys_dict_type_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_dict_type_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_dict_type_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_dict_type_id_seq OWNED BY public.sys_dict_type.id;

-- Name: sys_file; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_file (
    id bigint NOT NULL,
    storage_id bigint NOT NULL,
    original_name character varying(500) NOT NULL,
    object_key character varying(1000) NOT NULL,
    extension character varying(32) DEFAULT ''::character varying NOT NULL,
    mime_type character varying(255) DEFAULT 'application/octet-stream'::character varying NOT NULL,
    size bigint DEFAULT 0 NOT NULL,
    sha256 character(64) DEFAULT ''::bpchar NOT NULL,
    access_type character varying(16) DEFAULT 'private'::character varying NOT NULL,
    status character varying(32) DEFAULT 'pending'::character varying NOT NULL,
    uploader_id bigint NOT NULL,
    uploaded_at timestamp with time zone,
    recycle_at timestamp with time zone,
    purge_after timestamp with time zone,
    purge_error character varying(1000) DEFAULT ''::character varying NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    tenant_id bigint NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL,
    quota_consumed boolean DEFAULT false NOT NULL
);

ALTER TABLE ONLY public.sys_file FORCE ROW LEVEL SECURITY;

-- Name: sys_file_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_file_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_file_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_file_id_seq OWNED BY public.sys_file.id;

-- Name: sys_file_reference; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_file_reference (
    id bigint NOT NULL,
    file_id bigint NOT NULL,
    business_type character varying(64) NOT NULL,
    business_id character varying(128) NOT NULL,
    field_name character varying(64) DEFAULT 'attachments'::character varying NOT NULL,
    created_by bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    tenant_id bigint NOT NULL
);

ALTER TABLE ONLY public.sys_file_reference FORCE ROW LEVEL SECURITY;

-- Name: sys_file_reference_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_file_reference_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_file_reference_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_file_reference_id_seq OWNED BY public.sys_file_reference.id;

-- Name: sys_scheduled_job_log; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_scheduled_job_log (
    id bigint NOT NULL,
    job_id bigint NOT NULL,
    trigger_type character varying(32) NOT NULL,
    started_at timestamp with time zone NOT NULL,
    finished_at timestamp with time zone,
    success boolean,
    attempt integer DEFAULT 1 NOT NULL,
    output text,
    error_message text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL
);

-- Name: sys_job_log_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_job_log_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_job_log_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_job_log_id_seq OWNED BY public.sys_scheduled_job_log.id;

-- Name: sys_login_log; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_login_log (
    id bigint NOT NULL,
    user_id bigint,
    username character varying(64) NOT NULL,
    login_method character varying(32) DEFAULT 'password'::character varying NOT NULL,
    success boolean NOT NULL,
    failure_reason character varying(255) DEFAULT ''::character varying NOT NULL,
    ip character varying(64) DEFAULT ''::character varying NOT NULL,
    location character varying(255) DEFAULT ''::character varying NOT NULL,
    user_agent character varying(1000) DEFAULT ''::character varying NOT NULL,
    device_type character varying(64) DEFAULT ''::character varying NOT NULL,
    os character varying(128) DEFAULT ''::character varying NOT NULL,
    browser character varying(128) DEFAULT ''::character varying NOT NULL,
    is_suspicious boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    tenant_id bigint DEFAULT 0 NOT NULL
);

ALTER TABLE ONLY public.sys_login_log FORCE ROW LEVEL SECURITY;

-- Name: sys_login_log_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_login_log_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_login_log_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_login_log_id_seq OWNED BY public.sys_login_log.id;

-- Name: sys_mail_config; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_mail_config (
    id bigint NOT NULL,
    name character varying(128) NOT NULL,
    smtp_host character varying(255) DEFAULT ''::character varying NOT NULL,
    smtp_port integer DEFAULT 465 NOT NULL,
    encryption character varying(16) DEFAULT 'tls'::character varying NOT NULL,
    username character varying(255) DEFAULT ''::character varying NOT NULL,
    password_encrypted text DEFAULT ''::text NOT NULL,
    is_default boolean DEFAULT false NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL,
    deleted_at timestamp with time zone,
    sender_name character varying(128) DEFAULT ''::character varying NOT NULL,
    sender_email character varying(255) DEFAULT ''::character varying NOT NULL,
    CONSTRAINT ck_mail_config_default_enabled CHECK (((NOT is_default) OR enabled)),
    CONSTRAINT ck_mail_config_encryption CHECK (((encryption)::text = ANY (ARRAY[('tls'::character varying)::text, ('starttls'::character varying)::text])))
);

-- Name: sys_mail_config_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_mail_config_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_mail_config_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_mail_config_id_seq OWNED BY public.sys_mail_config.id;

-- Name: sys_mail_log; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_mail_log (
    id bigint NOT NULL,
    tenant_id bigint DEFAULT 0 NOT NULL,
    source character varying(32) DEFAULT ''::character varying NOT NULL,
    recipient character varying(255) DEFAULT ''::character varying NOT NULL,
    subject character varying(255) DEFAULT ''::character varying NOT NULL,
    status character varying(16) NOT NULL,
    error character varying(1000) DEFAULT ''::character varying NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    content text DEFAULT ''::text NOT NULL,
    mail_config_id bigint DEFAULT 0 NOT NULL,
    sent_at timestamp with time zone,
    template_code character varying(100) DEFAULT ''::character varying NOT NULL,
    template_lang character varying(16) DEFAULT ''::character varying NOT NULL,
    mail_config_name character varying(128) DEFAULT ''::character varying NOT NULL
);

ALTER TABLE ONLY public.sys_mail_log FORCE ROW LEVEL SECURITY;

-- Name: COLUMN sys_mail_log.status; Type: COMMENT; Schema: public; Owner: -

COMMENT ON COLUMN public.sys_mail_log.status IS 'Delivery outcome: sent | failed | skipped. No default: the caller must state the result.';

-- Name: sys_mail_log_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_mail_log_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_mail_log_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_mail_log_id_seq OWNED BY public.sys_mail_log.id;

-- Name: sys_mail_template; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_mail_template (
    id bigint NOT NULL,
    code character varying(100) NOT NULL,
    category character varying(32) DEFAULT ''::character varying NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL
);

-- Name: sys_mail_template_content; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_mail_template_content (
    id bigint NOT NULL,
    template_id bigint NOT NULL,
    lang character varying(16) NOT NULL,
    subject character varying(500) DEFAULT ''::character varying NOT NULL,
    content text DEFAULT ''::text NOT NULL,
    text_content text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL
);

-- Name: sys_mail_template_content_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_mail_template_content_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_mail_template_content_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_mail_template_content_id_seq OWNED BY public.sys_mail_template_content.id;

-- Name: sys_mail_template_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_mail_template_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_mail_template_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_mail_template_id_seq OWNED BY public.sys_mail_template.id;

-- Name: sys_menu; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_menu (
    id bigint NOT NULL,
    parent_id bigint DEFAULT 0 NOT NULL,
    type character varying(16) NOT NULL,
    name character varying(128) NOT NULL,
    code character varying(128) NOT NULL,
    route_path character varying(255) DEFAULT ''::character varying NOT NULL,
    component character varying(255) DEFAULT ''::character varying NOT NULL,
    redirect character varying(255) DEFAULT ''::character varying NOT NULL,
    icon character varying(128) DEFAULT ''::character varying NOT NULL,
    sort integer DEFAULT 0 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    plugin_id character varying(16) DEFAULT ''::character varying NOT NULL,
    managed boolean DEFAULT false NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    visible boolean DEFAULT true NOT NULL
);

-- Name: COLUMN sys_menu.visible; Type: COMMENT; Schema: public; Owner: -

COMMENT ON COLUMN public.sys_menu.visible IS 'Sidebar visibility. FALSE keeps the node routable and its buttons granted; enabled=FALSE hides it as well.';

-- Name: sys_menu_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_menu_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_menu_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_menu_id_seq OWNED BY public.sys_menu.id;

-- Name: sys_notice; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_notice (
    id bigint NOT NULL,
    title character varying(255) NOT NULL,
    notice_type character varying(32) DEFAULT 'notice'::character varying NOT NULL,
    priority character varying(16) DEFAULT 'normal'::character varying NOT NULL,
    content text NOT NULL,
    target_type character varying(32) DEFAULT 'all'::character varying NOT NULL,
    target_ids jsonb,
    status character varying(32) DEFAULT 'draft'::character varying NOT NULL,
    is_pinned boolean DEFAULT false NOT NULL,
    publish_at timestamp with time zone,
    published_by bigint,
    revoked_at timestamp with time zone,
    created_by bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    notified_at timestamp with time zone,
    tenant_id bigint NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL,
    revoked_by bigint DEFAULT 0 NOT NULL,
    CONSTRAINT ck_sys_notice_target CHECK ((((notice_type)::text <> 'notification'::text) OR ((target_type)::text <> 'all'::text)))
);

ALTER TABLE ONLY public.sys_notice FORCE ROW LEVEL SECURITY;

-- Name: sys_notice_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_notice_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_notice_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_notice_id_seq OWNED BY public.sys_notice.id;

-- Name: sys_notice_read; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_notice_read (
    notice_id bigint NOT NULL,
    user_id bigint NOT NULL,
    read_at timestamp with time zone DEFAULT now() NOT NULL,
    tenant_id bigint NOT NULL
);

ALTER TABLE ONLY public.sys_notice_read FORCE ROW LEVEL SECURITY;

-- Name: sys_notification; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_notification (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    channel character varying(32) NOT NULL,
    title character varying(255) NOT NULL,
    content text DEFAULT ''::text NOT NULL,
    biz_type character varying(64) DEFAULT ''::character varying NOT NULL,
    biz_id character varying(64) DEFAULT ''::character varying NOT NULL,
    read_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    tenant_id bigint NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL
);

ALTER TABLE ONLY public.sys_notification FORCE ROW LEVEL SECURITY;

-- Name: sys_notification_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_notification_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_notification_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_notification_id_seq OWNED BY public.sys_notification.id;

-- Name: sys_operation_log; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_operation_log (
    id bigint NOT NULL,
    user_id bigint,
    username character varying(64) DEFAULT ''::character varying NOT NULL,
    module character varying(64) NOT NULL,
    action character varying(64) NOT NULL,
    permission character varying(128) DEFAULT ''::character varying NOT NULL,
    method character varying(16) NOT NULL,
    path character varying(500) NOT NULL,
    target_type character varying(64) DEFAULT ''::character varying NOT NULL,
    target_id character varying(128) DEFAULT ''::character varying NOT NULL,
    target_name character varying(255) DEFAULT ''::character varying NOT NULL,
    request_id character varying(64) DEFAULT ''::character varying NOT NULL,
    ip character varying(64) DEFAULT ''::character varying NOT NULL,
    user_agent character varying(1000) DEFAULT ''::character varying NOT NULL,
    success boolean NOT NULL,
    status_code integer DEFAULT 200 NOT NULL,
    duration_ms bigint DEFAULT 0 NOT NULL,
    before_json jsonb,
    after_json jsonb,
    error_code character varying(64) DEFAULT ''::character varying NOT NULL,
    error_message character varying(1000) DEFAULT ''::character varying NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    tenant_id bigint NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    CONSTRAINT ck_sys_operation_log_action_catalog CHECK (public.dragz_audit_action_valid((action)::text)),
    CONSTRAINT ck_sys_operation_log_module_catalog CHECK (public.dragz_audit_module_valid((module)::text))
);

ALTER TABLE ONLY public.sys_operation_log FORCE ROW LEVEL SECURITY;

-- Name: sys_operation_log_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_operation_log_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_operation_log_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_operation_log_id_seq OWNED BY public.sys_operation_log.id;

-- Name: sys_page_view; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_page_view (
    id bigint NOT NULL,
    tenant_id bigint DEFAULT 0 NOT NULL,
    user_id bigint NOT NULL,
    path character varying(500) DEFAULT ''::character varying NOT NULL,
    ip character varying(64) DEFAULT ''::character varying NOT NULL,
    user_agent character varying(1000) DEFAULT ''::character varying NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

ALTER TABLE ONLY public.sys_page_view FORCE ROW LEVEL SECURITY;

-- Name: sys_page_view_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_page_view_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_page_view_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_page_view_id_seq OWNED BY public.sys_page_view.id;

-- Name: sys_plan; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_plan (
    id bigint NOT NULL,
    code character varying(64) NOT NULL,
    name character varying(128) NOT NULL,
    remark character varying(500) DEFAULT ''::character varying NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    sort integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    version integer DEFAULT 1 NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL
);

-- Name: sys_plan_entitlement; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_plan_entitlement (
    id bigint NOT NULL,
    plan_id bigint NOT NULL,
    entitlement_key character varying(128) NOT NULL,
    entitlement_value text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL
);

-- Name: sys_plan_entitlement_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_plan_entitlement_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_plan_entitlement_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_plan_entitlement_id_seq OWNED BY public.sys_plan_entitlement.id;

-- Name: sys_plan_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_plan_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_plan_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_plan_id_seq OWNED BY public.sys_plan.id;

-- Name: sys_plan_menu; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_plan_menu (
    plan_id bigint NOT NULL,
    menu_id bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

-- Name: sys_plan_version; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_plan_version (
    id bigint NOT NULL,
    plan_id bigint NOT NULL,
    version integer NOT NULL,
    snapshot jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

-- Name: sys_plan_version_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_plan_version_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_plan_version_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_plan_version_id_seq OWNED BY public.sys_plan_version.id;

-- Name: sys_position; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_position (
    id bigint NOT NULL,
    code character varying(64) NOT NULL,
    name character varying(128) NOT NULL,
    sort integer DEFAULT 0 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    remark character varying(500) DEFAULT ''::character varying NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    tenant_id bigint NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL
);

ALTER TABLE ONLY public.sys_position FORCE ROW LEVEL SECURITY;

-- Name: sys_position_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_position_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_position_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_position_id_seq OWNED BY public.sys_position.id;

-- Name: sys_refresh_token; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_refresh_token (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    token_hash character(64) NOT NULL,
    family_id character(36) NOT NULL,
    device_id character varying(128) DEFAULT ''::character varying NOT NULL,
    device_name character varying(255) DEFAULT ''::character varying NOT NULL,
    login_method character varying(32) DEFAULT 'password'::character varying NOT NULL,
    ip character varying(64) DEFAULT ''::character varying NOT NULL,
    user_agent character varying(1000) DEFAULT ''::character varying NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    last_used_at timestamp with time zone,
    revoked_at timestamp with time zone,
    revoke_reason character varying(255) DEFAULT ''::character varying NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    tenant_id bigint,
    created_by bigint DEFAULT 0 NOT NULL
);

-- Name: COLUMN sys_refresh_token.tenant_id; Type: COMMENT; Schema: public; Owner: -

COMMENT ON COLUMN public.sys_refresh_token.tenant_id IS 'Tenant the session was opened in. NULL only for tokens issued before 017.';

-- Name: sys_refresh_token_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_refresh_token_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_refresh_token_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_refresh_token_id_seq OWNED BY public.sys_refresh_token.id;

-- Name: sys_role; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_role (
    id bigint NOT NULL,
    code character varying(64) NOT NULL,
    name character varying(128) NOT NULL,
    data_scope smallint DEFAULT 1 NOT NULL,
    sort integer DEFAULT 0 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    is_system boolean DEFAULT false NOT NULL,
    remark character varying(500) DEFAULT ''::character varying NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    tenant_id bigint NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL
);

ALTER TABLE ONLY public.sys_role FORCE ROW LEVEL SECURITY;

-- Name: sys_role_department; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_role_department (
    role_id bigint NOT NULL,
    department_id bigint NOT NULL,
    tenant_id bigint NOT NULL
);

ALTER TABLE ONLY public.sys_role_department FORCE ROW LEVEL SECURITY;

-- Name: sys_role_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_role_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_role_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_role_id_seq OWNED BY public.sys_role.id;

-- Name: sys_role_menu; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_role_menu (
    role_id bigint NOT NULL,
    menu_id bigint NOT NULL,
    tenant_id bigint NOT NULL
);

ALTER TABLE ONLY public.sys_role_menu FORCE ROW LEVEL SECURITY;

-- Name: sys_scheduled_job; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_scheduled_job (
    id bigint NOT NULL,
    name character varying(128) NOT NULL,
    handler character varying(128) NOT NULL,
    cron_expression character varying(128) NOT NULL,
    payload jsonb,
    timeout_seconds integer DEFAULT 60 NOT NULL,
    max_retries integer DEFAULT 0 NOT NULL,
    enabled boolean DEFAULT false NOT NULL,
    last_run_at timestamp with time zone,
    next_run_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL
);

-- Name: COLUMN sys_scheduled_job.enabled; Type: COMMENT; Schema: public; Owner: -

COMMENT ON COLUMN public.sys_scheduled_job.enabled IS 'FALSE = disabled (not scheduled), TRUE = enabled. Manual runs stay available while disabled.';

-- Name: sys_scheduled_job_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_scheduled_job_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_scheduled_job_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_scheduled_job_id_seq OWNED BY public.sys_scheduled_job.id;

-- SMS gateway configuration (platform-global, no RLS). Several providers may
-- coexist; at most one enabled default. Credentials stay encrypted at rest.

-- Name: sys_sms_config; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_sms_config (
    id bigint NOT NULL,
    name character varying(128) NOT NULL,
    provider character varying(32) DEFAULT 'aliyun'::character varying NOT NULL,
    access_key_encrypted text DEFAULT ''::text NOT NULL,
    secret_key_encrypted text DEFAULT ''::text NOT NULL,
    sign_name character varying(128) DEFAULT ''::character varying NOT NULL,
    template_id character varying(128) DEFAULT ''::character varying NOT NULL,
    app_id character varying(128) DEFAULT ''::character varying NOT NULL,
    region character varying(64) DEFAULT ''::character varying NOT NULL,
    endpoint character varying(255) DEFAULT ''::character varying NOT NULL,
    is_default boolean DEFAULT false NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT ck_sms_config_default_enabled CHECK (((NOT is_default) OR enabled)),
    CONSTRAINT ck_sms_config_provider CHECK (((provider)::text = ANY (ARRAY[('aliyun'::character varying)::text, ('tencent'::character varying)::text, ('custom'::character varying)::text])))
);

-- Name: sys_sms_config_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_sms_config_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_sms_config_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_sms_config_id_seq OWNED BY public.sys_sms_config.id;

-- SMS scene template catalogue: one row per template registered in code
-- (internal/smstemplate); rows are seeded below and never created or deleted
-- from the UI. provider_template_id carries the optional per-scene override of
-- the gateway's default provider-side template id. Platform-global: no
-- tenant_id and no RLS.

-- Name: sys_sms_template; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_sms_template (
    id bigint NOT NULL,
    code character varying(100) NOT NULL,
    category character varying(32) DEFAULT ''::character varying NOT NULL,
    provider_template_id character varying(128) DEFAULT ''::character varying NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL
);

-- Per-language override for an SMS scene template. An absent row means "use
-- the code default" — the same layering as sys_mail_template_content.

-- Name: sys_sms_template_content; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_sms_template_content (
    id bigint NOT NULL,
    template_id bigint NOT NULL,
    lang character varying(16) NOT NULL,
    content text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL
);

-- Name: sys_sms_template_content_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_sms_template_content_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_sms_template_content_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_sms_template_content_id_seq OWNED BY public.sys_sms_template_content.id;

-- Name: sys_sms_template_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_sms_template_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_sms_template_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_sms_template_id_seq OWNED BY public.sys_sms_template.id;

-- Name: sys_social_bind_log; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_social_bind_log (
    id bigint NOT NULL,
    tenant_id bigint DEFAULT 0 NOT NULL,
    event character varying(32) NOT NULL,
    provider_id bigint DEFAULT 0 NOT NULL,
    provider_type character varying(32) DEFAULT ''::character varying NOT NULL,
    provider_name character varying(128) DEFAULT ''::character varying NOT NULL,
    user_id bigint DEFAULT 0 NOT NULL,
    username character varying(64) DEFAULT ''::character varying NOT NULL,
    external_user_id character varying(255) DEFAULT ''::character varying NOT NULL,
    success boolean DEFAULT true NOT NULL,
    failure_reason character varying(255) DEFAULT ''::character varying NOT NULL,
    ip character varying(64) DEFAULT ''::character varying NOT NULL,
    user_agent character varying(1000) DEFAULT ''::character varying NOT NULL,
    device_name character varying(128) DEFAULT ''::character varying NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    location character varying(255) DEFAULT ''::character varying NOT NULL,
    user_type character varying(16) DEFAULT 'admin'::character varying NOT NULL,
    CONSTRAINT sys_social_bind_log_user_type_check CHECK (((user_type)::text = ANY ((ARRAY['admin'::character varying, 'member'::character varying])::text[])))
);

ALTER TABLE ONLY public.sys_social_bind_log FORCE ROW LEVEL SECURITY;

-- Name: sys_social_bind_log_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_social_bind_log_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_social_bind_log_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_social_bind_log_id_seq OWNED BY public.sys_social_bind_log.id;

-- Name: sys_social_provider; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_social_provider (
    id bigint NOT NULL,
    provider_type character varying(32) NOT NULL,
    name character varying(128) NOT NULL,
    client_id character varying(255) NOT NULL,
    client_secret_encrypted text NOT NULL,
    authorization_url character varying(500) DEFAULT ''::character varying NOT NULL,
    token_url character varying(500) DEFAULT ''::character varying NOT NULL,
    user_info_url character varying(500) DEFAULT ''::character varying NOT NULL,
    callback_url character varying(500) NOT NULL,
    scopes character varying(1000) DEFAULT ''::character varying NOT NULL,
    enabled boolean DEFAULT false NOT NULL,
    sort integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL,
    agent_id character varying(64) DEFAULT ''::character varying NOT NULL,
    remark character varying(500) DEFAULT ''::character varying NOT NULL,
    user_type character varying(16) DEFAULT 'admin'::character varying NOT NULL,
    CONSTRAINT sys_social_provider_user_type_check CHECK (((user_type)::text = ANY ((ARRAY['admin'::character varying, 'member'::character varying])::text[])))
);

-- Name: COLUMN sys_social_provider.enabled; Type: COMMENT; Schema: public; Owner: -

COMMENT ON COLUMN public.sys_social_provider.enabled IS 'FALSE = disabled, TRUE = enabled. Providers start disabled until an operator enables them.';

-- Name: sys_social_provider_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_social_provider_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_social_provider_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_social_provider_id_seq OWNED BY public.sys_social_provider.id;

-- Name: sys_social_user; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_social_user (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    provider_id bigint NOT NULL,
    external_user_id character varying(255) NOT NULL,
    external_username character varying(255) DEFAULT ''::character varying NOT NULL,
    external_email character varying(255) DEFAULT ''::character varying NOT NULL,
    profile_json jsonb,
    bound_at timestamp with time zone DEFAULT now() NOT NULL,
    last_login_at timestamp with time zone,
    user_type character varying(16) DEFAULT 'admin'::character varying NOT NULL,
    union_id character varying(128) DEFAULT ''::character varying NOT NULL,
    avatar_url character varying(500) DEFAULT ''::character varying NOT NULL,
    CONSTRAINT sys_social_user_user_type_check CHECK (((user_type)::text = ANY ((ARRAY['admin'::character varying, 'member'::character varying])::text[])))
);

-- Name: sys_social_user_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_social_user_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_social_user_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_social_user_id_seq OWNED BY public.sys_social_user.id;

-- Name: sys_storage_config; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_storage_config (
    id bigint NOT NULL,
    name character varying(128) NOT NULL,
    storage_type character varying(32) NOT NULL,
    endpoint character varying(500) DEFAULT ''::character varying NOT NULL,
    bucket character varying(255) DEFAULT ''::character varying NOT NULL,
    region character varying(128) DEFAULT ''::character varying NOT NULL,
    access_key_encrypted text,
    secret_key_encrypted text,
    base_path character varying(255) DEFAULT ''::character varying NOT NULL,
    public_base_url character varying(500) DEFAULT ''::character varying NOT NULL,
    use_https boolean DEFAULT true NOT NULL,
    private_access boolean DEFAULT true NOT NULL,
    max_file_size bigint DEFAULT 104857600 NOT NULL,
    allowed_extensions text,
    is_default boolean DEFAULT false NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL,
    path_style boolean DEFAULT true NOT NULL,
    CONSTRAINT ck_sys_storage_config_default_enabled CHECK (((NOT is_default) OR enabled))
);

-- Name: sys_storage_config_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_storage_config_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_storage_config_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_storage_config_id_seq OWNED BY public.sys_storage_config.id;

-- Name: sys_tenant; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_tenant (
    id bigint NOT NULL,
    code character varying(64) NOT NULL,
    name character varying(128) NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    remark character varying(500) DEFAULT ''::character varying NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    slug character varying(64) DEFAULT ''::character varying NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL
);

ALTER TABLE ONLY public.sys_tenant FORCE ROW LEVEL SECURITY;

-- Name: sys_tenant_config; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_tenant_config (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    config_group character varying(64) NOT NULL,
    config_key character varying(128) NOT NULL,
    config_value text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL
);

ALTER TABLE ONLY public.sys_tenant_config FORCE ROW LEVEL SECURITY;

-- Name: sys_tenant_config_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_tenant_config_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_tenant_config_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_tenant_config_id_seq OWNED BY public.sys_tenant_config.id;

-- Name: sys_tenant_domain; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_tenant_domain (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    host character varying(255) NOT NULL,
    verified_at timestamp with time zone,
    is_primary boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL
);

-- Name: sys_tenant_domain_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_tenant_domain_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_tenant_domain_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_tenant_domain_id_seq OWNED BY public.sys_tenant_domain.id;

-- Name: sys_tenant_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_tenant_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_tenant_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_tenant_id_seq OWNED BY public.sys_tenant.id;

-- Name: sys_tenant_impersonation; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_tenant_impersonation (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    actor_user_id bigint NOT NULL,
    target_user_id bigint NOT NULL,
    reason character varying(500) DEFAULT ''::character varying NOT NULL,
    started_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    ended_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL
);

ALTER TABLE ONLY public.sys_tenant_impersonation FORCE ROW LEVEL SECURITY;

-- Name: sys_tenant_impersonation_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_tenant_impersonation_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_tenant_impersonation_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_tenant_impersonation_id_seq OWNED BY public.sys_tenant_impersonation.id;

-- Name: sys_tenant_invite; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_tenant_invite (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    email character varying(255) DEFAULT ''::character varying NOT NULL,
    role_ids bigint[] DEFAULT '{}'::bigint[] NOT NULL,
    department_id bigint,
    is_tenant_admin boolean DEFAULT false NOT NULL,
    token_hash character(64) NOT NULL,
    status character varying(16) DEFAULT 'pending'::character varying NOT NULL,
    invited_by bigint NOT NULL,
    accepted_by bigint,
    expires_at timestamp with time zone NOT NULL,
    accepted_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    revoked_at timestamp with time zone,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL,
    invited_user_id bigint,
    position_ids bigint[] DEFAULT '{}'::bigint[] NOT NULL
);

ALTER TABLE ONLY public.sys_tenant_invite FORCE ROW LEVEL SECURITY;

-- Name: sys_tenant_invite_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_tenant_invite_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_tenant_invite_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_tenant_invite_id_seq OWNED BY public.sys_tenant_invite.id;

-- Name: sys_tenant_member; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_tenant_member (
    tenant_id bigint NOT NULL,
    user_id bigint NOT NULL,
    department_id bigint,
    is_tenant_admin boolean DEFAULT false NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL,
    last_used_at timestamp with time zone
);

ALTER TABLE ONLY public.sys_tenant_member FORCE ROW LEVEL SECURITY;

-- Name: sys_tenant_quota; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_tenant_quota (
    tenant_id bigint NOT NULL,
    quota_key character varying(128) NOT NULL,
    limit_value bigint NOT NULL,
    used_value bigint DEFAULT 0 NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL,
    CONSTRAINT ck_sys_tenant_quota_limit CHECK ((limit_value >= 0))
);

ALTER TABLE ONLY public.sys_tenant_quota FORCE ROW LEVEL SECURITY;

-- Name: sys_tenant_subscription; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_tenant_subscription (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    plan_id bigint NOT NULL,
    status character varying(32) DEFAULT 'active'::character varying NOT NULL,
    started_at timestamp with time zone DEFAULT now() NOT NULL,
    ended_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    trial_ends_at timestamp with time zone,
    grace_ends_at timestamp with time zone,
    plan_version_id bigint,
    plan_snapshot jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL,
    CONSTRAINT ck_subscription_status CHECK (((status)::text = ANY (ARRAY[('trial'::character varying)::text, ('active'::character varying)::text, ('overdue'::character varying)::text, ('cancelled'::character varying)::text])))
);

ALTER TABLE ONLY public.sys_tenant_subscription FORCE ROW LEVEL SECURITY;

-- Name: sys_tenant_subscription_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_tenant_subscription_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_tenant_subscription_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_tenant_subscription_id_seq OWNED BY public.sys_tenant_subscription.id;

-- Name: sys_usage_counter; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_usage_counter (
    tenant_id bigint NOT NULL,
    quota_key character varying(128) NOT NULL,
    period_key character varying(32) NOT NULL,
    used_value bigint DEFAULT 0 NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL
);

ALTER TABLE ONLY public.sys_usage_counter FORCE ROW LEVEL SECURITY;

-- Name: sys_user; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_user (
    id bigint NOT NULL,
    username character varying(64) NOT NULL,
    password_hash character varying(255) NOT NULL,
    nickname character varying(128) NOT NULL,
    email character varying(255) DEFAULT ''::character varying NOT NULL,
    mobile character varying(32) DEFAULT ''::character varying NOT NULL,
    avatar_file_id bigint,
    gender smallint DEFAULT 0 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    is_super_admin boolean DEFAULT false NOT NULL,
    must_change_password boolean DEFAULT true NOT NULL,
    password_changed_at timestamp with time zone,
    last_login_at timestamp with time zone,
    last_login_ip character varying(64) DEFAULT ''::character varying NOT NULL,
    failed_login_count integer DEFAULT 0 NOT NULL,
    locked_until timestamp with time zone,
    token_version bigint DEFAULT 0 NOT NULL,
    remark character varying(500) DEFAULT ''::character varying NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    created_by bigint DEFAULT 0 NOT NULL,
    updated_by bigint DEFAULT 0 NOT NULL,
    birthday date,
    bio character varying(500) DEFAULT ''::character varying NOT NULL,
    password_usable boolean DEFAULT true NOT NULL,
    CONSTRAINT ck_sys_user_gender CHECK ((gender = ANY (ARRAY[0, 1, 2])))
);

-- Name: sys_user_id_seq; Type: SEQUENCE; Schema: public; Owner: -

CREATE SEQUENCE public.sys_user_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Name: sys_user_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -

ALTER SEQUENCE public.sys_user_id_seq OWNED BY public.sys_user.id;

-- Name: sys_user_position; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_user_position (
    user_id bigint NOT NULL,
    position_id bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    tenant_id bigint NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL
);

ALTER TABLE ONLY public.sys_user_position FORCE ROW LEVEL SECURITY;

-- Name: sys_user_role; Type: TABLE; Schema: public; Owner: -

CREATE TABLE public.sys_user_role (
    user_id bigint NOT NULL,
    role_id bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    tenant_id bigint NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL
);

ALTER TABLE ONLY public.sys_user_role FORCE ROW LEVEL SECURITY;

-- Name: sys_config id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_config ALTER COLUMN id SET DEFAULT nextval('public.sys_config_id_seq'::regclass);

-- Name: sys_config_log id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_config_log ALTER COLUMN id SET DEFAULT nextval('public.sys_config_log_id_seq'::regclass);

-- Name: sys_department id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_department ALTER COLUMN id SET DEFAULT nextval('public.sys_department_id_seq'::regclass);

-- Name: sys_dict_item id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_dict_item ALTER COLUMN id SET DEFAULT nextval('public.sys_dict_item_id_seq'::regclass);

-- Name: sys_dict_type id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_dict_type ALTER COLUMN id SET DEFAULT nextval('public.sys_dict_type_id_seq'::regclass);

-- Name: sys_file id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_file ALTER COLUMN id SET DEFAULT nextval('public.sys_file_id_seq'::regclass);

-- Name: sys_file_reference id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_file_reference ALTER COLUMN id SET DEFAULT nextval('public.sys_file_reference_id_seq'::regclass);

-- Name: sys_login_log id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_login_log ALTER COLUMN id SET DEFAULT nextval('public.sys_login_log_id_seq'::regclass);

-- Name: sys_mail_config id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_mail_config ALTER COLUMN id SET DEFAULT nextval('public.sys_mail_config_id_seq'::regclass);

-- Name: sys_mail_log id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_mail_log ALTER COLUMN id SET DEFAULT nextval('public.sys_mail_log_id_seq'::regclass);

-- Name: sys_mail_template id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_mail_template ALTER COLUMN id SET DEFAULT nextval('public.sys_mail_template_id_seq'::regclass);

-- Name: sys_mail_template_content id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_mail_template_content ALTER COLUMN id SET DEFAULT nextval('public.sys_mail_template_content_id_seq'::regclass);

-- Name: sys_menu id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_menu ALTER COLUMN id SET DEFAULT nextval('public.sys_menu_id_seq'::regclass);

-- Name: sys_notice id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_notice ALTER COLUMN id SET DEFAULT nextval('public.sys_notice_id_seq'::regclass);

-- Name: sys_notification id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_notification ALTER COLUMN id SET DEFAULT nextval('public.sys_notification_id_seq'::regclass);

-- Name: sys_operation_log id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_operation_log ALTER COLUMN id SET DEFAULT nextval('public.sys_operation_log_id_seq'::regclass);

-- Name: sys_page_view id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_page_view ALTER COLUMN id SET DEFAULT nextval('public.sys_page_view_id_seq'::regclass);

-- Name: sys_plan id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_plan ALTER COLUMN id SET DEFAULT nextval('public.sys_plan_id_seq'::regclass);

-- Name: sys_plan_entitlement id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_plan_entitlement ALTER COLUMN id SET DEFAULT nextval('public.sys_plan_entitlement_id_seq'::regclass);

-- Name: sys_plan_version id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_plan_version ALTER COLUMN id SET DEFAULT nextval('public.sys_plan_version_id_seq'::regclass);

-- Name: sys_position id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_position ALTER COLUMN id SET DEFAULT nextval('public.sys_position_id_seq'::regclass);

-- Name: sys_refresh_token id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_refresh_token ALTER COLUMN id SET DEFAULT nextval('public.sys_refresh_token_id_seq'::regclass);

-- Name: sys_role id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_role ALTER COLUMN id SET DEFAULT nextval('public.sys_role_id_seq'::regclass);

-- Name: sys_scheduled_job id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_scheduled_job ALTER COLUMN id SET DEFAULT nextval('public.sys_scheduled_job_id_seq'::regclass);

-- Name: sys_scheduled_job_log id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_scheduled_job_log ALTER COLUMN id SET DEFAULT nextval('public.sys_job_log_id_seq'::regclass);

-- Name: sys_sms_config id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_sms_config ALTER COLUMN id SET DEFAULT nextval('public.sys_sms_config_id_seq'::regclass);

-- Name: sys_sms_template id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_sms_template ALTER COLUMN id SET DEFAULT nextval('public.sys_sms_template_id_seq'::regclass);

-- Name: sys_sms_template_content id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_sms_template_content ALTER COLUMN id SET DEFAULT nextval('public.sys_sms_template_content_id_seq'::regclass);

-- Name: sys_social_bind_log id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_social_bind_log ALTER COLUMN id SET DEFAULT nextval('public.sys_social_bind_log_id_seq'::regclass);

-- Name: sys_social_provider id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_social_provider ALTER COLUMN id SET DEFAULT nextval('public.sys_social_provider_id_seq'::regclass);

-- Name: sys_social_user id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_social_user ALTER COLUMN id SET DEFAULT nextval('public.sys_social_user_id_seq'::regclass);

-- Name: sys_storage_config id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_storage_config ALTER COLUMN id SET DEFAULT nextval('public.sys_storage_config_id_seq'::regclass);

-- Name: sys_tenant id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant ALTER COLUMN id SET DEFAULT nextval('public.sys_tenant_id_seq'::regclass);

-- Name: sys_tenant_config id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant_config ALTER COLUMN id SET DEFAULT nextval('public.sys_tenant_config_id_seq'::regclass);

-- Name: sys_tenant_domain id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant_domain ALTER COLUMN id SET DEFAULT nextval('public.sys_tenant_domain_id_seq'::regclass);

-- Name: sys_tenant_impersonation id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant_impersonation ALTER COLUMN id SET DEFAULT nextval('public.sys_tenant_impersonation_id_seq'::regclass);

-- Name: sys_tenant_invite id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant_invite ALTER COLUMN id SET DEFAULT nextval('public.sys_tenant_invite_id_seq'::regclass);

-- Name: sys_tenant_subscription id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant_subscription ALTER COLUMN id SET DEFAULT nextval('public.sys_tenant_subscription_id_seq'::regclass);

-- Name: sys_user id; Type: DEFAULT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_user ALTER COLUMN id SET DEFAULT nextval('public.sys_user_id_seq'::regclass);

--
-- Data for Name: sys_audit_catalog; Type: TABLE DATA; Schema: public; Owner: -
--

INSERT INTO public.sys_audit_catalog VALUES ('module', 'auth.session', '登录会话', 'Authentication', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'auth.profile', '个人资料', 'Profile', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'auth.password', '登录密码', 'Password', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'auth.contact', '联系方式', 'Contact Info', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'auth.register', '账号注册', 'Registration', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.user', '用户管理', 'User Management', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.department', '部门管理', 'Departments', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.position', '岗位管理', 'Positions', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.role', '角色管理', 'Roles', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.menu', '菜单管理', 'Menus', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.dict', '字典管理', 'Dictionaries', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.config', '系统配置', 'System Settings', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.translation', '翻译管理', 'Translations', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.notice', '通知公告', 'Notices', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.file', '文件管理', 'Files', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.member', '成员管理', 'Members', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.session', '在线用户', 'Sessions', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.job', '定时任务', 'Scheduled Jobs', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.plugin', '插件管理', 'Plugins', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.tenantconfig', '租户设置', 'Tenant Settings', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.mail_template', '邮件模板', 'Mail Templates', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'system.sms_template', '短信模板', 'SMS Templates', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'platform.tenant', '租户管理', 'Tenants', '');
INSERT INTO public.sys_audit_catalog VALUES ('module', 'platform.plan', '套餐管理', 'Plans', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'create', '新增记录', 'Create Record', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'update', '修改记录', 'Update Record', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'delete', '删除记录', 'Delete Record', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'batch_delete', '批量删除', 'Bulk Delete', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'batch_update', '批量修改', 'Bulk Update', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'publish', '发布公告', 'Publish Notice', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'revoke', '撤回公告', 'Revoke Notice', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'grant', '授予权限', 'Grant Permission', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'invite', '邀请成员', 'Invite Member', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'upload', '上传文件', 'Upload File', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'import', '导入数据', 'Import Data', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'export', '导出数据', 'Export Data', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'login', '账号登录', 'Account Sign In', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'logout', '退出登录', 'Sign Out', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'refresh', '刷新令牌', 'Refresh Token', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'reset', '恢复默认', 'Restore Defaults', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'reset_password', '重置密码', 'Reset Password', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'change_password', '修改密码', 'Change Password', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'change_email', '修改邮箱', 'Change Email', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'change_mobile', '修改手机', 'Change Mobile', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'change_contact', '修改联系方式', 'Change Contact Info', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'force_logout', '强制下线', 'Force Sign Out', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'impersonate', '模拟登录', 'Impersonate', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'revoke_impersonation', '撤销模拟登录', 'Revoke Impersonation', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'unbind_oauth', '解绑社交账号', 'Unbind Social Account', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'switch_tenant', '切换租户', 'Switch Tenant', '');
INSERT INTO public.sys_audit_catalog VALUES ('action', 'execute', '执行请求', 'Execute Request', '');

--
-- Data for Name: sys_config; Type: TABLE DATA; Schema: public; Owner: -
--

INSERT INTO public.sys_config VALUES (7, 'security', 'security.login.maxAttempts', 'config.label.security_login_maxAttempts', 'number', '5', '5', false, false, 'immediate', 'config.desc.security_login_maxAttempts', '2026-12-19 18:57:25.430496+08', '2026-12-19 18:57:25.430496+08', 0, 0, false, '', '{}');
INSERT INTO public.sys_config VALUES (8, 'security', 'security.login.lockMinutes', 'config.label.security_login_lockMinutes', 'number', '30', '30', false, false, 'immediate', 'config.desc.security_login_lockMinutes', '2026-12-19 18:57:25.430496+08', '2026-12-19 18:57:25.430496+08', 0, 0, false, '', '{}');
INSERT INTO public.sys_config VALUES (9, 'security', 'security.password.minLength', 'config.label.security_password_minLength', 'number', '8', '8', false, false, 'immediate', 'config.desc.security_password_minLength', '2026-12-19 18:57:25.430496+08', '2026-12-19 18:57:25.430496+08', 0, 0, false, '', '{}');
INSERT INTO public.sys_config VALUES (11, 'internal', 'migration.039.admin_without_department', 'Admin department migration', 'string', 'done', NULL, false, true, 'immediate', '', '2026-12-19 18:57:34.392294+08', '2026-12-19 18:57:34.392294+08', 0, 0, false, '', '{}');
INSERT INTO public.sys_config VALUES (12, 'security', 'security.captcha.type', 'config.label.security_captcha_type', 'number', '0', '0', false, false, 'immediate', 'config.desc.security_captcha_type', '2026-12-19 18:57:37.678099+08', '2026-12-19 18:57:37.930753+08', 0, 0, false, '', '{}');
INSERT INTO public.sys_config VALUES (1, 'basic', 'system.dateTimeFormat', 'config.label.system_dateTimeFormat', 'string', 'YYYY-MM-DD HH:mm:ss', 'YYYY-MM-DD HH:mm:ss', false, false, 'immediate', 'config.desc.system_dateTimeFormat', '2026-12-19 18:57:25.430496+08', '2026-12-19 18:57:43.695688+08', 0, 0, true, '', '{}');
INSERT INTO public.sys_config VALUES (10, 'notice', 'notice.revokeWindowMinutes', 'config.label.notice_revokeWindowMinutes', 'number', '5', '5', false, false, 'immediate', 'config.desc.notice_revokeWindowMinutes', '2026-12-19 18:57:26.616356+08', '2026-12-19 18:57:43.695688+08', 0, 0, true, '', '{}');
INSERT INTO public.sys_config VALUES (14, 'security', 'security.inviteTtlHours', 'config.label.security_inviteTtlHours', 'number', '72', '72', false, false, 'immediate', 'config.desc.security_inviteTtlHours', '2026-12-19 18:57:40.247827+08', '2026-12-19 18:57:43.931173+08', 0, 0, false, '', '{}');
INSERT INTO public.sys_config VALUES (2, 'basic', 'system.companyName', 'config.label.system_companyName', 'string', '', '', false, false, 'immediate', 'config.desc.system_companyName', '2026-12-19 18:57:25.430496+08', '2026-12-19 18:57:43.931173+08', 0, 0, true, '', '{}');
INSERT INTO public.sys_config VALUES (3, 'basic', 'system.companySiteLink', 'config.label.system_companySiteLink', 'string', '', '', false, false, 'immediate', 'config.desc.system_companySiteLink', '2026-12-19 18:57:25.430496+08', '2026-12-19 18:57:43.931173+08', 0, 0, true, '', '{}');
INSERT INTO public.sys_config VALUES (4, 'basic', 'system.copyright', 'config.label.system_copyright', 'string', '', '', false, false, 'immediate', 'config.desc.system_copyright', '2026-12-19 18:57:25.430496+08', '2026-12-19 18:57:43.931173+08', 0, 0, true, '', '{}');
INSERT INTO public.sys_config VALUES (5, 'basic', 'system.icp', 'config.label.system_icp', 'string', '', '', false, false, 'immediate', 'config.desc.system_icp', '2026-12-19 18:57:25.430496+08', '2026-12-19 18:57:43.931173+08', 0, 0, true, '', '{}');
INSERT INTO public.sys_config VALUES (6, 'basic', 'system.icpLink', 'config.label.system_icpLink', 'string', '', '', false, false, 'immediate', 'config.desc.system_icpLink', '2026-12-19 18:57:25.430496+08', '2026-12-19 18:57:43.931173+08', 0, 0, true, '', '{}');

--
-- Data for Name: sys_config_log; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_department; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_dict_item; Type: TABLE DATA; Schema: public; Owner: -
--

INSERT INTO public.sys_dict_item VALUES (1, 1, '男', 'male', 'blue', '', 1, true, false, '', '2026-12-19 18:57:25.447352+08', '2026-12-19 18:57:25.447352+08', NULL, 0, 0);
INSERT INTO public.sys_dict_item VALUES (2, 1, '女', 'female', 'pink', '', 2, true, false, '', '2026-12-19 18:57:25.447352+08', '2026-12-19 18:57:25.447352+08', NULL, 0, 0);
INSERT INTO public.sys_dict_item VALUES (3, 1, '保密', 'unknown', '', '', 3, true, true, '', '2026-12-19 18:57:25.447352+08', '2026-12-19 18:57:43.431968+08', NULL, 0, 0);
INSERT INTO public.sys_dict_item VALUES (5, 2, '邀请邮件', 'invite', 'blue', '', 2, true, false, '', '2026-12-19 18:57:43.431968+08', '2026-12-19 18:57:43.431968+08', NULL, 0, 0);
INSERT INTO public.sys_dict_item VALUES (6, 2, '验证码邮件', 'verify', 'green', '', 3, true, false, '', '2026-12-19 18:57:43.431968+08', '2026-12-19 18:57:43.431968+08', NULL, 0, 0);

--
-- Data for Name: sys_dict_type; Type: TABLE DATA; Schema: public; Owner: -
--

INSERT INTO public.sys_dict_type VALUES (1, 'user_sex', '性别', 'segmented', true, true, '通用性别选项', '2026-12-19 18:57:25.443961+08', '2026-12-19 18:57:25.443961+08', NULL, 0, 0);
INSERT INTO public.sys_dict_type VALUES (2, 'mail_source', '邮件来源', 'dropdown', true, true, '系统邮件来源选项', '2026-12-19 18:57:43.431968+08', '2026-12-19 18:57:43.431968+08', NULL, 0, 0);

--
-- Data for Name: sys_file; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_file_reference; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_login_log; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_mail_config; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_mail_log; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_mail_template; Type: TABLE DATA; Schema: public; Owner: -
--

INSERT INTO public.sys_mail_template VALUES (1, 'user_register_code', 'security', true, '2026-12-19 18:57:48.924318+08', '2026-12-19 18:57:48.924318+08', 0);
INSERT INTO public.sys_mail_template VALUES (2, 'password_reset_code', 'security', true, '2026-12-19 18:57:48.924318+08', '2026-12-19 18:57:48.924318+08', 0);
INSERT INTO public.sys_mail_template VALUES (3, 'email_change_code', 'security', true, '2026-12-19 18:57:48.924318+08', '2026-12-19 18:57:48.924318+08', 0);
INSERT INTO public.sys_mail_template VALUES (4, 'tenant_member_invite', 'member', true, '2026-12-19 18:57:48.924318+08', '2026-12-19 18:57:48.924318+08', 0);

--
-- Data for Name: sys_mail_template_content; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_menu; Type: TABLE DATA; Schema: public; Owner: -
--

INSERT INTO public.sys_menu VALUES (1, 0, 'page', '工作台', 'dashboard', '/analytics', '/dashboard/analytics/index', '', 'lucide:layout-dashboard', 0, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:25.436446+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (15, 10, 'page', '菜单管理', 'system_menu', '/organization/menus', '/system/menu/index', '', 'lucide:list-tree', 15, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:25.436446+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (21, 20, 'page', '字典管理', 'system_dict', '/settings/dictionaries', '/system/dict/index', '', 'lucide:book-key', 21, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:25.436446+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (22, 20, 'page', '配置管理', 'system_config', '/settings/config', '/system/config/index', '', 'lucide:sliders-horizontal', 24, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:25.436446+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (31, 20, 'page', '通知公告', 'system_notice', '/settings/notices', '/system/notice/index', '', 'lucide:megaphone', 25, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:25.436446+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (50, 0, 'directory', '运维审计', 'operations', '/operations', '', '/operations/online-users', 'lucide:shield', 50, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:25.436446+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (61, 50, 'page', '定时任务', 'system_job', '/operations/jobs', '/system/job/index', '', 'lucide:clock-3', 54, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:25.436446+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (12, 20, 'page', '部门管理', 'system_department', '/settings/departments', '/system/department/index', '', 'lucide:network', 22, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:40.719309+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (41, 20, 'page', '文件管理', 'system_file', '/settings/files', '/system/file/index', '', 'lucide:files', 26, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:40.719309+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (13, 20, 'page', '岗位管理', 'system_position', '/settings/positions', '/system/position/index', '', 'lucide:briefcase-business', 23, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:40.719309+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (14, 20, 'page', '角色管理', 'system_role', '/settings/roles', '/system/role/index', '', 'lucide:user-round-cog', 24, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:40.719309+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (11, 20, 'page', '用户管理', 'system_user', '/settings/users', '/system/user/index', '', 'lucide:users', 21, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:40.719309+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (10, 0, 'directory', '组织权限', 'organization', '/organization', '', '/organization/users', 'lucide:shield-check', 10, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:40.719309+08', '2026-12-19 18:57:40.719309+08', '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (20, 0, 'directory', '系统管理', 'settings', '/settings', '', '/settings/departments', 'lucide:settings', 20, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:41.223879+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (62, 50, 'page', '邮件日志', 'system_mail_log', '/operations/mail-logs', '/system/mail-log/index', '', 'lucide:mail-check', 51, true, '2026-12-19 18:57:41.697798+08', '2026-12-19 18:57:41.697798+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (51, 50, 'page', '在线用户', 'system_online', '/operations/online-users', '/system/security/online-user', '', 'lucide:monitor-smartphone', 52, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:41.697798+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (53, 50, 'page', '登录日志', 'system_login_log', '/operations/login-logs', '/system/log/login', '', 'lucide:log-in', 53, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:41.697798+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (54, 50, 'page', '操作日志', 'system_operation_log', '/operations/operation-logs', '/system/log/operation', '', 'lucide:history', 54, true, '2026-12-19 18:57:25.436446+08', '2026-12-19 18:57:41.697798+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (63, 20, 'page', '租户设置', 'system_tenant_config', '/settings/tenant-config', '/system/tenant-config/index', '', 'lucide:sliders-vertical', 28, true, '2026-12-19 18:57:43.695688+08', '2026-12-19 18:57:43.695688+08', NULL, '', false, 0, 0, true);
INSERT INTO public.sys_menu VALUES (64, 22, 'page', '网站配置', 'system_config_website', '/platform/config?tab=website', '/system/config/index', '', 'lucide:globe', 1, true, '2026-12-19 18:57:49.899687+08', '2026-12-19 18:57:49.899687+08', NULL, '', false, 0, 0, false);
INSERT INTO public.sys_menu VALUES (65, 22, 'page', '邮件配置', 'system_config_mail', '/platform/config?tab=mail', '/system/config/index', '', 'lucide:mail', 2, true, '2026-12-19 18:57:49.899687+08', '2026-12-19 18:57:49.899687+08', NULL, '', false, 0, 0, false);
INSERT INTO public.sys_menu VALUES (66, 22, 'page', '邮件模板', 'system_config_mail_template', '/platform/config?tab=mail-template', '/system/config/index', '', 'lucide:mails', 3, true, '2026-12-19 18:57:49.899687+08', '2026-12-19 18:57:49.899687+08', NULL, '', false, 0, 0, false);
INSERT INTO public.sys_menu VALUES (67, 22, 'page', '存储配置', 'system_config_storage', '/platform/config?tab=storage', '/system/config/index', '', 'lucide:database-zap', 4, true, '2026-12-19 18:57:49.899687+08', '2026-12-19 18:57:49.899687+08', NULL, '', false, 0, 0, false);

--
-- Data for Name: sys_notice; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_notice_read; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_notification; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_operation_log; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_page_view; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_plan; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_plan_entitlement; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_plan_menu; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_plan_version; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_position; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_refresh_token; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_role; Type: TABLE DATA; Schema: public; Owner: -
--

INSERT INTO public.sys_role VALUES (1, 'super_admin', '超级管理员', 0, 0, true, true, '系统内置角色，不允许删除', '2026-12-19 18:57:25.423461+08', '2026-12-19 18:57:25.423461+08', NULL, 1, 0, 0);

--
-- Data for Name: sys_role_department; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_role_menu; Type: TABLE DATA; Schema: public; Owner: -
--

INSERT INTO public.sys_role_menu VALUES (1, 1, 1);
INSERT INTO public.sys_role_menu VALUES (1, 50, 1);
INSERT INTO public.sys_role_menu VALUES (1, 20, 1);
INSERT INTO public.sys_role_menu VALUES (1, 22, 1);
INSERT INTO public.sys_role_menu VALUES (1, 12, 1);
INSERT INTO public.sys_role_menu VALUES (1, 21, 1);
INSERT INTO public.sys_role_menu VALUES (1, 41, 1);
INSERT INTO public.sys_role_menu VALUES (1, 61, 1);
INSERT INTO public.sys_role_menu VALUES (1, 53, 1);
INSERT INTO public.sys_role_menu VALUES (1, 15, 1);
INSERT INTO public.sys_role_menu VALUES (1, 31, 1);
INSERT INTO public.sys_role_menu VALUES (1, 51, 1);
INSERT INTO public.sys_role_menu VALUES (1, 54, 1);
INSERT INTO public.sys_role_menu VALUES (1, 13, 1);
INSERT INTO public.sys_role_menu VALUES (1, 14, 1);
INSERT INTO public.sys_role_menu VALUES (1, 11, 1);
INSERT INTO public.sys_role_menu VALUES (1, 62, 1);
INSERT INTO public.sys_role_menu VALUES (1, 63, 1);

--
-- Data for Name: sys_scheduled_job; Type: TABLE DATA; Schema: public; Owner: -
--

INSERT INTO public.sys_scheduled_job VALUES (7, '自动发布到期公告', 'notice.publish_due', '* * * * *', '{}', 60, 1, true, NULL, '2026-12-19 18:58:44.191119+08', '2026-12-19 18:57:44.191119+08', '2026-12-19 18:57:44.191119+08', NULL, 0, 0);
INSERT INTO public.sys_scheduled_job VALUES (1, '清理过期登录会话', 'cleanup.refresh_tokens', '15 3 * * *', '{"retentionDays": 7}', 120, 1, true, NULL, '2026-12-20 18:57:25.434281+08', '2026-12-19 18:57:25.434281+08', '2026-12-19 18:57:44.679829+08', NULL, 0, 0);
INSERT INTO public.sys_scheduled_job VALUES (2, '清理历史审计日志', 'cleanup.audit_logs', '30 3 * * 0', '{"retentionDays": 180}', 300, 1, true, NULL, '2026-12-20 18:57:25.434281+08', '2026-12-19 18:57:25.434281+08', '2026-12-19 18:57:44.679829+08', NULL, 0, 0);
INSERT INTO public.sys_scheduled_job VALUES (3, '清理上传失败记录', 'cleanup.failed_uploads', '45 3 * * *', '{"retentionDays": 7}', 120, 1, true, NULL, '2026-12-20 18:57:25.434281+08', '2026-12-19 18:57:25.434281+08', '2026-12-19 18:57:44.679829+08', NULL, 0, 0);
INSERT INTO public.sys_scheduled_job VALUES (4, '清理存储测试文件', 'cleanup.storage_test_files', '*/15 * * * *', '{"retentionHours": 1}', 300, 3, true, NULL, '2026-12-19 19:57:25.434281+08', '2026-12-19 18:57:25.434281+08', '2026-12-19 18:57:44.679829+08', NULL, 0, 0);
INSERT INTO public.sys_scheduled_job VALUES (5, '清理孤儿文件', 'cleanup.orphan_files', '0 4 * * *', '{"maxFiles": 1000, "graceDays": 7, "recycleDays": 30}', 300, 1, true, NULL, '2026-12-20 18:57:25.434281+08', '2026-12-19 18:57:25.434281+08', '2026-12-19 18:57:44.679829+08', NULL, 0, 0);

--
-- Data for Name: sys_scheduled_job_log; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_sms_config; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_sms_template; Type: TABLE DATA; Schema: public; Owner: -
--

INSERT INTO public.sys_sms_template VALUES (1, 'user_register_code', 'security', '', true, '2026-12-19 18:57:48.924318+08', '2026-12-19 18:57:48.924318+08', 0);
INSERT INTO public.sys_sms_template VALUES (2, 'password_reset_code', 'security', '', true, '2026-12-19 18:57:48.924318+08', '2026-12-19 18:57:48.924318+08', 0);
INSERT INTO public.sys_sms_template VALUES (3, 'email_change_code', 'security', '', true, '2026-12-19 18:57:48.924318+08', '2026-12-19 18:57:48.924318+08', 0);
INSERT INTO public.sys_sms_template VALUES (4, 'mobile_change_code', 'security', '', true, '2026-12-24 00:52:56.347671+08', '2026-12-24 00:52:56.347671+08', 0);

--
-- Data for Name: sys_sms_template_content; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_social_bind_log; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_social_provider; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_social_user; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_storage_config; Type: TABLE DATA; Schema: public; Owner: -
--

INSERT INTO public.sys_storage_config VALUES (1, '本地存储', 'local', '', '', '', NULL, NULL, './data/uploads', '', true, true, 104857600, NULL, true, true, '2026-12-19 18:57:25.432529+08', '2026-12-19 18:57:25.432529+08', NULL, 0, 0, false);

--
-- Data for Name: sys_tenant; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_tenant_config; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_tenant_domain; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_tenant_impersonation; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_tenant_invite; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_tenant_member; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_tenant_quota; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_tenant_subscription; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_usage_counter; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_user; Type: TABLE DATA; Schema: public; Owner: -
--

INSERT INTO public.sys_user VALUES (1, 'admin', '$2a$10$nuqZMV9zJg1WabE0tlp1c.UaaBi28cYdl0gS3jm0bMONTrBdYnn0C', 'Administrator', '', '', NULL, 0, true, true, false, NULL, NULL, '', 0, NULL, 0, '', '2026-12-19 18:57:25.42554+08', '2026-12-19 18:57:25.42554+08', NULL, 0, 0, NULL, '', true);

--
-- Data for Name: sys_user_position; Type: TABLE DATA; Schema: public; Owner: -
--

--
-- Data for Name: sys_user_role; Type: TABLE DATA; Schema: public; Owner: -
--

INSERT INTO public.sys_user_role VALUES (1, 1, '2026-12-19 18:57:25.427563+08', 1, 0);

-- Name: sys_config_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

-- [seed disabled: tenant/plan] INSERT INTO public.sys_plan VALUES
-- [seed disabled: tenant/plan] 	(1, 'free', '免费版', '平台内置免费套餐', true, 0, '2026-12-19 10:57:26.860481+00', '2026-12-19 10:57:26.860481+00', 1, 0, 0);
-- [seed disabled: tenant/plan] INSERT INTO public.sys_plan_entitlement VALUES
-- [seed disabled: tenant/plan] 	(1, 1, 'quota.seats', '100', '2026-12-19 10:57:26.860481+00', '2026-12-19 10:57:26.860481+00', 0, 0),
-- [seed disabled: tenant/plan] 	(2, 1, 'quota.storage_bytes', '10737418240', '2026-12-19 10:57:38.484166+00', '2026-12-19 10:57:38.484166+00', 0, 0);
-- [seed disabled: tenant/plan] INSERT INTO public.sys_plan_menu VALUES
-- [seed disabled: tenant/plan] 	(1, 1, '2026-12-19 10:57:38.484166+00'),
-- [seed disabled: tenant/plan] 	(1, 12, '2026-12-19 10:57:38.484166+00'),
-- [seed disabled: tenant/plan] 	(1, 13, '2026-12-19 10:57:38.484166+00'),
-- [seed disabled: tenant/plan] 	(1, 14, '2026-12-19 10:57:38.484166+00'),
-- [seed disabled: tenant/plan] 	(1, 31, '2026-12-19 10:57:38.484166+00'),
-- [seed disabled: tenant/plan] 	(1, 51, '2026-12-19 10:57:38.484166+00'),
-- [seed disabled: tenant/plan] 	(1, 53, '2026-12-19 10:57:38.484166+00'),
-- [seed disabled: tenant/plan] 	(1, 54, '2026-12-19 10:57:38.484166+00'),
-- [seed disabled: tenant/plan] 	(1, 41, '2026-12-19 10:57:38.484166+00'),
-- [seed disabled: tenant/plan] 	(1, 62, '2026-12-19 10:57:41.697798+00'),
-- [seed disabled: tenant/plan] 	(1, 63, '2026-12-19 10:57:43.695688+00');
-- [seed disabled: tenant/plan] INSERT INTO public.sys_plan_version VALUES
-- [seed disabled: tenant/plan] 	(1, 1, 1, '{"code": "free", "name": "免费版", "planId": 1, "version": 1, "entitlements": {"quota.seats": "100"}}', 0, '2026-12-19 10:57:28.905655+00');
-- [seed disabled: tenant/plan] INSERT INTO public.sys_tenant VALUES
-- [seed disabled: tenant/plan] 	(1, 'default', '默认租户', true, '', '2026-12-19 10:57:26.860481+00', '2026-12-19 10:57:27.577859+00', NULL, NULL, '', 'default', 0, 0);
-- [seed disabled: tenant/plan] INSERT INTO public.sys_tenant_member VALUES
-- [seed disabled: tenant/plan] 	(1, 1, NULL, true, true, '2026-12-19 10:57:26.860481+00', '2026-12-19 10:57:26.860481+00', 0, 0, NULL);
-- [seed disabled: tenant/plan] INSERT INTO public.sys_tenant_quota VALUES
-- [seed disabled: tenant/plan] 	(1, 'storage_bytes', 10737418240, 0, '2026-12-19 10:57:38.484166+00', 0),
-- [seed disabled: tenant/plan] 	(1, 'seats', 100, 1, '2026-12-19 10:57:38.484166+00', 0);
-- [seed disabled: tenant/plan] INSERT INTO public.sys_tenant_subscription VALUES
-- [seed disabled: tenant/plan] 	(1, 1, 1, 'active', '2026-12-19 10:57:26.860481+00', NULL, '2026-12-19 10:57:26.860481+00', '2026-12-19 10:57:26.860481+00', NULL, NULL, 1, '{"code": "free", "name": "免费版", "planId": 1, "version": 1, "entitlements": {"quota.seats": "100"}}', 0, 0);


SELECT pg_catalog.setval('public.sys_config_id_seq', 15, true);

-- Name: sys_config_log_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_config_log_id_seq', 1, false);

-- Name: sys_department_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_department_id_seq', 1, false);

-- Name: sys_dict_item_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_dict_item_id_seq', 13, true);

-- Name: sys_dict_type_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_dict_type_id_seq', 5, true);

-- Name: sys_file_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_file_id_seq', 1, false);

-- Name: sys_file_reference_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_file_reference_id_seq', 1, false);

-- Name: sys_job_log_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_job_log_id_seq', 1, false);

-- Name: sys_login_log_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_login_log_id_seq', 1, false);

-- Name: sys_mail_config_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_mail_config_id_seq', 1, false);

-- Name: sys_mail_log_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_mail_log_id_seq', 1, false);

-- Name: sys_mail_template_content_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_mail_template_content_id_seq', 1, false);

-- Name: sys_mail_template_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_mail_template_id_seq', 5, true);

-- Name: sys_menu_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_menu_id_seq', 67, true);

-- Name: sys_notice_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_notice_id_seq', 1, false);

-- Name: sys_notification_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_notification_id_seq', 1, false);

-- Name: sys_operation_log_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_operation_log_id_seq', 1, false);

-- Name: sys_page_view_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_page_view_id_seq', 1, false);

-- Name: sys_plan_entitlement_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_plan_entitlement_id_seq', 2, true);

-- Name: sys_plan_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_plan_id_seq', 1, true);

-- Name: sys_plan_version_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_plan_version_id_seq', 1, true);

-- Name: sys_position_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_position_id_seq', 1, false);

-- Name: sys_refresh_token_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_refresh_token_id_seq', 1, false);

-- Name: sys_role_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_role_id_seq', 1, true);

-- Name: sys_scheduled_job_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_scheduled_job_id_seq', 7, true);

-- Name: sys_sms_config_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_sms_config_id_seq', 1, false);

-- Name: sys_sms_template_content_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_sms_template_content_id_seq', 1, false);

-- Name: sys_sms_template_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_sms_template_id_seq', 4, true);

-- Name: sys_social_bind_log_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_social_bind_log_id_seq', 1, false);

-- Name: sys_social_provider_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_social_provider_id_seq', 1, false);

-- Name: sys_social_user_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_social_user_id_seq', 1, false);

-- Name: sys_storage_config_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_storage_config_id_seq', 1, true);

-- Name: sys_tenant_config_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_tenant_config_id_seq', 1, false);

-- Name: sys_tenant_domain_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_tenant_domain_id_seq', 1, false);

-- Name: sys_tenant_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_tenant_id_seq', 1, true);

-- Name: sys_tenant_impersonation_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_tenant_impersonation_id_seq', 1, false);

-- Name: sys_tenant_invite_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_tenant_invite_id_seq', 1, false);

-- Name: sys_tenant_subscription_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_tenant_subscription_id_seq', 1, true);

-- Name: sys_user_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -

SELECT pg_catalog.setval('public.sys_user_id_seq', 1, true);

-- Name: sys_file ck_sys_file_status; Type: CHECK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE public.sys_file
    ADD CONSTRAINT ck_sys_file_status CHECK (((status)::text = ANY (ARRAY[('pending'::character varying)::text, ('ready'::character varying)::text, ('failed'::character varying)::text, ('recycled'::character varying)::text, ('purged'::character varying)::text]))) NOT VALID;

-- Name: sys_mail_log ck_sys_mail_log_status; Type: CHECK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE public.sys_mail_log
    ADD CONSTRAINT ck_sys_mail_log_status CHECK (((status)::text = ANY (ARRAY[('sent'::character varying)::text, ('failed'::character varying)::text, ('skipped'::character varying)::text]))) NOT VALID;

-- Name: sys_notice ck_sys_notice_status; Type: CHECK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE public.sys_notice
    ADD CONSTRAINT ck_sys_notice_status CHECK (((status)::text = ANY (ARRAY[('draft'::character varying)::text, ('published'::character varying)::text, ('revoked'::character varying)::text]))) NOT VALID;

-- Name: sys_tenant_invite ck_sys_tenant_invite_status; Type: CHECK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE public.sys_tenant_invite
    ADD CONSTRAINT ck_sys_tenant_invite_status CHECK (((status)::text = ANY (ARRAY[('pending'::character varying)::text, ('accepted'::character varying)::text, ('revoked'::character varying)::text, ('expired'::character varying)::text]))) NOT VALID;

-- Name: sys_audit_catalog sys_audit_catalog_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_audit_catalog
    ADD CONSTRAINT sys_audit_catalog_pkey PRIMARY KEY (kind, code);

-- Name: sys_config_log sys_config_log_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_config_log
    ADD CONSTRAINT sys_config_log_pkey PRIMARY KEY (id);

-- Name: sys_config sys_config_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_config
    ADD CONSTRAINT sys_config_pkey PRIMARY KEY (id);

-- Name: sys_department sys_department_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_department
    ADD CONSTRAINT sys_department_pkey PRIMARY KEY (id);

-- Name: sys_dict_item sys_dict_item_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_dict_item
    ADD CONSTRAINT sys_dict_item_pkey PRIMARY KEY (id);

-- Name: sys_dict_type sys_dict_type_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_dict_type
    ADD CONSTRAINT sys_dict_type_pkey PRIMARY KEY (id);

-- Name: sys_file sys_file_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_file
    ADD CONSTRAINT sys_file_pkey PRIMARY KEY (id);

-- Name: sys_file_reference sys_file_reference_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_file_reference
    ADD CONSTRAINT sys_file_reference_pkey PRIMARY KEY (id);

-- Name: sys_scheduled_job_log sys_job_log_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_scheduled_job_log
    ADD CONSTRAINT sys_job_log_pkey PRIMARY KEY (id);

-- Name: sys_login_log sys_login_log_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_login_log
    ADD CONSTRAINT sys_login_log_pkey PRIMARY KEY (id);

-- Name: sys_mail_config sys_mail_config_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_mail_config
    ADD CONSTRAINT sys_mail_config_pkey PRIMARY KEY (id);

-- Name: sys_mail_log sys_mail_log_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_mail_log
    ADD CONSTRAINT sys_mail_log_pkey PRIMARY KEY (id);

-- Name: sys_mail_template sys_mail_template_code_key; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_mail_template
    ADD CONSTRAINT sys_mail_template_code_key UNIQUE (code);

-- Name: sys_mail_template_content sys_mail_template_content_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_mail_template_content
    ADD CONSTRAINT sys_mail_template_content_pkey PRIMARY KEY (id);

-- Name: sys_mail_template_content sys_mail_template_content_template_id_lang_key; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_mail_template_content
    ADD CONSTRAINT sys_mail_template_content_template_id_lang_key UNIQUE (template_id, lang);

-- Name: sys_mail_template sys_mail_template_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_mail_template
    ADD CONSTRAINT sys_mail_template_pkey PRIMARY KEY (id);

-- Name: sys_menu sys_menu_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_menu
    ADD CONSTRAINT sys_menu_pkey PRIMARY KEY (id);

-- Name: sys_notice sys_notice_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_notice
    ADD CONSTRAINT sys_notice_pkey PRIMARY KEY (id);

-- Name: sys_notice_read sys_notice_read_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_notice_read
    ADD CONSTRAINT sys_notice_read_pkey PRIMARY KEY (notice_id, user_id);

-- Name: sys_notification sys_notification_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_notification
    ADD CONSTRAINT sys_notification_pkey PRIMARY KEY (id);

-- Name: sys_operation_log sys_operation_log_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_operation_log
    ADD CONSTRAINT sys_operation_log_pkey PRIMARY KEY (id);

-- Name: sys_page_view sys_page_view_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_page_view
    ADD CONSTRAINT sys_page_view_pkey PRIMARY KEY (id);

-- Name: sys_plan_entitlement sys_plan_entitlement_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_plan_entitlement
    ADD CONSTRAINT sys_plan_entitlement_pkey PRIMARY KEY (id);

-- Name: sys_plan_menu sys_plan_menu_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_plan_menu
    ADD CONSTRAINT sys_plan_menu_pkey PRIMARY KEY (plan_id, menu_id);

-- Name: sys_plan sys_plan_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_plan
    ADD CONSTRAINT sys_plan_pkey PRIMARY KEY (id);

-- Name: sys_plan_version sys_plan_version_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_plan_version
    ADD CONSTRAINT sys_plan_version_pkey PRIMARY KEY (id);

-- Name: sys_position sys_position_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_position
    ADD CONSTRAINT sys_position_pkey PRIMARY KEY (id);

-- Name: sys_refresh_token sys_refresh_token_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_refresh_token
    ADD CONSTRAINT sys_refresh_token_pkey PRIMARY KEY (id);

-- Name: sys_role_department sys_role_department_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_role_department
    ADD CONSTRAINT sys_role_department_pkey PRIMARY KEY (role_id, department_id);

-- Name: sys_role_menu sys_role_menu_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_role_menu
    ADD CONSTRAINT sys_role_menu_pkey PRIMARY KEY (role_id, menu_id);

-- Name: sys_role sys_role_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_role
    ADD CONSTRAINT sys_role_pkey PRIMARY KEY (id);

-- Name: sys_scheduled_job sys_scheduled_job_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_scheduled_job
    ADD CONSTRAINT sys_scheduled_job_pkey PRIMARY KEY (id);

-- Name: sys_sms_config sys_sms_config_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_sms_config
    ADD CONSTRAINT sys_sms_config_pkey PRIMARY KEY (id);

-- Name: sys_sms_template sys_sms_template_code_key; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_sms_template
    ADD CONSTRAINT sys_sms_template_code_key UNIQUE (code);

-- Name: sys_sms_template_content sys_sms_template_content_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_sms_template_content
    ADD CONSTRAINT sys_sms_template_content_pkey PRIMARY KEY (id);

-- Name: sys_sms_template_content sys_sms_template_content_template_id_lang_key; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_sms_template_content
    ADD CONSTRAINT sys_sms_template_content_template_id_lang_key UNIQUE (template_id, lang);

-- Name: sys_sms_template sys_sms_template_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_sms_template
    ADD CONSTRAINT sys_sms_template_pkey PRIMARY KEY (id);

-- Name: sys_social_provider sys_social_provider_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_social_provider
    ADD CONSTRAINT sys_social_provider_pkey PRIMARY KEY (id);

-- Name: sys_social_user sys_social_user_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_social_user
    ADD CONSTRAINT sys_social_user_pkey PRIMARY KEY (id);

-- Name: sys_storage_config sys_storage_config_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_storage_config
    ADD CONSTRAINT sys_storage_config_pkey PRIMARY KEY (id);

-- Name: sys_tenant_config sys_tenant_config_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant_config
    ADD CONSTRAINT sys_tenant_config_pkey PRIMARY KEY (id);

-- Name: sys_tenant_domain sys_tenant_domain_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant_domain
    ADD CONSTRAINT sys_tenant_domain_pkey PRIMARY KEY (id);

-- Name: sys_tenant_impersonation sys_tenant_impersonation_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant_impersonation
    ADD CONSTRAINT sys_tenant_impersonation_pkey PRIMARY KEY (id);

-- Name: sys_tenant_invite sys_tenant_invite_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant_invite
    ADD CONSTRAINT sys_tenant_invite_pkey PRIMARY KEY (id);

-- Name: sys_tenant_member sys_tenant_member_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant_member
    ADD CONSTRAINT sys_tenant_member_pkey PRIMARY KEY (tenant_id, user_id);

-- Name: sys_tenant sys_tenant_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant
    ADD CONSTRAINT sys_tenant_pkey PRIMARY KEY (id);

-- Name: sys_tenant_quota sys_tenant_quota_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant_quota
    ADD CONSTRAINT sys_tenant_quota_pkey PRIMARY KEY (tenant_id, quota_key);

-- Name: sys_tenant_subscription sys_tenant_subscription_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant_subscription
    ADD CONSTRAINT sys_tenant_subscription_pkey PRIMARY KEY (id);

-- Name: sys_usage_counter sys_usage_counter_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_usage_counter
    ADD CONSTRAINT sys_usage_counter_pkey PRIMARY KEY (tenant_id, quota_key, period_key);

-- Name: sys_user sys_user_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_user
    ADD CONSTRAINT sys_user_pkey PRIMARY KEY (id);

-- Name: sys_user_position sys_user_position_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_user_position
    ADD CONSTRAINT sys_user_position_pkey PRIMARY KEY (user_id, position_id);

-- Name: sys_user_role sys_user_role_pkey; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_user_role
    ADD CONSTRAINT sys_user_role_pkey PRIMARY KEY (user_id, role_id);

-- Name: sys_department uk_department_tenant_id; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_department
    ADD CONSTRAINT uk_department_tenant_id UNIQUE (tenant_id, id);

-- Name: sys_file uk_file_object; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_file
    ADD CONSTRAINT uk_file_object UNIQUE (storage_id, object_key);

-- Name: sys_file_reference uk_file_reference; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_file_reference
    ADD CONSTRAINT uk_file_reference UNIQUE (file_id, business_type, business_id, field_name);

-- Name: sys_file uk_file_tenant_id; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_file
    ADD CONSTRAINT uk_file_tenant_id UNIQUE (tenant_id, id);

-- Name: sys_notice uk_notice_tenant_id; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_notice
    ADD CONSTRAINT uk_notice_tenant_id UNIQUE (tenant_id, id);

-- Name: sys_position uk_position_tenant_id; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_position
    ADD CONSTRAINT uk_position_tenant_id UNIQUE (tenant_id, id);

-- Name: sys_refresh_token uk_refresh_token_hash; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_refresh_token
    ADD CONSTRAINT uk_refresh_token_hash UNIQUE (token_hash);

-- Name: sys_role uk_role_tenant_id; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_role
    ADD CONSTRAINT uk_role_tenant_id UNIQUE (tenant_id, id);

-- Name: sys_social_user uk_social_user_external; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_social_user
    ADD CONSTRAINT uk_social_user_external UNIQUE (provider_id, external_user_id);

-- Name: sys_social_user uk_social_user_user; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_social_user
    ADD CONSTRAINT uk_social_user_user UNIQUE (user_type, user_id, provider_id);

-- Name: sys_config uk_sys_config_key; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_config
    ADD CONSTRAINT uk_sys_config_key UNIQUE (config_key);

-- Name: sys_tenant_config uk_tenant_config_key; Type: CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant_config
    ADD CONSTRAINT uk_tenant_config_key UNIQUE (tenant_id, config_key);

-- Name: idx_config_group; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_config_group ON public.sys_config USING btree (config_group);

-- Name: idx_config_log_key; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_config_log_key ON public.sys_config_log USING btree (config_type, config_key, created_at);

-- Name: idx_config_log_tenant_created; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_config_log_tenant_created ON public.sys_config_log USING btree (tenant_id, created_at DESC, id DESC);

-- Name: idx_department_parent; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_department_parent ON public.sys_department USING btree (parent_id);

-- Name: idx_file_reference_tenant_business; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_file_reference_tenant_business ON public.sys_file_reference USING btree (tenant_id, business_type, business_id);

-- Name: idx_file_status; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_file_status ON public.sys_file USING btree (status);

-- Name: idx_file_tenant_created; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_file_tenant_created ON public.sys_file USING btree (tenant_id, created_at DESC);

-- Name: idx_file_uploader; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_file_uploader ON public.sys_file USING btree (uploader_id);

-- Name: idx_job_log_job; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_job_log_job ON public.sys_scheduled_job_log USING btree (job_id, started_at);

-- Name: idx_job_log_success; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_job_log_success ON public.sys_scheduled_job_log USING btree (success, started_at);

-- Name: idx_login_log_success; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_login_log_success ON public.sys_login_log USING btree (success, created_at);

-- Name: idx_login_log_tenant_created; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_login_log_tenant_created ON public.sys_login_log USING btree (tenant_id, created_at DESC, id DESC);

-- Name: idx_login_log_tenant_method_created; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_login_log_tenant_method_created ON public.sys_login_log USING btree (tenant_id, login_method, created_at DESC, id DESC);

-- Name: idx_login_log_user; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_login_log_user ON public.sys_login_log USING btree (user_id, created_at);

-- Name: idx_login_log_username; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_login_log_username ON public.sys_login_log USING btree (username, created_at);

-- Name: idx_mail_config_deleted; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_mail_config_deleted ON public.sys_mail_config USING btree (deleted_at);

-- Name: idx_mail_log_created; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_mail_log_created ON public.sys_mail_log USING btree (created_at DESC, id DESC);

-- Name: idx_mail_log_tenant_created; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_mail_log_tenant_created ON public.sys_mail_log USING btree (tenant_id, created_at DESC, id DESC);

-- Name: idx_menu_parent; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_menu_parent ON public.sys_menu USING btree (parent_id);

-- Name: idx_notice_due_notify; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_notice_due_notify ON public.sys_notice USING btree (publish_at) WHERE ((deleted_at IS NULL) AND ((status)::text = 'published'::text) AND (notified_at IS NULL));

-- Name: idx_notice_read_user; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_notice_read_user ON public.sys_notice_read USING btree (user_id, read_at);

-- Name: idx_notice_status_publish; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_notice_status_publish ON public.sys_notice USING btree (status, publish_at);

-- Name: idx_notice_tenant_status; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_notice_tenant_status ON public.sys_notice USING btree (tenant_id, status, publish_at);

-- Name: idx_notification_tenant_user; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_notification_tenant_user ON public.sys_notification USING btree (tenant_id, user_id, created_at DESC);

-- Name: idx_operation_log_module; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_operation_log_module ON public.sys_operation_log USING btree (module, created_at);

-- Name: idx_operation_log_request; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_operation_log_request ON public.sys_operation_log USING btree (request_id);

-- Name: idx_operation_log_target; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_operation_log_target ON public.sys_operation_log USING btree (target_type, target_id);

-- Name: idx_operation_log_tenant_created; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_operation_log_tenant_created ON public.sys_operation_log USING btree (tenant_id, created_at DESC);

-- Name: idx_operation_log_user; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_operation_log_user ON public.sys_operation_log USING btree (user_id, created_at);

-- Name: idx_page_view_tenant_created; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_page_view_tenant_created ON public.sys_page_view USING btree (tenant_id, created_at DESC, id DESC);

-- Name: idx_page_view_tenant_created_user; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_page_view_tenant_created_user ON public.sys_page_view USING btree (tenant_id, created_at, user_id);

-- Name: idx_plan_menu_menu; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_plan_menu_menu ON public.sys_plan_menu USING btree (menu_id);

-- Name: idx_plan_version_plan; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_plan_version_plan ON public.sys_plan_version USING btree (plan_id, version DESC);

-- Name: idx_refresh_token_family; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_refresh_token_family ON public.sys_refresh_token USING btree (family_id);

-- Name: idx_refresh_token_tenant; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_refresh_token_tenant ON public.sys_refresh_token USING btree (tenant_id) WHERE (tenant_id IS NOT NULL);

-- Name: idx_refresh_token_user; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_refresh_token_user ON public.sys_refresh_token USING btree (user_id, revoked_at, expires_at);

-- Name: idx_role_department_department; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_role_department_department ON public.sys_role_department USING btree (department_id);

-- Name: idx_role_menu_menu; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_role_menu_menu ON public.sys_role_menu USING btree (menu_id);

-- Name: idx_sms_config_deleted; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_sms_config_deleted ON public.sys_sms_config USING btree (deleted_at);

-- Name: idx_social_bind_log_admin_created; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_social_bind_log_admin_created ON public.sys_social_bind_log USING btree (created_at DESC, id DESC) WHERE ((user_type)::text = 'admin'::text);

-- Name: idx_social_bind_log_event; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_social_bind_log_event ON public.sys_social_bind_log USING btree (event, created_at DESC);

-- Name: idx_social_bind_log_provider; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_social_bind_log_provider ON public.sys_social_bind_log USING btree (provider_id, created_at DESC);

-- Name: idx_social_bind_log_tenant_created; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_social_bind_log_tenant_created ON public.sys_social_bind_log USING btree (tenant_id, created_at DESC, id DESC);

-- Name: idx_social_bind_log_user; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_social_bind_log_user ON public.sys_social_bind_log USING btree (user_id, created_at DESC);

-- Name: idx_social_provider_type; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_social_provider_type ON public.sys_social_provider USING btree (provider_type);

-- Name: idx_social_provider_user_type; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_social_provider_user_type ON public.sys_social_provider USING btree (user_type, sort, id) WHERE (deleted_at IS NULL);

-- Name: idx_social_user_union; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_social_user_union ON public.sys_social_user USING btree (union_id) WHERE ((union_id)::text <> ''::text);

-- Name: idx_storage_default; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_storage_default ON public.sys_storage_config USING btree (is_default, enabled);

-- Name: idx_sys_config_owner_plugin; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_sys_config_owner_plugin ON public.sys_config USING btree (owner_plugin) WHERE ((owner_plugin)::text <> ''::text);

-- Name: idx_tenant_config_tenant; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_tenant_config_tenant ON public.sys_tenant_config USING btree (tenant_id);

-- Name: idx_tenant_domain_tenant; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_tenant_domain_tenant ON public.sys_tenant_domain USING btree (tenant_id);

-- Name: idx_tenant_impersonation_open; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_tenant_impersonation_open ON public.sys_tenant_impersonation USING btree (tenant_id, actor_user_id) WHERE (ended_at IS NULL);

-- Name: idx_tenant_invite_pending_user; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_tenant_invite_pending_user ON public.sys_tenant_invite USING btree (tenant_id, invited_user_id) WHERE (((status)::text = 'pending'::text) AND (invited_user_id IS NOT NULL));

-- Name: idx_tenant_invite_tenant; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_tenant_invite_tenant ON public.sys_tenant_invite USING btree (tenant_id, id DESC);

-- Name: idx_tenant_member_department; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_tenant_member_department ON public.sys_tenant_member USING btree (department_id);

-- Name: idx_tenant_member_user; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_tenant_member_user ON public.sys_tenant_member USING btree (user_id);

-- Name: idx_tenant_member_user_last_used; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_tenant_member_user_last_used ON public.sys_tenant_member USING btree (user_id, last_used_at DESC NULLS LAST);

-- Name: idx_usage_counter_tenant; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_usage_counter_tenant ON public.sys_usage_counter USING btree (tenant_id, quota_key, period_key);

-- Name: idx_user_avatar_file; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_user_avatar_file ON public.sys_user USING btree (avatar_file_id) WHERE (avatar_file_id IS NOT NULL);

-- Name: idx_user_email; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_user_email ON public.sys_user USING btree (email);

-- Name: idx_user_mobile; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_user_mobile ON public.sys_user USING btree (mobile);

-- Name: idx_user_position_position; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_user_position_position ON public.sys_user_position USING btree (position_id);

-- Name: idx_user_role_role; Type: INDEX; Schema: public; Owner: -

CREATE INDEX idx_user_role_role ON public.sys_user_role USING btree (role_id);

-- Name: uk_department_code; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_department_code ON public.sys_department USING btree (tenant_id, code) WHERE (deleted_at IS NULL);

-- Name: uk_dict_item_default; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_dict_item_default ON public.sys_dict_item USING btree (dict_type_id) WHERE ((is_default = true) AND (deleted_at IS NULL));

-- Name: uk_dict_item_value; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_dict_item_value ON public.sys_dict_item USING btree (dict_type_id, value) WHERE (deleted_at IS NULL);

-- Name: uk_dict_type_code; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_dict_type_code ON public.sys_dict_type USING btree (code) WHERE (deleted_at IS NULL);

-- Name: uk_mail_config_default; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_mail_config_default ON public.sys_mail_config USING btree (is_default) WHERE (is_default AND (deleted_at IS NULL));

-- Name: uk_menu_code; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_menu_code ON public.sys_menu USING btree (code) WHERE (deleted_at IS NULL);

-- Name: uk_plan_code; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_plan_code ON public.sys_plan USING btree (code);

-- Name: uk_plan_entitlement; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_plan_entitlement ON public.sys_plan_entitlement USING btree (plan_id, entitlement_key);

-- Name: uk_plan_version; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_plan_version ON public.sys_plan_version USING btree (plan_id, version);

-- Name: uk_position_code; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_position_code ON public.sys_position USING btree (tenant_id, code) WHERE (deleted_at IS NULL);

-- Name: uk_role_code; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_role_code ON public.sys_role USING btree (tenant_id, code) WHERE (deleted_at IS NULL);

-- Name: uk_sms_config_default; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_sms_config_default ON public.sys_sms_config USING btree (is_default) WHERE (is_default AND (deleted_at IS NULL));

-- Name: uk_social_provider_one_enabled; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_social_provider_one_enabled ON public.sys_social_provider USING btree (user_type, provider_type) WHERE (enabled AND (deleted_at IS NULL));

-- Name: uk_storage_config_default; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_storage_config_default ON public.sys_storage_config USING btree (is_default) WHERE (is_default AND (deleted_at IS NULL));

-- Name: uk_tenant_code; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_tenant_code ON public.sys_tenant USING btree (code) WHERE (deleted_at IS NULL);

-- Name: uk_tenant_domain_host; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_tenant_domain_host ON public.sys_tenant_domain USING btree (host);

-- Name: uk_tenant_invite_pending_email; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_tenant_invite_pending_email ON public.sys_tenant_invite USING btree (tenant_id, lower((email)::text)) WHERE (((status)::text = 'pending'::text) AND ((email)::text <> ''::text));

-- Name: uk_tenant_invite_token; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_tenant_invite_token ON public.sys_tenant_invite USING btree (token_hash);

-- Name: uk_tenant_slug; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_tenant_slug ON public.sys_tenant USING btree (slug) WHERE ((deleted_at IS NULL) AND ((slug)::text <> ''::text));

-- Name: uk_tenant_subscription_open; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_tenant_subscription_open ON public.sys_tenant_subscription USING btree (tenant_id) WHERE ((status)::text = ANY (ARRAY[('trial'::character varying)::text, ('active'::character varying)::text, ('overdue'::character varying)::text]));

-- Name: uk_user_email; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_user_email ON public.sys_user USING btree (lower((email)::text)) WHERE (((email)::text <> ''::text) AND (deleted_at IS NULL));

-- Name: uk_user_mobile; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_user_mobile ON public.sys_user USING btree (mobile) WHERE (((mobile)::text <> ''::text) AND (deleted_at IS NULL));

-- Name: uk_user_username; Type: INDEX; Schema: public; Owner: -

CREATE UNIQUE INDEX uk_user_username ON public.sys_user USING btree (lower((username)::text)) WHERE (deleted_at IS NULL);

-- Name: sys_department trg_department_parent_tenant; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_department_parent_tenant BEFORE INSERT OR UPDATE OF parent_id, tenant_id ON public.sys_department FOR EACH ROW EXECUTE FUNCTION public.app_check_department_parent_tenant();

-- Deferred so a single transaction may demote the old default before
-- promoting the replacement (create and set-default both do exactly that).
-- Name: sys_storage_config trg_ensure_default_storage_config; Type: TRIGGER; Schema: public; Owner: -

CREATE CONSTRAINT TRIGGER trg_ensure_default_storage_config AFTER INSERT OR DELETE OR UPDATE OF is_default, enabled, deleted_at ON public.sys_storage_config DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.ensure_default_storage_config();

-- Name: sys_department trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_department FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_file trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_file FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_file_reference trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_file_reference FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_notice trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_notice FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_notice_read trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_notice_read FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_notification trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_notification FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_operation_log trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_operation_log FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_position trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_position FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_role trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_role FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_role_department trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_role_department FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_role_menu trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_role_menu FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_tenant_config trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_tenant_config FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_tenant_impersonation trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_tenant_impersonation FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_tenant_invite trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_tenant_invite FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_tenant_member trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_tenant_member FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_tenant_quota trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_tenant_quota FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_tenant_subscription trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_tenant_subscription FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_usage_counter trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_usage_counter FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_user_position trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_user_position FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_user_role trg_fill_tenant_id; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON public.sys_user_role FOR EACH ROW EXECUTE FUNCTION public.app_fill_tenant_id();

-- Name: sys_tenant_member trg_guard_deleted_user_membership; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_guard_deleted_user_membership BEFORE INSERT OR UPDATE ON public.sys_tenant_member FOR EACH ROW EXECUTE FUNCTION public.app_guard_deleted_user_membership();

-- Name: sys_social_user trg_social_user_provider_type; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_social_user_provider_type BEFORE INSERT OR UPDATE OF provider_id, user_type ON public.sys_social_user FOR EACH ROW EXECUTE FUNCTION public.sys_social_user_check_provider_type();

-- Name: sys_config trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_config FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_department trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_department FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_dict_item trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_dict_item FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_dict_type trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_dict_type FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_file trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_file FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_menu trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_menu FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_notice trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_notice FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_plan trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_plan FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_plan_entitlement trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_plan_entitlement FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_position trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_position FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_role trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_role FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_scheduled_job trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_scheduled_job FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_social_provider trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_social_provider FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_storage_config trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_storage_config FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_tenant trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_tenant FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_tenant_domain trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_tenant_domain FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_tenant_member trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_tenant_member FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_tenant_quota trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_tenant_quota FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_tenant_subscription trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_tenant_subscription FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_usage_counter trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_usage_counter FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_user trg_touch_updated_at; Type: TRIGGER; Schema: public; Owner: -

CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.sys_user FOR EACH ROW EXECUTE FUNCTION public.app_touch_updated_at();

-- Name: sys_dict_item fk_dict_item_type; Type: FK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_dict_item
    ADD CONSTRAINT fk_dict_item_type FOREIGN KEY (dict_type_id) REFERENCES public.sys_dict_type(id) ON DELETE CASCADE;

-- Name: sys_file_reference fk_file_reference_file_tenant; Type: FK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_file_reference
    ADD CONSTRAINT fk_file_reference_file_tenant FOREIGN KEY (tenant_id, file_id) REFERENCES public.sys_file(tenant_id, id) ON DELETE CASCADE;

-- Name: sys_scheduled_job_log fk_job_log_job; Type: FK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_scheduled_job_log
    ADD CONSTRAINT fk_job_log_job FOREIGN KEY (job_id) REFERENCES public.sys_scheduled_job(id) ON DELETE CASCADE;

-- Name: sys_notice_read fk_notice_read_notice_tenant; Type: FK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_notice_read
    ADD CONSTRAINT fk_notice_read_notice_tenant FOREIGN KEY (tenant_id, notice_id) REFERENCES public.sys_notice(tenant_id, id) ON DELETE CASCADE;

-- Name: sys_plan_menu fk_plan_menu_menu; Type: FK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_plan_menu
    ADD CONSTRAINT fk_plan_menu_menu FOREIGN KEY (menu_id) REFERENCES public.sys_menu(id) ON DELETE CASCADE;

-- Name: sys_plan_menu fk_plan_menu_plan; Type: FK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_plan_menu
    ADD CONSTRAINT fk_plan_menu_plan FOREIGN KEY (plan_id) REFERENCES public.sys_plan(id) ON DELETE CASCADE;

-- Name: sys_role_department fk_role_department_department_tenant; Type: FK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_role_department
    ADD CONSTRAINT fk_role_department_department_tenant FOREIGN KEY (tenant_id, department_id) REFERENCES public.sys_department(tenant_id, id) ON DELETE CASCADE;

-- Name: sys_tenant_subscription fk_subscription_plan; Type: FK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant_subscription
    ADD CONSTRAINT fk_subscription_plan FOREIGN KEY (plan_id) REFERENCES public.sys_plan(id);

-- Name: sys_tenant_subscription fk_subscription_tenant; Type: FK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant_subscription
    ADD CONSTRAINT fk_subscription_tenant FOREIGN KEY (tenant_id) REFERENCES public.sys_tenant(id);

-- Name: sys_tenant_invite fk_tenant_invite_department; Type: FK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_tenant_invite
    ADD CONSTRAINT fk_tenant_invite_department FOREIGN KEY (tenant_id, department_id) REFERENCES public.sys_department(tenant_id, id) DEFERRABLE INITIALLY DEFERRED;

-- Name: sys_user_position fk_user_position_position_tenant; Type: FK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_user_position
    ADD CONSTRAINT fk_user_position_position_tenant FOREIGN KEY (tenant_id, position_id) REFERENCES public.sys_position(tenant_id, id) ON DELETE CASCADE;

-- Name: sys_user_role fk_user_role_role_tenant; Type: FK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_user_role
    ADD CONSTRAINT fk_user_role_role_tenant FOREIGN KEY (tenant_id, role_id) REFERENCES public.sys_role(tenant_id, id) ON DELETE CASCADE;

-- Name: sys_mail_template_content sys_mail_template_content_template_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_mail_template_content
    ADD CONSTRAINT sys_mail_template_content_template_id_fkey FOREIGN KEY (template_id) REFERENCES public.sys_mail_template(id) ON DELETE CASCADE;

-- Name: sys_sms_template_content sys_sms_template_content_template_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -

ALTER TABLE ONLY public.sys_sms_template_content
    ADD CONSTRAINT sys_sms_template_content_template_id_fkey FOREIGN KEY (template_id) REFERENCES public.sys_sms_template(id) ON DELETE CASCADE;

-- Name: sys_config_log; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_config_log ENABLE ROW LEVEL SECURITY;

-- Name: sys_department; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_department ENABLE ROW LEVEL SECURITY;

-- Name: sys_file; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_file ENABLE ROW LEVEL SECURITY;

-- Name: sys_file_reference; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_file_reference ENABLE ROW LEVEL SECURITY;

-- Name: sys_login_log; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_login_log ENABLE ROW LEVEL SECURITY;

-- Name: sys_mail_log; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_mail_log ENABLE ROW LEVEL SECURITY;

-- Name: sys_notice; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_notice ENABLE ROW LEVEL SECURITY;

-- Name: sys_notice_read; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_notice_read ENABLE ROW LEVEL SECURITY;

-- Name: sys_notification; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_notification ENABLE ROW LEVEL SECURITY;

-- Name: sys_operation_log; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_operation_log ENABLE ROW LEVEL SECURITY;

-- Name: sys_page_view; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_page_view ENABLE ROW LEVEL SECURITY;

-- Name: sys_position; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_position ENABLE ROW LEVEL SECURITY;

-- Name: sys_role; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_role ENABLE ROW LEVEL SECURITY;

-- Name: sys_role_department; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_role_department ENABLE ROW LEVEL SECURITY;

-- Name: sys_role_menu; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_role_menu ENABLE ROW LEVEL SECURITY;

-- Name: sys_tenant; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_tenant ENABLE ROW LEVEL SECURITY;

-- Name: sys_tenant_config; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_tenant_config ENABLE ROW LEVEL SECURITY;

-- Name: sys_tenant_impersonation; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_tenant_impersonation ENABLE ROW LEVEL SECURITY;

-- Name: sys_tenant_invite; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_tenant_invite ENABLE ROW LEVEL SECURITY;

-- Name: sys_tenant_member; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_tenant_member ENABLE ROW LEVEL SECURITY;

-- Name: sys_tenant_quota; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_tenant_quota ENABLE ROW LEVEL SECURITY;

-- Name: sys_tenant_subscription; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_tenant_subscription ENABLE ROW LEVEL SECURITY;

-- Name: sys_usage_counter; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_usage_counter ENABLE ROW LEVEL SECURITY;

-- Name: sys_user_position; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_user_position ENABLE ROW LEVEL SECURITY;

-- Name: sys_user_role; Type: ROW SECURITY; Schema: public; Owner: -

ALTER TABLE public.sys_user_role ENABLE ROW LEVEL SECURITY;

-- Name: sys_config_log tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_config_log USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_department tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_department USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_file tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_file USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_file_reference tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_file_reference USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_login_log tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_login_log USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_mail_log tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_mail_log USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_notice tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_notice USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_notice_read tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_notice_read USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_notification tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_notification USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_operation_log tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_operation_log USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_page_view tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_page_view USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_position tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_position USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_role tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_role USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_role_department tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_role_department USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_role_menu tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_role_menu USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_social_bind_log tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_social_bind_log USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_tenant tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_tenant USING ((public.app_rls_bypass() OR (id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (id = public.app_current_tenant_id())));

-- Name: sys_tenant_config tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_tenant_config USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_tenant_impersonation tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_tenant_impersonation USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_tenant_invite tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_tenant_invite USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_tenant_member tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_tenant_member USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_tenant_quota tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_tenant_quota USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_tenant_subscription tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_tenant_subscription USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_usage_counter tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_usage_counter USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_user_position tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_user_position USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

-- Name: sys_user_role tenant_isolation; Type: POLICY; Schema: public; Owner: -

CREATE POLICY tenant_isolation ON public.sys_user_role USING ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))) WITH CHECK ((public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id())));

COMMIT;
