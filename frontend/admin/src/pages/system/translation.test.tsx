import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { StrictMode } from 'react';
import i18n from '@/i18n';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  createResourceApi: vi.fn(),
  deleteResourceApi: vi.fn(),
  deleteTranslationByCodeApi: vi.fn(),
  exportTranslationsApi: vi.fn(),
  getResourceApi: vi.fn(),
  importTranslationsApi: vi.fn(),
  listResourceApi: vi.fn(),
  listTranslationCandidatesApi: vi.fn(),
  purgeOrphansApi: vi.fn(),
  translatePresetTextApi: vi.fn(),
  updateResourceApi: vi.fn(),
  updateResourceStatusApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  createResourceApi: apiMocks.createResourceApi,
  deleteResourceApi: apiMocks.deleteResourceApi,
  deleteTranslationByCodeApi: apiMocks.deleteTranslationByCodeApi,
  exportTranslationsApi: apiMocks.exportTranslationsApi,
  getResourceApi: apiMocks.getResourceApi,
  importTranslationsApi: apiMocks.importTranslationsApi,
  listResourceApi: apiMocks.listResourceApi,
  listTranslationCandidatesApi: apiMocks.listTranslationCandidatesApi,
  purgeOrphansApi: apiMocks.purgeOrphansApi,
  translatePresetTextApi: apiMocks.translatePresetTextApi,
  updateResourceApi: apiMocks.updateResourceApi,
  updateResourceStatusApi: apiMocks.updateResourceStatusApi,
  updateResourceEnabledApi: apiMocks.updateResourceStatusApi,
}));
vi.mock('@/stores/access', () => ({ hasAccessByCodes: () => true }));

const preferencesState = {
  preferences: {
    custom: { defaultTableSize: 20, enableFormFullscreen: false },
  },
};
vi.mock('@/stores/preferences', () => ({
  usePreferencesStore: Object.assign(
    (selector?: (state: typeof preferencesState) => unknown) => (selector ? selector(preferencesState) : preferencesState),
    { getState: () => preferencesState },
  ),
}));

class ResizeObserverMock {
  disconnect() {}
  observe() {}
  unobserve() {}
}
vi.stubGlobal('ResizeObserver', ResizeObserverMock);
vi.mock('@/components/Page', () => ({ Page: ({ children }: { children: React.ReactNode }) => <>{children}</> }));

import { TranslationPage } from './translation';

// The list API returns exactly code / zhCN / en.
const translatedRow = {
  code: 'menu.dashboard',
  zhCN: '工作台',
  en: 'Dashboard',
};
const untranslatedRow = {
  code: 'menu.system',
  zhCN: '系统管理',
  en: '',
};

const rowOf = (element: HTMLElement) => element.closest('.ant-table-row');

function headerLabels(): string[] {
  return Array.from(document.querySelectorAll('thead th')).map((node) => (node.textContent ?? '').trim());
}

async function openEditor(key: string, editLabel: RegExp) {
  const row = rowOf(await screen.findByText(key));
  expect(row).not.toBeNull();
  fireEvent.click(within(row!).getByRole('button', { name: editLabel }));
  await waitFor(() => expect(document.getElementById('zhCN')).not.toBeNull());
}

