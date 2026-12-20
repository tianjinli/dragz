import { useEffect, useState } from 'react';
import { Button, Form, Input, Modal, message } from 'antd';
import { KeyRound, Mail, Pencil, Smartphone } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { sendContactCodeApi, updateEmailApi, updateMobileApi } from '@/api/auth';
import { useMailConfigured } from '@/hooks/useMailConfigured';
import { useSmsConfigured } from '@/hooks/useSmsConfigured';
import { useAuthStore } from '@/stores/auth';
import type { AdminUserInfo } from '@/types';
import { emailError, mobileError } from '@/utils/user-validation';
import { PasswordForm } from './PasswordForm';
import { SettingsSection } from './SettingsSection';

type ContactChannel = 'email' | 'mobile';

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
 * 账号安全 — verified email / mobile change and password. Each contact edit
 * needs a code sent through the matching channel; when that channel has no
 * usable default account/gateway the edit control is disabled up front.
 */
export function PasswordSettings({ user }: { user: AdminUserInfo }) {
  const { t } = useTranslation();
  const loadAccess = useAuthStore((state) => state.loadAccess);
  const [contactOpen, setContactOpen] = useState<ContactChannel | null>(null);
  const [passwordOpen, setPasswordOpen] = useState(false);
  const [form] = Form.useForm<{ code: string; target: string }>();
  const [sending, setSending] = useState(false);
  const [saving, setSaving] = useState(false);
  const [cooldown, setCooldown] = useState(0);
  // Editing a contact needs a verification code. Without a default SMTP
  // account / SMS gateway the service is unavailable, so disable the button.
  // probeKey re-probes on every dialog open: this page is keep-alive cached,
  // so a config cancelled in another tab after mount must still be picked up.
  const [probeKey, setProbeKey] = useState(0);
  const mailConfigured = useMailConfigured(true, probeKey);
  const smsConfigured = useSmsConfigured(true, probeKey);

  useEffect(() => {
    if (cooldown <= 0) return undefined;
    const timer = window.setTimeout(() => setCooldown((value) => value - 1), 1000);
    return () => window.clearTimeout(timer);
  }, [cooldown]);

  const closeContact = () => {
    setContactOpen(null);
    form.resetFields();
    setCooldown(0);
  };

  const openContact = (channel: ContactChannel) => {
    setPasswordOpen(false);
    setContactOpen(channel);
    setProbeKey((value) => value + 1);
    const current = channel === 'email' ? user.email : user.mobile;
    form.setFieldsValue({ code: '', target: current || '' });
  };

  const targetError = (channel: ContactChannel, value: string) =>
    channel === 'email' ? emailError(value) : mobileError(value);

  const sendCode = async () => {
    const channel = contactOpen;
    if (!channel) return;
    const target = String(form.getFieldValue('target') ?? '').trim();
    const error = targetError(channel, target);
    if (error || !target) {
      form.setFields([{
        errors: [error || t(channel === 'email' ? 'pages.profile.newEmailRequired' : 'pages.profile.newMobileRequired')],
        name: 'target',
      }]);
      return;
    }
    setSending(true);
    try {
      await sendContactCodeApi({ channel, target });
      setCooldown(60);
      void message.success(t('pages.profile.codeSent'));
    } catch {
      // The request layer already surfaced the error; keep the dialog open.
    } finally {
      setSending(false);
    }
  };

  const submitContact = async () => {
    const channel = contactOpen;
    if (!channel) return;
    const values = await form.validateFields();
    setSaving(true);
    try {
      if (channel === 'email') {
        await updateEmailApi({ code: values.code.trim(), email: values.target.trim() });
      } else {
        await updateMobileApi({ code: values.code.trim(), mobile: values.target.trim() });
      }
      await loadAccess();
      closeContact();
      void message.success(t('pages.profile.contactUpdated'));
    } finally {
      setSaving(false);
    }
  };

  const emailText = user.email ? maskEmail(user.email) : t('pages.profile.notBound');
  const mobileText = user.mobile ? maskMobile(user.mobile) : t('pages.profile.notBound');
  const channelConfigured = contactOpen === 'mobile' ? smsConfigured : mailConfigured;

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
            <button
              aria-label={t('pages.profile.editEmail')}
              className={`settings-security-edit${mailConfigured ? '' : ' is-disabled'}`}
              disabled={!mailConfigured}
              onClick={() => openContact('email')}
              type="button"
            >
              <Pencil size={15} strokeWidth={1.75} />
            </button>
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
              {!smsConfigured ? (
                <div className="settings-security-hint">{t('pages.profile.mobileSmsUnconfigured')}</div>
              ) : null}
            </div>
            <button
              aria-label={t('pages.profile.editMobile')}
              className={`settings-security-edit${smsConfigured ? '' : ' is-disabled'}`}
              disabled={!smsConfigured}
              onClick={() => openContact('mobile')}
              type="button"
            >
              <Pencil size={15} strokeWidth={1.75} />
            </button>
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
                closeContact();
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
        onCancel={closeContact}
        open={contactOpen !== null}
        title={t(contactOpen === 'mobile' ? 'pages.profile.editMobile' : 'pages.profile.editEmail')}
      >
        <Form form={form} layout="vertical" onFinish={() => void submitContact()}>
          {!channelConfigured ? (
            <div className="settings-security-hint">
              {t(contactOpen === 'mobile' ? 'pages.profile.mobileSmsUnconfigured' : 'pages.profile.emailMailUnconfigured')}
            </div>
          ) : null}
          <Form.Item
            label={t(contactOpen === 'mobile' ? 'pages.profile.newMobile' : 'pages.profile.newEmail')}
            name="target"
            rules={[
              {
                validator: async (_rule, value: string) => {
                  const trimmed = String(value ?? '').trim();
                  const channel = contactOpen ?? 'email';
                  if (!trimmed) {
                    throw new Error(t(channel === 'email' ? 'pages.profile.newEmailRequired' : 'pages.profile.newMobileRequired'));
                  }
                  const error = targetError(channel, trimmed);
                  if (error) throw new Error(error);
                },
              },
            ]}
          >
            <Input
              autoComplete={contactOpen === 'mobile' ? 'tel' : 'email'}
              maxLength={contactOpen === 'mobile' ? 11 : 255}
            />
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
                disabled={!channelConfigured || sending || cooldown > 0}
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
            <Button onClick={closeContact}>{t('common.cancel')}</Button>
            <Button
              disabled={!channelConfigured || saving}
              loading={saving}
              onClick={() => form.submit()}
              type="primary"
            >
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
    </SettingsSection>
  );
}
