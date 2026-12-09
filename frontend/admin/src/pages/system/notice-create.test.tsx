import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { StrictMode } from 'react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  createResourceApi: vi.fn(),
  deleteResourceApi: vi.fn(),
  getResourceApi: vi.fn(),
  listDepartmentsApi: vi.fn(),
  listResourceApi: vi.fn(),
  listRolesApi: vi.fn(),
  listNoticeTargetsApi: vi.fn(async () => ({ items: [] })),
  listUsersApi: vi.fn(),
  updateResourceApi: vi.fn(),
  updateResourceStatusApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  createResourceApi: apiMocks.createResourceApi,
  deleteResourceApi: apiMocks.deleteResourceApi,
  getNoticeApi: vi.fn(),
  getResourceApi: apiMocks.getResourceApi,
  listDepartmentsApi: apiMocks.listDepartmentsApi,
  listResourceApi: apiMocks.listResourceApi,
  listRolesApi: apiMocks.listRolesApi,
  listNoticeTargetsApi: apiMocks.listNoticeTargetsApi,
  listUsersApi: apiMocks.listUsersApi,
  updateResourceApi: apiMocks.updateResourceApi,
  updateResourceStatusApi: apiMocks.updateResourceStatusApi,
  updateResourceEnabledApi: apiMocks.updateResourceStatusApi,
}));
vi.mock('@/stores/access', () => ({ hasAccessByCodes: () => true }));
vi.mock('@/stores/preferences', () => ({
  usePreferencesStore: Object.assign(() => ({}), {
    getState: () => ({ preferences: { custom: { defaultTableSize: 20 } } }),
  }),
}));
vi.mock('@/components/NoticeRealtimeAlerts', () => ({ NoticeRealtimeAlerts: () => null }));

class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
vi.stubGlobal('ResizeObserver', ResizeObserverStub);

import { NoticePage } from './content';

describe('NoticePage create form', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('keeps 通知 selected on the first click', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);
    apiMocks.listUsersApi.mockResolvedValue({ items: [], total: 0 });
    apiMocks.listDepartmentsApi.mockResolvedValue([]);
    apiMocks.listRolesApi.mockResolvedValue([]);

    render(
      <StrictMode>
        <MemoryRouter>
          <NoticePage />
        </MemoryRouter>
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    fireEvent.change(await screen.findByLabelText('标题'), { target: { value: '保留我' } });
    fireEvent.click(await screen.findByText('通知'));

    await waitFor(() => {
      expect(screen.getByText('通知').closest('.ant-segmented-item')).toHaveClass(
        'ant-segmented-item-selected',
      );
    });
    expect(screen.getByLabelText('标题')).toHaveValue('保留我');
  });

  it('starts 发布时间 empty and submits no publish time', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);
    apiMocks.listUsersApi.mockResolvedValue({ items: [], total: 0 });
    apiMocks.listDepartmentsApi.mockResolvedValue([]);
    apiMocks.listRolesApi.mockResolvedValue([]);
    apiMocks.createResourceApi.mockResolvedValue({ id: 1 });

    render(
      <StrictMode>
        <MemoryRouter>
          <NoticePage />
        </MemoryRouter>
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    const publishInput = (await screen.findByLabelText(
      '发布时间',
    )) as HTMLInputElement;
    // The field is optional and must not be seeded with a default time.
    await waitFor(() => expect(publishInput.value).toBe(''));

    fireEvent.change(await screen.findByLabelText('标题'), {
      target: { value: '清空发布时间' },
    });
    const editor = await screen.findByRole('textbox', { name: '内容' });
    // ProseMirror ignores innerHTML writes, so replace the text the way a user
    // would: paste sanitized HTML into the (still empty) document.
    fireEvent.paste(editor, {
      clipboardData: {
        getData: (type: string) => (type === 'text/html' ? '<p>正文</p>' : ''),
      },
    });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() =>
      expect(apiMocks.createResourceApi).toHaveBeenCalledWith(
        '/system/notices',
        expect.objectContaining({ publishAt: null }),
      ),
    );
  });

  it('does not show a content validation error when create opens', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);
    apiMocks.listUsersApi.mockResolvedValue({ items: [], total: 0 });
    apiMocks.listDepartmentsApi.mockResolvedValue([]);
    apiMocks.listRolesApi.mockResolvedValue([]);

    render(
      <StrictMode>
        <MemoryRouter>
          <NoticePage />
        </MemoryRouter>
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    await screen.findByRole('textbox', { name: '内容' });

    await waitFor(() => {
      expect(screen.queryByText('请输入内容')).toBeNull();
    });
  });

  it('clears content after edit then create', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      {
        id: 9,
        title: '旧公告',
        noticeType: 'announcement',
        priority: 'normal',
        status: 'draft',
        content: '<p>旧正文</p>',
        targetType: 'all',
        targetIds: [],
        isPinned: false,
      },
    ]);
    apiMocks.listUsersApi.mockResolvedValue({ items: [], total: 0 });
    apiMocks.listDepartmentsApi.mockResolvedValue([]);
    apiMocks.listRolesApi.mockResolvedValue([]);
    apiMocks.getResourceApi.mockResolvedValue({
      id: 9,
      title: '旧公告',
      noticeType: 'announcement',
      priority: 'normal',
      status: 'draft',
      content: '<p>旧正文</p>',
      targetType: 'all',
      targetIds: [],
      isPinned: false,
    });

    render(
      <StrictMode>
        <MemoryRouter>
          <NoticePage />
        </MemoryRouter>
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '修改' }));
    const editEditor = await screen.findByRole('textbox', { name: '内容' });
    await waitFor(() => expect(editEditor.textContent).toContain('旧正文'));

    fireEvent.click(screen.getByRole('button', { name: '关闭' }));
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));

    const createEditor = await screen.findByRole('textbox', { name: '内容' });
    await waitFor(() =>
      expect(createEditor.textContent ?? '').not.toContain('旧正文'),
    );
  });
});
