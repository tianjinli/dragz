import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Preferences } from '@/types';

const mocks = vi.hoisted(() => ({
  applyThemeCssVariables: vi.fn(),
  cssColorToHex: vi.fn(),
  resolveThemePrimaryColor: vi.fn(),
}));

vi.mock('@/utils/theme-css', () => ({ applyThemeCssVariables: mocks.applyThemeCssVariables }));
vi.mock('@/stores/preferences', () => ({
  cssColorToHex: mocks.cssColorToHex,
  resolveThemePrimaryColor: mocks.resolveThemePrimaryColor,
}));

import { applyPreferencesThemeNow, runThemeViewTransition } from './theme-transition';

function prefs(mode: 'light' | 'dark'): Preferences {
  // The preferences store module is mocked in this file, so build a minimal
  // object instead of cloning defaultPreferences.
  return {
    theme: { mode, builtinType: 'custom', colorPrimary: '#0066e6' },
  } as unknown as Preferences;
}

interface FakeAnimation { onfinish: (() => void) | null }
let fakeTransition: { ready: Promise<void>; skipTransition: ReturnType<typeof vi.fn> };
let animations: FakeAnimation[];
let animateCalls: Array<{ keyframes: unknown; options: Record<string, unknown> }>;

function installViewTransition() {
  fakeTransition = { ready: Promise.resolve(), skipTransition: vi.fn() };
  Object.defineProperty(document, 'startViewTransition', {
    configurable: true,
    value: (callback: () => void) => {
      callback();
      return fakeTransition;
    },
  });
  animations = [];
  animateCalls = [];
  Object.defineProperty(document.documentElement, 'animate', {
    configurable: true,
    value: (keyframes: unknown, options: Record<string, unknown>) => {
      animateCalls.push({ keyframes, options });
      const animation: FakeAnimation = { onfinish: null };
      animations.push(animation);
      return animation;
    },
  });
}

describe('runThemeViewTransition', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    delete document.documentElement.dataset.theme;
  });

  afterEach(() => {
    // Remove the installed stubs so other tests see a plain jsdom document.
    delete (document as unknown as Record<string, unknown>).startViewTransition;
    delete (document.documentElement as unknown as Record<string, unknown>).animate;
    vi.unstubAllGlobals();
  });

  it('applies the change directly when startViewTransition is unsupported', () => {
    const apply = vi.fn();
    runThemeViewTransition({ clientX: 10, clientY: 20 }, apply);

    expect(apply).toHaveBeenCalledTimes(1);
    expect(apply).toHaveBeenCalledWith();
  });

  it('applies directly when the user prefers reduced motion', () => {
    const matchMediaSpy = vi.fn((query: string) => ({ matches: true, media: query }));
    vi.stubGlobal('matchMedia', matchMediaSpy);
    const apply = vi.fn();

    runThemeViewTransition({ clientX: 0, clientY: 0 }, apply);

    expect(matchMediaSpy).toHaveBeenCalledWith('(prefers-reduced-motion: reduce)');
    expect(apply).toHaveBeenCalledTimes(1);
  });

  it('expands the new snapshot with a circle when switching to dark', async () => {
    installViewTransition();
    document.documentElement.dataset.theme = 'light';
    const apply = vi.fn();

    runThemeViewTransition({ clientX: 100, clientY: 50 }, apply);
    await fakeTransition.ready;

    expect(apply).toHaveBeenCalledTimes(1);
    expect(animateCalls).toHaveLength(1);
    const { keyframes, options } = animateCalls[0];
    const clipPath = (keyframes as { clipPath: string[] }).clipPath;
    expect(clipPath[0]).toBe('circle(0px at 100px 50px)');
    expect(clipPath[1]).toMatch(/^circle\(\d+(\.\d+)?px at 100px 50px\)$/);
    expect(options.duration).toBe(450);
    expect(options.easing).toBe('ease-in');
    expect(options.pseudoElement).toBe('::view-transition-new(root)');

    // Finishing the animation skips the rest of the snapshot work.
    expect(fakeTransition.skipTransition).not.toHaveBeenCalled();
    animations[0].onfinish?.();
    expect(fakeTransition.skipTransition).toHaveBeenCalledTimes(1);
  });

  it('reverses the circle and fades the old snapshot when switching to light', async () => {
    installViewTransition();
    document.documentElement.dataset.theme = 'dark';
    const apply = vi.fn();

    runThemeViewTransition({ clientX: 0, clientY: 0 }, apply);
    await fakeTransition.ready;

    const { keyframes, options } = animateCalls[0];
    const clipPath = (keyframes as { clipPath: string[] }).clipPath;
    expect(clipPath[0]).toMatch(/^circle\(\d+(\.\d+)?px at 0px 0px\)$/);
    expect(clipPath[1]).toBe('circle(0px at 0px 0px)');
    expect(options.pseudoElement).toBe('::view-transition-old(root)');
  });
});

describe('applyPreferencesThemeNow', () => {
  it('resolves the primary color to hex before applying css variables', () => {
    mocks.resolveThemePrimaryColor.mockReturnValue('rgb(0, 102, 230)');
    mocks.cssColorToHex.mockReturnValue('#0066e6');
    const preferences = prefs('light');

    applyPreferencesThemeNow(preferences);

    expect(mocks.resolveThemePrimaryColor).toHaveBeenCalledWith(preferences);
    expect(mocks.cssColorToHex).toHaveBeenCalledWith('rgb(0, 102, 230)');
    expect(mocks.applyThemeCssVariables).toHaveBeenCalledWith(preferences, '#0066e6');
  });
});
