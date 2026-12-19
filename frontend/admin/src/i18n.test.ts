import { afterEach, describe, expect, it } from 'vitest';
import i18n from '@/i18n';

/**
 * `src/i18n.ts` is four lines of glue over a dependency that has already had two
 * major releases while this app stood still (25 -> 26 removed `initImmediate`,
 * the legacy `interpolation.format` and `showSupportNotice`; 27 changes the
 * `fallbackLng` default and the `strictInterpolationChecks` types). Nothing in
 * the app catches a regression here — a broken `init()` still renders, it just
 * renders raw keys — so these tests pin the exact surface we rely on:
 * synchronous init, `resolvedLanguage`, the `languageChanged` event and `<html lang>`.
 */

afterEach(async () => {
  await i18n.changeLanguage('zh-CN');
});

describe('i18n bootstrap', () => {
  it('initialises synchronously so the first render is already translated', () => {
    // `initAsync: false` is the only reason this holds without an await; with the
    // default (async) init the store is empty on the first tick and `t` returns keys.
    expect(i18n.isInitialized).toBe(true);
    expect(i18n.t('common.confirm')).toBe('确定');
  });

  it('resolves the bundled resources of both locales', async () => {
    expect(i18n.t('requestFailed')).toBe('请求失败');
    await i18n.changeLanguage('en-US');
    expect(i18n.t('requestFailed')).toBe('Request failed');
  });

  it('reports the active locale through resolvedLanguage', async () => {
    await i18n.changeLanguage('en-US');
    expect(i18n.language).toBe('en-US');
    expect(i18n.resolvedLanguage).toBe('en-US');
  });

  it('interpolates without HTML-escaping the substituted value', () => {
    // `escapeValue: false` matters: translations are rendered as React children,
    // and escaping here would show `&amp;` to the user.
    expect(i18n.t('common.unknownComponentDesc', { component: 'A & B' })).toContain('A & B');
  });
});

describe('document language', () => {
  it('narrows en-US to the en language tag', async () => {
    await i18n.changeLanguage('en-US');
    // Screen readers and spell checkers read this attribute, not the i18next store.
    expect(document.documentElement.lang).toBe('en');
  });

  it('follows every language change', async () => {
    await i18n.changeLanguage('en-US');
    await i18n.changeLanguage('zh-CN');
    expect(document.documentElement.lang).toBe('zh-CN');
  });
});
