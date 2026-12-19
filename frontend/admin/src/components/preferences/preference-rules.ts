import { effectiveDark } from '@/stores/preferences';
import type { Preferences } from '@/types';

export interface PreferenceDisabledRules {
  darkHeader: boolean;
  darkSidebar: boolean;
  sidebar: boolean;
}

/**
 * Semi-dark sidebar/header only apply under light (effective) theme.
 * Explicit `dark` or `auto` resolving to system dark disables those switches (vben parity).
 */
export function getPreferenceDisabledRules(preferences: Preferences): PreferenceDisabledRules {
  const { layout } = preferences.app;
  const dark = effectiveDark(preferences);
  return {
    darkHeader: dark,
    darkSidebar: dark || layout === 'header-nav',
    sidebar: layout === 'header-nav',
  };
}
