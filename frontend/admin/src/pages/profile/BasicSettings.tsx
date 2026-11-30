import { useEffect, useState } from 'react';
import { Button, Form, Input, Radio, Segmented, Select, message } from 'antd';
import { useTranslation } from 'react-i18next';
import { updateProfileApi } from '@/api/auth';
import { listDictionaryValuesApi, type DictionaryValueRecord } from '@/api/system';
import { useAuthStore } from '@/stores/auth';
import type { AdminUserInfo } from '@/types';
import { emailError, mobileError } from '@/utils/user-validation';
import { SettingsSection } from './SettingsSection';

interface BasicValues {
  email?: string;
  gender?: number;
  mobile?: string;
  realName: string;
}

interface GenderOption {
  label: string;
  value: number;
}

/** sys_user.gender is a SMALLINT (0 secret / 1 male / 2 female); the `user_sex`
 * dictionary carries presentation only, so its string codes map onto those. */
const GENDER_BY_DICT_CODE: Record<string, number> = {
  male: 1,
  female: 2,
  unknown: 0,
};

function fallbackGenderOptions(t: (key: string) => string): GenderOption[] {
  return [
    { label: t('system.users.genderSecret'), value: 0 },
    { label: t('system.users.genderMale'), value: 1 },
    { label: t('system.users.genderFemale'), value: 2 },
  ];
}

function genderOptionsFromDict(
  items: DictionaryValueRecord[],
  t: (key: string) => string,
): GenderOption[] {
  const options = items
    .map((item) => ({
      label: item.label,
      value: GENDER_BY_DICT_CODE[item.value],
    }))
    .filter((option): option is GenderOption => Number.isFinite(option.value));
  // An emptied or renamed dictionary must not leave the field unusable.
  return options.length ? options : fallbackGenderOptions(t);
}

/**
 * The dictionary type carries the control it should be rendered with
 * (`segmented` / `dropdown` / `checkbox`). Gender is a single value, so the
 * multi-select checkbox presentation degrades to radios that keep the choice
 * exclusive.
 */
function genderControl(displayType: string, options: GenderOption[]) {
  switch (displayType) {
    case 'dropdown':
      return <Select options={options} />;
    case 'checkbox':
      return <Radio.Group options={options} />;
    default:
      return <Segmented options={options} />;
  }
}

/**
 * 基本信息 — the only fields a user may change about themselves. The label and
 * its control share one row, and gender's options come from the `user_sex`
 * dictionary so an operator can reorder or relabel them without a code change.
 */
export function BasicSettings({
  onDirty,
  user,
}: {
  onDirty: (dirty: boolean) => void;
  user: AdminUserInfo;
}) {
  const { t } = useTranslation();
  const [form] = Form.useForm<BasicValues>();
  const loadAccess = useAuthStore((state) => state.loadAccess);
  const [saving, setSaving] = useState(false);
  const [genderOptions, setGenderOptions] = useState<GenderOption[]>(() =>
    fallbackGenderOptions(t),
  );
  const [genderDisplayType, setGenderDisplayType] = useState('segmented');

  useEffect(() => {
    onDirty(false);
  }, [onDirty]);

  useEffect(() => {
    let cancelled = false;
    void listDictionaryValuesApi('user_sex')
      .then(({ displayType, items }) => {
        if (cancelled) return;
        setGenderOptions(genderOptionsFromDict(items, t));
        if (displayType) setGenderDisplayType(displayType);
      })
      // The fallback list is already in place; a missing dictionary is not worth
      // blocking the panel or toasting about.
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [t]);

  const initialValues: BasicValues = {
    email: user.email,
    gender: user.gender ?? 0,
    mobile: user.mobile,
    realName: user.realName,
  };

  // Typing a value and then restoring it counts as "no change", so the submit
  // button stays unusable until the form really differs from the profile.
  const watchedRealName = Form.useWatch('realName', form);
  const watchedEmail = Form.useWatch('email', form);
  const watchedMobile = Form.useWatch('mobile', form);
  const watchedGender = Form.useWatch('gender', form);
  const unchanged =
    (watchedRealName ?? initialValues.realName).trim() === initialValues.realName.trim() &&
    (watchedEmail ?? '').trim() === (initialValues.email ?? '').trim() &&
    (watchedMobile ?? '').trim() === (initialValues.mobile ?? '').trim() &&
    (watchedGender ?? initialValues.gender ?? 0) === (initialValues.gender ?? 0);

  const submit = async (values: BasicValues) => {
    const realName = values.realName.trim();
    const email = values.email?.trim() ?? '';
    const mobile = values.mobile?.trim() ?? '';
    setSaving(true);
    try {
      await updateProfileApi({ email, gender: values.gender ?? 0, mobile, realName });
      await loadAccess();
      form.setFieldsValue({ email, mobile, realName });
      onDirty(false);
      void message.success(t('pages.profile.profileUpdated'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <SettingsSection description={t('pages.profile.basicDesc')} title={t('pages.profile.basicTitle')}>
      <div className="settings-form-block">
        <Form
          className="settings-form"
          form={form}
          initialValues={initialValues}
          labelAlign="left"
          labelCol={{ flex: '0 0 96px' }}
          layout="horizontal"
          onFinish={(values) => void submit(values)}
          onValuesChange={() => onDirty(true)}
          wrapperCol={{ flex: '1 1 auto' }}
        >
          <Form.Item
            label={t('pages.profile.realName')}
            name="realName"
            rules={[{ message: t('pages.profile.realNameRequired'), required: true, whitespace: true }]}
          >
            <Input autoComplete="name" maxLength={128} />
          </Form.Item>
          <Form.Item
            label={t('pages.profile.email')}
            name="email"
            rules={[{ validator: (_rule, value: string) => (emailError(value) ? Promise.reject(new Error(emailError(value))) : Promise.resolve()) }]}
          >
            <Input autoComplete="email" maxLength={255} placeholder={t('pages.profile.emailPlaceholder')} />
          </Form.Item>
          <Form.Item
            label={t('pages.profile.mobile')}
            name="mobile"
            rules={[{ validator: (_rule, value: string) => (mobileError(value) ? Promise.reject(new Error(mobileError(value))) : Promise.resolve()) }]}
          >
            <Input autoComplete="tel" maxLength={11} placeholder={t('pages.profile.mobilePlaceholder')} />
          </Form.Item>
          <Form.Item label={t('pages.profile.gender')} name="gender">
            {genderControl(genderDisplayType, genderOptions)}
          </Form.Item>
        </Form>
        {/* The action bar lives outside the form so the grid can keep one
            shared label column; the button triggers validation itself. It is
            always present and only unlocks once the values really differ from
            the profile. */}
        <div className="settings-actions">
          <Button disabled={saving || unchanged} loading={saving} onClick={() => form.submit()} type="primary">
            {t('pages.profile.saveSettings')}
          </Button>
        </div>
      </div>
    </SettingsSection>
  );
}
