import { afterEach, describe, expect, it, vi } from 'vitest';
import dayjs from 'dayjs';
import i18n from '@/i18n';
import { useAccessStore } from './access';
import { useLocaleStore } from './locale';
import { useMessagesStore } from '@/pages/system/notice/messages';
import { usePreferencesStore } from './preferences';
import { useTabsStore } from './tabs';

afterEach(async () => {
  useLocaleStore.setState({ locale: 'zh-CN' });
  useLocaleStore.getState().setLocale('zh-CN');
  await i18n.changeLanguage('zh-CN');
});

describe('locale store', () => {
  it('applies the language everywhere at once', () => {
    const before = useTabsStore.getState().localeEpoch;
    useLocaleStore.getState().setLocale('en-US');
    expect(i18n.language).toBe('en-US');
    expect(usePreferencesStore.getState().preferences.app.locale).toBe('en-US');
    expect(useTabsStore.getState().localeEpoch).toBe(before + 1);
    expect(dayjs.locale()).toBe('en');
  });

  it('keeps dayjs calendar labels on zh-cn for Chinese UI', () => {
    useLocaleStore.getState().setLocale('zh-CN');
    expect(dayjs.locale()).toBe('zh-cn');
  });

  it('bumps the epoch on every switch, even back to the same language', () => {
    const before = useTabsStore.getState().localeEpoch;
    useLocaleStore.getState().setLocale('zh-CN');
    expect(useTabsStore.getState().localeEpoch).toBe(before + 1);
  });

  it('does not refresh inbox notifications when there is no session', () => {
    const previousToken = useAccessStore.getState().accessToken;
    const refresh = vi.spyOn(useMessagesStore.getState(), 'refresh').mockResolvedValue();
    useAccessStore.getState().setAccessToken(null);
    try {
      useLocaleStore.getState().setLocale('en-US');
      expect(refresh).not.toHaveBeenCalled();
    } finally {
      refresh.mockRestore();
      useAccessStore.getState().setAccessToken(previousToken);
    }
  });
});
