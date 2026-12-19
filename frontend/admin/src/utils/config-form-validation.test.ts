import { describe, expect, it } from 'vitest';
import i18n from '@/i18n';
import {
  isConfigFieldRequired,
  validateConfigFieldValue,
} from './config-form-validation';

const t = i18n.t.bind(i18n);

describe('config-form-validation', () => {
  it('treats asterisk-marked platform mail fields as required', () => {
    expect(
      isConfigFieldRequired('mail.smtp.host', {
        noRequiredKeys: new Set<string>(),
        valueType: 'string',
      }),
    ).toBe(true);
    expect(
      isConfigFieldRequired('mail.smtp.testTo', {
        noRequiredKeys: new Set<string>(),
        valueType: 'string',
      }),
    ).toBe(false);
  });

  it('rejects empty required numbers and out-of-range values', () => {
    expect(
      validateConfigFieldValue('security.inviteTtlHours', '', {
        label: '邀请成员链接有效期',
        valueType: 'number',
        isSecret: false,
        required: true,
        t,
      }),
    ).toBe('请输入邀请成员链接有效期');

    expect(
      validateConfigFieldValue('security.inviteTtlHours', '0', {
        label: '邀请成员链接有效期',
        valueType: 'number',
        isSecret: false,
        required: true,
        t,
      }),
    ).toBe('邀请成员链接有效期不能小于 1');
  });
});