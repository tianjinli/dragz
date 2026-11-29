import { useState } from 'react';
import { Alert, App as AntApp, Button, Form, Input, Modal } from 'antd';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { formFieldTooltip, ValidatedFormItem } from '@/components/FormItemLabel';
import { changePasswordApi } from '@/api/auth';
import { useAccessStore } from '@/stores/access';
import { useAuthStore } from '@/stores/auth';
import { formValidator, passwordError } from '@/utils/user-validation';

interface PasswordValues {
  confirm: string;
  newPassword: string;
  oldPassword: string;
}

/**
 * Blocks the app until an account created with an initial password replaces
 * it. There is deliberately no close button: the backend rejects every other
 * protected route while sys_user.must_change_password is set.
 */
export function ForcePasswordChangeModal() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { message } = AntApp.useApp();
  const required = useAccessStore((state) => Boolean(state.userInfo?.mustChangePassword));
  const minLength = useAccessStore((state) => state.userInfo?.passwordMinLength ?? 8);
  const username = useAccessStore((state) => state.userInfo?.username ?? '');
  const [form] = Form.useForm<PasswordValues>();
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  const submit = async (values: PasswordValues) => {
    setLoading(true);
    setError('');
    try {
      const result = await changePasswordApi({
        newPassword: values.newPassword,
        oldPassword: values.oldPassword,
      });
      form.resetFields();
      // Clear the local flag before dropping the session. A late 40302 from a
      // request that started before the change could otherwise flip the flag
      // back on and leave the modal stuck on subsequent logins.
      const access = useAccessStore.getState();
      if (access.userInfo) {
        access.setUserInfo({ ...access.userInfo, mustChangePassword: false });
      }
      // ChangeSelfPassword bumps token_version, so the current access token
      // is already invalid. Drop the session instead of letting requests fail
      // one by one with 401.
      if (result.reloginRequired !== false) {
        await useAuthStore.getState().logout();
        navigate('/auth/login', { replace: true });
      } else {
        await useAuthStore.getState().loadAccess();
      }
      void message.success(t('auth.passwordChangedRelogin'));
    } catch (err) {
      // The request layer toasts the envelope message, but a transient toast is
      // easy to miss. Keep the failure inside the modal so it cannot look like
      // the change succeeded while the server flag stays set.
      setError(err instanceof Error && err.message ? err.message : t('auth.passwordChangeFailed'));
    } finally {
      setLoading(false);
    }
  };

  return (
    <Modal
      closable={false}
      footer={null}
      keyboard={false}
      mask={{ closable: false }}
      open={required}
      title={t('auth.firstPasswordTitle')}
      width={440}
    >
      <p style={{ marginBottom: 16 }}>{t('auth.firstPasswordDesc')}</p>
      {error ? <Alert title={error} showIcon type="error" style={{ marginBottom: 16 }} /> : null}
      <Form
        form={form}
        layout="vertical"
        preserve={false}
        onFinish={(values) => void submit(values)}
      >
        <ValidatedFormItem
          label={t('pages.profile.currentPassword')}
          name="oldPassword"
          rules={[{ required: true }]}
        >
          <Input.Password autoComplete="current-password" />
        </ValidatedFormItem>
        <ValidatedFormItem
          label={t('pages.profile.newPassword')}
          name="newPassword"
          tooltip={formFieldTooltip(
            t('pages.profile.passwordHint', { min: minLength }),
          )}
          rules={[
            { required: true },
            { validator: formValidator((value) => passwordError(value || '', minLength, username)) },
          ]}
        >
          <Input.Password autoComplete="new-password" />
        </ValidatedFormItem>
        <ValidatedFormItem
          dependencies={['newPassword']}
          label={t('pages.profile.confirmPassword')}
          name="confirm"
          rules={[
            { required: true },
            ({ getFieldValue }) => ({
              validator: (_, value: string) =>
                value === getFieldValue('newPassword')
                  ? Promise.resolve()
                  : Promise.reject(new Error(t('validation.passwordMismatch'))),
            }),
          ]}
        >
          <Input.Password autoComplete="new-password" />
        </ValidatedFormItem>
        <Form.Item style={{ marginBottom: 0 }}>
          <Button block htmlType="submit" loading={loading} size="large" type="primary">
            {t('auth.confirmChangePassword')}
          </Button>
        </Form.Item>
      </Form>
    </Modal>
  );
}
