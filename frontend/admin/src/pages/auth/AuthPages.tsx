import { useEffect, useState, type ReactNode } from 'react';
import { Button, Form, Input } from 'antd';
import type { AxiosError } from 'axios';
import { ArrowRight, Check, LayoutDashboard, LoaderCircle, LogIn, UserRound, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useLocation, useNavigate } from 'react-router-dom';
import { bindOAuthApi, exchangeOAuthApi, type OAuthExchangeIdentity } from '@/api/auth';
import { AuthLoginActionSurface, authToast } from '@/components/auth/AuthToast';
import { LoginFormPanel } from '@/components/auth/LoginFormPanel';
import { AuthLayout, AuthTitle } from '@/layout/AuthLayout';
import { SocialProviderIcon } from '@/pages/profile/SocialProviderIcon';
import {
  loginLockAccentFromRatio,
  loginLockProgressScale,
  loginLockTintFromRatio,
  resolveLockTotalMs,
} from '@/pages/auth/login-lock';
import { useAccessStore } from '@/stores/access';
import { useAuthStore } from '@/stores/auth';
import type { ApiEnvelope } from '@/types';
import { PROVIDER_TYPE_LABEL_KEYS } from '@/utils/provider-label';
import { workspaceHomePath } from '@/utils/workspace';
import { asciiCredentialError, asciiCredentialFromInput, formValidator } from '@/utils/user-validation';

export { loginLockAccentFromRatio, loginLockProgressScale, loginLockTintFromRatio, resolveLockTotalMs };

export function LoginPage() {
  return (
    <AuthLayout>
      <LoginFormPanel />
    </AuthLayout>
  );
}

export function OAuthCallbackPage() {
  const location = useLocation();
  const params = new URLSearchParams(location.search);
  // An unbound external identity leaves the callback with a one-time bind
  // token: the visitor proves an existing account instead of hitting a dead
  // 403, and binding hands back a full session.
  const bindToken = params.get('bindToken');
  if (bindToken) {
    return <OAuthBindPanel bindToken={bindToken} fromProfile={params.get('from') === 'profile'} />;
  }
  return <OAuthExchangeCard />;
}

type OAuthCallbackResult = {
  kind: 'success' | 'error';
  message: string;
  target: string;
  identity?: OAuthExchangeIdentity;
};

/** Same rule as the invite page: show username and nickname when distinct. */
function localAccountLabel(username: string, nickname?: string) {
  const user = username.trim();
  const nick = nickname?.trim() ?? '';
  if (!user) return nick;
  if (!nick || nick === user) return user;
  return `${user}（${nick}）`;
}

/** Vendor label first, then the external account (username / email / id). */
function socialAccountLabel(identity: OAuthExchangeIdentity, t: (key: string) => string) {
  const key = PROVIDER_TYPE_LABEL_KEYS[identity.providerType];
  const provider = key ? t(key) : identity.providerType;
  const external =
    identity.externalUsername?.trim() ||
    identity.externalEmail?.trim() ||
    identity.externalUserId?.trim() ||
    '';
  return { provider, external };
}

