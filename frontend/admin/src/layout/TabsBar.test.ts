import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createElement } from 'react';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { tabCloseAvailability, TabsBar } from './TabsBar';
import { usePreferencesStore } from '@/stores/preferences';
import { useTabsStore } from '@/stores/tabs';
import type { TabDefinition } from '@/types';

const tab = (key: string): TabDefinition => ({ key, path: key, title: key });

function CurrentPath() {
  const location = useLocation();
  return createElement('output', { 'data-testid': 'current-path' }, location.pathname + location.search);
}

beforeEach(() => {
  localStorage.clear();
  usePreferencesStore.getState().reset();
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    unobserve() {}
    disconnect() {}
  });
  Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', {
    configurable: true,
    value: vi.fn(),
  });
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  Reflect.deleteProperty(HTMLElement.prototype, 'scrollIntoView');
});

describe('tab more-menu availability', () => {
  it('disables close-left on the first tab and close-right on the last tab', () => {
    const tabs = [tab('/a'), tab('/b'), tab('/c')];
    expect(tabCloseAvailability(tabs[0]!, tabs)).toMatchObject({
      canClose: true,
      canCloseLeft: false,
      canCloseRight: true,
      canCloseOthers: true,
      canCloseAll: true,
    });
    expect(tabCloseAvailability(tabs[2]!, tabs)).toMatchObject({
      canCloseLeft: true,
      canCloseRight: false,
    });
  });

  it('disables close-all when only one tab remains', () => {
    const tabs = [tab('/users')];
    expect(tabCloseAvailability(tabs[0]!, tabs)).toEqual({
      canClose: false,
      canCloseAll: false,
      canCloseLeft: false,
      canCloseOthers: false,
      canCloseRight: false,
    });
  });

  it('disables every close action when only the workbench remains', () => {
    const tabs = [tab('/analytics')];
    expect(tabCloseAvailability(tabs[0]!, tabs)).toEqual({
      canClose: false,
      canCloseAll: false,
      canCloseLeft: false,
      canCloseOthers: false,
      canCloseRight: false,
    });
  });
});

describe('TabsBar wheel behavior', () => {
  it('navigates to the tab path when its key is only the pathname', () => {
    const tabs = [
      { ...tab('/a'), path: '/a?tab=details' },
      tab('/b'),
    ];
    useTabsStore.setState({
      activeKey: '/b',
      tabs,
      visitHistory: ['/a', '/b'],
      maximized: false,
      refreshKeys: {},
    });

    render(
      createElement(
        MemoryRouter,
        { initialEntries: ['/b'] },
        createElement(TabsBar),
        createElement(CurrentPath),
      ),
    );

    fireEvent.click(screen.getByText('/a'));
    expect(screen.getByTestId('current-path')).toHaveTextContent('/a?tab=details');
  });

  it('keeps the active tab when the wheel scrolls over the tab bar', () => {
    const tabs = [tab('/a'), tab('/b'), tab('/c')];
    useTabsStore.setState({
      activeKey: '/a',
      tabs,
      visitHistory: ['/a'],
      maximized: false,
      refreshKeys: {},
    });

    const { container } = render(
      createElement(
        MemoryRouter,
        { initialEntries: ['/a'] },
        createElement(TabsBar),
        createElement(CurrentPath),
      ),
    );
    const scroller = container.querySelector<HTMLElement>('.tabs-scroll');
    expect(scroller).not.toBeNull();

    fireEvent.wheel(scroller!, { deltaY: 100 });
    fireEvent.wheel(scroller!, { deltaY: -100 });

    expect(screen.getByTestId('current-path')).toHaveTextContent('/a');
    expect(useTabsStore.getState().activeKey).toBe('/a');
  });
});
