import { cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  effectiveDark: vi.fn(),
  usePreferencesStore: vi.fn(),
  update: vi.fn(),
  applyPreferencesThemeNow: vi.fn(),
  runThemeViewTransition: vi.fn(),
}));

vi.mock('@/stores/preferences', () => ({
  effectiveDark: mocks.effectiveDark,
  usePreferencesStore: mocks.usePreferencesStore,
}));

vi.mock('@/utils/theme-transition', () => ({
  applyPreferencesThemeNow: mocks.applyPreferencesThemeNow,
  runThemeViewTransition: mocks.runThemeViewTransition,
}));

import { ThemeModeButton } from './ThemeModeButton';

const prefs = {
  theme: { mode: 'light', builtinType: 'custom', colorPrimary: '#0066e6' },
};

function mockStore() {
  mocks.usePreferencesStore.mockImplementation((selector: (state: unknown) => unknown) =>
    selector({ preferences: prefs, update: mocks.update }),
  );
}

describe('ThemeModeButton', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    // The toggle runs the transition callback synchronously in tests.
    mocks.runThemeViewTransition.mockImplementation(
      (_event: unknown, apply: () => void) => apply(),
    );
    mockStore();
  });

  afterEach(cleanup);

  it('shows the moon icon and the to-dark hint while in light mode', () => {
    mocks.effectiveDark.mockReturnValue(false);

    const { container } = render(<ThemeModeButton />);

    const button = container.querySelector('button') as HTMLButtonElement;
    expect(button.className).toContain('is-light');
    expect(button.getAttribute('aria-label')).toBe('切换到深色');
    expect(container.querySelector('.theme-mode-icon')).not.toBeNull();
  });

  it('shows the sun icon while in dark mode', () => {
    mocks.effectiveDark.mockReturnValue(true);

    const { container } = render(<ThemeModeButton />);

    const button = container.querySelector('button') as HTMLButtonElement;
    expect(button.className).toContain('is-dark');
    expect(button.getAttribute('aria-label')).toBe('切换到浅色');
  });

  it('toggles to dark and applies the new theme immediately', () => {
    mocks.effectiveDark.mockReturnValue(false);
    const { container } = render(<ThemeModeButton />);

    fireEvent.click(container.querySelector('button') as HTMLButtonElement);

    expect(mocks.runThemeViewTransition).toHaveBeenCalledTimes(1);
    expect(mocks.applyPreferencesThemeNow).toHaveBeenCalledTimes(1);
    const applied = mocks.applyPreferencesThemeNow.mock.calls[0][0];
    expect(applied.theme.mode).toBe('dark');
    expect(applied.theme.builtinType).toBe('custom');
    // Only the theme slice is persisted, not the whole preferences object.
    expect(mocks.update).toHaveBeenCalledWith({ theme: applied.theme });
  });

  it('toggles back to light while dark', () => {
    mocks.effectiveDark.mockReturnValue(true);
    const { container } = render(<ThemeModeButton />);

    fireEvent.click(container.querySelector('button') as HTMLButtonElement);

    const applied = mocks.applyPreferencesThemeNow.mock.calls[0][0];
    expect(applied.theme.mode).toBe('light');
  });

  it('appends the caller className and honors the icon size', () => {
    mocks.effectiveDark.mockReturnValue(false);

    const { container } = render(<ThemeModeButton className="ml-2" iconSize={20} />);

    const button = container.querySelector('button') as HTMLButtonElement;
    expect(button.className).toContain('ml-2');
    const icon = container.querySelector('.theme-mode-icon') as SVGElement;
    expect(icon.getAttribute('width')).toBe('20');
  });
});
