import { useCallback, useEffect, useState, type ReactNode } from 'react';
import { Button, Form, Input, Spin, Tag } from 'antd';
import type { AxiosError } from 'axios';
import { useTranslation } from 'react-i18next';
import { Link, Navigate, useNavigate, useParams } from 'react-router-dom';
import { ArrowLeft, Building2, Clock, Mail, ShieldCheck, UserRound } from 'lucide-react';
import {
  acceptInvite,
  previewInvite,
  registerInvite,
  type InvitePreview,
  type InviteStatus,
} from '@/api/lifecycle';
import { AuthLoginActionSurface, authToast } from '@/components/auth/AuthToast';
import { ValidatedFormItem } from '@/components/FormItemLabel';
import { AuthLayout } from '@/layout/AuthLayout';
import { useAccessStore } from '@/stores/access';
import { useTabsStore } from '@/stores/tabs';
import { useAuthStore } from '@/stores/auth';
import type { ApiEnvelope } from '@/types';
import { formatDateTime } from '@/utils/format-time';
import {
  asciiCredentialFromInput,
  formValidator,
  passwordError,
  usernameError,
} from '@/utils/user-validation';
import { workspaceHomePath } from '@/utils/workspace';

type RegisterFormValues = {
  username: string;
  password: string;
  confirmPassword: string;
};

const STATUS_COLORS: Record<InviteStatus, string> = {
  pending: 'green',
  accepted: 'blue',
  expired: 'orange',
  revoked: 'red',
};

/** 同时展示登录账号和姓名；缺失或重复时只保留有区分度的那一个。 */
function currentAccountLabel(user?: { username?: string; nickname?: string } | null) {
  const username = user?.username?.trim() ?? '';
  const nickname = user?.nickname?.trim() ?? '';
  if (!username) return nickname;
  if (!nickname || nickname === username) return username;
  return `${username}（${nickname}）`;
}

/**
 * Email-invite landing page: one structured summary card so every state
 * (pending / accepted / expired / revoked, logged in or not) reads at a
 * glance — who invited, what you get, until when, and the one action.
 */
