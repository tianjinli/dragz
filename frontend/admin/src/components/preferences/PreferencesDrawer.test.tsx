import { App as AntApp } from 'antd';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { defaultPreferences, usePreferencesStore } from '@/stores/preferences';
import { useLocaleStore } from '@/stores/locale';
import { PreferencesDrawer } from './PreferencesDrawer';

function renderDrawer() {
  return render(<MemoryRouter><AntApp><PreferencesDrawer onClose={() => undefined} open /></AntApp></MemoryRouter>);
}

function mockMatchMedia(dark: boolean) {
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: (query: string) => ({
      matches: query.includes('prefers-color-scheme: dark') ? dark : false,
      media: query,
      onchange: null,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
      addListener: () => undefined,
      removeListener: () => undefined,
      dispatchEvent: () => false,
    }),
  });
}

describe('Golden Master preferences drawer', () => {
  beforeEach(() => {
    mockMatchMedia(false);
    usePreferencesStore.setState({ preferences: structuredClone(defaultPreferences) });
  });
  afterEach(cleanup);

  it('renders the three exact sections and tracks reset state', () => {
    renderDrawer();
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(screen.getAllByRole('tab').map((tab) => tab.textContent)).toEqual(['外观', '布局', '通用']);
    const reset = screen.getByRole('button', { name: '数据有变化，点击可进行重置' });
    expect(reset).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: '浅色' }));
    expect(reset).toBeEnabled();
    fireEvent.click(reset);
    expect(usePreferencesStore.getState().preferences).toEqual(defaultPreferences);
  });

  it('resets language to Chinese along with preferences', () => {
    useLocaleStore.setState({ locale: 'en-US' });
    usePreferencesStore.setState({
      preferences: { ...structuredClone(defaultPreferences), app: { ...defaultPreferences.app, locale: 'en-US' } },
    });
    renderDrawer();
    fireEvent.click(screen.getByRole('tab', { name: '通用' }));
    const reset = screen.getByRole('button', { name: '数据有变化，点击可进行重置' });
    expect(reset).toBeEnabled();
    fireEvent.click(reset);
    expect(useLocaleStore.getState().locale).toBe('zh-CN');
    expect(usePreferencesStore.getState().preferences).toEqual(defaultPreferences);
  });

  it('applies header-nav and parent-child disabled rules', () => {
    renderDrawer();
    fireEvent.click(screen.getByRole('tab', { name: '布局' }));
    expect(screen.queryByText('内容全屏')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: '水平' }));
    expect(screen.queryByRole('switch', { name: '显示侧边栏' })).not.toBeInTheDocument();
    expect(screen.queryByRole('spinbutton', { name: '侧边栏宽度' })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('switch', { name: '显示标签栏' }));
    expect(screen.getByRole('switch', { name: '显示标签页图标' })).toBeDisabled();
  });

  it('shows breadcrumb settings only in vertical layout', () => {
    renderDrawer();
    fireEvent.click(screen.getByRole('tab', { name: '布局' }));
    expect(screen.getByRole('heading', { name: '面包屑' })).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '水平' }));
    expect(screen.queryByRole('heading', { name: '面包屑' })).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '混合' }));
    expect(screen.queryByRole('heading', { name: '面包屑' })).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '垂直' }));
    expect(screen.getByRole('heading', { name: '面包屑' })).toBeInTheDocument();
  });

  it('hides semi-dark sidebar/header when follow-system resolves to dark', () => {
    mockMatchMedia(true);
    usePreferencesStore.setState({
      preferences: {
        ...structuredClone(defaultPreferences),
        theme: { ...defaultPreferences.theme, mode: 'auto' },
      },
    });
    renderDrawer();
    expect(screen.queryByRole('switch', { name: '深色侧边栏' })).not.toBeInTheDocument();
    expect(screen.queryByRole('switch', { name: '深色顶栏' })).not.toBeInTheDocument();
  });

  it('hides semi-dark sidebar/header in explicit dark theme', () => {
    usePreferencesStore.setState({
      preferences: {
        ...structuredClone(defaultPreferences),
        theme: { ...defaultPreferences.theme, mode: 'dark' },
      },
    });
    renderDrawer();
    expect(screen.queryByRole('switch', { name: '深色侧边栏' })).not.toBeInTheDocument();
    expect(screen.queryByRole('switch', { name: '深色顶栏' })).not.toBeInTheDocument();
  });

  it('keeps semi-dark sidebar/header available when follow-system resolves to light', () => {
    mockMatchMedia(false);
    usePreferencesStore.setState({
      preferences: {
        ...structuredClone(defaultPreferences),
        theme: { ...defaultPreferences.theme, mode: 'auto' },
      },
    });
    renderDrawer();
    expect(screen.getByRole('switch', { name: '深色侧边栏' })).toBeEnabled();
    expect(screen.getByRole('switch', { name: '深色顶栏' })).toBeEnabled();
  });

  it('opens the dropdown select with a check on the selected option and updates on pick', () => {
    renderDrawer();
    fireEvent.click(screen.getByRole('tab', { name: '布局' }));
    fireEvent.click(screen.getByRole('button', { name: '全局搜索' }));

    expect(screen.getByRole('listbox', { name: '全局搜索' })).toBeInTheDocument();
    expect(screen.getByRole('option', { name: '顶栏' })).toHaveAttribute('aria-selected', 'true');

    fireEvent.click(screen.getByRole('option', { name: '不显示' }));

    expect(usePreferencesStore.getState().preferences.widget.globalSearchButtonPosition).toBe('none');
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument();
  });

  it('closes the dropdown select on outside click without changing the value', () => {
    renderDrawer();
    fireEvent.click(screen.getByRole('tab', { name: '布局' }));
    fireEvent.click(screen.getByRole('button', { name: '全局搜索' }));
    expect(screen.getByRole('listbox')).toBeInTheDocument();

    fireEvent.mouseDown(screen.getByRole('heading', { name: '小部件' }));

    expect(screen.queryByRole('listbox')).not.toBeInTheDocument();
    expect(usePreferencesStore.getState().preferences.widget.globalSearchButtonPosition).toBe('header');
  });
});
