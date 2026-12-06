import { useEffect, useState } from 'react';
import { Button, DatePicker, Form, Input, Segmented, Select, message } from 'antd';
import dayjs, { type Dayjs } from 'dayjs';
import { useTranslation } from 'react-i18next';
import { updateProfileApi } from '@/api/auth';
import {
  GENDER_CODE_TO_NUMBER,
  useDictionaryValues,
} from '@/hooks/useDictionary';
import { useAuthStore } from '@/stores/auth';
import type { AdminUserInfo } from '@/types';
import { SettingsSection } from './SettingsSection';

interface BasicValues {
  bio?: string;
  birthday?: Dayjs | null;
  gender?: number;
  nickname: string;
}

interface GenderOption {
  label: string;
  value: number;
}

function fallbackGenderOptions(t: (key: string) => string): GenderOption[] {
  return [
    { label: t('system.users.genderSecret'), value: 0 },
    { label: t('system.users.genderMale'), value: 1 },
    { label: t('system.users.genderFemale'), value: 2 },
  ];
}

function genderControl(displayType: string, options: GenderOption[]) {
  switch (displayType) {
    case 'dropdown':
      return <Select options={options} />;
    default:
      return <Segmented options={options} />;
  }
}

function birthdayDayjs(value?: string | null) {
  if (!value) return null;
  const parsed = dayjs(value);
  return parsed.isValid() ? parsed : null;
}

/**
 * 基本资料 — nickname / birthday / gender / bio. Email and mobile live under
 * 账号安全 and require a verification code to change.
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
  const { items, displayType } = useDictionaryValues('user_sex');

  useEffect(() => {
    onDirty(false);
  }, [onDirty]);

  const genderOptions: GenderOption[] = items.length
    ? items
        .map((item) => ({
          label: item.label,
          value: GENDER_CODE_TO_NUMBER[item.value],
        }))
        .filter((option): option is GenderOption => Number.isFinite(option.value))
    : fallbackGenderOptions(t);

  const initialValues: BasicValues = {
    bio: user.bio ?? '',
    birthday: birthdayDayjs(user.birthday),
    gender: user.gender ?? 0,
    nickname: user.nickname,
  };

  const watchedNickname = Form.useWatch('nickname', form);
  const watchedBirthday = Form.useWatch('birthday', form);
  const watchedGender = Form.useWatch('gender', form);
  const watchedBio = Form.useWatch('bio', form);
  const initialBirthday = initialValues.birthday?.format('YYYY-MM-DD') ?? '';
  const watchedBirthdayKey = watchedBirthday?.format('YYYY-MM-DD') ?? '';
  const unchanged =
    (watchedNickname ?? initialValues.nickname).trim() === initialValues.nickname.trim() &&
    watchedBirthdayKey === initialBirthday &&
    (watchedGender ?? initialValues.gender ?? 0) === (initialValues.gender ?? 0) &&
    (watchedBio ?? '').trim() === (initialValues.bio ?? '').trim();

  const submit = async (values: BasicValues) => {
    const nickname = values.nickname.trim();
    const bio = values.bio?.trim() ?? '';
    const birthday = values.birthday?.isValid() ? values.birthday.format('YYYY-MM-DD') : '';
    setSaving(true);
    try {
      await updateProfileApi({
        bio,
        birthday,
        gender: values.gender ?? 0,
        nickname,
      });
      await loadAccess();
      form.setFieldsValue({
        bio,
        birthday: birthday ? dayjs(birthday) : null,
        nickname,
      });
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
            label={t('pages.profile.nickname')}
            name="nickname"
            rules={[{ message: t('pages.profile.nicknameRequired'), required: true, whitespace: true }]}
          >
            <Input autoComplete="nickname" maxLength={128} />
          </Form.Item>
          <Form.Item label={t('pages.profile.birthday')} name="birthday">
            <DatePicker allowClear format="YYYY-MM-DD" style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item label={t('pages.profile.gender')} name="gender">
            {genderControl(displayType, genderOptions)}
          </Form.Item>
          <Form.Item label={t('pages.profile.bio')} name="bio">
            <Input.TextArea
              autoSize={{ maxRows: 5, minRows: 3 }}
              maxLength={500}
              placeholder={t('pages.profile.bioPlaceholder')}
              showCount
            />
          </Form.Item>
        </Form>
        <div className="settings-actions">
          <Button disabled={saving || unchanged} loading={saving} onClick={() => form.submit()} type="primary">
            {t('common.save')}
          </Button>
        </div>
      </div>
    </SettingsSection>
  );
}