export function InvitePage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { token = '' } = useParams();
  const accessToken = useAccessStore((state) => state.accessToken);
  const userInfo = useAccessStore((state) => state.userInfo);
  const switchTenant = useAuthStore((state) => state.switchTenant);
  const loadAccess = useAuthStore((state) => state.loadAccess);
  const [preview, setPreview] = useState<InvitePreview>();
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notFound, setNotFound] = useState(false);
  const [registerForm] = Form.useForm<RegisterFormValues>();

  const load = useCallback(async () => {
    if (!token) {
      setLoading(false);
      setNotFound(true);
      setError(t('invite.invalid'));
      return;
    }
    setLoading(true);
    try {
      setPreview(await previewInvite(token));
      setNotFound(false);
      setError('');
    } catch (err) {
      const response = (err as AxiosError<ApiEnvelope<unknown>>).response;
      setNotFound(response?.status === 404 || response?.data?.code === 40401);
      setError(response?.data?.message || t('invite.invalid'));
    } finally {
      setLoading(false);
    }
  }, [t, token]);

  useEffect(() => {
    void load();
  }, [load]);

  // 邀请页是公开路由，不经过 Protected 的 bootstrap；已登录但 userInfo 未就绪
  // 时按需拉取，文案才能拿到账号和姓名。失败时保持未展示，接受按钮会走 401 回登录。
  useEffect(() => {
    if (accessToken && !userInfo) {
      void loadAccess().catch(() => undefined);
    }
  }, [accessToken, loadAccess, userInfo]);

  const loginRedirect = `/auth/login?redirect=${encodeURIComponent(`/auth/invite/${token}`)}`;

  const accept = async () => {
    setBusy(true);
    setError('');
    try {
      const result = await acceptInvite(token);
      await switchTenant(result.tenantId);
      navigate(workspaceHomePath(useAccessStore.getState().userInfo), { replace: true });
      useTabsStore.getState().reset();
    } catch (err) {
      const envelope = (err as AxiosError<ApiEnvelope<unknown>>).response?.data;
      if (envelope?.code === 401) {
        navigate(loginRedirect, { replace: true });
        return;
      }
      setError(envelope?.message || t('invite.acceptFailed'));
    } finally {
      setBusy(false);
    }
  };

  const submitRegister = async () => {
    let values: RegisterFormValues;
    try {
      values = await registerForm.validateFields();
    } catch {
      return;
    }
    setBusy(true);
    setError('');
    try {
      const result = await registerInvite(token, {
        username: values.username.trim(),
        password: values.password,
      });
      useAccessStore.getState().setAccessToken(result.accessToken);
      useAccessStore.getState().setTenantId(result.tenantId);
      await loadAccess();
      navigate(workspaceHomePath(useAccessStore.getState().userInfo), { replace: true });
      useTabsStore.getState().reset();
    } catch (err) {
      const envelope = (err as AxiosError<ApiEnvelope<unknown>>).response?.data;
      authToast.error(envelope?.message || t('invite.registerFailed'));
    } finally {
      setBusy(false);
    }
  };

  const status: InviteStatus = preview?.status ?? 'pending';
  const pending = status === 'pending';
  const emailRegistered = !!preview?.emailRegistered;
  const minPassword = preview?.passwordMinLength || 8;
  const fatal = error && !preview;

  const identity = preview?.isTenantAdmin
    ? t('invite.roleTenantAdmin')
    : (preview?.roleNames ?? []).join(t('common.enumerationSeparator'));
  const accountLabel = currentAccountLabel(userInfo);

  type DetailRow = {
    icon: ReactNode;
    key: string;
    label: string;
    value: string;
  };
  const details: DetailRow[] = preview
    ? ([
        preview.inviterName
          ? {
              icon: <UserRound size={14} />,
              key: 'inviter',
              label: t('invite.inviter'),
              value: preview.inviterName,
            }
          : null,
        preview.email
          ? {
              icon: <Mail size={14} />,
              key: 'email',
              label: t('invite.email'),
              value: preview.email,
            }
          : null,
        identity
          ? {
              icon: <ShieldCheck size={14} />,
              key: 'identity',
              label: t('invite.identity'),
              value: identity,
            }
          : null,
        preview.departmentName
          ? {
              icon: <Building2 size={14} />,
              key: 'department',
              label: t('invite.department'),
              value: preview.departmentName,
            }
          : null,
        {
          icon: <Clock size={14} />,
          key: 'expires',
          label: t('invite.expiresAt'),
          value: formatDateTime(preview.expiresAt),
        },
        pending && accessToken && accountLabel
          ? {
              icon: <UserRound size={14} />,
              key: 'currentAccount',
              label: t('invite.currentAccount'),
              value: accountLabel,
            }
          : null,
        status === 'accepted' && preview.acceptedAt
          ? {
              icon: <Clock size={14} />,
              key: 'accepted',
              label: t('invite.acceptedAt'),
              value: formatDateTime(preview.acceptedAt),
            }
          : null,
      ] as (DetailRow | null)[]).filter((row): row is DetailRow => row !== null)
    : [];

  let stateMessage = '';
  if (preview && status === 'accepted') {
    stateMessage = t('invite.alreadyAccepted');
  } else if (preview && !pending) {
    stateMessage = t('invite.notPending');
  }

  if (notFound && !loading) {
    return <Navigate replace to="/404" />;
  }

  return (
    <AuthLayout>
      <div className="auth-form-card auth-invite-card">
        {loading ? (
          <div className="startup-loading">
            <Spin size="large" />
          </div>
        ) : fatal ? (
          <>
            <p className="auth-invite-message is-error">{error}</p>
            <Link to="/auth/login">{t('signup.backToLogin')}</Link>
          </>
        ) : preview ? (
          <>
            <div className="auth-invite-head">
              <Link
                aria-label={t('signup.backToLogin')}
                className="auth-invite-back"
                to="/auth/login"
              >
                <ArrowLeft size={18} />
              </Link>
              <h2 className="auth-invite-title">
                {t('invite.joinTenant', { tenant: preview.tenantName })}
              </h2>
              <Tag className="auth-invite-status" color={STATUS_COLORS[status]}>
                {t(`invite.status.${status}`)}
              </Tag>
            </div>

            <dl className="auth-invite-details">
              {details.map((row) => (
                <div className="auth-invite-detail-row" key={row.key}>
                  <dt>
                    {row.icon}
                    {row.label}
                  </dt>
                  <dd>
                    <span className="auth-invite-detail-value">{row.value}</span>
                  </dd>
                </div>
              ))}
            </dl>

            {stateMessage ? (
              <p className={`auth-invite-notice${pending ? '' : ' is-terminal'}`}>{stateMessage}</p>
            ) : null}
            {error ? <p className="auth-invite-notice is-error">{error}</p> : null}

            {pending && accessToken ? (
              <Button
                block
                className="auth-login-submit"
                loading={busy}
                size="large"
                type="primary"
                onClick={() => void accept()}
              >
                {t('invite.accept')}
              </Button>
            ) : null}

            {pending && !accessToken && (emailRegistered || !preview.email) ? (
              <>
                <p className="auth-invite-hint">
                  {preview.email ? t('invite.emailTaken') : t('invite.openInviteHint')}
                </p>
                <Button
                  block
                  className="auth-login-submit"
                  size="large"
                  type="primary"
                  onClick={() => navigate(loginRedirect)}
                >
                  {t('invite.signInToAccept')}
                </Button>
              </>
            ) : null}

            {pending && !accessToken && !emailRegistered && preview.email ? (
              <>
                <Form
                  className="auth-invite-register"
                  form={registerForm}
                  layout="vertical"
                  requiredMark={false}
                  onFinish={() => void submitRegister()}
                >
                  <ValidatedFormItem
                    name="username"
                    rules={[
                      { required: true, message: t('auth.usernameRequired') },
                      { validator: formValidator(usernameError) },
                    ]}
                  >
                    <Input autoComplete="username" maxLength={64} placeholder={t('auth.usernamePlaceholder')} size="large" />
                  </ValidatedFormItem>
                  <ValidatedFormItem
                    getValueFromEvent={asciiCredentialFromInput}
                    name="password"
                    rules={[
                      { required: true, message: t('auth.passwordRequired') },
                      {
                        validator: formValidator((value) =>
                          passwordError(value ?? '', minPassword, registerForm.getFieldValue('username')),
                        ),
                      },
                    ]}
                  >
                    <Input.Password
                      autoComplete="new-password"
                      maxLength={64}
                      placeholder={t('auth.passwordPlaceholder')}
                      size="large"
                    />
                  </ValidatedFormItem>
                  <ValidatedFormItem
                    dependencies={['password']}
                    getValueFromEvent={asciiCredentialFromInput}
                    name="confirmPassword"
                    rules={[
                      { required: true, message: t('signup.confirmPasswordRequired') },
                      ({ getFieldValue }) => ({
                        validator: async (_rule, value?: string) => {
                          if (value === getFieldValue('password')) return;
                          throw new Error(t('validation.passwordMismatch'));
                        },
                      }),
                    ]}
                  >
                    <Input.Password
                      autoComplete="new-password"
                      maxLength={64}
                      placeholder={t('common.inputPlaceholder', { label: t('signup.confirmPassword') })}
                      size="large"
                    />
                  </ValidatedFormItem>
                  <AuthLoginActionSurface>
                    <Button
                      block
                      className="auth-login-submit"
                      htmlType="submit"
                      loading={busy}
                      size="large"
                      type="primary"
                    >
                      {t('invite.createAndJoin')}
                    </Button>
                  </AuthLoginActionSurface>
                </Form>
              </>
            ) : null}
          </>
        ) : null}
      </div>
    </AuthLayout>
  );
}
