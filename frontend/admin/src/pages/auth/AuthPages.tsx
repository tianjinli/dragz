import { useEffect, useState } from 'react';
import { Alert, Button, Form, Input } from 'antd';
import type { AxiosError } from 'axios';
import { useTranslation } from 'react-i18next';
import { useLocation, useNavigate } from 'react-router-dom';
import { bindOAuthApi, exchangeOAuthApi } from '@/api/auth';
import { AuthLoginActionSurface, authToast } from '@/components/auth/AuthToast';
import { LoginFormPanel } from '@/components/auth/LoginFormPanel';
import { AuthLayout, AuthTitle } from '@/layout/AuthLayout';
import {
  loginLockAccentFromRatio,
  loginLockProgressScale,
  loginLockTintFromRatio,
  resolveLockTotalMs,
} from '@/pages/auth/login-lock';
import { useAccessStore } from '@/stores/access';
import { useAuthStore } from '@/stores/auth';
import type { ApiEnvelope } from '@/types';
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
};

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
        setResult({ kind: 'success', message: t('auth.oauthSuccess'), target });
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
  return (
    <AuthLayout>
      <div className="auth-form-card">
        <AuthTitle subtitle={t('auth.oauthSubtitle')} title={t('auth.oauthTitle')} />
        <Alert
          showIcon
          type={result?.kind === 'error' ? 'error' : result ? 'success' : 'info'}
          title={result ? result.message : t('auth.oauthProcessing')}
        />
        {result ? (
          <AuthLoginActionSurface>
            <div className="auth-login-action">
              <Button
                block
                className="auth-login-submit"
                onClick={() => navigate(result.target, { replace: true })}
                size="large"
                type="primary"
              >
                {t('auth.oauthResultConfirm')}
              </Button>
            </div>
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
