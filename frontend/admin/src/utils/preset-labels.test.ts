import { afterEach, describe, expect, it } from 'vitest';
import i18n from '@/i18n';
import { dictItemLabel, dictTypeLabel, jobLabel, menuLabel, presetLabel } from './preset-labels';

describe('preset-labels', () => {
  afterEach(async () => {
    await i18n.changeLanguage('zh-CN');
  });

  it('resolves built-in dictionary type and item labels in English', async () => {
    await i18n.changeLanguage('en-US');

    expect(dictTypeLabel('user_sex', '性别', true)).toBe('Gender');
    expect(dictItemLabel('user_sex', 'male', '男', true)).toBe('Male');
    expect(dictItemLabel('user_sex', 'unknown', '保密', true)).toBe('Undisclosed');
    expect(dictTypeLabel('priority', '优先级', true)).toBe('Priority');
    expect(dictItemLabel('priority', 'middle', '中', true)).toBe('Medium');
    expect(dictTypeLabel('mail_source', '邮件来源', true)).toBe('Mail Source');
    expect(dictItemLabel('mail_source', 'verify', '验证码邮件', true)).toBe('Verification code');
    expect(jobLabel('cleanup.audit_logs', '清理历史审计日志')).toBe('Clean up audit logs');
    expect(jobLabel('notice.publish_due', '自动发布到期公告')).toBe('Publish scheduled notices');
  });

  it('keeps stored Chinese labels for custom dictionaries and missing keys', async () => {
    await i18n.changeLanguage('en-US');

    expect(dictTypeLabel('custom_type', '自定义', false)).toBe('自定义');
    expect(dictItemLabel('custom_type', 'value', '自定义项', false)).toBe('自定义项');
    expect(dictTypeLabel('missing_type', '未知类型', true)).toBe('未知类型');
    expect(dictItemLabel('user_sex', 'missing_value', '未知项', true)).toBe('未知项');
    expect(presetLabel('menu.not_a_menu', '兜底')).toBe('兜底');
    expect(menuLabel('dashboard', '工作台')).toBe('Dashboard');
    expect(jobLabel('custom.handler', '自定义任务')).toBe('自定义任务');
  });

  it('falls back to stored Chinese when the interface is Chinese', () => {
    expect(dictTypeLabel('user_sex', '性别', true)).toBe('性别');
    expect(dictItemLabel('user_sex', 'male', '男', true)).toBe('男');
    expect(jobLabel('cleanup.audit_logs', '清理历史审计日志')).toBe('清理历史审计日志');
  });
});
