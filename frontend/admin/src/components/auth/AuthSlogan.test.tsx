import { cleanup, render } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { AUTH_LOGO } from '@/constants/auth';
import { defaultPreferences, usePreferencesStore } from '@/stores/preferences';
import { AuthSlogan } from './AuthSlogan';

describe('AuthSlogan', () => {
  afterEach(cleanup);

  it('renders the app name and logo from preferences', () => {
    render(<AuthSlogan />);

    const img = document.querySelector('img') as HTMLImageElement;
    expect(img.getAttribute('src')).toBe(AUTH_LOGO);
    expect(img.getAttribute('alt')).toBe(defaultPreferences.app.name);
    expect(document.querySelector('.auth-logo-mark span')?.textContent).toBe(defaultPreferences.app.name);
  });

  it('follows a renamed app preference', () => {
    const prefs = JSON.parse(JSON.stringify(defaultPreferences)) as typeof defaultPreferences;
    prefs.app.name = '自定义品牌';
    usePreferencesStore.setState({ preferences: prefs });

    render(<AuthSlogan />);

    expect(document.querySelector('img')?.getAttribute('alt')).toBe('自定义品牌');
    expect(document.querySelector('.auth-logo-mark span')?.textContent).toBe('自定义品牌');
  });
});
