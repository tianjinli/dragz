import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { StrictMode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  listResourceApi: vi.fn(),
  listDepartmentsApi: vi.fn(),
  listUsersApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  createResourceApi: vi.fn(),
  deleteResourceApi: vi.fn(),
  listResourceApi: apiMocks.listResourceApi,
  updateResourceApi: vi.fn(),
  updateResourceEnabledApi: vi.fn(),
  updateResourceVisibleApi: vi.fn(),
  listDepartmentsApi: apiMocks.listDepartmentsApi,
  listUsersApi: apiMocks.listUsersApi,
  listMenusApi: async () => [],
  listAssignableMenusApi: async () => [],
}));
vi.mock('@/stores/access', () => ({ hasAccessByCodes: () => true }));

const preferencesState = {
  preferences: {
    app: { timezone: 'Asia/Shanghai' },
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

import { PositionPage } from './positions';

describe('PositionPage search', () => {
  afterEach(cleanup);

  it('renders positions as table rows', async () => {
    apiMocks.listResourceApi.mockResolvedValue({ items: [{ id: 1, name: '工程师', code: 'ENG', userCount: 3, sort: 1, enabled: true, remark: '研发' }], total: 1 });

    const { container } = render(<StrictMode><PositionPage /></StrictMode>);

    await waitFor(() => expect(container.querySelector('.ant-table-tbody tr.ant-table-row')).not.toBeNull());
    expect(container.querySelector('.ant-table-tbody tr.ant-table-row')!.textContent).toContain('工程师');
    expect(container.querySelector('.ant-table-thead')!.textContent).toContain('岗位名称');
    expect(apiMocks.listResourceApi).toHaveBeenCalledWith('/system/positions', expect.objectContaining({ keyword: '', page: 1, pageSize: 20 }));
  });

  it('submits keyword only when clicking query', async () => {
    apiMocks.listResourceApi.mockResolvedValue({ items: [], total: 0 });

    render(<StrictMode><PositionPage /></StrictMode>);
    await waitFor(() => expect(apiMocks.listResourceApi).toHaveBeenCalledWith('/system/positions', expect.objectContaining({ keyword: '', page: 1, pageSize: 20 })));
    const callsAfterLoad = apiMocks.listResourceApi.mock.calls.length;

    fireEvent.change(screen.getByPlaceholderText('名称或编码'), { target: { value: 'dev' } });
    expect(apiMocks.listResourceApi.mock.calls.length).toBe(callsAfterLoad);

    fireEvent.click(screen.getByRole('button', { name: /查\s*询/ }));
    await waitFor(() => expect(apiMocks.listResourceApi).toHaveBeenLastCalledWith('/system/positions', expect.objectContaining({ keyword: 'dev', page: 1, pageSize: 20 })));
  });
});