function OAuthExchangeCard() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const location = useLocation();
  const [result, setResult] = useState<OAuthCallbackResult | null>(null);
  useEffect(() => {
    const params = new URLSearchParams(location.search);
    const fromProfile = params.get('from') === 'profile';
    const code = params.get('code');
    if (!code) {
      setResult({
        kind: 'error',
        message: t('auth.missingCode'),
        target: fromProfile ? '/profile' : '/auth/login',
      });
      return;
    }
    void exchangeOAuthApi(code)
      .then(async (token) => {
        useAccessStore.getState().setAccessToken(token.accessToken);
        await useAuthStore.getState().loadAccess();
        // A binding started from the personal center returns here; land back
        // on the profile so the refreshed binding list is visible.
        const target = fromProfile
          ? '/profile'
          : workspaceHomePath(useAccessStore.getState().userInfo);
        setResult({ kind: 'success', message: t('auth.oauthSuccess'), target, identity: token.identity });
      })
      .catch((error: unknown) => {
        // Keep the business message on screen until the user confirms; an
        // automatic redirect would hide it before it can be read.
        const envelope = (error as AxiosError<ApiEnvelope<unknown>>).response?.data;
        setResult({
          kind: 'error',
          message: envelope?.message || t('auth.oauthFailed'),
          target: fromProfile ? '/profile' : '/auth/login',
        });
      });
  }, [location.search, t]);

  const state: 'processing' | 'success' | 'error' = result?.kind ?? 'processing';
  const statusIcon: ReactNode =
    state === 'processing' ? (
      <LoaderCircle className="auth-oauth-result-spinner" size={24} strokeWidth={2.2} />
    ) : state === 'success' ? (
      <Check size={24} strokeWidth={2.6} />
    ) : (
      <X size={24} strokeWidth={2.4} />
    );
  const heading = result ? result.message : t('auth.oauthResultProcessingTitle');
  const hint =
    state === 'success'
      ? t('auth.oauthResultSuccessHint')
      : state === 'error'
        ? t('auth.oauthResultErrorHint')
        : t('auth.oauthProcessing');

  const destination =
    result?.target === '/profile'
      ? { icon: <UserRound size={14} />, label: t('auth.oauthResultDestProfile') }
      : result?.target === '/auth/login'
        ? { icon: <LogIn size={14} />, label: t('auth.oauthResultDestLogin') }
        : { icon: <LayoutDashboard size={14} />, label: t('auth.oauthResultDestWorkspace') };

  const identity = state === 'success' ? result?.identity : undefined;
  const social = identity ? socialAccountLabel(identity, t) : undefined;
  const local = identity ? localAccountLabel(identity.username, identity.nickname) : '';

  return (
    <AuthLayout>
      <div className={`auth-form-card auth-oauth-result-card is-${state}`}>
        <AuthTitle title={t('auth.oauthTitle')} />
        <div aria-live="polite" className="auth-oauth-result-panel" role="status">
          <div aria-hidden className="auth-oauth-result-emblem">
            {statusIcon}
          </div>
          <h3 className="auth-oauth-result-title">{heading}</h3>
          <p className="auth-oauth-result-hint">{hint}</p>
          {result ? (
            <dl className="auth-oauth-result-details">
              <div className="auth-oauth-result-detail-row">
                <dt>
                  <SocialProviderIcon className="auth-oauth-result-identity-provider" providerType={identity?.providerType ?? ''} />
                  {t('auth.oauthResultSocialAccount')}
                </dt>
                <dd>
                  {social ? (
                    <>
                      <span className="auth-oauth-result-identity-value">{social.provider}</span>
                      {social.external ? (
                        <span className="auth-oauth-result-identity-external">{social.external}</span>
                      ) : null}
                    </>
                  ) : (
                    <span className="auth-oauth-result-identity-placeholder">—</span>
                  )}
                </dd>
              </div>
              <div className="auth-oauth-result-detail-row">
                <dt>
                  <UserRound size={14} />
                  {t('auth.oauthResultLocalAccount')}
                </dt>
                <dd>
                  {local ? (
                    <span className="auth-oauth-result-identity-value">{local}</span>
                  ) : (
                    <span className="auth-oauth-result-identity-placeholder">—</span>
                  )}
                </dd>
              </div>
              <div className="auth-oauth-result-detail-row auth-oauth-result-destination">
                <dt>{t('auth.oauthResultDestination')}</dt>
                <dd className="auth-oauth-result-destination-value">
                  {destination.icon}
                  {destination.label}
                </dd>
              </div>
            </dl>
          ) : (
            <div aria-hidden className="auth-oauth-result-progress">
              <span />
            </div>
          )}
        </div>
        {result ? (
          <AuthLoginActionSurface>
            <Button
              block
              className="auth-login-submit auth-oauth-result-submit"
              onClick={() => navigate(result.target, { replace: true })}
              size="large"
              type="primary"
            >
              <span className="auth-login-submit-inner">
                {t('auth.oauthResultConfirm')}
                <ArrowRight aria-hidden size={16} />
              </span>
            </Button>
          </AuthLoginActionSurface>
        ) : null}
      </div>
    </AuthLayout>
  );
}

/**
 * 绑定已有账号:the bind page for an unbound third-party identity. The
 * credentials verify against the local account; on success the binding is
 * stored and the caller is signed in with a fresh token pair, so no second
 * login round-trip is needed.
 */
function OAuthBindPanel({ bindToken, fromProfile }: { bindToken: string; fromProfile: boolean }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [form] = Form.useForm();
  const [submitting, setSubmitting] = useState(false);

  const submit = async (values: { password: string; username: string }) => {
    setSubmitting(true);
    try {
      const token = await bindOAuthApi({
        bindToken,
        deviceName: navigator.userAgent,
        password: values.password,
        username: values.username,
      });
      useAccessStore.getState().setAccessToken(token.accessToken);
      await useAuthStore.getState().loadAccess();
      const home = workspaceHomePath(useAccessStore.getState().userInfo);
      navigate(fromProfile ? '/profile' : home, { replace: true });
    } catch (error) {
      // Same surface as a normal sign-in: the localized business message from
      // the server (e.g. "用户名或密码错误"), no "binding failed:" prefix.
      const envelope = (error as AxiosError<ApiEnvelope<unknown>>).response?.data;
      authToast.error(envelope?.message || t('auth.oauthBindFailed'));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <AuthLayout>
      <div className="auth-form-card">
        <AuthTitle subtitle={t('auth.oauthBindSubtitle')} title={t('auth.oauthBindTitle')} />
        <Form
          className="auth-login-form"
          form={form}
          layout="vertical"
          onFinish={(values) => void submit(values as { password: string; username: string })}
          requiredMark={false}
        >
          <Form.Item
            getValueFromEvent={asciiCredentialFromInput}
            name="username"
            rules={[
              { required: true, message: t('auth.usernameRequired') },
              { validator: formValidator(asciiCredentialError) },
            ]}
          >
            <Input autoComplete="username" placeholder={t('auth.usernamePlaceholder')} size="large" />
          </Form.Item>
          <Form.Item
            getValueFromEvent={asciiCredentialFromInput}
            name="password"
            rules={[
              { required: true, message: t('auth.passwordRequired') },
              { validator: formValidator(asciiCredentialError) },
            ]}
          >
            <Input.Password autoComplete="current-password" placeholder={t('auth.passwordPlaceholder')} size="large" />
          </Form.Item>
          <AuthLoginActionSurface>
            <div className="auth-login-action">
              <Button
                block
                className="auth-login-submit"
                data-testid="oauth-bind-submit"
                disabled={submitting}
                htmlType="submit"
                loading={submitting}
                size="large"
                type="primary"
              >
                {t('auth.oauthBindSubmit')}
              </Button>
            </div>
          </AuthLoginActionSurface>
        </Form>
      </div>
    </AuthLayout>
  );
}
