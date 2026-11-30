import { useTranslation } from 'react-i18next';
import type { AdminUserInfo } from '@/types';
import { PasswordForm } from './PasswordForm';
import { SettingsSection } from './SettingsSection';

/**
 * 密码设置 — the only credential action a user performs on themselves. The
 * account summary rows (bound email / mobile / status) that used to live here
 * belong to 基本信息 and are gone; this panel is the password form alone.
 */
export function PasswordSettings({ user }: { user: AdminUserInfo }) {
  const { t } = useTranslation();
  return (
    <SettingsSection
      description={t('pages.profile.passwordDesc')}
      title={t('pages.profile.passwordTab')}
    >
      <PasswordForm user={user} />
    </SettingsSection>
  );
}
