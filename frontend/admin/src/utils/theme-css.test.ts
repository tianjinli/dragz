import { beforeEach, describe, expect, it } from 'vitest';
import type { Preferences } from '@/types';
import { defaultPreferences } from '@/stores/preferences';
import {
  antdBorderRadius,
  applyThemeCssVariables,
  contrastForeground,
  parseThemeRadiusRem,
} from './theme-css';

function prefs(overrides: Partial<Preferences['theme']> & { app?: Partial<Preferences['app']> }): Preferences {
  const base = JSON.parse(JSON.stringify(defaultPreferences)) as Preferences;
  Object.assign(base.theme, overrides);
  if (overrides.app) Object.assign(base.app, overrides.app);
  return base;
}

describe('contrastForeground', () => {
  it('picks dark text on light backgrounds and light text on dark ones', () => {
    expect(contrastForeground('#ffffff')).toBe('#09090b');
    expect(contrastForeground('#000000')).toBe('#fafafa');
  });

  it('falls back to the default brand color for non-hex input', () => {
    // #0066e6 is dark enough to require light text.
    expect(contrastForeground('rgb(0, 102, 230)')).toBe('#fafafa');
  });

  it('treats short hex as mid-luminance and picks dark text', () => {
    // '#abc' cannot be parsed as 6 digits → 0.5 luminance → dark text.
    expect(contrastForeground('#abc')).toBe('#09090b');
  });
});

describe('parseThemeRadiusRem', () => {
  it('keeps a stored 0 instead of substituting the default', () => {
    expect(parseThemeRadiusRem('0')).toBe(0);
    expect(parseThemeRadiusRem(0)).toBe(0);
  });

  it('parses numeric strings and numbers', () => {
    expect(parseThemeRadiusRem('0.25')).toBe(0.25);
    expect(parseThemeRadiusRem(0.5)).toBe(0.5);
  });

  it('defaults to 0.5 for garbage values; an empty string parses as 0', () => {
    expect(parseThemeRadiusRem('abc')).toBe(0.5);
    expect(parseThemeRadiusRem(undefined)).toBe(0.5);
    // Number('') === 0 is finite, so the stored default keeps a real zero.
    expect(parseThemeRadiusRem('')).toBe(0);
  });
});

describe('antdBorderRadius', () => {
  it('scales the rem radius by 16 into px', () => {
    expect(antdBorderRadius(prefs({ radius: '0.5' }))).toBe(8);
    expect(antdBorderRadius(prefs({ radius: '0' }))).toBe(0);
  });
});

describe('applyThemeCssVariables', () => {
  beforeEach(() => {
    const root = document.documentElement;
    root.className = '';
    root.removeAttribute('style');
    delete root.dataset.theme;
    delete root.dataset.builtinTheme;
    delete root.dataset.radius;
  });

  it('writes dark tokens, radius, font sizes and accessibility toggles', () => {
    const root = document.documentElement;
    applyThemeCssVariables(prefs({
      mode: 'dark', builtinType: 'zinc', radius: '0.5', fontSize: 14,
      app: { colorWeakMode: true, colorGrayMode: false },
    }), '#ffffff');

    expect(root.dataset.theme).toBe('dark');
    expect(root.dataset.builtinTheme).toBe('zinc');
    expect(root.dataset.radius).toBe('0.5');
    expect(root.style.getPropertyValue('--radius')).toBe('0.5rem');
    expect(root.style.getPropertyValue('--font-size-base')).toBe('14px');
    expect(root.style.getPropertyValue('--menu-font-size')).toBe('calc(14px * 0.875)');
    expect(root.style.fontSize).toBe('14px');
    expect(root.classList.contains('invert-mode')).toBe(true);
    expect(root.classList.contains('grayscale-mode')).toBe(false);
    expect(root.style.getPropertyValue('--primary-foreground')).toBe('#09090b');
  });

  it('sets the neutral preset text palette in dark mode and clears it otherwise', () => {
    const root = document.documentElement;
    applyThemeCssVariables(prefs({ mode: 'dark', builtinType: 'zinc' }), '#ffffff');
    expect(root.style.getPropertyValue('--text')).toBe('#fafafa');
    expect(root.style.getPropertyValue('--muted')).toBe('#a1a1aa');
    expect(root.style.getPropertyValue('--border')).toBe('#27272a');

    // A non-neutral builtin must not leak the neutral palette into the theme.
    applyThemeCssVariables(prefs({ mode: 'dark', builtinType: 'violet' }), '#ffffff');
    expect(root.style.getPropertyValue('--text')).toBe('');
    expect(root.style.getPropertyValue('--muted')).toBe('');
    expect(root.style.getPropertyValue('--border')).toBe('');
  });

  it('uses the custom primary color and switches back to light', () => {
    const root = document.documentElement;
    applyThemeCssVariables(prefs({ mode: 'light', builtinType: 'custom', colorPrimary: '#0066e6' }), '#0066e6');

    expect(root.dataset.theme).toBe('light');
    expect(root.style.getPropertyValue('--primary')).toBe('#0066e6');
    // #0066e6 luminance is low → light foreground.
    expect(root.style.getPropertyValue('--primary-foreground')).toBe('#fafafa');
  });
});
