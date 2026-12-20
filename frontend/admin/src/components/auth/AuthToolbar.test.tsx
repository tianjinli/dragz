import { cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { defaultPreferences } from '@/stores/preferences';

const mocks = vi.hoisted(() => ({
  usePreferencesStore: vi.fn(),
  update: vi.fn(),
}));

vi.mock('@/stores/preferences', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/stores/preferences')>();
  return { ...actual, usePreferencesStore: mocks.usePreferencesStore };
});

vi.mock('@/components/ThemeModeButton', () => ({
  ThemeModeButton: () => <button type="button">theme-mode</button>,
}));

import { AuthToolbar } from './AuthToolbar';

function mockPrefs(overrides: Record<string, unknown> = {}) {
  const prefs = JSON.parse(JSON.stringify(defaultPreferences)) as Record<string, any>;
  Object.assign(prefs.theme, overrides.theme ?? {});
  Object.assign(prefs.widget, overrides.widget ?? {});
  prefs.app.authPageLayout = overrides.authPageLayout ?? prefs.app.authPageLayout;
  mocks.usePreferencesStore.mockImplementation((selector: (state: unknown) => unknown) =>
    selector({ preferences: prefs, update: mocks.update }),
  );
  return prefs;
}

describe('AuthToolbar', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(cleanup);

  it('renders a color preset per palette entry (custom excluded)', () => {
    mockPrefs();
    const { container } = render(<AuthToolbar />);

    const presets = container.querySelectorAll('.auth-color-presets button');
    expect(presets.length).toBeGreaterThan(3);
    expect(presets.length).toBeLessThan(10);
    expect(container.querySelector('.auth-palette-button')).not.toBeNull();
  });

  it('marks the active preset selected and updates theme+primary on click', () => {
    mockPrefs({ theme: { builtinType: 'violet' } });
    const { container } = render(<AuthToolbar />);

    const selected = container.querySelector('.auth-color-presets button.selected') as HTMLButtonElement;
    expect(selected.getAttribute('aria-label')).toBe('violet');
    expect(selected.getAttribute('aria-pressed')).toBe('true');

    const other = Array.from(
      container.querySelectorAll('.auth-color-presets button'),
    ).find((button) => button.getAttribute('aria-label') !== 'violet') as HTMLButtonElement;
    fireEvent.click(other);

    expect(mocks.update).toHaveBeenCalledTimes(1);
    const patch = mocks.update.mock.calls[0][0];
    expect(patch.theme.builtinType).toBe(other.getAttribute('aria-label'));
    // The primary color is re-resolved for the new builtin theme.
    expect(patch.theme.colorPrimary).toBeTruthy();
  });

  it('always renders the language toggle when the widget is enabled', () => {
    mockPrefs({ widget: { languageToggle: true } });
    const { container } = render(<AuthToolbar />);

    expect(container.querySelector('button[aria-label="切换语言"]')).not.toBeNull();
  });

  it('hides the language toggle when the widget is disabled', () => {
    mockPrefs({ widget: { languageToggle: false } });
    const { container } = render(<AuthToolbar />);

    expect(container.querySelector('button[aria-label="切换语言"]')).toBeNull();
  });

  it('hides the theme mode button when themeToggle is disabled', () => {
    mockPrefs({ widget: { themeToggle: false } });
    const { container } = render(<AuthToolbar />);

    expect(container.textContent).not.toContain('theme-mode');
  });

  it('shows the theme mode button when themeToggle is enabled', () => {
    mockPrefs({ widget: { themeToggle: true } });
    const { container } = render(<AuthToolbar />);

    expect(container.textContent).toContain('theme-mode');
  });
});
