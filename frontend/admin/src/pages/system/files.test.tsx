import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { StrictMode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  deleteFileApi: vi.fn(),
  downloadFileApi: vi.fn(),
  getFileDetailApi: vi.fn(),
  listFilesApi: vi.fn(),
  uploadFileApi: vi.fn(),
  uploadFileByUrlApi: vi.fn(),
  reload: vi.fn(),
  crudProps: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  deleteFileApi: apiMocks.deleteFileApi,
  downloadFileApi: apiMocks.downloadFileApi,
  getFileContentBlobApi: vi.fn(),
  getFileDetailApi: apiMocks.getFileDetailApi,
  getUploadLimitApi: vi.fn(async () => ({ maxFileSizeMb: 20 })),
  getMyNoticeApi: vi.fn(),
  listDepartmentsApi: vi.fn(),
  listFilesApi: apiMocks.listFilesApi,
  listMyNoticesApi: vi.fn(),
  listMyNotificationsApi: vi.fn(),
  listRolesApi: vi.fn(),
  listNoticeTargetsApi: vi.fn(async () => ({ items: [] })),
  listUsersApi: vi.fn(),
  markNoticeReadApi: vi.fn(),
  markNotificationReadApi: vi.fn(),
  publishNoticeApi: vi.fn(),
  revokeNoticeApi: vi.fn(),
  storageFileContentUrl: (id: number) => `/api/system/files/${id}/content`,
  toAbsoluteHttpUrl: (path: string) => path,
  uploadFileApi: apiMocks.uploadFileApi,
  uploadFileByUrlApi: apiMocks.uploadFileByUrlApi,
}));

vi.mock('@/components/ResourceCrudPage', () => ({
  ResourceCrudPage: (props: unknown) => {
    apiMocks.crudProps(props);
    return null;
  },
}));

vi.mock('@/components/DataTablePage', () => ({
  DataTablePage: ({
    title,
    loadData,
    columns = [],
    actions = [],
    extra,
    selectionActions,
  }: {
    title: string;
    loadData: (query: { keyword: string; page: number; pageSize: number }) => unknown;
    columns?: Array<{ dataIndex?: string; render?: (value: unknown, row: Record<string, unknown>) => React.ReactNode }>;
    actions?: Array<{ label: string; confirmName?: (row: { id: number; originalName: string }) => string; onClick: (row: { id: number; originalName: string }, reload: () => Promise<void>) => unknown }>;
    extra?: React.ReactNode;
    selectionActions?: (selection: { selectedKeys: number[]; clear: () => void }) => React.ReactNode;
  }) => {
    void loadData({ keyword: '', page: 1, pageSize: 20, filters: {} } as never);
    const row = {
      id: 9,
      originalName: 'photo.png',
      extension: 'png',
      mimeType: 'image/png',
      accessType: 'public',
    };
    const nameColumn = columns.find((column) => column.dataIndex === 'originalName');
    const previewColumn = columns.find((column) => column.dataIndex === 'preview');
    const typeColumn = columns.find((column) => column.dataIndex === 'mimeType');
    return (
      <div data-columns={columns.map((column) => column.dataIndex ?? '').join(',')}>
        <h1>{title}</h1>
        <div data-testid="preview-cell">{previewColumn?.render?.(row.id, row)}</div>
        <div data-testid="file-name-cell">{nameColumn?.render?.(row.originalName, row)}</div>
        <div data-testid="type-cell">{typeColumn?.render?.(row.mimeType, row)}</div>
        <div>{selectionActions?.({ selectedKeys: [], clear: vi.fn() })}</div>
        <div>{extra}</div>
        {actions.map((action) => (
          <button key={action.label} data-confirm-name={action.confirmName?.(row)} onClick={() => void action.onClick(row, apiMocks.reload)}>
            {action.label}
          </button>
        ))}
      </div>
    );
  },
}));

import { FilePage } from './files';

describe('FilePage', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  const emptyList = () => {
    apiMocks.listFilesApi.mockResolvedValue({ items: [], total: 0 });
  };

  it('lists files without any recycle-bin entry and without recycled param', async () => {
    emptyList();

    render(
      <StrictMode>
        <FilePage />
      </StrictMode>,
    );

    expect(screen.getByText('文件管理')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /回收站/ })).not.toBeInTheDocument();
    expect(apiMocks.listFilesApi).toHaveBeenCalledWith(
      expect.objectContaining({ page: 1, pageSize: 20 }),
    );
    expect(apiMocks.listFilesApi.mock.calls[0]?.[0]).not.toHaveProperty('recycled');
  });

  it('deletes a row permanently and reports 已删除', async () => {
    emptyList();
    apiMocks.deleteFileApi.mockResolvedValue(undefined);

    render(
      <StrictMode>
        <FilePage />
      </StrictMode>,
    );

    expect(screen.getByRole('button', { name: '删除' })).toHaveAttribute(
      'data-confirm-name',
      'photo.png',
    );

    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(apiMocks.deleteFileApi).toHaveBeenCalledWith(9));
    await waitFor(() =>
      expect(screen.getByText('已删除')).toBeInTheDocument(),
    );
  });

  it('opens the drag-and-drop upload modal instead of the file picker', async () => {
    emptyList();

    render(
      <StrictMode>
        <FilePage />
      </StrictMode>,
    );

    fireEvent.click(screen.getByRole('button', { name: /上传文件/ }));
    await waitFor(() =>
      expect(
        screen.getByText('拖拽文件到此处，或点击选择文件'),
      ).toBeInTheDocument(),
    );
  });

  it('puts the preview column first and opens the preview overlay on click', () => {
    emptyList();

    render(
      <StrictMode>
        <FilePage />
      </StrictMode>,
    );

    const previewCell = screen.getByTestId('preview-cell');
    const img = previewCell.querySelector('img.file-thumb__img');
    expect(img).not.toBeNull();
    expect(img).toHaveAttribute('src', '/api/system/files/9/content');
    expect(img).toHaveAttribute('loading', 'lazy');

    const columnsHost = previewCell.parentElement!;
    expect(columnsHost.getAttribute('data-columns')).toMatch(/^preview,originalName,/);

    // 操作栏不再保留「预览」按钮，点击第一列缩略图打开同一个预览遮罩。
    expect(screen.queryByRole('button', { name: '预览' })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: '复制链接' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '下载' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '删除' })).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '预览 photo.png' }));
    expect(screen.getByRole('dialog', { name: '预览' })).toBeInTheDocument();
  });

  it('shows a readable file type label instead of the raw mime type', () => {
    emptyList();

    render(
      <StrictMode>
        <FilePage />
      </StrictMode>,
    );

    expect(screen.getByTestId('type-cell')).toHaveTextContent('PNG 图片');
  });

  it('renders a disabled batch-delete button until rows are selected', () => {
    emptyList();

    render(
      <StrictMode>
        <FilePage />
      </StrictMode>,
    );

    expect(screen.getByRole('button', { name: '批量删除' })).toBeDisabled();
  });
});
