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

  it('uses declarative required flag and bounds for plugin settings', () => {
    expect(
      isConfigFieldRequired('demo.maxInvoices', {
        noRequiredKeys: new Set(['demo.maxInvoices']),
        valueType: 'number',
        required: true,
      }),
    ).toBe(true);

    expect(
      validateConfigFieldValue('demo.maxInvoices', '99', {
        label: '发票上限',
        valueType: 'number',
        isSecret: false,
        required: true,
        bounds: { min: 1, max: 60 },
        t,
      }),
    ).toBe('发票上限不能大于 60');
  });
});