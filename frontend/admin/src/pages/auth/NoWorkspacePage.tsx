import { Button } from 'antd';
import { useTranslation } from 'react-i18next';
import { Navigate, useNavigate } from 'react-router-dom';
import { AuthLayout, AuthTitle } from '@/layout/AuthLayout';
import { useAccessStore } from '@/stores/access';
import { useAuthStore } from '@/stores/auth';
import { needsWorkspace, workspaceHomePath } from '@/utils/workspace';

/**
 * Signed-in account with zero tenant memberships. Avoids dumping the visitor
 * into an empty AdminLayout / Forbidden shell after they were removed from
 * their only workspace (or never joined one).
 */
export function NoWorkspacePage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const token = useAccessStore((state) => state.accessToken);
  const user = useAccessStore((state) => state.userInfo);
  const logout = useAuthStore((state) => state.logout);

  if (!token) {
    return <Navigate replace to="/auth/login" />;
  }
  if (!needsWorkspace(user)) {
    return <Navigate replace to={workspaceHomePath(user)} />;
  }

  const leave = async () => {
    await logout();
    navigate('/auth/login', { replace: true });
  };

  return (
    <AuthLayout>
      <AuthTitle subtitle={t('auth.noWorkspaceSubtitle')} title={t('auth.noWorkspaceTitle')} />
      <p className="auth-invite-notice is-terminal">{t('auth.noWorkspaceHint')}</p>
      <Button block className="auth-login-submit" size="large" type="primary" onClick={() => void leave()}>
        {t('auth.noWorkspaceLogout')}
      </Button>
    </AuthLayout>
  );
}
