import { useMemo, useState } from 'react';
import { Button, Form, Input, message } from 'antd';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { changePasswordApi } from '@/api/auth';
import { formFieldTooltip } from '@/components/FormItemLabel';
import { useAuthStore } from '@/stores/auth';
import type { AdminUserInfo } from '@/types';
import { passwordError } from '@/utils/user-validation';

interface PasswordValues {
  confirm: string;
  newPassword: string;
  oldPassword: string;
}

const STRENGTH_KEYS = ['weak', 'fair', 'good', 'strong'] as const;

/**
 * Rough strength score (0-4) used only for the four-segment meter. The real
 * policy lives in `passwordError` and on the server; this never gates submit.
 */
function strengthScore(value: string) {
  if (!value) return 0;
  const classes = [/[a-z]/, /[A-Z]/, /\d/, /[^A-Za-z0-9]/].filter((pattern) => pattern.test(value)).length;
  const lengthBonus = Array.from(value).length >= 12 ? 1 : 0;
  return Math.min(4, Math.max(1, classes + lengthBonus));
}

/**
 * 修改密码 form. It fills the 密码设置 panel (the panel owns the title and the
 * description), so a successful change either re-issues the session or sends
 * the user back to the login page.
 */
export function PasswordForm({ user }: { user: AdminUserInfo }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [form] = Form.useForm<PasswordValues>();
  const loadAccess = useAuthStore((state) => state.loadAccess);
  const [saving, setSaving] = useState(false);
  const newPassword = Form.useWatch('newPassword', form) ?? '';
  const oldPassword = Form.useWatch('oldPassword', form) ?? '';
  const confirm = Form.useWatch('confirm', form) ?? '';
  const score = useMemo(() => strengthScore(newPassword), [newPassword]);
  // All three fields start empty, so "nothing typed" means the form still
  // matches its initial state and the submit button stays unusable.
  const hasInput = Boolean(oldPassword || newPassword || confirm);

  const submit = async (values: PasswordValues) => {
    setSaving(true);
    try {
      const result = await changePasswordApi({ newPassword: values.newPassword, oldPassword: values.oldPassword });
      form.resetFields();
      if (result.reloginRequired !== false) {
        await useAuthStore.getState().logout();
        navigate('/auth/login', { replace: true });
        void message.success(t('auth.passwordChangedRelogin'));
        return;
      }
      await loadAccess();
      void message.success(t('pages.profile.passwordChanged'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="settings-password-block">
      <Form
        className="settings-form"
        form={form}
        labelAlign="left"
        labelCol={{ flex: '0 0 96px' }}
        layout="horizontal"
        onFinish={(values) => void submit(values)}
        wrapperCol={{ flex: '1 1 auto' }}
      >
        <Form.Item
          label={t('pages.profile.currentPassword')}
          name="oldPassword"
          rules={[{ message: t('pages.profile.currentPasswordRequired'), required: true }]}
        >
          <Input.Password
            autoComplete="current-password"
            placeholder={t('pages.profile.currentPasswordPlaceholder')}
          />
        </Form.Item>
        <Form.Item
          label={t('pages.profile.newPassword')}
          name="newPassword"
          tooltip={formFieldTooltip(t('system.users.initialPasswordHint'))}
          rules={[
            { message: t('pages.profile.newPasswordRequired'), required: true },
            {
              validator: (_rule, value: string) => {
                const error = value ? passwordError(value, user.passwordMinLength ?? 8, user.username) : undefined;
                return error ? Promise.reject(new Error(error)) : Promise.resolve();
              },
            },
          ]}
        >
          <Input.Password
            autoComplete="new-password"
            placeholder={t('pages.profile.newPasswordPlaceholder')}
          />
        </Form.Item>
        {newPassword ? (
          <div className="settings-strength">
            <span aria-hidden="true" className="settings-strength-bar">
              {[1, 2, 3, 4].map((segment) => (
                <span
                  className={`settings-strength-segment${segment <= score ? ` is-level-${score}` : ''}`}
                  key={segment}
                />
              ))}
            </span>
            <span className="settings-strength-label">
              {t('pages.profile.strengthLabel')}：{t(`pages.profile.strength.${STRENGTH_KEYS[score - 1]}`)}
            </span>
          </div>
        ) : null}
        <Form.Item
          dependencies={['newPassword']}
          label={t('pages.profile.confirmPassword')}
          name="confirm"
          rules={[
            { message: t('pages.profile.confirmPasswordRequired'), required: true },
            ({ getFieldValue }) => ({
              validator: (_rule, value: string) =>
                !value || value === getFieldValue('newPassword')
                  ? Promise.resolve()
                  : Promise.reject(new Error(t('validation.passwordMismatch'))),
            }),
          ]}
        >
          <Input.Password
            autoComplete="new-password"
            placeholder={t('pages.profile.confirmPasswordPlaceholder')}
          />
        </Form.Item>
      </Form>
      {/* The action bar lives outside the form so the grid can keep one
          shared label column; the button triggers validation itself. */}
      {/* Always visible; it only unlocks once the user starts typing. */}
      <div className="settings-actions">
        <Button
          disabled={saving || !hasInput}
          loading={saving}
          onClick={() => form.submit()}
          type="primary"
        >
          {t('pages.profile.changePassword')}
        </Button>
      </div>
    </div>
  );
}