describe('TranslationPage', () => {
  beforeEach(() => {
    apiMocks.translatePresetTextApi.mockResolvedValue({
      text: '',
      provider: 'stub',
      cached: false,
    });
    apiMocks.exportTranslationsApi.mockResolvedValue(undefined);
    apiMocks.importTranslationsApi.mockResolvedValue({ imported: 0, skipped: 0 });
    apiMocks.purgeOrphansApi.mockResolvedValue({ removed: 0 });
    apiMocks.deleteTranslationByCodeApi.mockResolvedValue(undefined);
  });

  afterEach(() => {
    cleanup();
    void i18n.changeLanguage('zh-CN');
    vi.clearAllMocks();
  });

  it('renders exactly code, Chinese and English columns', async () => {
    apiMocks.listResourceApi.mockResolvedValue({ items: [translatedRow], total: 1 });
    render(<StrictMode><TranslationPage /></StrictMode>);

    await waitFor(() => expect(headerLabels()).toContain('中文'));
    expect(headerLabels()).toEqual(['标识', '中文', '英文', '操作']);
    expect(screen.getByText('工作台')).toBeInTheDocument();
    expect(screen.getByText('Dashboard')).toBeInTheDocument();
    expect(apiMocks.listResourceApi).toHaveBeenCalledWith(
      '/system/translations',
      expect.not.objectContaining({ lang: expect.anything() }),
    );
  }, 120000);

  it('uses short create and edit drawer titles', async () => {
    apiMocks.listResourceApi.mockResolvedValue({ items: [translatedRow], total: 1 });
    apiMocks.listTranslationCandidatesApi.mockResolvedValue([]);
    render(<StrictMode><TranslationPage /></StrictMode>);

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    await waitFor(() =>
      expect(document.querySelector('.form-drawer-title')?.textContent).toBe('新增翻译'),
    );

    fireEvent.click(await screen.findByRole('button', { name: '关闭' }));
    await openEditor('menu.dashboard', /修改/);
    await waitFor(() =>
      expect(document.querySelector('.form-drawer-title')?.textContent).toBe('编辑翻译'),
    );
  }, 120000);

  it('switches the list group through the header tabs', async () => {
    apiMocks.listResourceApi.mockResolvedValue({ items: [translatedRow], total: 1 });
    render(<StrictMode><TranslationPage /></StrictMode>);

    await waitFor(() => expect(apiMocks.listResourceApi).toHaveBeenCalled());
    apiMocks.listResourceApi.mockClear();
    apiMocks.listResourceApi.mockResolvedValue({ items: [translatedRow], total: 1 });

    fireEvent.click(await screen.findByRole('tab', { name: '菜单' }));
    await waitFor(() =>
      expect(apiMocks.listResourceApi).toHaveBeenCalledWith(
        '/system/translations',
        expect.objectContaining({ namespace: 'menu' }),
      ),
    );

    apiMocks.listResourceApi.mockClear();
    fireEvent.click(await screen.findByRole('tab', { name: '全部' }));
    await waitFor(() =>
      expect(apiMocks.listResourceApi).toHaveBeenCalledWith(
        '/system/translations',
        expect.not.objectContaining({ namespace: expect.anything() }),
      ),
    );
  });

  it('maps the drawer fields onto the save payload', async () => {
    void i18n.changeLanguage('en-US');
    apiMocks.listResourceApi.mockResolvedValue({ items: [translatedRow], total: 1 });
    render(<StrictMode><TranslationPage /></StrictMode>);

    await waitFor(() => expect(headerLabels()).toContain('English'));
    await openEditor('menu.dashboard', /Edit/);
    const chinese = document.getElementById('zhCN') as HTMLInputElement;
    const english = document.getElementById('en') as HTMLInputElement;
    expect(chinese.value).toBe('工作台');
    expect(english.value).toBe('Dashboard');

    fireEvent.change(chinese, { target: { value: '控制台' } });
    fireEvent.change(english, { target: { value: 'Workbench' } });
    fireEvent.click(await screen.findByRole('button', { name: /Save/ }));
    await waitFor(() => expect(apiMocks.updateResourceApi).toHaveBeenCalled());
    expect(apiMocks.updateResourceApi.mock.calls[0][2]).toEqual({
      code: 'menu.dashboard',
      source: '控制台',
      values: { en: 'Workbench' },
    });
  }, 120000);

  it('lets an untranslated row be filled in from the drawer', async () => {
    apiMocks.listResourceApi.mockResolvedValue({ items: [untranslatedRow], total: 1 });
    render(<StrictMode><TranslationPage /></StrictMode>);

    await waitFor(() => expect(screen.getByText('未翻译')).toBeInTheDocument());
    await openEditor('menu.system', /修改/);
    const english = document.getElementById('en') as HTMLInputElement;
    expect(english.value).toBe('');

    fireEvent.change(english, { target: { value: 'System' } });
    fireEvent.click(await screen.findByRole('button', { name: /保\s*存/ }));
    await waitFor(() => expect(apiMocks.updateResourceApi).toHaveBeenCalled());
    expect(apiMocks.updateResourceApi.mock.calls[0][2]).toEqual({
      code: 'menu.system',
      source: '系统管理',
      values: { en: 'System' },
    });
  }, 120000);

  it('requires every drawer field, so an empty translation cannot be saved', async () => {
    apiMocks.listResourceApi.mockResolvedValue({ items: [untranslatedRow], total: 1 });
    render(<StrictMode><TranslationPage /></StrictMode>);

    await waitFor(() => expect(screen.getByText('未翻译')).toBeInTheDocument());
    await openEditor('menu.system', /修改/);
    expect((document.getElementById('en') as HTMLInputElement).value).toBe('');

    fireEvent.click(await screen.findByRole('button', { name: /保\s*存/ }));

    // Required rule keeps the drawer open and never reaches the API.
    await waitFor(() => expect(document.getElementById('en')).not.toBeNull());
    expect(apiMocks.updateResourceApi).not.toHaveBeenCalled();
  }, 120000);

  it('adds a translation by picking an entity that has none yet', async () => {
    apiMocks.listResourceApi.mockResolvedValue({ items: [untranslatedRow], total: 1 });
    apiMocks.listTranslationCandidatesApi.mockResolvedValue([
      { code: 'menu.system', source: '系统管理' },
    ]);
    render(<StrictMode><TranslationPage /></StrictMode>);

    await waitFor(() => expect(screen.getByText('未翻译')).toBeInTheDocument());
    fireEvent.click(await screen.findByRole('button', { name: /新\s*增/ }));
    const keyInput = await waitFor(() => {
      const node = document.getElementById('code');
      expect(node).not.toBeNull();
      return node as HTMLInputElement;
    });
    fireEvent.mouseDown(keyInput);
    fireEvent.click(
      await waitFor(() => {
        const option = Array.from(
          document.querySelectorAll('.ant-select-item-option'),
        ).find((node) => node.textContent?.trim() === 'menu.system');
        expect(option).toBeDefined();
        return option as HTMLElement;
      }),
    );
    expect((document.getElementById('zhCN') as HTMLInputElement).value).toBe('系统管理');

    fireEvent.change(document.getElementById('en') as HTMLInputElement, {
      target: { value: 'System' },
    });
    fireEvent.click(await screen.findByRole('button', { name: /保\s*存/ }));
    await waitFor(() => expect(apiMocks.createResourceApi).toHaveBeenCalled());
    expect(apiMocks.createResourceApi.mock.calls[0]).toEqual([
      '/system/translations',
      {
        code: 'menu.system',
        source: '系统管理',
        values: { en: 'System' },
      },
    ]);
  }, 120000);

  it('does not refill the old Chinese text when re-adding a deleted code', async () => {
    apiMocks.listResourceApi.mockResolvedValue({ items: [untranslatedRow], total: 1 });
    apiMocks.listTranslationCandidatesApi.mockResolvedValue([
      { code: 'dict.priority.test', source: '' },
    ]);
    render(<StrictMode><TranslationPage /></StrictMode>);

    fireEvent.click(await screen.findByRole('button', { name: /新\s*增/ }));
    const codeInput = await waitFor(() => {
      const node = document.getElementById('code');
      expect(node).not.toBeNull();
      return node as HTMLInputElement;
    });
    fireEvent.mouseDown(codeInput);
    fireEvent.click(
      await waitFor(() => {
        const option = Array.from(
          document.querySelectorAll('.ant-select-item-option'),
        ).find((node) => node.textContent?.trim() === 'dict.priority.test');
        expect(option).toBeDefined();
        return option as HTMLElement;
      }),
    );
    const chinese = document.getElementById('zhCN') as HTMLInputElement;
    expect(chinese.value).toBe('');

    fireEvent.change(chinese, { target: { value: '新测试' } });
    fireEvent.change(document.getElementById('en') as HTMLInputElement, {
      target: { value: 'New Test' },
    });
    fireEvent.click(await screen.findByRole('button', { name: /保\s*存/ }));
    await waitFor(() => expect(apiMocks.createResourceApi).toHaveBeenCalled());
    expect(apiMocks.createResourceApi.mock.calls[0][1]).toEqual({
      code: 'dict.priority.test',
      source: '新测试',
      values: { en: 'New Test' },
    });
  }, 120000);

  it('deletes every translation of the row by code and hides it from the list', async () => {
    const hidden = new Set<string>();
    apiMocks.listResourceApi.mockImplementation(() =>
      Promise.resolve({
        items: [translatedRow, untranslatedRow].filter((row) => !hidden.has(row.code)),
        total: 2 - hidden.size,
      }),
    );
    apiMocks.deleteTranslationByCodeApi.mockImplementation((code: string) => {
      hidden.add(code);
      return Promise.resolve(undefined);
    });
    render(<StrictMode><TranslationPage /></StrictMode>);

    const untranslated = rowOf(await screen.findByText('menu.system'));
    expect(within(untranslated!).getByRole('button', { name: /删除/ })).toBeEnabled();

    const translated = rowOf(screen.getByText('menu.dashboard'));
    fireEvent.click(within(translated!).getByRole('button', { name: /删除/ }));
    fireEvent.click(await screen.findByRole('button', { name: /确\s*[定认]/ }));
    await waitFor(() =>
      expect(apiMocks.deleteTranslationByCodeApi).toHaveBeenCalledWith('menu.dashboard'),
    );
    expect(apiMocks.deleteTranslationByCodeApi).toHaveBeenCalledTimes(1);
    expect(apiMocks.deleteResourceApi).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.queryByText('menu.dashboard')).toBeNull());
    expect(screen.getByText('menu.system')).toBeInTheDocument();
  }, 120000);

  it('translates one field into the other language on demand', async () => {
    void i18n.changeLanguage('en-US');
    apiMocks.listResourceApi.mockResolvedValue({ items: [translatedRow], total: 1 });
    apiMocks.translatePresetTextApi.mockImplementation(({ text, target }) =>
      Promise.resolve({ text: `${text}-${target}`, provider: 'stub', cached: false }),
    );
    render(<StrictMode><TranslationPage /></StrictMode>);

    await waitFor(() => expect(headerLabels()).toContain('English'));
    await openEditor('menu.dashboard', /Edit/);
    const buttons = await screen.findAllByRole('button', { name: /Translate the current/ });
    expect(buttons).toHaveLength(2);

    fireEvent.click(buttons[0]);
    await waitFor(() =>
      expect(apiMocks.translatePresetTextApi).toHaveBeenCalledWith({
        text: '工作台',
        source: 'zh',
        target: 'en',
      }),
    );
    await waitFor(() =>
      expect((document.getElementById('en') as HTMLInputElement).value).toBe('工作台-en'),
    );

    apiMocks.translatePresetTextApi.mockClear();
    fireEvent.click(buttons[1]);
    await waitFor(() =>
      expect(apiMocks.translatePresetTextApi).toHaveBeenCalledWith({
        text: '工作台-en',
        source: 'en',
        target: 'zh',
      }),
    );
  }, 120000);

  it('shows maintenance actions as icons only', async () => {
    apiMocks.listResourceApi.mockResolvedValue({ items: [translatedRow], total: 1 });
    render(<StrictMode><TranslationPage /></StrictMode>);

    await waitFor(() => expect(apiMocks.listResourceApi).toHaveBeenCalled());
    for (const name of [/导\s*出/, /导\s*入/, /清理孤儿/]) {
      const button = await screen.findByRole('button', { name });
      expect(button.textContent).toBe('');
    }

    fireEvent.click(await screen.findByRole('tab', { name: '菜单' }));
    fireEvent.click(await screen.findByRole('button', { name: /导\s*出/ }));
    await waitFor(() =>
      expect(apiMocks.exportTranslationsApi).toHaveBeenCalledWith({
        namespace: 'menu',
      }),
    );

    apiMocks.listResourceApi.mockClear();
    fireEvent.click(await screen.findByRole('button', { name: /清理孤儿/ }));
    fireEvent.click(await screen.findByRole('button', { name: /确\s*[定认]/ }));
    await waitFor(() => expect(apiMocks.purgeOrphansApi).toHaveBeenCalled());
    await waitFor(() => expect(apiMocks.listResourceApi).toHaveBeenCalled());
  }, 120000);
});
