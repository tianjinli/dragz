import { useEffect, useState } from 'react';
import { Button, Form, Input, Modal, Tooltip, message } from 'antd';
import { KeyRound, Mail, Pencil, Smartphone } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { sendContactCodeApi, updateEmailApi } from '@/api/auth';
import { useMailGuard } from '@/hooks/useMailGuard';
import { useAuthStore } from '@/stores/auth';
import type { AdminUserInfo } from '@/types';
import { emailError } from '@/utils/user-validation';
import { PasswordForm } from './PasswordForm';
import { SettingsSection } from './SettingsSection';

function maskEmail(value: string) {
  const [local, domain] = value.split('@');
  if (!local || !domain) return value;
  if (local.length <= 2) return `${local[0] ?? ''}***@${domain}`;
  return `${local.slice(0, 1)}***${local.slice(-1)}@${domain}`;
}

function maskMobile(value: string) {
  if (value.length < 7) return value;
  return `${value.slice(0, 3)}****${value.slice(-4)}`;
}

/**
 * 账号安全 — verified email change, read-only mobile (SMS not wired yet),
 * and password.
 */
export function PasswordSettings({ user }: { user: AdminUserInfo }) {
  const { t } = useTranslation();
  const loadAccess = useAuthStore((state) => state.loadAccess);
  const [emailOpen, setEmailOpen] = useState(false);
  const [passwordOpen, setPasswordOpen] = useState(false);
  const [form] = Form.useForm<{ code: string; target: string }>();
  const [sending, setSending] = useState(false);
  const [saving, setSaving] = useState(false);
  const [cooldown, setCooldown] = useState(0);
  // Guard the email-edit action: editing needs a verification code, so with no
  // default SMTP account we show the mail-config guide and resume on return.
  const { mailConfigured, request: requestEditEmail, modal: mailGuardModal } = useMailGuard({
    action: 'editEmail',
    onResume: () => {
      setPasswordOpen(false);
      setEmailOpen(true);
      form.setFieldsValue({ code: '', target: user.email || '' });
    },
  });

  useEffect(() => {
    if (cooldown <= 0) return undefined;
    const timer = window.setTimeout(() => setCooldown((value) => value - 1), 1000);
    return () => window.clearTimeout(timer);
  }, [cooldown]);

  const closeEmail = () => {
    setEmailOpen(false);
    form.resetFields();
    setCooldown(0);
  };

  const openEmail = () => {
    setPasswordOpen(false);
    setEmailOpen(true);
    form.setFieldsValue({ code: '', target: user.email || '' });
  };

  const sendCode = async () => {
    const target = String(form.getFieldValue('target') ?? '').trim();
    const error = emailError(target);
    if (error || !target) {
      form.setFields([{ errors: [error || t('pages.profile.newEmailRequired')], name: 'target' }]);
      return;
    }
    setSending(true);
    try {
      await sendContactCodeApi({ channel: 'email', target });
      setCooldown(60);
      void message.success(t('pages.profile.codeSent'));
    } finally {
      setSending(false);
    }
  };

  const submitEmail = async () => {
    const values = await form.validateFields();
    setSaving(true);
    try {
      await updateEmailApi({ code: values.code.trim(), email: values.target.trim() });
      await loadAccess();
      closeEmail();
      void message.success(t('pages.profile.contactUpdated'));
    } finally {
      setSaving(false);
    }
  };

  const emailText = user.email ? maskEmail(user.email) : t('pages.profile.notBound');
  const mobileText = user.mobile ? maskMobile(user.mobile) : t('pages.profile.notBound');

  return (
    <SettingsSection
      description={t('pages.profile.securityDesc')}
      title={t('pages.profile.securityTitle')}
    >
      <div className="settings-security-block">
        <ul className="settings-security-list">
          <li className="settings-security-item">
            <span aria-hidden="true" className="settings-security-icon">
              <Mail size={16} strokeWidth={1.75} />
            </span>
            <div className="settings-security-copy">
              <div className="settings-security-label">{t('pages.profile.email')}</div>
              <div className="settings-security-value" title={user.email || undefined}>
                {emailText}
              </div>
              {!mailConfigured ? (
                <div className="settings-security-hint">{t('pages.profile.emailMailUnconfigured')}</div>
              ) : null}
            </div>
            <Tooltip title={t('pages.profile.editEmail')}>
              <button
                aria-label={t('pages.profile.editEmail')}
                className="settings-security-edit"
                onClick={() => requestEditEmail(openEmail)}
                type="button"
              >
                <Pencil size={15} strokeWidth={1.75} />
              </button>
            </Tooltip>
          </li>
          <li className="settings-security-item">
            <span aria-hidden="true" className="settings-security-icon">
              <Smartphone size={16} strokeWidth={1.75} />
            </span>
            <div className="settings-security-copy">
              <div className="settings-security-label">{t('pages.profile.mobile')}</div>
              <div className="settings-security-value" title={user.mobile || undefined}>
                {mobileText}
              </div>
              <div className="settings-security-hint">{t('pages.profile.mobileAdminOnly')}</div>
            </div>
            <Tooltip title={t('pages.profile.mobileAdminOnly')}>
              <button
                aria-label={t('pages.profile.editMobile')}
                className="settings-security-edit is-disabled"
                disabled
                type="button"
              >
                <Pencil size={15} strokeWidth={1.75} />
              </button>
            </Tooltip>
          </li>
          <li className="settings-security-item">
            <span aria-hidden="true" className="settings-security-icon">
              <KeyRound size={16} strokeWidth={1.75} />
            </span>
            <div className="settings-security-copy">
              <div className="settings-security-label">{t('pages.profile.changePassword')}</div>
              <div className="settings-security-value">••••••••</div>
            </div>
            <button
              aria-label={t('pages.profile.editPassword')}
              className="settings-security-edit"
              onClick={() => {
                closeEmail();
                setPasswordOpen(true);
              }}
              type="button"
            >
              <Pencil size={15} strokeWidth={1.75} />
            </button>
          </li>
        </ul>
      </div>

      <Modal
        destroyOnHidden
        footer={null}
        onCancel={closeEmail}
        open={emailOpen}
        title={t('pages.profile.editEmail')}
      >
        <Form form={form} layout="vertical" onFinish={() => void submitEmail()}>
          <Form.Item
            label={t('pages.profile.newEmail')}
            name="target"
            rules={[
              {
                validator: async (_rule, value: string) => {
                  const trimmed = String(value ?? '').trim();
                  if (!trimmed) {
                    throw new Error(t('pages.profile.newEmailRequired'));
                  }
                  const error = emailError(trimmed);
                  if (error) throw new Error(error);
                },
              },
            ]}
          >
            <Input autoComplete="email" maxLength={255} />
          </Form.Item>
          <Form.Item label={t('pages.profile.verificationCode')} required>
            <div className="settings-code-row">
              <Form.Item
                name="code"
                noStyle
                rules={[{ message: t('pages.profile.codeRequired'), required: true, whitespace: true }]}
              >
                <Input autoComplete="one-time-code" maxLength={8} />
              </Form.Item>
              <Button
                disabled={!mailConfigured || sending || cooldown > 0}
                loading={sending}
                onClick={() => void sendCode()}
              >
                {cooldown > 0
                  ? t('pages.profile.resendCode', { seconds: cooldown })
                  : t('pages.profile.sendCode')}
              </Button>
            </div>
          </Form.Item>
          <div className="settings-modal-actions">
            <Button onClick={closeEmail}>{t('common.cancel')}</Button>
            <Button loading={saving} onClick={() => form.submit()} type="primary">
              {t('common.confirm')}
            </Button>
          </div>
        </Form>
      </Modal>

      <Modal
        destroyOnHidden
        footer={null}
        onCancel={() => setPasswordOpen(false)}
        open={passwordOpen}
        title={t('pages.profile.editPassword')}
      >
        <PasswordForm onCancel={() => setPasswordOpen(false)} user={user} />
      </Modal>
      {mailGuardModal}
    </SettingsSection>
  );
}
